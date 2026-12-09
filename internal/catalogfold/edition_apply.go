package catalogfold

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/cataloghistory"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogtxn"
)

type EditionEditReport struct {
	MutationResult
	Revision string   `json:"revision"`
	Cards    []string `json:"cards"`
	Editions int      `json:"editions"`
}

// EditEditions binds a same-card native edition placement to the current
// platform metadata and decision file before publishing its document changes.
func EditEditions(ctx context.Context, root, platform, decisions, revision string, apply bool) (EditionEditReport, error) {
	var out EditionEditReport
	started := time.Now()
	if !catalogedit.Component(platform) || catalogfs.IsBackupPlatform(platform) || decisions == "" || apply != (revision != "") {
		return out, fmt.Errorf("require one exact platform, decisions and a revision only on apply")
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return out, err
	}
	release, err := catalogaccess.Read(base)
	if err != nil {
		return out, err
	}
	p := migrationPlan{}
	p.Platform = platform
	o := MigrationOptions{ReviewPath: decisions, Revision: revision, Apply: apply}
	out.Editions, err = p.planEditionEdits(ctx, base, o)
	release()
	if err != nil {
		return out, err
	}
	if apply {
		if p.Revision != revision {
			return out, fmt.Errorf("stale edition preview for %q", platform)
		}
		err = p.publishMetadataPlan(ctx, base, o, 2, "edition-apply")
	}
	out.MutationResult = p.MutationResult
	out.Cost.ElapsedMS = time.Since(started).Milliseconds()
	out.Revision = p.Revision
	out.Cards = p.owners
	return out, err
}

func (p *migrationPlan) planEditionEdits(ctx context.Context, base string, o MigrationOptions) (int, error) {
	live, raw, packed, cards, err := p.readNativeEdit(ctx, base, o)
	if err != nil {
		return 0, err
	}
	changed, count, err := projectEditions(p.Platform, cards, raw)
	if err != nil {
		return 0, err
	}
	if len(changed) == 0 {
		return 0, fmt.Errorf("empty edition transaction")
	}
	originals := make(map[string]*cm.Card, len(cards))
	for _, c := range cards {
		originals[c.Folder] = c
	}
	media := make(map[string][]string, len(changed))
	missing := cm.UnresolvedAddons(cards)
	for i, c := range changed {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		old := originals[c.Folder]
		if old == nil || !catalogedit.Component(c.Folder) || i > 0 && c.Folder <= changed[i-1].Folder {
			return 0, fmt.Errorf("invalid edition card folder %q", c.Folder)
		}
		if missing[c.Folder] != "" {
			return 0, fmt.Errorf("unresolved edition owner %q", c.Folder)
		}
		for key := range c.Game.Editions {
			if old.Game.Editions[key] == nil {
				media[c.Folder] = append(media[c.Folder], key)
			}
		}
		slices.Sort(media[c.Folder])
		game, fp := c.OriginalDocuments()
		oldGame, oldFP := old.OriginalDocuments()
		if bytes.Equal(game, oldGame) || (fp == nil) != (oldFP == nil) {
			return 0, fmt.Errorf("expected a changed game and the original register layout on %q", c.Folder)
		}
		if bytes.Equal(fp, oldFP) {
			fp = nil
		}
		if err := p.addNativeEdit(live, c.Folder, packed, game, fp); err != nil {
			return 0, err
		}
		p.owners = append(p.owners, c.Folder)
	}
	if err := cataloghistory.CheckMigrationNames(live, p.before, p.owners); err != nil {
		return 0, err
	}
	p.checkLive = func() error {
		for _, owner := range p.owners {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := checkEditionMedia(filepath.Join(live, owner), media[owner]); err != nil {
				return err
			}
		}
		return nil
	}
	if err := p.checkLive(); err != nil {
		return 0, err
	}
	return count, p.finishMetadataPlan(ctx, base, o, "rommeta-edition-apply-v2")
}

// A preexisting directory must not acquire an edition owner just because
// the review introduces its name. Checking entries also catches case aliases
// on case-sensitive filesystems without scanning the media tree.
func checkEditionMedia(owner string, editions []string) error {
	media := filepath.Join(owner, "media")
	info, err := catalogfs.Lstat(media)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("invalid edition media directory %q", media)
	}
	entries, err := catalogfs.ReadDir(media)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		for _, edition := range editions {
			if strings.EqualFold(entry.Name(), edition) {
				return fmt.Errorf("edition %q conflicts with existing media path %q", edition, filepath.Join(media, entry.Name()))
			}
		}
	}
	return nil
}

