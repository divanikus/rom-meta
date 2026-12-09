package main

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
	"rommeta/internal/exporter"
)

type migrationPreview struct {
	Deferred    bool                     `json:"deferred_disc_review,omitempty"`
	Source      string                   `json:"source_sha256,omitempty"`
	AddonFor    string                   `json:"addon_for,omitempty"`
	RepeatedIDs []string                 `json:"repeated_source_ids,omitempty"`
	Status      string                   `json:"status"`
	Reason      string                   `json:"reason,omitempty"`
	Edition     string                   `json:"default_edition,omitempty"`
	Release     string                   `json:"default_release,omitempty"`
	Releases    map[string][]string      `json:"releases,omitempty"`
	RenamedSets map[string]string        `json:"renamed_sets,omitempty"`
	Discs       []string                 `json:"discs,omitempty"`
	Suggestions []dat.DiscSetDecision    `json:"disc_review,omitempty"`
	Pins        []exporter.MediaOverride `json:"media_overrides,omitempty"`
}

func previewMigration(platform string, cards []*catalogmodel.Card, review, profile string, assemble, deferReview bool) (map[string]*migrationPreview, error) {
	reviewData, err := dat.LoadMigrationReview(review, platform, cards)
	if err != nil {
		return nil, err
	}
	out := map[string]*migrationPreview{}
	projected := slices.Clone(cards)
	for i, c := range cards {
		r := &migrationPreview{Status: "native"}
		out[c.Folder] = r
		if c.Version == 1 {
			if len(c.Holds) > 0 {
				r.Source = dat.MigrationSource(c)
			}
			source, suggestions, assemblyErr := reviewData.ResolveMigrationDiscs(c, assemble, deferReview)
			r.Suggestions = suggestions
			for j := range r.Suggestions {
				r.Suggestions[j].Platform = platform
			}
			if assemblyErr != nil {
				r.Status, r.Reason = "held", assemblyErr.Error()
				continue
			}
			next, err := catalogmodel.PreviewV2(source, reviewData.Editions[c.Folder])
			if err != nil {
				for j := range r.Suggestions {
					s := &r.Suggestions[j]
					switch s.Status {
					case "default":
						s.Resolve = "Resolve card holds before selecting the metadata default"
					case "assembled":
						s.Resolve = "Resolve card holds before assembly"
					case "addon":
						s.Resolve = "Resolve card holds before add-on migration"
					case "standalone":
						s.Resolve = "Resolve card holds before standalone migration"
					case "extended":
						s.Resolve = "Resolve card holds before adding alternative pressings"
					default:
						continue
					}
					s.Status = "candidate"
					s.Reason = "card did not pass migration preview"
				}
				r.Status, r.Reason = "held", err.Error()
				continue
			}
			projected[i] = next
			r.Status = "projected"
			r.Deferred = next.HasDeferredDiscs()
		}
		card := projected[i]
		if link := card.Game.AddonFor; link != nil {
			r.AddonFor = link.Card
		}
		r.Edition, r.Release, _ = card.Default()
		r.Discs = slices.Sorted(maps.Keys(card.Game.Discs))
		r.Releases = map[string][]string{}
		for ed, e := range card.Game.Editions {
			r.Releases[ed] = slices.Sorted(maps.Keys(e.Releases))
			for key, rel := range e.Releases {
				if old := rel.Extra["legacy_disc_set_key"].Value; rel.DiscSet != nil && old != "" {
					if r.RenamedSets == nil {
						r.RenamedSets = map[string]string{}
					}
					r.RenamedSets[old] = key
				}
			}
		}
	}
	repeatedSourceIDs(cards, out)
	if err := catalogmodel.Validate(projected); err != nil {
		return nil, fmt.Errorf("projected platform: %w", err)
	}
	if profile != "" {
		data, err := os.ReadFile(profile)
		if err != nil {
			return nil, err
		}
		p, err := exporter.ExportProfile("", string(data))
		if err != nil {
			return nil, err
		}
		pins, err := exporter.QualifyMediaOverrides(platform, projected, p)
		if err != nil {
			return nil, err
		}
		for _, pin := range pins {
			r := out[strings.TrimPrefix(pin.Game, "platforms/"+platform+"/")]
			r.Pins = append(r.Pins, pin)
		}
	}
	return out, nil
}

