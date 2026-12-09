package catalogfold

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/dat"
)

type MutationCost struct {
	ChangedBytes int64 `json:"changed_bytes"`
	NewBytes     int64 `json:"new_bytes"`
	ReusedBytes  int64 `json:"reused_bytes"`
	StageBytes   int64 `json:"stage_bytes"`
	PeakBytes    int64 `json:"peak_bytes"`
	ElapsedMS    int64 `json:"elapsed_ms"`
	Paths        int   `json:"paths"`
}

type MutationResult struct {
	ID          string       `json:"id,omitempty"`
	OperationID string       `json:"operation_id,omitempty"`
	Platform    string       `json:"platform"`
	Published   bool         `json:"published"`
	Cost        MutationCost `json:"cost"`
}

// Callers own the existing catalog writer lock and derived-index batch.
// A writer receives an isolated data root, never a link to mutable live bytes.
func RecordMutation(ctx context.Context, root, platform, origin, kind string, mutate func(string) error) (MutationResult, error) {
	return runMutation(ctx, root, platform, origin, kind, true, true, 0, mutate)
}
func PreviewMutation(ctx context.Context, root, platform, origin, kind string, mutate func(string) error) (MutationResult, error) {
	return runMutation(ctx, root, platform, origin, kind, false, true, 0, mutate)
}

// NativeMutation confines a schema 2 writer to an isolated stage.
// The caller owns the catalog writer lock on apply, like RecordMutation.
func NativeMutation(ctx context.Context, root, platform, origin, kind string, apply, history bool, mutate func(string) error) (MutationResult, error) {
	return runMutation(ctx, root, platform, origin, kind, apply, history, 2, mutate)
}

// ProviderMediaMutation limits a platform job to the requested provider's
// physical packs, including loose files routed to the same packs.
func ProviderMediaMutation(ctx context.Context, root, platform, origin, source, kind string, history bool, mutate func(string) error) (MutationResult, error) {
	if !catalogedit.Component(source) {
		return MutationResult{}, fmt.Errorf("invalid media provider")
	}
	return runMutation(ctx, root, platform, origin, "media", true, history, 0, mutate, providerPacks(source, kind)...)
}

// CardMutation gives editor callbacks access to the named card's media
// without exposing any other card's media to the private writer.
func CardMutation(ctx context.Context, root, platform, origin, kind, owner string, apply, history bool, mutate func(string) error) (MutationResult, error) {
	if !catalogedit.Component(owner) {
		return MutationResult{}, fmt.Errorf("invalid owner")
	}
	return runMutation(ctx, root, platform, origin, kind, apply, history, 0, mutate, owner)
}

func runMutation(ctx context.Context, root, platform, origin, kind string, apply, history bool, schema int, mutate func(string) error, owners ...string) (MutationResult, error) {
	started := time.Now()
	result := MutationResult{Platform: platform}
	if ctx == nil {
		ctx = context.Background()
	}
	if !catalogedit.Component(platform) || mutate == nil || (origin != "web" && origin != "cli") {
		return result, fmt.Errorf("invalid mutation scope")
	}
	switch kind {
	case "edit", "raw", "fingerprints", "disc-set", "dat", "variants", "provider", "media":
	default:
		return result, fmt.Errorf("unsupported recorded mutation: %s", kind)
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return result, err
	}
	if schema == 0 && kind != "dat" {
		version, err := catalogschema.DetectPlatformVersion(filepath.Join(base, "platforms", platform))
		if err != nil {
			return result, err
		}
		if version == 2 {
			schema = 2
		}
	}
	scope := cardScope{}
	for _, owner := range owners {
		scope[owner] = true
	}
	if kind == "media" && len(owners) == 0 {
		scope["*"] = true
	}
	tx, err := stageMutation(ctx, base, platform, origin, kind == "dat" || kind == "variants", apply, false, scope)
	if err != nil {
		return result, err
	}
	defer tx.abort()
	tx.history = history
	tx.changes.CatalogSchema = schema
	work := func() error { return mutate(tx.stageRoot) }
	if kind == "dat" && tx.scope != nil {
		err = dat.WithMediaStage(tx.stagePath, tx.stageMedia, work)
	} else {
		err = work()
	}
	if err != nil {
		return result, err
	}
	inspect := catalogtxn.InspectPayload
	staged, err := inspect(ctx, tx.stagePath)
	if err != nil {
		return result, err
	}
	files := tx.before.Diff(staged)
	if schema == 2 && kind == "edit" && tx.changes.PlatformDelta == 0 {
		changed, err := tx.retargetAddonRename(files)
		if err != nil {
			return result, err
		}
		if changed {
			staged, err = inspect(ctx, tx.stagePath)
			if err != nil {
				return result, err
			}
			files = tx.before.Diff(staged)
		}
	}
	if len(files) == 0 {
		result.Cost = MutationCost{StageBytes: staged.Bytes(), PeakBytes: staged.Bytes(), ElapsedMS: time.Since(started).Milliseconds()}
		return result, tx.checkCurrent()
	}
	if err = tx.checkScope(files); err != nil {
		return result, err
	}
	cards := map[string]bool{}
	for _, f := range files {
		if cataloghistory.PlatformFile(f.Path) {
			if kind != "dat" && kind != "variants" {
				return result, fmt.Errorf("%s cannot change platform file %q", kind, f.Path)
			}
			continue
		}
		owner, _, child := strings.Cut(f.Path, "/")
		if !catalogedit.Component(owner) || !child && (f.Before != nil && !f.Before.Mode.IsDir() || f.After != nil && !f.After.Mode.IsDir()) {
			return result, fmt.Errorf("unsupported platform path %q", f.Path)
		}
		cards[owner] = true
	}
	var names []string
	for name := range cards {
		names = append(names, name)
	}
	slices.Sort(names)
	tx.changes.Actions = []catalogtxn.Action{{Kind: kind, Inputs: names, Targets: names}}
	if schema != 2 {
		if err = validateMutation(ctx, tx.stagePath, names, tx.originalPath, tx.changes.PlatformDelta); err != nil {
			return result, err
		}
	}
	result.Cost, err = estimateMutation(ctx, base, tx, staged, files, started)
	if err != nil {
		return result, err
	}
	if !apply {
		return result, tx.checkCurrent()
	}
	err = tx.commit(false)
	if tx.published {
		result.ID = tx.changes.ID
		result.OperationID = tx.changes.ParentID
		result.Published = true
	}
	result.Cost.ElapsedMS = time.Since(started).Milliseconds()
	return result, err
}

