package cataloghistory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"rommeta/internal/catalogtxn"
)

// A short-lived switch log is also used when retained history is disabled.
// Slots are private to the transaction. Every rename consumes exactly one
// source. Recovery infers the completed prefix from both ends of each move.
type switchItem struct{ Path, Before, After string }
type switchPlan struct {
	ID, Platform, Record string
	Items                []switchItem
	Seal                 string
}

func switchDir(id string) string { return filepath.Join(".rommeta", "publish-"+id) }
func (p *switchPlan) slot(i int, side string) string {
	return filepath.Join(switchDir(p.ID), fmt.Sprintf("%s-%d", side, i))
}
func (p *switchPlan) encode() ([]byte, error) {
	p.Seal = ""
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	p.Seal = fmt.Sprintf("%x", sha256.Sum256(raw))
	return json.Marshal(p)
}

// Treat a created or removed directory as a unit. Replacements inside
// surviving cards move only the changed file, never sibling archives.
func switchHash(ctx context.Context, root, rel string) (string, error) {
	dir, name := filepath.Split(filepath.FromSlash(rel))
	if err := checkDir(root, filepath.ToSlash(filepath.Clean(dir))); err != nil {
		return "", err
	}
	path := filepath.Join(root, dir, name)
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if reparse(st) {
		return "", fmt.Errorf("unsafe publication path")
	}
	if st.IsDir() {
		tree, err := catalogtxn.InspectPayload(ctx, path)
		if err != nil {
			return "", err
		}
		return tree.Revision, nil
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("unexpected publication payload")
	}
	h, err := hashFile(root, filepath.ToSlash(rel))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%s", st.Mode(), h)))), nil
}

func (p *switchPlan) validate() error {
	if !recordName.MatchString(p.ID) || !single(p.Platform) || len(p.Items) == 0 || p.Record != "" && !digestOK(p.Record) {
		return fmt.Errorf("invalid publication scope")
	}
	seen := map[string]bool{}
	for _, a := range p.Items {
		if safeRel(a.Path) != nil || (!strings.HasPrefix(a.Path, "platforms/"+p.Platform+"/") && !(p.Platform == "Arcade" && bindingName(a.Path))) ||
			a.Before == "" && a.After == "" || a.Before != "" && !digestOK(a.Before) || a.After != "" && !digestOK(a.After) {
			return fmt.Errorf("invalid publication path")
		}
		k := strings.ToLower(a.Path)
		for s := k; s != "."; s = filepath.ToSlash(filepath.Dir(s)) {
			if seen[s] {
				return fmt.Errorf("overlapping publication paths")
			}
		}
		seen[k] = true
	}
	return nil
}

func (p *switchPlan) add(ctx context.Context, root, stage, rel string, f catalogtxn.Change) error {
	old, err := switchHash(ctx, root, rel)
	if err != nil {
		return err
	}
	next, err := switchHash(ctx, stage, rel)
	if err != nil {
		return err
	}
	if (old == "") != (f.Before == nil) || (next == "") != (f.After == nil) {
		return fmt.Errorf("changed publication input %q", rel)
	}
	for _, side := range []struct {
		st   *catalogtxn.State
		hash string
	}{{f.Before, old}, {f.After, next}} {
		if side.st != nil && side.st.Mode.IsRegular() && side.st.SHA256 != "" && side.hash != fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%s", side.st.Mode, side.st.SHA256)))) {
			return fmt.Errorf("publication input drift %q", rel)
		}
	}
	p.Items = append(p.Items, switchItem{rel, old, next})
	return nil
}

