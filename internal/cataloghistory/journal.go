// Package cataloghistory records optional, private recovery data for one
// platform operation. History files are never catalog inputs.
package cataloghistory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"rommeta/internal/catalogtxn"
)

const (
	prepared  = "prepared"
	committed = "committed"
	aborted   = "aborted"
)

// Versions 1 through 4: each non-directory Before.SHA256 is the address of an
// independent recovery object. After.SHA256 identifies the published bytes.
// Only relative names are persisted, including temporary recovery locations.
type manifest struct {
	Version       int                  `json:"version"`
	Created       time.Time            `json:"created"`
	Phase         string               `json:"phase"`
	Changes       catalogtxn.ChangeSet `json:"changes"`
	AfterRevision string               `json:"after_revision"`
	Stage         string               `json:"stage"`
	Backup        string               `json:"backup"`
	KeepBackup    bool                 `json:"keep_backup"`
	StoredBytes   int64                `json:"stored_bytes"`
	Checksum      string               `json:"checksum"`
	Members       []member             `json:"members,omitempty"`
	BeforeContent string               `json:"before_content,omitempty"`
	AfterContent  string               `json:"after_content,omitempty"`
}

type Record struct {
	root string
	m    manifest
}

func digestOK(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func single(name string) bool {
	return !strings.Contains(name, "/") && safeRel(name) == nil && !secret.MatchString(name)
}

func (m *manifest) validate() error {
	c := m.Changes
	if m.Version < 1 || m.Version > 4 || m.Created.IsZero() || m.StoredBytes < 0 || !single(c.ID) || !single(c.ParentID) || !single(c.Platform) ||
		(c.Origin != "cli" && c.Origin != "web") || !digestOK(c.ExpectedRevision) || !digestOK(m.AfterRevision) ||
		(m.Phase != prepared && m.Phase != committed && m.Phase != aborted && m.Phase != expired) || len(c.Files) == 0 || len(c.Actions) == 0 {
		return fmt.Errorf("invalid history manifest or version")
	}
	validBackup := strings.HasPrefix(m.Backup, "backups/"+c.Platform+".fold-backup-") && strings.Count(m.Backup, "/") == 1 && safeRel(m.Backup) == nil
	if m.Version == 4 {
		validBackup = m.Backup == "" && !m.KeepBackup
	}
	if !validBackup || !strings.HasPrefix(m.Stage, ".rommeta/fold-") || strings.Count(m.Stage, "/") != 1 || safeRel(m.Stage) != nil {
		return fmt.Errorf("invalid recovery locations")
	}
	if c.PlatformDelta < -1 || c.PlatformDelta > 1 || c.PlatformDelta != 0 && (m.Version < 2 || len(c.Actions) != 1 || c.Reverses == "" && c.Actions[0].Kind != "dat" && c.Actions[0].Kind != "variants") {
		return fmt.Errorf("invalid platform transition")
	}
	if err := m.validateSchema(); err != nil {
		return err
	}
	if err := validateBinding(c); err != nil {
		return err
	}
	if m.Version == 1 && (c.Reverses != "" || c.Binding != nil || len(m.Members) > 0) {
		return fmt.Errorf("unexpected legacy history fields")
	}
	if c.Reverses != "" && (!recordName.MatchString(c.Reverses) || c.Reverses == c.ID || len(c.Actions) != 1) {
		return fmt.Errorf("invalid history predecessor")
	}
	for _, a := range c.Actions {
		if c.Reverses != "" {
			if a.Kind != "undo" && a.Kind != "redo" {
				return fmt.Errorf("invalid reversal kind")
			}
		} else if m.Version < 3 && !recordableKind(a.Kind) {
			return fmt.Errorf("unknown history action")
		}
		for _, folders := range [][]string{a.Inputs, a.Targets} {
			for _, folder := range folders {
				if !single(folder) {
					return fmt.Errorf("unsafe action folder")
				}
			}
		}
		for _, move := range a.Transfers {
			if safeRel(move.From) != nil || safeRel(move.To) != nil || secret.MatchString(move.From) || secret.MatchString(move.To) {
				return fmt.Errorf("invalid history transfer")
			}
		}
	}
	seen := map[string]bool{}
	for _, f := range c.Files {
		key := strings.ToLower(f.Path)
		if m.Version >= 3 && runtime.GOOS == "linux" {
			// validateSchema already restricts each owner to exact, fixed
			// metadata filenames and forbids creates, deletes or transfers.
			key = f.Path
		}
		if secret.MatchString(f.Path) {
			return errPrivate
		}
		if seen[key] || safeRel(f.Path) != nil || f.Before == nil && f.After == nil {
			return fmt.Errorf("invalid or conflicting history path %q", f.Path)
		}
		seen[key] = true
		for _, state := range []*catalogtxn.State{f.Before, f.After} {
			if state == nil {
				continue
			}
			if state.Mode.IsDir() && state.SHA256 == "" && state.Size == 0 {
				continue
			}
			if !state.Mode.IsRegular() || state.Size < 0 || !digestOK(state.SHA256) {
				return fmt.Errorf("invalid file evidence for %q", f.Path)
			}
			if err := validatePayloadName(f.Path); err != nil {
				return err
			}
		}
	}
	for _, v := range m.Members {
		if safeRel(v.Path) != nil || secret.MatchString(v.Path) || seen[strings.ToLower(v.Path)] || !(v.Mode.IsDir() && v.Hash == "" || v.Mode.IsRegular() && digestOK(v.Hash)) {
			return fmt.Errorf("invalid history dependency")
		}
		seen[strings.ToLower(v.Path)] = true
	}
	return nil
}

func encode(m manifest) ([]byte, error) {
	return seal(&m)
}

func seal(m *manifest) ([]byte, error) {
	m.Checksum = ""
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	m.Checksum = fmt.Sprintf("%x", sha256.Sum256(b))
	return json.Marshal(m)
}

func load(root, id string) (*Record, error) {
	data, err := readRecord(root, id)
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("invalid history record %q", id)
	}
	// Require the exact canonical wire format to reject unknown and duplicate keys.
	b, err := encode(m)
	if err != nil || m.Changes.ID != id || !bytes.Equal(b, data) {
		return nil, fmt.Errorf("damaged or unsupported history record %q", id)
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return &Record{root: root, m: m}, nil
}

func (r *Record) save(phase string) error {
	if phase != prepared {
		// Do not overwrite missing, edited or already resolved evidence.
		current, err := readRecord(r.root, r.m.Changes.ID)
		if err != nil {
			return err
		}
		expected, err := encode(r.m)
		if err != nil {
			return err
		}
		if r.m.Phase != prepared || !bytes.Equal(expected, current) {
			return fmt.Errorf("prepared history record changed")
		}
	}
	m := r.m
	m.Phase = phase
	if err := m.validate(); err != nil {
		return err
	}
	b, err := seal(&m)
	if err != nil {
		return err
	}
	if err = writeRecord(r.root, m.Changes.ID, b); err != nil {
		return err
	}
	r.m = m
	return nil
}

// Prepare runs under the writer lock. Exclusive history recording fails
// closed if any file cannot be recovered. Never persist settings or user requests.
func Prepare(ctx context.Context, root, stageRoot, backup string, keep bool, c catalogtxn.ChangeSet, before, after catalogtxn.Tree) (*Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !single(c.Platform) || !single(c.ID) || !single(c.ParentID) || c.ExpectedRevision != before.Revision {
		return nil, fmt.Errorf("invalid recording scope")
	}
	relStage, err := filepath.Rel(root, stageRoot)
	if err != nil {
		return nil, err
	}
	var relBackup string
	metadata := before.IsMetadata()
	if metadata != after.IsMetadata() || metadata && (c.BeforeSchema == 0 || backup != "" || keep) {
		return nil, fmt.Errorf("invalid metadata-only migration scope")
	}
	if !metadata {
		relBackup, err = filepath.Rel(root, backup)
		if err != nil {
			return nil, err
		}
	}
	r := &Record{root: root, m: manifest{Version: 2, Created: time.Now().UTC(), Phase: prepared, Changes: c, Stage: filepath.ToSlash(relStage), Backup: filepath.ToSlash(relBackup), KeepBackup: keep, AfterRevision: after.Revision}}
	if c.BeforeSchema != 0 {
		if !slices.EqualFunc(c.Files, before.Diff(after), func(a, b catalogtxn.Change) bool {
			return a.Path == b.Path && samePayload(a.Before, b.Before) && samePayload(a.After, b.After)
		}) {
			return nil, fmt.Errorf("migration does not match the complete physical delta")
		}
		r.m.Version = 3
		if metadata {
			r.m.Version = 4
		}
		r.m.BeforeContent = before.ContentDigest()
		r.m.AfterContent = after.ContentDigest()
	}
	src := filepath.Join(root, "platforms", c.Platform)
	dst := filepath.Join(stageRoot, "platforms", c.Platform)
	if err := checkDir(root, "platforms/"+c.Platform); err != nil && !(c.PlatformDelta == 1 && os.IsNotExist(err)) {
		return nil, err
	}
	if err := checkDir(root, r.m.Stage+"/platforms/"+c.Platform); err != nil {
		return nil, err
	}
	if !metadata {
		if err := checkDir(root, "backups"); err != nil {
			return nil, err
		}
	}
	for _, side := range []struct {
		dir  string
		tree catalogtxn.Tree
	}{{src, before}, {dst, after}} {
		if r.m.Version >= 3 && len(c.Actions) == 1 {
			err = CheckMigrationNames(side.dir, side.tree, c.Actions[0].Inputs)
		} else {
			err = side.tree.CheckNames(safeRel)
			if err != nil && runtime.GOOS == "linux" && r.m.Version == 2 && c.CatalogSchema == 2 && c.PlatformDelta == 0 && !keep {
				names, e := unchangedCardRoots(src, before, after, c)
				if e != nil {
					return nil, e
				}
				err = CheckMigrationNames(side.dir, side.tree, names)
			}
		}
		if err != nil {
			return nil, err
		}
	}
	// Check the entire policy before retaining any bytes. Only touched files
	// need content hashes; physical packs include all their members.
	for _, f := range c.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if safeRel(f.Path) != nil || secret.MatchString(f.Path) {
			return nil, fmt.Errorf("unsafe change path")
		}
		for _, side := range []struct {
			dir   string
			state *catalogtxn.State
		}{{src, f.Before}, {dst, f.After}} {
			st := side.state
			if st == nil || st.Mode.IsDir() {
				continue
			}
			if !st.Mode.IsRegular() {
				return nil, fmt.Errorf("unsupported history file %q", f.Path)
			}
			hash, err := validatedDigest(side.dir, f.Path)
			if err != nil {
				return nil, err
			}
			if st.SHA256 != "" && st.SHA256 != hash {
				return nil, fmt.Errorf("input changed during history preparation: %s", f.Path)
			}
			st.SHA256 = hash
		}
	}
	if err := r.m.validate(); err != nil {
		return nil, err
	}
	if r.m.Version < 3 {
		// A sparse stage omits unchanged media. The unchanged dependencies
		// are exactly the live siblings outside the verified physical delta.
		dependencyRoot := dst
		if c.PlatformDelta == 0 {
			dependencyRoot = src
		}
		r.m.Members, err = dependencies(ctx, dependencyRoot, c)
		if err != nil {
			return nil, err
		}
	}
	if err := r.prepareObjects(ctx, src, dst, stageRoot, metadataBarrier); err != nil {
		return nil, err
	}
	if err := r.save(prepared); err != nil {
		return nil, err
	}
	return r, nil
}