func estimateMutation(ctx context.Context, base string, tx *platformTransaction, staged catalogtxn.Tree, files []catalogtxn.Change, started time.Time) (MutationCost, error) {
	if err := tx.checkSchemas(files); err != nil {
		return MutationCost{}, err
	}
	c := MutationCost{Paths: len(files), StageBytes: staged.Bytes()}
	for _, f := range files {
		if f.After != nil {
			c.ChangedBytes += f.After.Size
		} else if f.Before != nil {
			c.ChangedBytes += f.Before.Size
		}
	}
	if !tx.history {
		c.PeakBytes = c.StageBytes
		c.ElapsedMS = time.Since(started).Milliseconds()
		return c, nil
	}
	var err error
	c.NewBytes, c.ReusedBytes, err = cataloghistory.Estimate(ctx, base, tx.originalPath, tx.stagePath, files)
	c.PeakBytes = max(tx.before.Bytes(), c.StageBytes+c.NewBytes)
	c.ElapsedMS = time.Since(started).Milliseconds()
	return c, err
}

func validateMutation(ctx context.Context, dir string, cards []string, live string, delta int) error {
	if delta == 1 {
		live = dir
	}
	if _, err := catalogfs.PlatformLayout(dir); err != nil {
		return err
	}
	return validateReversal(ctx, dir, cards, live)
}

func hasPlatformFiles(c catalogtxn.ChangeSet) bool {
	for _, f := range c.Files {
		if cataloghistory.PlatformFile(f.Path) {
			return true
		}
	}
	return false
}

