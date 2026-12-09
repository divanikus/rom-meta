package dat

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/contentidentity"
)

const migrationDiscRule = "redump-local-disc-sequence-v1"

// AssembleMigrationDiscs is opt-in. The input must be the resolved platform
// view. Keep the original decisions on refusal so inspect can explain the
// competing evidence. Publication still needs a complete migration preview.
func AssembleMigrationDiscs(c *cm.Card) (*cm.Card, []DiscSetDecision, error) {
	if c == nil || c.Version != 1 || c.Game.Editions["base"] == nil {
		return nil, nil, fmt.Errorf("expected a resolved v1 card")
	}
	report := InferV2DiscKeys(c)
	rows := report.Entries
	if len(rows) == 0 {
		return c, nil, nil
	}
	for _, d := range rows {
		if d.Status != "candidate" {
			return c, rows, fmt.Errorf("disc set %q: %s", d.Name, d.Reason)
		}
	}
	// A shorter contiguous prefix can hide a missing last disc. Compare
	// against known local declarations as well as other proposed groups.
	count := len(rows[0].Members)
	for _, r := range c.Game.Editions["base"].Releases {
		if r.DiscSet != nil && len(r.DiscSet.Discs) != count {
			return c, rows, fmt.Errorf("disc counts differ from a declared set on this card")
		}
	}
	hashes := migrationDiscHashes(c)
	sets := map[string]*cm.Release{}
	for _, d := range rows {
		if len(d.Members) != count {
			return c, rows, fmt.Errorf("disc counts differ between candidate sets on this card")
		}
		r, err := migrationDiscRelease(c, d, hashes)
		if err != nil {
			return c, rows, fmt.Errorf("disc set %q: %w", d.Name, err)
		}
		sets[d.Name] = r
	}
	next, err := c.WithLegacyDiscSets(sets)
	if err != nil {
		return c, rows, err
	}
	for i := range rows {
		rows[i].Status = "assembled"
		rows[i].Reason = migrationDiscRule
		rows[i].Resolve = ""
	}
	return next, rows, nil
}

// Shared audio tracks are common. Require some distinguishing payload
// evidence per slot without elevating a filename hint to a verified match.
func migrationDiscHashes(c *cm.Card) map[string]map[string]bool {
	byDisc := map[string]map[string]bool{}
	for _, f := range c.Fingerprints.Items {
		if !c.LegacyDiscFragment(f.Disc) {
			continue
		}
		file := f.Extra["file"]
		for _, alg := range []struct {
			name string
			size int
		}{{"sha1", 20}, {"sha256", 32}} {
			value := catalogyaml.Scalar(catalogyaml.Value(&file, alg.name))
			if len(value) != alg.size*2 {
				continue
			}
			if _, err := hex.DecodeString(value); err != nil {
				continue
			}
			if byDisc[f.Disc] == nil {
				byDisc[f.Disc] = map[string]bool{}
			}
			byDisc[f.Disc][strings.ToLower(value)] = true
		}
	}
	return byDisc
}

// Preserve the spelling, position and delimiters of the disc marker. Only
// the actual slot may vary. Existing inference checks numbering and totals.
var migrationMarker = regexp.MustCompile(`(?i)[(\[](?:disc|disk|cd) ([0-9]+|[ivx]+|[a-z])(?: of (?:[0-9]+|[ivx]+|[a-z]))?[)\]]`)