// A file publication leaves unselected card roots in place. On Linux,
// allow pre-existing case siblings only when both sides contain the same
// exact card directories and neither the action nor its delta touches them.
// CheckMigrationNames verifies separate inodes and checks nested names.
func unchangedCardRoots(src string, before, after catalogtxn.Tree, c catalogtxn.ChangeSet) ([]string, error) {
	blocked := map[string]bool{}
	for _, name := range Cards(c) {
		blocked[strings.ToLower(name)] = true
	}
	for _, change := range c.Files {
		name, _, _ := strings.Cut(change.Path, "/")
		blocked[strings.ToLower(name)] = true
	}
	list, err := os.ReadDir(src)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range list {
		n := entry.Name()
		if !entry.IsDir() || blocked[strings.ToLower(n)] {
			continue
		}
		left, l := before.Lookup(n)
		right, r := after.Lookup(n)
		if !l || !r || !left.Mode.IsDir() || left != right {
			continue
		}
		for _, doc := range []string{"game.yaml", "metadata.zip"} {
			x, ok := before.Lookup(n + "/" + doc)
			y, exists := after.Lookup(n + "/" + doc)
			if ok && exists && x.Mode.IsRegular() && x.SHA256 != "" && x.SHA256 == y.SHA256 {
				names = append(names, n)
				break
			}
		}
	}
	return names, nil
}