// PublishFiles uses the same durable reader barrier as document migrations.
// Until the marker exists the live tree is untouched. Afterwards the log
// and private slots are sufficient even if the caller's scratch is gone.
func PublishFiles(ctx context.Context, root, stage string, c catalogtxn.ChangeSet, r *Record, refresh func() error) (bool, error) {
	return publishFiles(ctx, root, stage, c, r, refresh, nil)
}
func publishFiles(ctx context.Context, root, stage string, c catalogtxn.ChangeSet, r *Record, refresh func() error, afterMove func() error) (bool, error) {
	p := switchPlan{ID: c.ID, Platform: c.Platform}
	if !recordName.MatchString(c.ID) || !single(c.Platform) || c.PlatformDelta != 0 || c.BeforeSchema != 0 {
		return false, fmt.Errorf("invalid publication")
	}
	if r != nil {
		if !r.Prepared() || r.m.Changes.ID != c.ID {
			return false, fmt.Errorf("invalid publication record")
		}
		p.Record = r.Revision()
	}
	dirs := map[string]bool{}
	for _, f := range c.Files {
		if dirs[filepath.ToSlash(filepath.Dir(f.Path))] {
			dirs[f.Path] = true
			continue
		}
		if f.Before != nil && f.Before.Mode.IsDir() || f.After != nil && f.After.Mode.IsDir() {
			dirs[f.Path] = true
		}
		if err := p.add(ctx, root, stage, "platforms/"+c.Platform+"/"+f.Path, f); err != nil {
			return false, err
		}
	}
	if c.Binding != nil {
		if err := p.add(ctx, root, stage, c.Binding.Path, *c.Binding); err != nil {
			return false, err
		}
	}
	if err := p.validate(); err != nil {
		return false, err
	}
	raw, err := p.encode()
	if err != nil || len(raw) > maxRecordBytes {
		return false, fmt.Errorf("invalid publication size")
	}
	base, err := checkedRoot(root)
	if err != nil {
		return false, err
	}
	defer base.Close()
	dir := switchDir(p.ID)
	if err = base.Mkdir(dir, 0700); err != nil {
		return false, err
	}
	armed := false
	defer func() {
		if !armed {
			_ = base.RemoveAll(dir)
		}
	}()
	for i, a := range p.Items {
		if a.After == "" {
			continue
		}
		if err = ctx.Err(); err != nil {
			return false, err
		}
		if err = os.Rename(filepath.Join(stage, filepath.FromSlash(a.Path)), filepath.Join(root, p.slot(i, "new"))); err != nil {
			return false, err
		}
	}
	tmp, _, err := stageBytes(base, dir, "plan-", bytes.NewReader(raw))
	if err != nil {
		return false, err
	}
	if err = base.Rename(tmp, filepath.Join(dir, "plan.json")); err != nil {
		return false, err
	}
	if err = syncStage(ctx, filepath.Join(root, dir)); err != nil {
		return false, err
	}
	if err = syncDir(filepath.Join(root, ".rommeta")); err != nil {
		return false, err
	}
	// The durable slots are now self-contained. Discard the private
	// projection before a crash can leave two independent staging trees.
	rel, err := filepath.Rel(root, stage)
	if err != nil || filepath.Dir(rel) != ".rommeta" || !strings.HasPrefix(filepath.Base(rel), "fold-") {
		return false, fmt.Errorf("unsafe publication stage")
	}
	if err = base.RemoveAll(rel); err != nil {
		return false, err
	}
	marker := &Record{root: root, m: manifest{Changes: c}}
	if err = marker.beginMetadata(); err != nil {
		id, e := pendingID(root)
		armed = id == p.ID || e != nil
		return false, err
	}
	armed = true
	return p.apply(ctx, root, r, refresh, afterMove)
}

func (p *switchPlan) positions(ctx context.Context, root string) ([]int, error) {
	states := make([]int, len(p.Items))
	incomplete := false
	for i, a := range p.Items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		live, err := switchHash(ctx, root, a.Path)
		if err != nil {
			return nil, err
		}
		old, err := switchHash(ctx, root, p.slot(i, "old"))
		if err != nil {
			return nil, err
		}
		next, err := switchHash(ctx, root, p.slot(i, "new"))
		if err != nil {
			return nil, err
		}
		switch {
		case live == a.Before && old == "" && next == a.After:
			states[i] = 0
		case live == "" && old == a.Before && next == a.After && old != "" && next != "":
			states[i] = 1
		case live == a.After && old == a.Before && next == "":
			states[i] = 2
		default:
			return nil, fmt.Errorf("publication evidence changed at %q", a.Path)
		}
		if incomplete && states[i] != 0 {
			return nil, fmt.Errorf("unordered publication")
		}
		incomplete = states[i] != 2
	}
	return states, nil
}