func (r *migrationPreview) print() {
	fmt.Printf("  v2 preview %s", r.Status)
	if r.Reason != "" {
		fmt.Printf(" (%s)", r.Reason)
	}
	fmt.Println()
	if r.Deferred {
		fmt.Println("    Deferred disc review")
	}
	if r.AddonFor != "" {
		fmt.Printf("    Add-on for %q (inventory only, game schema 3)\n", r.AddonFor)
	}
	for _, ed := range slices.Sorted(maps.Keys(r.Releases)) {
		fmt.Printf("    Edition %q: %q\n", ed, r.Releases[ed])
	}
	if r.Edition != "" {
		fmt.Printf("    Projected default %q / %q\n", r.Edition, r.Release)
	}
	for _, old := range slices.Sorted(maps.Keys(r.RenamedSets)) {
		fmt.Printf("    Set %q -> %q\n", old, r.RenamedSets[old])
	}
	for _, s := range r.Suggestions {
		switch s.Status {
		case "default":
			fmt.Printf("    Shared default disc %q -> %q\n", s.DefaultDisc, s.Name)
			fmt.Printf("      Owning releases: %q\n", s.DefaultOwners)
			continue
		case "ambiguous_default":
			fmt.Printf("    Choose default_release for %q from %q\n", s.DefaultDisc, s.DefaultOwners)
			continue
		}
		fmt.Printf("    Disc review %q [%s] %s\n", s.Name, s.Status, s.Reason)
		for _, m := range s.Members {
			if m.Optional || m.Main || m.Card != "" && m.Card != s.Card {
				printDiscSlot(m, s.Card)
			}
		}
		if s.Status == "extended" {
			printAlternativePressings(s.Members)
		}
	}
	for _, id := range r.RepeatedIDs {
		fmt.Printf("    Repeated source ID %s\n", id)
	}
	for _, p := range r.Pins {
		fmt.Printf("    Media %q / %q / %s -> %q\n", p.Edition, p.Release, p.Role, p.Path)
	}
}

func printDiscSlot(m dat.DiscSetMember, parent string) {
	label := ""
	if m.Optional {
		label = " (optional)"
	}
	if m.Main {
		label += " (main)"
	}
	if m.Card != "" && m.Card != parent {
		label += fmt.Sprintf(" from %q", m.Card)
	}
	fmt.Printf("    Slot %d  %q%s\n", m.Slot, m.Release, label)
}

func printAlternativePressings(members []dat.DiscSetMember) {
	for _, m := range members {
		fmt.Printf("      Slot %d  preferred %q\n", m.Slot, m.Release)
		if m.Evidence == "full-track-sha1-size" {
			fmt.Println("        Compared complete track inventories by SHA-1 and size")
		}
		for _, alt := range m.Alternatives {
			fmt.Printf("        Alternative %q\n", alt)
		}
	}
}

// Source IDs may be absent, reused or reassigned. Report duplicates inside
// one platform and authority without using them to join or rename releases.
func repeatedSourceIDs(cards []*catalogmodel.Card, out map[string]*migrationPreview) {
	type sourceID struct{ source, id string }
	type owner struct{ folder, key string }
	seen := map[sourceID][]owner{}
	for _, c := range cards {
		if c.Version != 1 {
			continue
		}
		add := func(key string, a catalogmodel.Extras) {
			s := sourceID{a["source"].Value, a["entry_id"].Value}
			if s.id != "" && (s.source == "no-intro" || s.source == "redump") {
				seen[s] = append(seen[s], owner{c.Folder, key})
			}
		}
		for k, r := range c.Game.Editions["base"].Releases {
			add(k, r.Authority)
		}
		for k, d := range c.Game.Discs {
			add(k, d.Authority)
		}
	}
	for s, owners := range seen {
		if len(owners) < 2 {
			continue
		}
		for _, o := range owners {
			r := out[o.folder]
			r.RepeatedIDs = append(r.RepeatedIDs, fmt.Sprintf("%s %q / %q", s.source, s.id, o.key))
		}
	}
	for _, r := range out {
		slices.Sort(r.RepeatedIDs)
	}
}
