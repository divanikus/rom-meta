package catalogfold

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfs"
	"rommeta/internal/cataloghistory"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/dat"
	"rommeta/internal/discreview"
)

// DiscEditReport identifies the exact reviewed scope, separate from the
// transaction and operation IDs which only exist after journal preparation.
type DiscEditReport struct {
	MutationResult
	Revision  string              `json:"revision"`
	Cards     []string            `json:"cards"`
	Sets      int                 `json:"sets"`
	Volumes   int                 `json:"volumes"`
	Partial   int                 `json:"partial,omitempty"`
	Remaining map[string][]string `json:"remaining_discs,omitempty"`
	Deferred  int                 `json:"deferred,omitempty"`
	Extended  int                 `json:"extended,omitempty"`
	Addons    int                 `json:"addons,omitempty"`
}

// EditDiscs always rebuilds the native evidence. The preview revision binds
// the decisions file, all platform documents and each rendered replacement.
func EditDiscs(ctx context.Context, root, platform, decisions, revision string, apply bool) (DiscEditReport, error) {
	return editDiscPlan(ctx, root, platform, decisions, revision, apply, false)
}

// EditReviewedDiscs publishes explicit v2 decisions, including every changed
// companion in the same journal entry. Use a separate preview revision domain.
func EditReviewedDiscs(ctx context.Context, root, platform, decisions, revision string, apply bool) (DiscEditReport, error) {
	return editDiscPlan(ctx, root, platform, decisions, revision, apply, true)
}

func editDiscPlan(ctx context.Context, root, platform, decisions, revision string, apply, reviewed bool) (DiscEditReport, error) {
	var out DiscEditReport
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
	err = p.planDiscEdits(ctx, base, o, &out, reviewed)
	release()
	if err != nil {
		return out, err
	}
	if apply {
		if p.Revision != revision {
			return out, fmt.Errorf("stale disc preview for %q", platform)
		}
		err = p.publishMetadataPlan(ctx, base, o, 2, "disc-apply")
	}
	out.MutationResult = p.MutationResult
	out.Cost.ElapsedMS = time.Since(started).Milliseconds()
	out.Revision = p.Revision
	out.Cards = p.owners
	return out, err
}

func (p *migrationPlan) planDiscEdits(ctx context.Context, base string, o MigrationOptions, out *DiscEditReport, reviewed bool) error {
	live, raw, packed, cards, err := p.readNativeEdit(ctx, base, o)
	if err != nil {
		return err
	}
	domain := "rommeta-disc-apply-v2"
	var changed []*cm.Card
	var rows []*discreview.Proposal
	if reviewed {
		domain = "rommeta-disc-reviewed-v2"
		var ops []dat.DiscSetDecision
		changed, ops, err = dat.ProjectReviewedDiscs(p.Platform, cards, raw)
		if err != nil {
			return err
		}
		for _, op := range ops {
			switch op.Status {
			case "assembled":
				out.Sets++
			case "standalone":
				out.Volumes++
			case "extended":
				out.Extended++
			case "addon":
				out.Addons++
			}
		}
	} else {
		changed, rows, err = discreview.ProjectConfirmed(p.Platform, cards, raw)
		if err != nil {
			return err
		}
	}
	originals := make(map[string]*cm.Card, len(cards))
	for _, c := range cards {
		originals[c.Folder] = c
	}
	if len(changed) == 0 {
		return fmt.Errorf("empty disc transaction")
	}
	for i, c := range changed {
		if err := ctx.Err(); err != nil {
			return err
		}
		old := originals[c.Folder]
		if old == nil || !catalogedit.Component(c.Folder) || i > 0 && c.Folder <= changed[i-1].Folder {
			return fmt.Errorf("invalid card folder %q", c.Folder)
		}
		p.owners = append(p.owners, c.Folder)
		game, fp := c.OriginalDocuments()
		if reviewed {
			if c.HasDeferredDiscs() {
				if err := dat.ValidatePartialReview(old, c); err != nil {
					return fmt.Errorf("partial review on %q: %w", c.Folder, err)
				}
				out.Partial++
				if out.Remaining == nil {
					out.Remaining = map[string][]string{}
				}
				for k := range c.Game.Discs {
					if c.DeferredFragment(k) {
						out.Remaining[c.Folder] = append(out.Remaining[c.Folder], k)
					}
				}
				slices.Sort(out.Remaining[c.Folder])
			} else if old.HasDeferredDiscs() {
				out.Deferred++
			}
			oldGame, oldFP := old.OriginalDocuments()
			if bytes.Equal(game, oldGame) || (fp == nil) != (oldFP == nil) {
				return fmt.Errorf("expected a changed game and the original register layout on %q", c.Folder)
			}
			if bytes.Equal(fp, oldFP) {
				fp = nil
			}
		} else if rows[i].Volume != "" {
			out.Volumes++
		} else {
			// Set membership never changes physical fingerprint ownership. Retain
			// the exact original bytes, including register formatting and comments.
			fp = nil
			out.Sets += len(rows[i].Groups)
		}
		if err := p.addNativeEdit(live, c.Folder, packed, game, fp); err != nil {
			return err
		}
	}
	if err := cataloghistory.CheckMigrationNames(live, p.before, p.owners); err != nil {
		return err
	}
	return p.finishMetadataPlan(ctx, base, o, domain)
}

