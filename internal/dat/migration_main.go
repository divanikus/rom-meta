package dat

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/contentidentity"
)

const reviewedMainRule = "reviewed-main-disc-set-v1"

// Only a confirmed review may turn an ordinary release into position one.
// Require the exact edition on every supplemental disc. A bare "Disc 2",
// a similar title or a matching serial alone cannot justify promotion.
func prepareReviewedMains(c *cm.Card, rows []reviewSet) (*cm.Card, error) {
	if c.IsNativeReview() && len(rows) == 1 && len(rows[0].Discs) == 2 && strings.HasSuffix(rows[0].Discs[1].Disc, " (Data Install Senyou Disc)") {
		next, err := prepareInstallPair(c, rows[0])
		if err != nil || next != c {
			return next, err
		}
	}
	next := c
	for _, row := range rows {
		for i, s := range row.Discs {
			if s.Card != "" || s.Source != "" {
				return nil, fmt.Errorf("external disc %q requires platform review", s.Disc)
			}
			if !s.Main {
				continue
			}
			if i != 0 || s.Number != 1 || s.Optional || len(s.Alternatives) > 0 || len(row.Discs) < 2 {
				return nil, fmt.Errorf("main requires a single mandatory first disc in %q", row.Name)
			}
			key := s.Disc
			main := c.Game.Editions["base"].Releases[key]
			if main == nil || main.DiscSet != nil || main.Authority["source"].Value != "redump" || main.Authority["entry_name"].Value != key {
				return nil, fmt.Errorf("main requires an exact ordinary Redump release %q", key)
			}
			_, profile := contentidentity.Analyze(key)
			if _, marked := parseV2Disc(key); marked || v2DiscTrack.MatchString(key) || profile.Kind != "retail" {
				return nil, fmt.Errorf("expected an unnumbered main game for %q", key)
			}
			count := 0
			for _, group := range rows {
				for _, slot := range group.Discs {
					if key == slot.Disc || slices.Contains(slot.Alternatives, key) {
						count++
					}
				}
			}
			if count != 1 {
				return nil, fmt.Errorf("main release %q must have exactly one owner", key)
			}
			for _, extra := range row.Discs[1:] {
				if !extra.Optional || extra.Main || len(extra.Alternatives) > 0 || !c.LegacyDiscFragment(extra.Disc) || supplementRole(c, key, extra.Disc) == "" {
					return nil, fmt.Errorf("main %q requires an optional supplemental fragment of the same issue, got %q", key, extra.Disc)
				}
				entry := c.Game.Discs[extra.Disc]
				if entry.Authority["source"].Value != "redump" || entry.Authority["entry_name"].Value != extra.Disc {
					return nil, fmt.Errorf("expected exact Redump supplement %q", extra.Disc)
				}
			}
			var err error
			next, err = next.WithReviewedLegacyMain(key)
			if err != nil {
				return nil, err
			}
		}
	}
	return next, nil
}

// A data-install UMD can be an ordinary release because its printed
// qualifier is not a generic disc marker. Admit only a reviewed local
// pair. Neither the automatic grouper nor the v1 adapter infers this move.
func prepareInstallPair(c *cm.Card, row reviewSet) (*cm.Card, error) {
	first, second := row.Discs[0], row.Discs[1]
	stem, ok := strings.CutSuffix(first.Disc, " (Game Disc)")
	if !ok || second.Disc != stem+" (Data Install Senyou Disc)" || !c.LegacyDiscFragment(first.Disc) {
		return c, nil
	}
	r := c.Game.Editions["base"].Releases[second.Disc]
	if r == nil {
		return c, nil
	}
	if _, marked := parseV2Disc(stem); marked || strings.TrimSpace(stem) == "" || v2DiscTrack.MatchString(stem) || row.Boot != nil {
		return nil, fmt.Errorf("conflicting install pair %q", row.Name)
	}
	for i, s := range row.Discs {
		if s.Number != i+1 || s.Optional || s.Main || s.Card != "" || s.Source != "" || len(s.Alternatives) > 0 {
			return nil, fmt.Errorf("expected a mandatory local game and installation pair for %q", row.Name)
		}
	}
	game := c.Game.Discs[first.Disc]
	meta, err := migrationDiscMetadata(game)
	if err != nil {
		return nil, err
	}
	if game.Authority["source"].Value != "redump" || game.Authority["entry_name"].Value != first.Disc || r.Authority["source"].Value != "redump" || r.Authority["entry_name"].Value != second.Disc ||
		game.Authority["version"].Value != r.Authority["version"].Value || game.Title != r.Title || len(r.Regions) == 0 || !slices.Equal(meta.Regions, r.Regions) || !slices.Equal(meta.Languages, r.Languages) || meta.Revision != r.Revision {
		return nil, fmt.Errorf("expected matching Redump game and installation releases for %q", row.Name)
	}
	return c.WithReviewedLegacyMain(second.Disc)
}

func supplementRole(c *cm.Card, main, key string) string {
	if c.IsNativeReview() && key == main+" (Disc 2) (Kinect Sensor Taiou Title Update Disc)" {
		return "update"
	}
	p, ok := parseV2Disc(key)
	if !ok || p.role != "" {
		return ""
	}
	suffix, ok := strings.CutPrefix(p.title, main+" ")
	if !ok || len(suffix) < 3 || !((suffix[0] == '(' && suffix[len(suffix)-1] == ')') || (suffix[0] == '[' && suffix[len(suffix)-1] == ']')) {
		return ""
	}
	switch name := strings.ToLower(suffix[1 : len(suffix)-1]); name {
	case "bonus disc", "movie disc", "trailer disc", "special disc", "append disc", "extra disc", "soundtrack disc":
		return strings.TrimSuffix(name, " disc")
	}
	return ""
}

// Bind the promotion and its slots to the source documents, so replay can
// recheck the review without accepting an unrelated ordinary release.
func mainDigest(c *cm.Card, name string, set *cm.DiscSet) (string, error) {
	return discSetDigest(name, []any{reviewedMainRule, reviewSource(c), set})
}

// Reconstruct any allowed edition placements before comparing physical
// owners, provider targets, variant bases and fingerprints. Only a whole
// edition move can take the composite release out of base.
func verifyMainProjection(resolved, native *cm.Card, mainSet string) error {
	var placements []cm.EditionPlacement
	var whole *cm.EditionPlacement
	for _, key := range slices.Sorted(maps.Keys(native.Game.Editions)) {
		if key == "base" {
			continue
		}
		ed := native.Game.Editions[key]
		p := cm.EditionPlacement{From: resolved.Folder, Game: resolved.Folder, Edition: key, Title: ed.Title}
		if ed.Releases[mainSet] != nil {
			whole = &p
			continue
		}
		p.Releases = slices.Sorted(maps.Keys(ed.Releases))
		placements = append(placements, p)
	}
	if whole != nil {
		placements = append(placements, *whole)
	}
	expected, err := cm.PreviewV2(resolved, placements)
	if err != nil {
		return err
	}
	g, fp, err := cm.EncodePreview(expected)
	if err != nil {
		return err
	}
	actualG, actualFP, err := cm.EncodePreview(native)
	if err != nil {
		return err
	}
	if !bytes.Equal(g, actualG) || !bytes.Equal(fp, actualFP) {
		return fmt.Errorf("reviewed main disc projection differs on %q", resolved.Folder)
	}
	return nil
}
