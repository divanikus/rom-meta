package catalogfold

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/cataloghistory"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/dat"
	"rommeta/internal/taskprogress"
)

type MigrationOptions struct {
	AssembleDiscSets bool
	DeferDiscReview  bool
	Apply            bool
	Revision         string
	ReviewPath       string
	Progress         taskprogress.Func
}

type MigrationReport struct {
	Deferred          []string              `json:"deferred_disc_reviews,omitempty"`
	Defaults          []dat.DiscSetDecision `json:"reviewed_defaults,omitempty"`
	Addons            []dat.DiscSetDecision `json:"addon_releases,omitempty"`
	Standalone        []dat.DiscSetDecision `json:"standalone_releases,omitempty"`
	AddedAlternatives []dat.DiscSetDecision `json:"added_alternatives,omitempty"`
	Assembled         []dat.DiscSetDecision `json:"assembled_disc_sets,omitempty"`
	MutationResult
	Revision  string   `json:"revision,omitempty"`
	Cards     int      `json:"cards"`
	Converted int      `json:"converted"`
	Native    int      `json:"native"`
	Holds     []string `json:"holds,omitempty"`
	Noop      bool     `json:"noop"`
}

type migrationPlan struct {
	MigrationReport
	before    catalogtxn.Tree
	review    string
	owners    []string
	documents []catalogtxn.Change
	payload   map[string][]byte
	checkLive func() error
}

func reviewDigest(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (p *migrationPlan) checkReview(path string) error {
	sum, err := reviewDigest(path)
	if err != nil {
		return err
	}
	if sum != p.review {
		return fmt.Errorf("migration review changed during planning")
	}
	return nil
}

// Keep optional platform headers optional. In particular a portable platform
// with just cards must round-trip without acquiring a generated summary.
func migrateHeader(data []byte) ([]byte, error) {
	doc, err := catalogyaml.Parse(data)
	if err != nil {
		return nil, err
	}
	root := doc.Root()
	// Validate duplicate keys, including legacy summaries with schema 0.
	var fields map[string]any
	if err := root.Decode(&fields); err != nil {
		return nil, err
	}
	if n := catalogyaml.Value(root, "schema_version"); n != nil {
		if n.Kind != yaml.ScalarNode || n.Tag != "!!int" || n.Value != "1" && n.Value != "0" {
			return nil, fmt.Errorf("expected a v1 header")
		}
		n.Value = "2"
	} else if err := catalogyaml.Set(root, "schema_version", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "2"}); err != nil {
		return nil, err
	}
	if v, err := catalogschema.ExplicitNodeVersion(root); err != nil || v != 2 {
		return nil, fmt.Errorf("invalid migrated header: %v", err)
	}
	return doc.Marshal()
}