// The recorded inverse must be usable without an external file or running
// today's inference rules again. Verify both full native graphs and the
// direction of every review marker. The journal separately verifies bytes.
func (tx *platformTransaction) checkDiscSchemas() error {
	a := tx.changes.Actions[0]
	// Normalize undo to the forward direction. Retain only the selected
	// cards between full-platform reads.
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
		sides[i] = make(map[string]*cm.Card, len(a.Inputs))
		missing := cm.UnresolvedAddons(cards)
		for _, card := range cards {
			if _, selected := slices.BinarySearch(a.Inputs, card.Folder); !selected {
				continue
			}
			if missing[card.Folder] != "" {
				return fmt.Errorf("disc review has missing add-on target on %q", card.Folder)
			}
			sides[i][card.Folder] = card
		}
		if len(sides[i]) != len(a.Inputs) {
			return fmt.Errorf("missing native disc owner")
		}
	}
	for _, name := range a.Inputs {
		old, next := sides[0][name], sides[1][name]
		if _, pending := next.Game.Extra["migration_review"]; pending {
			if err := dat.ValidatePartialReview(old, next); err != nil {
				return fmt.Errorf("unexpected review state on %q: %w", name, err)
			}
			continue
		}
		if !old.HasDeferredDiscs() {
			if err := checkDiscExtension(old, next, sides[0], sides[1]); err != nil {
				return fmt.Errorf("unexpected disc owner %q: %w", name, err)
			}
		}
	}
	return nil
}

// An existing playable owner may acquire optional media from a newly
// resolved sibling. Remove only those new positions and their declaration
// on a detached copy, then require the rest of the owner to match exactly.
func checkDiscExtension(old, next *cm.Card, before, after map[string]*cm.Card) error {
	game, fp := next.OriginalDocuments()
	_, oldFP := old.OriginalDocuments()
	if !bytes.Equal(fp, oldFP) {
		return fmt.Errorf("companion changed the owner's register")
	}
	restored, err := cm.Decode(next.Folder, game, fp)
	if err != nil {
		return err
	}
	added := false
	for ed, e := range restored.Game.Editions {
		prior := old.Game.Editions[ed]
		if prior == nil {
			continue
		}
		for key, r := range e.Releases {
			prev := prior.Releases[key]
			set := r.DiscSet
			if prev == nil || prev.DiscSet == nil || set == nil || len(set.Discs) <= len(prev.DiscSet.Discs) {
				continue
			}
			marker := set.Extra["inference"]
			digest, err := hex.DecodeString(catalogyaml.Scalar(catalogyaml.Value(&marker, "declaration_sha256")))
			if err != nil || len(digest) != sha256.Size || catalogyaml.Scalar(catalogyaml.Value(&marker, "rule")) != "reviewed-companion-set-v1" {
				return fmt.Errorf("missing reviewed companion declaration for %q", key)
			}
			kept := make([]cm.Disc, 0, len(prev.DiscSet.Discs))
			for _, d := range set.Discs {
				if slices.ContainsFunc(prev.DiscSet.Discs, func(x cm.Disc) bool { return x.Number == d.Number }) {
					kept = append(kept, d)
					continue
				}
				src, dst := before[d.Card], after[d.Card]
				if !d.Optional || len(d.Alternatives) > 0 || src == nil || dst == nil || !src.DeferredFragment(d.Disc) || dst.Game.Discs[d.Disc] == nil || dst.Game.Discs[d.Disc].Hold != "" {
					return fmt.Errorf("invalid new companion slot %d in %q", d.Number, key)
				}
				added = true
			}
			set.Discs = kept
			if priorMarker, ok := prev.DiscSet.Extra["inference"]; ok {
				set.Extra["inference"] = priorMarker
			} else {
				delete(set.Extra, "inference")
			}
		}
	}
	if !added {
		return fmt.Errorf("no new optional companion")
	}
	want, _, err := cm.EncodePreview(old)
	if err != nil {
		return err
	}
	got, _, err := cm.EncodePreview(restored)
	if err != nil {
		return err
	}
	if !bytes.Equal(want, got) {
		return fmt.Errorf("companion changed existing owner metadata")
	}
	return nil
}
