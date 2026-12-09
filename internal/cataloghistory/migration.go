package cataloghistory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"rommeta/internal/catalogtxn"
)

// Metadata transactions replace existing documents in the
// same existing card folders. A Linux catalog can contain distinct cards
// that differ by case. Never extend this exception to moves, new names,
// nested aliases, or a filesystem that resolves one root through another.
func CheckMigrationNames(dir string, t catalogtxn.Tree, cards []string) error {
	if runtime.GOOS != "linux" {
		return t.CheckNames(safeRel)
	}
	first := make(map[string]string, len(cards))
	groups := map[string][]string{}
	for _, card := range cards {
		key := strings.ToLower(card)
		if prev, ok := first[key]; ok {
			if groups[key] == nil {
				groups[key] = []string{prev}
			}
			groups[key] = append(groups[key], card)
		} else {
			first[key] = card
		}
	}
	exact := map[string]bool{}
	for _, group := range groups {
		var seen []os.FileInfo
		for _, name := range group {
			entry, ok := t.Lookup(name)
			if !single(name) || !ok || !entry.Mode.IsDir() {
				return fmt.Errorf("missing exact migration card %q", name)
			}
			st, err := os.Lstat(filepath.Join(dir, name))
			if err != nil {
				return err
			}
			if !st.IsDir() || slices.ContainsFunc(seen, func(other os.FileInfo) bool { return os.SameFile(st, other) }) {
				return fmt.Errorf("case collision at %q", name)
			}
			seen = append(seen, st)
			exact[name] = true
		}
	}
	return t.CheckCardNames(safeRel, exact)
}

// Both formats seal a full platform digest. V3 used a complete platform
// swap. V4 seals only metadata and requires in-place publication. Older
// readers must reject v4 rather than attempt a directory swap.
func (m *manifest) validateSchema() error {
	c := m.Changes
	if m.Version < 3 {
		if c.BeforeSchema != 0 || m.BeforeContent != "" || m.AfterContent != "" ||
			c.CatalogSchema != 0 && (c.CatalogSchema != 2 || m.Version != 2 || c.Binding != nil) {
			return fmt.Errorf("invalid catalog schema for history action")
		}
		return nil
	}
	if c.Binding != nil || c.PlatformDelta != 0 || len(c.Actions) != 1 || len(m.Members) != 0 ||
		!digestOK(m.BeforeContent) || !digestOK(m.AfterContent) || m.BeforeContent == m.AfterContent {
		return fmt.Errorf("invalid migration history scope")
	}
	a := c.Actions[0]
	native := m.Version == 4 && c.BeforeSchema == 2 && c.CatalogSchema == 2
	forward := !native && a.Kind == "migrate" ||
		native && (a.Kind == "disc-apply" || a.Kind == "edition-apply")
	if c.Reverses == "" && !forward ||
		c.Reverses != "" && a.Kind != "undo" && a.Kind != "redo" {
		return fmt.Errorf("invalid migration history action")
	}
	from, to := 1, 2
	if native {
		from = 2
	} else if a.Kind == "undo" {
		from, to = 2, 1
	}
	if c.BeforeSchema != from || c.CatalogSchema != to {
		return fmt.Errorf("invalid migration schema direction")
	}
	if len(a.Inputs) == 0 || !slices.Equal(a.Inputs, a.Targets) || !slices.IsSorted(a.Inputs) || len(a.Transfers) > 0 {
		return fmt.Errorf("invalid migration membership")
	}
	// Exactly one physical game document per owner, in the same layout on
	// both sides. A transition cannot claim a media file or a generated index.
	owners := make(map[string]string, len(a.Inputs))
	for i, f := range c.Files {
		if f.Before == nil || f.After == nil || !f.Before.Mode.IsRegular() || !f.After.Mode.IsRegular() {
			return fmt.Errorf("invalid migration document replacement")
		}
		// In-place recovery recognizes the exact published prefix. Each
		// replacement must advance it unambiguously, in canonical order.
		if m.Version == 4 && (samePayload(f.Before, f.After) || i > 0 && c.Files[i-1].Path >= f.Path) {
			return fmt.Errorf("ambiguous migration document order or state")
		}
		if f.Path == "_catalog.yaml" || f.Path == "_platform.yaml" {
			if native {
				return fmt.Errorf("native review cannot change platform headers")
			}
			continue
		}
		folder, file, ok := strings.Cut(f.Path, "/")
		if !ok {
			return fmt.Errorf("invalid migration path")
		}
		switch file {
		case "metadata.zip", "game.yaml":
			if owners[folder] != "" {
				return fmt.Errorf("duplicate migration owner")
			}
			owners[folder] = file
		case "fingerprints.yaml":
		default:
			return fmt.Errorf("invalid migration payload")
		}
	}
	if len(owners) != len(a.Inputs) {
		return fmt.Errorf("incomplete migration scope")
	}
	for i, folder := range a.Inputs {
		if owners[folder] == "" || i > 0 && a.Inputs[i-1] == folder {
			return fmt.Errorf("inconsistent migration card list")
		}
	}
	for _, f := range c.Files {
		if folder, file, _ := strings.Cut(f.Path, "/"); file == "fingerprints.yaml" && owners[folder] != "game.yaml" {
			return fmt.Errorf("unowned migration register")
		}
	}
	return nil
}

