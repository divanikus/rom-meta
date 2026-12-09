package cataloghistory

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const expired = "expired"

// Usage reports file lengths, not allocated filesystem blocks. LogicalBytes
// counts each retained preimage reference, including duplicate contents.
type Usage struct {
	Records           int   `json:"records"`
	Expired           int   `json:"expired"`
	Objects           int   `json:"objects"`
	ObjectBytes       int64 `json:"object_bytes"`
	ManifestBytes     int64 `json:"manifest_bytes"`
	LogicalBytes      int64 `json:"logical_bytes"`
	DeduplicatedBytes int64 `json:"deduplicated_bytes"`
	OrphanBytes       int64 `json:"orphan_bytes"`
}

type Expiration struct {
	Before    time.Time `json:"before"`
	Revision  string    `json:"revision"`
	IDs       []string  `json:"ids"`
	Objects   int       `json:"objects"`
	Bytes     int64     `json:"bytes"`
	Protected int       `json:"protected"`
	Applied   bool      `json:"applied"`
	Usage     Usage     `json:"usage"`
}

func ParseCutoff(value string) (time.Time, error) {
	cutoff, err := time.Parse(time.RFC3339, value)
	if err != nil {
		cutoff, err = time.Parse(time.DateOnly, value)
	}
	if err != nil || cutoff.IsZero() {
		return time.Time{}, fmt.Errorf("before must be a UTC date (YYYY-MM-DD) or RFC3339 timestamp")
	}
	return cutoff.UTC(), nil
}

type retentionPlan struct {
	Expiration
	records map[string]*Record
	remove  []string
}

func StorageUsage(ctx context.Context, root string) (Usage, error) {
	p, err := planRetention(ctx, root, time.Time{})
	return p.Usage, err
}

func PreviewExpiration(ctx context.Context, root string, before time.Time) (Expiration, error) {
	if before.IsZero() {
		return Expiration{}, fmt.Errorf("expiration requires an explicit cutoff")
	}
	p, err := planRetention(ctx, root, before.UTC())
	return p.Expiration, err
}