// A completed publication is durable before lifting the reader barrier.
// A cleanup failure can leave disposable slots, never an ambiguous live tree.
func (p *switchPlan) apply(ctx context.Context, root string, r *Record, refresh func() error, afterMove func() error) (bool, error) {
	states, err := p.positions(ctx, root)
	if err != nil {
		return false, err
	}
	base, err := checkedRoot(root)
	if err != nil {
		return false, err
	}
	defer base.Close()
	for i, a := range p.Items {
		if err = ctx.Err(); err != nil {
			return false, err
		}
		live := filepath.FromSlash(a.Path)
		move := func(src, dst, h string) error {
			got, e := switchHash(ctx, root, src)
			if e != nil {
				return e
			}
			if got != h {
				return fmt.Errorf("source changed during publication")
			}
			if _, e = base.Lstat(dst); !errors.Is(e, fs.ErrNotExist) {
				return fmt.Errorf("publication destination occupied")
			}
			if e = base.Rename(src, dst); e != nil {
				return e
			}
			if e = errors.Join(syncDir(filepath.Dir(filepath.Join(root, src))), syncDir(filepath.Dir(filepath.Join(root, dst)))); e != nil {
				return e
			}
			if afterMove != nil {
				return afterMove()
			}
			return nil
		}
		if states[i] == 0 && a.Before != "" {
			if err = move(live, p.slot(i, "old"), a.Before); err != nil {
				return false, err
			}
		}
		if states[i] != 2 && a.After != "" {
			if err = move(p.slot(i, "new"), live, a.After); err != nil {
				return false, err
			}
		}
	}
	if r != nil && !r.Committed() {
		if err = r.Commit(); err != nil {
			return false, err
		}
	}
	if err = refresh(); err != nil {
		return true, err
	}
	if id, e := pendingID(root); e != nil || id != p.ID {
		return true, fmt.Errorf("publication marker changed")
	}
	if err = base.Remove(filepath.FromSlash(pendingPath)); err != nil {
		return true, err
	}
	if err = syncDir(filepath.Join(root, ".rommeta")); err != nil {
		return true, err
	}
	for i, item := range p.Items {
		if item.Before == "" {
			continue
		}
		name := p.slot(i, "old")
		if h, e := switchHash(context.WithoutCancel(ctx), root, name); e != nil || h != item.Before {
			return true, fmt.Errorf("temporary original changed at %q", name)
		}
		if err = base.RemoveAll(name); err != nil {
			return true, err
		}
	}
	dir := switchDir(p.ID)
	if err = base.Remove(filepath.Join(dir, "plan.json")); err != nil {
		return true, err
	}
	return true, base.Remove(dir)
}

// PendingPublication distinguishes file transactions from schema migrations.
func PendingPublication(root, id string) (bool, error) { return pendingSwitch(root, id) }

func pendingSwitch(root, id string) (bool, error) {
	current, err := pendingID(root)
	if err != nil || current == "" || id != current {
		return false, err
	}
	err = checkDir(root, filepath.ToSlash(switchDir(id)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func recoverSwitch(ctx context.Context, root, id, revision string, refresh func(string) error) (MigrationRecovery, error) {
	result := MigrationRecovery{ID: id, State: "partially_published", Action: "resume"}
	file, err := openRegular(root, filepath.ToSlash(filepath.Join(switchDir(id), "plan.json")))
	if err != nil {
		return result, err
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxRecordBytes+1))
	file.Close()
	var p switchPlan
	if err != nil || len(raw) > maxRecordBytes || json.Unmarshal(raw, &p) != nil || p.ID != id || p.validate() != nil {
		return result, fmt.Errorf("invalid publication plan")
	}
	canonical, err := p.encode()
	if err != nil || !bytes.Equal(raw, canonical) {
		return result, fmt.Errorf("damaged publication plan")
	}
	result.Platform = p.Platform
	var r *Record
	if p.Record != "" {
		r, err = load(root, id)
		if err != nil {
			return result, err
		}
		original := r.m
		original.Phase = prepared
		if _, err = seal(&original); err != nil || original.Checksum != p.Record || (!r.Prepared() && !r.Committed()) {
			return result, fmt.Errorf("publication record changed")
		}
		if err = r.objectsOK(); err != nil {
			return result, err
		}
	}
	states, err := p.positions(ctx, root)
	if err != nil {
		return result, err
	}
	if states[len(states)-1] == 2 {
		result.State = "published_unfinalized"
		result.Action = "finalize"
	} else if r != nil && r.Committed() {
		return result, fmt.Errorf("incomplete committed publication")
	}
	result.Revision = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(p.Seal, states, result.State))))
	if refresh == nil {
		return result, nil
	}
	if revision == "" || revision != result.Revision {
		return result, fmt.Errorf("stale publication recovery preview")
	}
	result.Applied, err = p.apply(ctx, root, r, func() error { return refresh(p.Platform) }, nil)
	return result, err
}