// Creating the prepared manifest is a separate, synchronous operation.
// Even a failed preparation flushes any new private objects before returning.
func (r *Record) prepareObjects(ctx context.Context, src, dst, stageRoot string, open func(string, ...string) (*metadataFlush, error)) (err error) {
	root, c := r.root, r.m.Changes
	var barrier *metadataFlush
	stage := syncStage
	if r.MetadataOnly() {
		if err := ensureStore(root); err != nil {
			return err
		}
		barrier, err = open(root, src, dst, filepath.Join(root, historyRoot), filepath.Join(root, transactions), filepath.Join(root, objects))
		if err != nil {
			return err
		}
		if barrier != nil {
			defer func() { err = errors.Join(err, barrier.Sync(), barrier.Close()) }()
			stage = barrier.walkStage
		}
	}
	if err := stage(ctx, dst); err != nil {
		return fmt.Errorf("sync staged platform: %w", err)
	}
	if !r.MetadataOnly() {
		if err := ensureStore(root); err != nil {
			return err
		}
	}
	if _, err := readRecord(root, c.ID); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("transaction ID already exists")
	}
	for _, f := range c.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.Before == nil || f.Before.Mode.IsDir() {
			continue
		}
		id, n, fresh, err := barrier.storeObject(root, src, f.Path, f.Before.SHA256)
		if err != nil {
			return err
		}
		if id != f.Before.SHA256 || n != f.Before.Size {
			return fmt.Errorf("preimage changed: %s", f.Path)
		}
		if fresh {
			r.m.StoredBytes += n
		}
	}
	if err := r.storeBinding(stageRoot); err != nil {
		return err
	}
	return nil
}