func (p *migrationPlan) readNativeEdit(ctx context.Context, base string, o MigrationOptions) (string, []byte, bool, []*cm.Card, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, false, nil, err
	}
	if err := cataloghistory.CheckMigrationReady(ctx, base, p.Platform); err != nil {
		return "", nil, false, nil, err
	}
	if err := cataloghistory.CheckPlatformPath(base, p.Platform, false); err != nil {
		return "", nil, false, nil, err
	}
	raw, err := os.ReadFile(o.ReviewPath)
	if err != nil {
		return "", nil, false, nil, err
	}
	p.review = fmt.Sprintf("%x", sha256.Sum256(raw))
	live := filepath.Join(base, "platforms", p.Platform)
	p.before, err = catalogtxn.InspectMetadata(ctx, live)
	if err != nil {
		return "", nil, false, nil, err
	}
	packed, err := catalogfs.PlatformLayout(live)
	if err != nil {
		return "", nil, false, nil, err
	}
	cards, err := cm.ReadNativePlatform(live)
	if err != nil {
		return "", nil, false, nil, err
	}
	if o.Apply {
		p.payload = map[string][]byte{}
	}
	p.Cost.StageBytes = p.before.Bytes()
	return live, raw, packed, cards, nil
}

func (p *migrationPlan) addNativeEdit(live, folder string, packed bool, game, fp []byte) error {
	if packed {
		buf, err := catalogfs.RenderMetadata(filepath.Join(live, folder), game, fp)
		if err != nil {
			return err
		}
		return p.add(folder+"/metadata.zip", buf)
	}
	if err := p.add(folder+"/game.yaml", game); err != nil {
		return err
	}
	if fp != nil {
		return p.add(folder+"/fingerprints.yaml", fp)
	}
	return nil
}

func (tx *platformTransaction) checkNativeEditSchemas() error {
	c := tx.changes
	if !tx.history || (!tx.full && !tx.before.IsMetadata()) || len(c.Actions) != 1 || c.Binding != nil || c.PlatformDelta != 0 {
		return fmt.Errorf("invalid native metadata transaction")
	}
	a := c.Actions[0]
	if len(a.Inputs) == 0 || !slices.Equal(a.Inputs, a.Targets) {
		return fmt.Errorf("invalid native metadata scope")
	}
	kind := a.Kind
	if c.Reverses != "" {
		if a.Kind != "undo" && a.Kind != "redo" {
			return fmt.Errorf("invalid native metadata inverse")
		}
		kind = tx.inverseNativeKind
	}
	switch kind {
	case "disc-apply":
		return tx.checkDiscSchemas()
	case "edition-apply":
		return tx.checkEditionSchemas()
	default:
		return fmt.Errorf("invalid native metadata action %q", kind)
	}
}

func (tx *platformTransaction) checkEditionSchemas() error {
	a := tx.changes.Actions[0]
	dirs := []string{tx.originalPath, tx.stagePath}
	if a.Kind == "undo" {
		slices.Reverse(dirs)
	}
	var sides [2]map[string]*cm.Card
	for i, dir := range dirs {
		if err := tx.ctx.Err(); err != nil {
			return err
		}
		cards, err := cm.ReadNativePlatform(dir)
		if err != nil {
			return err
		}
		if err := cm.Validate(cards); err != nil {
			return err
		}
		sides[i] = make(map[string]*cm.Card, len(a.Inputs))
		missing := cm.UnresolvedAddons(cards)
		for _, card := range cards {
			if _, found := slices.BinarySearch(a.Inputs, card.Folder); !found {
				continue
			}
			if missing[card.Folder] != "" {
				return fmt.Errorf("unresolved edition owner %q", card.Folder)
			}
			sides[i][card.Folder] = card
		}
		if len(sides[i]) != len(a.Inputs) {
			return fmt.Errorf("missing native edition owner")
		}
	}
	for _, name := range a.Inputs {
		if err := tx.ctx.Err(); err != nil {
			return err
		}
		old, next := sides[0][name], sides[1][name]
		base := next.Game.Editions["base"]
		if base == nil {
			return fmt.Errorf("missing base edition on %q", name)
		}
		var rows []cm.EditionPlacement
		for _, key := range slices.Sorted(maps.Keys(next.Game.Editions)) {
			if old.Game.Editions[key] != nil {
				continue
			}
			ed := next.Game.Editions[key]
			rows = append(rows, cm.EditionPlacement{
				From: name, Game: name, Edition: key, Title: ed.Title,
				BaseTitle: base.Title, Releases: slices.Sorted(maps.Keys(ed.Releases)),
			})
		}
		replayed, err := cm.PlaceNativeEditions(old, rows)
		if err != nil {
			return fmt.Errorf("replay editions for %q: %w", name, err)
		}
		wantGame, wantFP := replayed.OriginalDocuments()
		gotGame, gotFP := next.OriginalDocuments()
		if !bytes.Equal(wantGame, gotGame) || !bytes.Equal(wantFP, gotFP) {
			return fmt.Errorf("edition placement changed other metadata on %q", name)
		}
	}
	return nil
}