func (p *migrationPlan) add(name string, data []byte) error {
	old, ok := p.before.Lookup(name)
	if !ok || !old.Mode.IsRegular() {
		return fmt.Errorf("missing physical document %s", name)
	}
	if err := cataloghistory.CheckProjection(name, data); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	next := catalogtxn.State{Mode: old.Mode, Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	if old.SHA256 == next.SHA256 {
		return nil
	}
	p.documents = append(p.documents, catalogtxn.Change{Path: name, Before: &old, After: &next})
	if p.payload != nil {
		p.payload[name] = data
	}
	p.Cost.StageBytes += next.Size - old.Size
	p.Cost.ChangedBytes += next.Size
	return nil
}

func (p *migrationPlan) build(ctx context.Context, base string, o MigrationOptions) error {
	if err := cataloghistory.CheckMigrationReady(ctx, base, p.Platform); err != nil {
		return err
	}
	live := filepath.Join(base, "platforms", p.Platform)
	if err := cataloghistory.CheckPlatformPath(base, p.Platform, false); err != nil {
		return err
	}
	var err error
	p.before, err = catalogtxn.InspectMetadata(ctx, live)
	if err != nil {
		return err
	}
	schema, err := catalogschema.DetectPlatformVersion(live)
	if err != nil {
		return err
	}
	packed, err := catalogfs.PlatformLayout(live)
	if err != nil {
		return err
	}
	cards, err := cm.ReadPlatform(live)
	if err != nil {
		return err
	}
	if err := unresolvedAddon(cards); err != nil {
		p.Holds = append(p.Holds, err.Error())
	}
	p.Cards = len(cards)
	if len(cards) == 0 {
		p.Holds = []string{"empty platform"}
		return nil
	}
	for _, c := range cards {
		if c.Version == 2 {
			p.Native++
		}
		if c.Version != schema {
			p.Holds = append(p.Holds, c.Folder+": mixed platform schema")
		}
		if !catalogedit.Component(c.Folder) {
			return fmt.Errorf("invalid card folder %q", c.Folder)
		}
		p.owners = append(p.owners, c.Folder)
	}
	if err = cataloghistory.CheckMigrationNames(live, p.before, p.owners); err != nil {
		return err
	}
	if len(p.Holds) > 0 {
		return nil
	}
	if schema == 2 {
		if err := cm.Validate(cards); err != nil {
			return err
		}
		p.Noop = true
		return nil
	}
	p.review, err = reviewDigest(o.ReviewPath)
	if err != nil {
		return err
	}
	review, err := dat.LoadMigrationReview(o.ReviewPath, p.Platform, cards)
	if err != nil {
		return err
	}
	if o.Apply {
		p.payload = make(map[string][]byte)
	}
	p.Cost.StageBytes = p.before.Bytes()
	for i, c := range cards {
		if err := ctx.Err(); err != nil {
			return err
		}
		o.Progress.Update("migrate", i+1, len(cards), c.Folder)
		var assembled []dat.DiscSetDecision
		if o.AssembleDiscSets || o.DeferDiscReview || o.ReviewPath != "" {
			candidate, decisions, err := review.ResolveMigrationDiscs(c, o.AssembleDiscSets, o.DeferDiscReview)
			if err != nil {
				p.Holds = append(p.Holds, fmt.Sprintf("%s: %v", c.Folder, err))
				continue
			}
			c, assembled = candidate, decisions
		}
		if len(c.Holds) > 0 {
			p.Holds = append(p.Holds, c.Folder+": "+strings.Join(c.Holds, ", "))
			continue
		}
		next, err := cm.PreviewV2(c, review.Editions[c.Folder])
		if err != nil {
			p.Holds = append(p.Holds, fmt.Sprintf("%s: %v", c.Folder, err))
			continue
		}
		if next.HasDeferredDiscs() {
			p.Deferred = append(p.Deferred, c.Folder)
		}
		for _, decision := range assembled {
			decision.Platform = p.Platform
			switch decision.Status {
			case "extended":
				p.AddedAlternatives = append(p.AddedAlternatives, decision)
			case "standalone":
				p.Standalone = append(p.Standalone, decision)
			case "default":
				p.Defaults = append(p.Defaults, decision)
			case "addon":
				p.Addons = append(p.Addons, decision)
			default:
				p.Assembled = append(p.Assembled, decision)
			}
		}
		cards[i] = next
		game, fp := next.OriginalDocuments()
		if packed {
			b, err := catalogfs.RenderMetadata(filepath.Join(live, c.Folder), game, fp)
			if err != nil {
				return fmt.Errorf("%s: %w", c.Folder, err)
			}
			if err = p.add(c.Folder+"/metadata.zip", b); err != nil {
				return err
			}
		} else {
			if err = p.add(c.Folder+"/game.yaml", game); err != nil {
				return err
			}
			if fp != nil {
				if err = p.add(c.Folder+"/fingerprints.yaml", fp); err != nil {
					return err
				}
			}
		}
		p.Converted++
	}
	if len(p.Holds) > 0 {
		p.Cost = MutationCost{}
		return nil
	}
	if err := unresolvedAddon(cards); err != nil {
		p.Holds = []string{err.Error()}
		return nil
	}
	if err := cm.Validate(cards); err != nil {
		p.Holds = []string{err.Error()}
		return nil
	}
	for _, name := range []string{"_catalog.yaml", "_platform.yaml"} {
		if _, ok := p.before.Lookup(name); !ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join(live, name))
		if err != nil {
			return err
		}
		b, err = migrateHeader(b)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err = p.add(name, b); err != nil {
			return err
		}
	}
	return p.finishMetadataPlan(ctx, base, o, "rommeta-migration-metadata-v1-v2")
}

