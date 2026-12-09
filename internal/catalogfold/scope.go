package catalogfold

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogchanges"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
)

// All card documents stay available for graph checks. Only owners that can
// transfer media need their physical payloads in the writer's private tree.
type cardScope map[string]bool

// ProviderStageFilter lets the planner estimate the same files staged by
// the provider job, without opening payloads or contacting the provider.
func ProviderStageFilter(source, kind string) func(string) bool {
	s := cardScope{}
	if kind != "metadata" {
		for _, k := range providerPacks(source, kind) {
			s[k] = true
		}
	}
	return s.include
}

func providerPacks(source, kind string) []string {
	return []string{"/" + kind + "." + source + ".zip", "/media." + source + ".zip"}
}

func (s cardScope) include(path string) bool {
	owner, tail, child := strings.Cut(path, "/")
	if !child {
		return owner != "_index.sqlite" && owner != "_catalog-revision"
	}
	if s[owner] || s["*"] || s[path] {
		return true
	}
	lower := strings.ToLower(tail)
	if strings.HasPrefix(lower, "media/") {
		pack, err := catalogfs.PackName(tail)
		return err == nil && s["/"+pack]
	}
	if strings.HasPrefix(lower, "artwork.") || strings.HasPrefix(lower, "video.") || strings.HasPrefix(lower, "media.") {
		return s["/"+tail]
	}
	return true
}
func (tx *platformTransaction) stageMedia(names []string) error {
	if len(names) == 0 {
		return nil
	}
	if err := tx.checkCurrent(); err != nil {
		return err
	}
	scope := cardScope{}
	for k := range tx.scope {
		scope[k] = true
	}
	for _, name := range names {
		if !catalogedit.Component(name) {
			return fmt.Errorf("invalid media owner")
		}
		scope[name] = true
	}
	before, err := catalogtxn.InspectScope(tx.ctx, tx.originalPath, scope.include)
	if err != nil {
		return err
	}
	for _, name := range names {
		if tx.scope[name] {
			continue
		}
		err = filepath.WalkDir(filepath.Join(tx.originalPath, name), func(path string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if err := tx.ctx.Err(); err != nil {
				return err
			}
			rel, err := filepath.Rel(tx.originalPath, path)
			if err != nil {
				return err
			}
			if d.IsDir() || tx.scope.include(filepath.ToSlash(rel)) {
				return nil
			}
			return copyFoldFile(path, filepath.Join(tx.stagePath, rel))
		})
		if err != nil {
			return err
		}
	}
	if err := tx.checkCurrent(); err != nil {
		return err
	}
	tx.before = before
	tx.scope = scope
	tx.changes.ExpectedRevision = before.Revision
	return tx.checkCurrent()
}

func inverseScope(changes catalogtxn.ChangeSet) cardScope {
	scope := cardScope{}
	for _, f := range changes.Files {
		scope[f.Path] = true
	}
	return scope
}
func (s cardScope) group(g Group) {
	s[g.Keep.Folder] = true
	for _, m := range g.Merge {
		s[m.Folder] = true
	}
}
func (s cardScope) arcade(m *mameFoldPlan, targets []string) {
	if m == nil {
		return
	}
	for _, g := range m.report.Groups {
		if len(targets) > 0 && !slices.Contains(targets, g.Target) {
			continue
		}
		s[g.Target] = true
		for _, n := range g.Sources {
			s[n] = true
		}
	}
}

func scopedFold(ctx context.Context, root, platform, origin, parent string, apply, keep bool, scope cardScope) (*platformTransaction, error) {
	if keep && apply {
		return startPlatformTransaction(ctx, root, platform, origin, parent)
	}
	tx, err := stageMutation(ctx, root, platform, origin, false, apply, false, scope)
	if err == nil && parent != "" {
		tx.changes.ParentID = parent
	}
	return tx, err
}

// A projected tree must never be swapped over the live platform. A newly
// written path cannot silently replace an existing, omitted file. Nor can
// a writer drop omitted children by removing their parent directory.
func (tx *platformTransaction) checkScope(files []catalogtxn.Change) error {
	if tx.scope == nil {
		return nil
	}
	for _, f := range files {
		if f.Before == nil && !tx.scope.include(f.Path) {
			if _, err := os.Lstat(filepath.Join(tx.originalPath, filepath.FromSlash(f.Path))); !os.IsNotExist(err) {
				return fmt.Errorf("unselected media collision: %q", f.Path)
			}
		}
		if f.Before != nil && f.Before.Mode.IsDir() && (f.After == nil || !f.After.Mode.IsDir() || f.After.Mode != f.Before.Mode) {
			owner, _, _ := strings.Cut(f.Path, "/")
			if !tx.scope[owner] && !tx.scope["*"] {
				err := filepath.WalkDir(filepath.Join(tx.originalPath, filepath.FromSlash(f.Path)), func(path string, d os.DirEntry, e error) error {
					if e != nil {
						return e
					}
					rel, err := filepath.Rel(tx.originalPath, path)
					if err != nil {
						return err
					}
					if !d.IsDir() && !tx.scope.include(filepath.ToSlash(rel)) {
						return fmt.Errorf("unselected media under %q", f.Path)
					}
					return nil
				})
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (tx *platformTransaction) publishFiles() error {
	root := filepath.Dir(filepath.Dir(tx.originalPath))
	release, err := catalogedit.ProtectPublication(root)
	if err != nil {
		return tx.cancelRecord(err)
	}
	defer release()
	unlock, err := catalogaccess.Exclusive(root)
	if err != nil {
		return tx.cancelRecord(err)
	}
	defer unlock()
	if err = tx.checkCurrent(); err != nil {
		return tx.cancelRecord(err)
	}
	tx.published, err = cataloghistory.PublishFiles(tx.ctx, root, tx.stageRoot, tx.changes, tx.record, func() error { return catalogchanges.Touch(tx.originalPath) })
	if err != nil {
		if pending, e := cataloghistory.PendingPublication(root, tx.changes.ID); pending || e != nil {
			return fmt.Errorf("publication %s interrupted; inspect catalog migrate --recover %s: %w", tx.changes.ID, tx.changes.ID, err)
		}
		if !tx.published {
			return tx.cancelRecord(err)
		}
	}
	return err
}