func migrationDiscRelease(c *cm.Card, d DiscSetDecision, hashes map[string]map[string]bool) (*cm.Release, error) {
	if _, profile := contentidentity.Analyze(d.Name); profile.Kind != "retail" {
		return nil, fmt.Errorf("non-retail sequence requires review")
	}
	counts := map[string]int{}
	for _, m := range d.Members {
		for sum := range hashes[m.Release] {
			counts[sum]++
		}
	}
	// Compare like with like. A SHA-256 on one disc and only SHA-1 on
	// another cannot distinguish two payloads, even with different names.
	comparable := false
	for _, width := range []int{40, 64} {
		contributing := 0
		for _, m := range d.Members {
			for sum := range hashes[m.Release] {
				if len(sum) == width && counts[sum] == 1 {
					contributing++
					break
				}
			}
		}
		if contributing == len(d.Members) {
			comparable = true
			break
		}
	}
	if !comparable {
		return nil, fmt.Errorf("each disc needs distinct evidence under a common SHA-1 or SHA-256 algorithm")
	}
	set := &cm.DiscSet{}
	var pattern string
	var first *cm.Release
	for i, m := range d.Members {
		disc := c.Game.Discs[m.Release]
		if disc.Authority["source"].Value != "redump" || disc.Authority["entry_name"].Value != m.Release {
			return nil, fmt.Errorf("expected the exact Redump entry name for %q", m.Release)
		}
		positions := migrationMarker.FindAllStringSubmatchIndex(m.Release, 2)
		if len(positions) != 1 {
			return nil, fmt.Errorf("ambiguous number marker on %q", m.Release)
		}
		idx := positions[0]
		shape := m.Release[:idx[2]] + "#" + m.Release[idx[3]:]
		if i > 0 && pattern != shape {
			return nil, fmt.Errorf("disc markers differ outside the slot number")
		}
		pattern = shape
		reference := c.Game.Discs[d.Members[0].Release]
		if i > 0 {
			tags, other := disc.Extra["tags"], reference.Extra["tags"]
			if !slices.Equal(catalogyaml.Strings(&tags), catalogyaml.Strings(&other)) {
				return nil, fmt.Errorf("disc tags differ within sequence")
			}
		}
		r, err := migrationDiscMetadata(disc)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", m.Release, err)
		}
		if i == 0 {
			first = r
		} else if !sameDiscMetadata(first, r) {
			return nil, fmt.Errorf("disc metadata differs within sequence")
		}
		part, _ := parseV2Disc(m.Release)
		set.Discs = append(set.Discs, cm.Disc{Number: m.Slot, Disc: m.Release, Label: part.label, Role: part.role})
	}
	digest, err := discSetDigest(d.Name, map[string]any{"discs": set.Discs})
	if err != nil {
		return nil, err
	}
	var meta yaml.Node
	if err := meta.Encode(map[string]string{"rule": migrationDiscRule, "declaration_sha256": digest}); err != nil {
		return nil, err
	}
	set.Extra = cm.Extras{"inference": meta}
	first.DiscSet = set
	return first, nil
}

func sameDiscMetadata(a, b *cm.Release) bool {
	return a.Title == b.Title && slices.Equal(a.Regions, b.Regions) && slices.Equal(a.Languages, b.Languages) && a.Status == b.Status && a.Revision == b.Revision
}

func migrationDiscMetadata(d *cm.Entry) (*cm.Release, error) {
	for _, n := range []yaml.Node{d.Authority["version"], d.Extra["revision"], d.Extra["status"]} {
		if n.Kind != 0 && (n.Kind != yaml.ScalarNode || n.ShortTag() == "!!null") {
			return nil, fmt.Errorf("invalid version or status")
		}
	}
	r := &cm.Release{Title: d.Title, Revision: d.Extra["revision"].Value, Status: d.Extra["status"].Value}
	if r.Status != "" && r.Status != "retail" {
		return nil, fmt.Errorf("non-retail status requires review")
	}
	for _, key := range []string{"regions", "languages", "tags"} {
		n, ok := d.Extra[key]
		if !ok {
			continue
		}
		items := []*yaml.Node{&n}
		if n.Kind == yaml.SequenceNode {
			items = n.Content
		}
		for _, v := range items {
			if v.Kind != yaml.ScalarNode || v.ShortTag() != "!!str" || strings.TrimSpace(v.Value) == "" {
				return nil, fmt.Errorf("invalid %s", key)
			}
			switch key {
			case "regions":
				r.Regions = append(r.Regions, v.Value)
			case "languages":
				r.Languages = append(r.Languages, v.Value)
			case "tags":
				if v.Value != "revision" && v.Value != "unlicensed" && v.Value != "retail" {
					return nil, fmt.Errorf("disc tag %q requires review", v.Value)
				}
			}
		}
	}
	if len(r.Regions) == 0 {
		return nil, fmt.Errorf("missing region evidence")
	}
	return r, nil
}