// Both operations seal the full source metadata and exact ordered replacements.
// Separate revision domains prevent using a migration token for a disc edit.
func (p *migrationPlan) finishMetadataPlan(ctx context.Context, base string, o MigrationOptions, domain string) error {
	live := filepath.Join(base, "platforms", p.Platform)
	var err error
	slices.SortFunc(p.documents, func(a, b catalogtxn.Change) int { return strings.Compare(a.Path, b.Path) })
	// Only original bytes are on disk in preview. Projected bytes have already
	// passed the pack and privacy checks in add, and are rechecked at Prepare.
	originals := slices.Clone(p.documents)
	for i := range originals {
		originals[i].After = nil
	}
	p.Cost.Paths = len(originals)
	p.Cost.NewBytes, p.Cost.ReusedBytes, err = cataloghistory.Estimate(ctx, base, live, "", originals)
	if err != nil {
		return err
	}
	p.Cost.PeakBytes = max(p.before.Bytes(), p.Cost.StageBytes+p.Cost.NewBytes)
	if err := p.checkReview(o.ReviewPath); err != nil {
		return err
	}
	current, err := catalogtxn.InspectMetadata(ctx, live)
	if err != nil {
		return err
	}
	if current.Revision != p.before.Revision {
		return fmt.Errorf("platform changed during migration preview")
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s %q %s %s\n", domain, p.Platform, p.before.Revision, p.review)
	if o.AssembleDiscSets {
		fmt.Fprintln(h, "assemble-disc-sets")
	}
	if o.DeferDiscReview {
		fmt.Fprintln(h, "defer-disc-review")
	}
	for _, f := range p.documents {
		fmt.Fprintf(h, "%q %s\n", f.Path, f.After.SHA256)
	}
	p.Revision = fmt.Sprintf("%x", h.Sum(nil))
	return nil
}

func (p *migrationPlan) verify(files []catalogtxn.Change) error {
	if !slices.EqualFunc(files, p.documents, func(a, b catalogtxn.Change) bool {
		return a.Path == b.Path && a.Before != nil && a.After != nil && *a.Before == *b.Before && a.After.Mode == b.After.Mode && a.After.SHA256 == b.After.SHA256
	}) {
		return fmt.Errorf("migration stage differs from reviewed documents")
	}
	return nil
}

// Migrate upgrades one complete platform. Preview creates no catalog files.
// Apply recomputes the projected physical bytes before taking the writer lock,
// then checks the locked snapshot and the final staged delta against the plan.
func Migrate(ctx context.Context, root, platform string, o MigrationOptions) (MigrationReport, error) {
	started := time.Now()
	var p migrationPlan
	p.Platform = platform
	if !catalogedit.Component(platform) || catalogfs.IsBackupPlatform(platform) || o.Apply != (o.Revision != "") {
		return p.MigrationReport, fmt.Errorf("expected exact platform and a revision only on apply")
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return p.MigrationReport, err
	}
	releaseRead, err := catalogaccess.Read(base)
	if err != nil {
		return p.MigrationReport, err
	}
	err = p.build(ctx, base, o)
	releaseRead()
	if err != nil {
		return p.MigrationReport, err
	}
	p.Cost.ElapsedMS = time.Since(started).Milliseconds()
	if !o.Apply {
		return p.MigrationReport, nil
	}
	if len(p.Holds) > 0 {
		return p.MigrationReport, fmt.Errorf("migration held: %s", p.Holds[0])
	}
	if p.Noop || o.Revision != p.Revision {
		return p.MigrationReport, fmt.Errorf("stale migration preview for %s", platform)
	}
	err = p.publishMetadataPlan(ctx, base, o, 1, "migrate")
	p.Cost.ElapsedMS = time.Since(started).Milliseconds()
	return p.MigrationReport, err
}

func (p *migrationPlan) publishMetadataPlan(ctx context.Context, base string, o MigrationOptions, from int, kind string) error {
	platform := p.Platform
	if err := ctx.Err(); err != nil {
		return err
	}
	release, err := catalogedit.LockMigration(base)
	if err != nil {
		return err
	}
	defer release()
	if err := p.checkReview(o.ReviewPath); err != nil {
		return err
	}
	if err := checkMigrationSpace(filepath.Join(base, ".rommeta"), p.Cost.PeakBytes, migrationFreeBytes); err != nil {
		return err
	}
	tx, err := stageMetadata(ctx, base, platform, "cli")
	if err != nil {
		return err
	}
	defer tx.abort()
	if tx.before.Revision != p.before.Revision {
		return fmt.Errorf("platform changed after metadata preview")
	}
	tx.changes.BeforeSchema, tx.changes.CatalogSchema = from, 2
	tx.changes.Actions = []catalogtxn.Action{{Kind: kind, Inputs: p.owners, Targets: p.owners}}
	for i, f := range p.documents {
		if err := ctx.Err(); err != nil {
			return err
		}
		o.Progress.Update("stage", i+1, len(p.documents), f.Path)
		if err := os.WriteFile(filepath.Join(tx.stagePath, filepath.FromSlash(f.Path)), p.payload[f.Path], 0600); err != nil {
			return err
		}
		delete(p.payload, f.Path)
	}
	tx.verifyReverse = func() error {
		if err := p.verify(tx.changes.Files); err != nil {
			return err
		}
		if p.checkLive != nil {
			if err := p.checkLive(); err != nil {
				return err
			}
		}
		return p.checkReview(o.ReviewPath)
	}
	err = tx.commitMetadata()
	if tx.record != nil {
		p.ID, p.OperationID = tx.changes.ID, tx.changes.ParentID
	}
	p.Published = tx.published
	if !tx.published && err == nil {
		err = fmt.Errorf("metadata plan produced no physical changes")
	}

	return err
}

func checkMigrationSpace(dir string, needed int64, free func(string) (uint64, error)) error {
	n, err := free(dir)
	if err != nil {
		return fmt.Errorf("check migration storage: %w", err)
	}
	if needed < 0 || n < uint64(needed) {
		return fmt.Errorf("insufficient space for migration: estimated %d bytes, %d available", needed, n)
	}
	return nil
}

func sameBoot(a, b *int) bool { return a == b || a != nil && b != nil && *a == *b }

// Apply, undo and redo must all validate the same membership. A v1 side can
// contain unresolved disc holds only when the v2 side supplies the precise
// assembly justified by that v1 evidence. Journal hashes separately pin the
// complete documents, including any reviewed whole-edition placement.
func verifyDiscAssembly(old, native *cm.Card) error {
	if native.HasDeferredDiscs() {
		// The entire unresolved view is replayable without an external file.
		// Re-encode both sides to check the in-memory ownership graph too.
		kept, err := old.WithDeferredDiscs()
		if err != nil {
			return err
		}
		expected, err := cm.PreviewV2(kept, nil)
		if err != nil {
			return err
		}
		g, f, err := cm.EncodePreview(expected)
		if err != nil {
			return err
		}
		actualGame, actualFP, err := cm.EncodePreview(native)
		if err != nil {
			return err
		}
		if !bytes.Equal(g, actualGame) || !bytes.Equal(f, actualFP) {
			return fmt.Errorf("deferred disc evidence differs from v1 projection")
		}
		return nil
	}
	resolved, decisions, err := dat.ReplayReviewedDiscs(old, native)
	if err != nil {
		return err
	}
	if len(decisions) == 0 || len(resolved.Holds) > 0 || len(resolved.Inventory) > 0 {
		return fmt.Errorf("unresolved legacy records")
	}
	if want, got := resolved.Game.AddonFor, native.Game.AddonFor; (want == nil) != (got == nil) || want != nil && *want != *got {
		return fmt.Errorf("reviewed addon_for differs")
	}
	reviewedRelease := func(d dat.DiscSetDecision) bool {
		return d.Status == "standalone" || d.Status == "extended" || d.Status == "addon" || d.Status == "default"
	}
	if slices.ContainsFunc(decisions, reviewedRelease) {
		// Canonicalize extension nodes and reject v1 keys colliding with typed v2 fields.
		resolved, err = cm.PreviewV2(resolved, nil)
		if err != nil {
			return err
		}
	}
	for _, d := range decisions {
		if d.Status == "default" {
			if err := verifyDefaultOwners(resolved, native, d); err != nil {
				return err
			}
			continue
		}
		if reviewedRelease(d) {
			if err := verifyReviewedRelease(resolved, native, d.Name); err != nil {
				return err
			}
			continue
		}
		expected := resolved.Game.Editions["base"].Releases[d.Name].DiscSet
		var actual *cm.DiscSet
		for _, e := range native.Game.Editions {
			if r := e.Releases[d.Name]; r != nil {
				if actual != nil || r.DiscSet == nil {
					return fmt.Errorf("ambiguous assembled set %q", d.Name)
				}
				actual = r.DiscSet
			}
		}
		if actual == nil || !sameBoot(actual.Boot, expected.Boot) || !slices.EqualFunc(actual.Discs, expected.Discs, func(a, b cm.Disc) bool {
			return a.Number == b.Number && a.Disc == b.Disc && a.Card == "" && a.Label == b.Label && a.Role == b.Role && a.Optional == b.Optional && slices.Equal(a.Alternatives, b.Alternatives)
		}) {
			return fmt.Errorf("assembly differs for %q", d.Name)
		}
		for _, key := range []string{"rule", "declaration_sha256"} {
			value := func(set *cm.DiscSet) string {
				n := set.Extra["inference"]
				return catalogyaml.Scalar(catalogyaml.Value(&n, key))
			}
			if value(actual) != value(expected) {
				return fmt.Errorf("assembly provenance differs for %q", d.Name)
			}
		}
	}
	return nil
}

// All owners of a shared v1 default, including pre-existing sets and their
// boot slots, must match the reconstructed review. Other sets cannot gain it.
func verifyDefaultOwners(resolved, native *cm.Card, d dat.DiscSetDecision) error {
	if !slices.Equal(native.LocalDiscOwners(d.DefaultDisc), d.DefaultOwners) {
		return fmt.Errorf("reviewed default disc %q has different owners", d.DefaultDisc)
	}
	for _, key := range d.DefaultOwners {
		if err := verifyReviewedRelease(resolved, native, key); err != nil {
			return err
		}
	}
	return nil
}

// Compare the entire reviewed release, including a pre-existing set and its slots.
// The journal pins complete document bytes. Recheck the release and its
// original owner separately, including the review marker and legacy key.
func verifyReviewedRelease(resolved, native *cm.Card, key string) error {
	var actual *cm.Release
	for _, ed := range native.Game.Editions {
		if r := ed.Releases[key]; r != nil {
			if actual != nil {
				return fmt.Errorf("ambiguous reviewed release %q", key)
			}
			actual = r
		}
	}
	if actual == nil || native.Game.Discs[key] != nil {
		return fmt.Errorf("missing reviewed release %q", key)
	}
	expected := resolved.Game.Editions["base"].Releases[key]
	want, err := yaml.Marshal(expected)
	if err != nil {
		return err
	}
	got, err := yaml.Marshal(actual)
	if err != nil {
		return err
	}
	if !slices.Equal(want, got) {
		return fmt.Errorf("reviewed release differs for %q", key)
	}
	return nil
}