func planRetention(ctx context.Context, root string, before time.Time) (retentionPlan, error) {
	p := retentionPlan{Expiration: Expiration{Before: before, IDs: []string{}}, records: map[string]*Record{}}
	if err := ctx.Err(); err != nil {
		return p, err
	}
	rows, err := Reviews(ctx, root)
	if err != nil {
		return p, err
	}
	revision := sha256.New()
	fmt.Fprintf(revision, "retention-v1 %s\n", before.Format(time.RFC3339Nano))
	candidates := map[string]bool{}
	refs := map[string]int64{}
	var keep []string
	for _, row := range rows {
		if row.Record == nil || row.State == "uncertain" {
			return p, fmt.Errorf("history %s is uncertain: %s", row.ID, row.Detail)
		}
		m := row.Record.m
		p.records[row.ID] = row.Record
		p.Usage.Records++
		path, err := manifestPath(row.ID)
		if err != nil {
			return p, err
		}
		st, err := os.Lstat(filepath.Join(root, path))
		if err != nil {
			return p, err
		}
		p.Usage.ManifestBytes += st.Size()
		fmt.Fprintf(revision, "%s %s %s\n", row.ID, m.Checksum, row.State)
		if m.Phase == expired {
			p.Usage.Expired++
			continue
		}
		// Aborted reversals must never consume their predecessor ID. Keep
		// their original phase. No successful operation needs their preimages.
		if m.Phase == aborted {
			continue
		}
		if row.State == committed && m.Created.Before(before) {
			candidates[row.ID] = true
		} else {
			keep = append(keep, row.ID)
		}
		for _, change := range m.Changes.AllFiles() {
			if st := change.Before; st != nil && st.Mode.IsRegular() {
				if n, found := refs[st.SHA256]; found && n != st.Size {
					return p, fmt.Errorf("conflicting recovery lengths for %s", st.SHA256)
				}
				refs[st.SHA256] = st.Size
				p.Usage.LogicalBytes += st.Size
			}
		}
	}
	// If a manifest was removed by hand, its payloads could look like
	// orphans. A surviving reversal proves that the graph is incomplete.
	for _, row := range rows {
		m := row.Record.m
		id := m.Changes.Reverses
		if id == "" {
			continue
		}
		parent := p.records[id]
		if parent == nil || parent.m.Changes.Platform != row.Platform ||
			parent.m.Phase != committed && !(parent.m.Phase == expired && (m.Phase == expired || m.Phase == aborted)) {
			return p, fmt.Errorf("history %s has a missing or inconsistent predecessor %s", row.ID, id)
		}
	}
	// A kept undo or redo needs all its predecessors, regardless of age.
	for i := 0; i < len(keep); i++ {
		parent := p.records[keep[i]].m.Changes.Reverses
		if candidates[parent] {
			delete(candidates, parent)
			keep = append(keep, parent)
		}
	}
	protected := map[string]bool{}
	for _, id := range keep {
		for _, f := range p.records[id].m.Changes.AllFiles() {
			if f.Before != nil && f.Before.Mode.IsRegular() {
				protected[f.Before.SHA256] = true
			}
		}
	}
	p.Protected = len(keep)
	// Expire descendants before their ancestors. If the process stops between
	// two phase changes, every remaining retained chain is still complete.
	children := map[string]int{}
	for id := range candidates {
		parent := p.records[id].m.Changes.Reverses
		if candidates[parent] {
			children[parent]++
		}
	}
	for _, row := range rows {
		if candidates[row.ID] && children[row.ID] == 0 {
			p.IDs = append(p.IDs, row.ID)
		}
	}
	for i := 0; i < len(p.IDs); i++ {
		parent := p.records[p.IDs[i]].m.Changes.Reverses
		if candidates[parent] {
			children[parent]--
			if children[parent] == 0 {
				p.IDs = append(p.IDs, parent)
			}
		}
	}
	if len(p.IDs) != len(candidates) {
		return p, fmt.Errorf("cyclic history dependencies")
	}
	for _, id := range p.IDs {
		fmt.Fprintf(revision, "expire %s\n", id)
	}
	err = scanObjects(ctx, root, func(digest string, info fs.FileInfo) error {
		p.Usage.Objects++
		p.Usage.ObjectBytes += info.Size()
		size, referenced := refs[digest]
		if referenced {
			if size != info.Size() {
				return fmt.Errorf("damaged recovery object %s", digest)
			}
			delete(refs, digest)
		} else {
			p.Usage.OrphanBytes += info.Size()
		}
		// Old failed attempts and interrupted sweeps can leave unreferenced
		// objects. A newly appeared orphan must wait until its own cutoff.
		if !protected[digest] && (referenced || info.ModTime().Before(before)) {
			if err := verifyObject(root, digest); err != nil {
				return err
			}
			p.remove = append(p.remove, digest)
			p.Bytes += info.Size()
			fmt.Fprintf(revision, "remove %s %d\n", digest, info.Size())
		}
		return nil
	})
	if err != nil {
		return p, err
	}
	for digest := range refs {
		return p, fmt.Errorf("missing recovery object %s", digest)
	}
	p.Usage.DeduplicatedBytes = p.Usage.LogicalBytes - (p.Usage.ObjectBytes - p.Usage.OrphanBytes)
	p.Objects = len(p.remove)
	p.Revision = fmt.Sprintf("%x", revision.Sum(nil))
	return p, nil
}