func stageMutation(ctx context.Context, base, platform, origin string, allowNew, apply, documents bool, scopes ...cardScope) (*platformTransaction, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if apply {
		if err := cataloghistory.Reconcile(ctx, base, platform); err != nil {
			return nil, err
		}
	}
	live := filepath.Join(base, "platforms", platform)
	if err := cataloghistory.CheckPlatformPath(base, platform, allowNew); err != nil {
		return nil, err
	}
	delta := 0
	inspect := catalogtxn.InspectPayload
	if documents {
		inspect = catalogtxn.Inspect
	}
	var scope cardScope
	if len(scopes) != 0 {
		scope = scopes[0]
	}
	if scope != nil {
		inspect = func(ctx context.Context, path string) (catalogtxn.Tree, error) {
			return catalogtxn.InspectScope(ctx, path, scope.include)
		}
	}
	before, err := inspect(ctx, live)
	if err != nil {
		if !allowNew || !os.IsNotExist(err) {
			return nil, err
		}
		if err := cataloghistory.CheckAbsent(base, platform); err != nil {
			return nil, err
		}
		delta = 1
		before = catalogtxn.Absent()
	}
	parent := filepath.Join(base, ".rommeta")
	var scratch string
	if apply {
		if err := os.MkdirAll(parent, 0755); err != nil {
			return nil, err
		}
	} else {
		// Prefer catalog-volume scratch for hard-linked media. The nested
		// runtime path keeps preview writes out of derived-index batches.
		scratch, err = os.MkdirTemp(base, ".rommeta-preview-")
		if err != nil {
			scratch, err = os.MkdirTemp("", "rommeta-preview-")
		}
		if err != nil {
			return nil, err
		}
		parent = filepath.Join(scratch, ".rommeta")
		if err := os.Mkdir(parent, 0700); err != nil {
			os.Remove(scratch)
			return nil, err
		}
	}
	stage, err := os.MkdirTemp(parent, "fold-")
	if err != nil {
		if scratch != "" {
			os.RemoveAll(scratch)
		}
		return nil, err
	}
	tx := &platformTransaction{ctx: ctx, history: true, full: !documents, previewRoot: scratch, rename: renameFoldDirectory, removeOriginal: catalogfs.RemoveAll, before: before, root: stage, stageRoot: stage, stagePath: filepath.Join(stage, "platforms", platform), originalPath: live, changes: catalogtxn.ChangeSet{ID: catalogtxn.NewID(), ParentID: catalogtxn.NewID(), Origin: origin, Platform: platform, ExpectedRevision: before.Revision, PlatformDelta: delta}}
	if delta == 0 && scope != nil {
		tx.scope = scope
		if scope["/remove"] {
			// Inverting platform creation already verified every member. Its
			// destination is empty. No payload needs a round trip through scratch.
			st, _ := before.Lookup(".")
			err = os.MkdirAll(tx.stagePath, st.Mode.Perm())
			if err == nil {
				err = os.Chmod(tx.stagePath, st.Mode.Perm())
			}
		} else {
			err = copyMutationTree(ctx, live, tx.stagePath, scope)
		}
	} else if delta == 0 && documents {
		// Only these writers replace the two metadata documents. They must
		// never receive general media or platform-header write callbacks.
		err = clonePlatformForFoldContext(ctx, live, tx.stagePath)
	} else if delta == 0 {
		err = copyMutationTree(ctx, live, tx.stagePath)
	} else {
		err = os.MkdirAll(tx.stagePath, 0755)
	}
	if err != nil {
		tx.abort()
		return nil, err
	}
	return tx, nil
}

func copyMutationTree(ctx context.Context, from, to string, scopes ...cardScope) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		if info.IsDir() {
			if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
				return err
			}
			return os.Chmod(dst, info.Mode().Perm())
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported mutation input %q", rel)
		}
		if len(scopes) > 0 && !scopes[0].include(filepath.ToSlash(rel)) {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		if err = os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
			return err
		}
		return os.Chmod(dst, info.Mode().Perm())
	})
}

func (tx *platformTransaction) checkCurrent() error {
	if tx.changes.PlatformDelta == 1 {
		return cataloghistory.CheckAbsent(filepath.Dir(filepath.Dir(tx.originalPath)), tx.changes.Platform)
	}
	var revision string
	var err error
	if tx.scope != nil {
		var tree catalogtxn.Tree
		tree, err = catalogtxn.InspectScope(tx.ctx, tx.originalPath, tx.scope.include)
		revision = tree.Revision
	} else if tx.full {
		var tree catalogtxn.Tree
		tree, err = catalogtxn.InspectPayload(tx.ctx, tx.originalPath)
		revision = tree.Revision
	} else {
		revision, err = catalogtxn.Revision(tx.ctx, tx.originalPath)
	}
	if err != nil {
		return err
	}
	if revision != tx.changes.ExpectedRevision {
		return fmt.Errorf("catalog changed during apply; rebuild the plan for %s", tx.changes.Platform)
	}
	return nil
}

func (tx *platformTransaction) estimate(started time.Time) (MutationCost, error) {
	inspect := catalogtxn.Inspect
	if tx.full {
		inspect = catalogtxn.InspectPayload
	}
	stage, err := inspect(tx.ctx, tx.stagePath)
	if err != nil {
		return MutationCost{}, err
	}
	base := filepath.Dir(filepath.Dir(tx.originalPath))
	files := tx.before.Diff(stage)
	cost, err := estimateMutation(tx.ctx, base, tx, stage, files, started)
	if err != nil {
		return cost, err
	}
	if binding := tx.changes.Binding; binding != nil {
		added, reused, err := cataloghistory.Estimate(tx.ctx, base, base, tx.stageRoot, []catalogtxn.Change{*binding})
		if err != nil {
			return cost, err
		}
		cost.Paths++
		cost.NewBytes += added
		cost.ReusedBytes += reused
		cost.ChangedBytes += binding.After.Size
		cost.StageBytes += binding.After.Size
		cost.PeakBytes = max(cost.PeakBytes, cost.StageBytes+cost.NewBytes)
	}
	err = tx.checkCurrent()
	cost.ElapsedMS = time.Since(started).Milliseconds()
	return cost, err
}