// IsMigration selects the recovery-capable lock before reversing an operation.
// The caller must reload and verify the transaction after acquiring the lock.
func IsMigration(root, id string) (bool, error) {
	if ok, err := pendingSwitch(root, id); err != nil || ok {
		return ok, err
	}
	r, err := load(root, id)
	if err != nil {
		return false, err
	}
	return r.m.Version >= 3, nil
}

// MetadataOnly distinguishes in-place migration records from legacy swaps.
func (r *Record) MetadataOnly() bool { return r.m.Version == 4 }

// The sealed digest includes unchanged documents and exact owner paths.
// Only legacy swaps also include media, sidecars and empty subdirectories.
func (r *Record) checkContents(ctx context.Context, dir string, after bool) error {
	if r.m.Version < 3 {
		return nil
	}
	want := r.m.BeforeContent
	if after {
		want = r.m.AfterContent
	}
	inspect := catalogtxn.InspectPayload
	if r.MetadataOnly() {
		inspect = catalogtxn.InspectMetadata
	}
	tree, err := inspect(ctx, dir)
	if err != nil {
		return err
	}
	if err := CheckMigrationNames(dir, tree, r.m.Changes.Actions[0].Inputs); err != nil {
		return err
	}
	for _, f := range r.m.Changes.Files {
		if _, ok := tree.Lookup(f.Path); !ok {
			return fmt.Errorf("missing exact migration path %q", f.Path)
		}
	}
	if tree.ContentDigest() != want {
		return fmt.Errorf("platform contents changed since migration")
	}
	return nil
}

// NativeEditKind identifies the forward action that validates a native
// metadata inverse. Retention keeps the predecessor chain for live records.
func (r *Record) NativeEditKind() (string, error) {
	c := r.Changes()
	if !r.MetadataOnly() || c.BeforeSchema != 2 || c.CatalogSchema != 2 {
		return "", nil
	}
	seen := map[string]bool{}
	for {
		if c.Reverses == "" {
			return c.Actions[0].Kind, nil
		}
		if seen[c.ID] {
			return "", fmt.Errorf("cyclic native metadata history")
		}
		seen[c.ID] = true
		prev, err := load(r.root, c.Reverses)
		if err != nil {
			return "", err
		}
		c = prev.Changes()
		if !prev.MetadataOnly() || c.BeforeSchema != 2 || c.CatalogSchema != 2 || c.Platform != r.m.Changes.Platform || !prev.Committed() {
			return "", fmt.Errorf("invalid native metadata predecessor %s", c.ID)
		}
	}
}