// Only a canonical two-level object name is a deletion candidate. Never
// traverse links or treat interrupted writes, arbitrary files or backups as CAS.
func scanObjects(ctx context.Context, root string, visit func(string, fs.FileInfo) error) error {
	if _, err := os.Lstat(filepath.Join(root, historyRoot)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	r, err := checkedRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := walkDir(r, objects, false); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := walkDir(r, transactions, false); err != nil {
		return fmt.Errorf("cannot establish retention reachability: %w", err)
	}
	dirs, err := fs.ReadDir(r.FS(), objects)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return err
		}
		prefix := dir.Name()
		if dir.Type().IsRegular() && strings.HasPrefix(prefix, "object-") && strings.HasSuffix(prefix, ".tmp") {
			continue
		}
		if len(prefix) != 2 || !digestOK(strings.Repeat(prefix, 32)) || !dir.IsDir() {
			return fmt.Errorf("unexpected history object directory %q", prefix)
		}
		rel := objects + "/" + prefix
		if err := walkDir(r, rel, false); err != nil {
			return err
		}
		entries, err := fs.ReadDir(r.FS(), rel)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := entry.Name()
			if !digestOK(name) || !strings.HasPrefix(name, prefix) {
				return fmt.Errorf("unexpected history object name %q", name)
			}
			f, err := openRegular(root, rel+"/"+name)
			if err != nil {
				return err
			}
			info, err := f.Stat()
			f.Close()
			if err != nil {
				return err
			}
			if err := visit(name, info); err != nil {
				return err
			}
		}
	}
	return nil
}

// ApplyExpiration requires the catalog writer lock. Publish all expiration
// markers durably before unlinking a single payload. An interruption can
// leave surplus bytes but never a retained transaction missing its object.
// Preview again to reclaim remaining unreferenced objects.
func ApplyExpiration(ctx context.Context, root string, before time.Time, revision string) (Expiration, error) {
	if before.IsZero() || !digestOK(revision) {
		return Expiration{}, fmt.Errorf("provide the cutoff and revision from an expiration preview")
	}
	p, err := planRetention(ctx, root, before.UTC())
	if err != nil {
		return Expiration{}, err
	}
	if p.Revision != revision {
		return Expiration{}, fmt.Errorf("history changed, preview expiration again")
	}
	for _, id := range p.IDs {
		if err := ctx.Err(); err != nil {
			return p.Expiration, err
		}
		r, err := load(root, id)
		if err != nil {
			return p.Expiration, err
		}
		if r.Revision() != p.records[id].Revision() {
			return p.Expiration, fmt.Errorf("transaction %s changed, preview expiration again", id)
		}
		r.m.Phase = expired
		data, err := encode(r.m)
		if err != nil {
			return p.Expiration, err
		}
		if err := writeRecord(root, id, data); err != nil {
			return p.Expiration, fmt.Errorf("mark %s expired, preview again: %w", id, err)
		}
	}
	if len(p.remove) > 0 {
		if err := p.sweep(ctx, root); err != nil {
			return p.Expiration, fmt.Errorf("history cleanup incomplete, preview again: %w", err)
		}
	}
	p.Applied = true
	return p.Expiration, nil
}

func (p retentionPlan) sweep(ctx context.Context, root string) error {
	// Reread the complete record set after marking, including new records. A
	// changed manifest or unexpected ID stops cleanup before payload removal.
	ids, err := recordIDs(root)
	if err != nil {
		return err
	}
	if len(ids) != len(p.records) {
		return fmt.Errorf("manifest set changed")
	}
	expiredIDs := make(map[string]bool, len(p.IDs))
	for _, id := range p.IDs {
		expiredIDs[id] = true
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, err := load(root, id)
		if err != nil {
			return err
		}
		expected := p.records[id]
		if expected == nil {
			return fmt.Errorf("unexpected transaction %s", id)
		}
		m := expected.m
		if expiredIDs[id] {
			m.Phase = expired
		}
		want, err := encode(m)
		if err != nil {
			return err
		}
		actual, err := encode(r.m)
		if err != nil {
			return err
		}
		if !slices.Equal(want, actual) {
			return fmt.Errorf("changed transaction %s", id)
		}
	}
	r, err := checkedRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, digest := range p.remove {
		if err := ctx.Err(); err != nil {
			return err
		}
		name, err := objectPath(digest)
		if err != nil {
			return err
		}
		if err := verifyObject(root, digest); err != nil {
			return err
		}
		if err := r.Remove(filepath.FromSlash(name)); err != nil {
			return err
		}
		if err := syncDir(filepath.Dir(filepath.Join(root, name))); err != nil {
			return err
		}
	}
	return nil
}
