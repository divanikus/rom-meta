package dat

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogrules"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/contentidentity"
)

type DiscSetReport struct {
	Candidates  int               `json:"candidates,omitempty"`
	Added       int               `json:"added"`
	Unchanged   int               `json:"unchanged"`
	Held        int               `json:"held"`
	Skipped     int               `json:"skipped"`
	SkipSamples []DiscSetDecision `json:"skip_samples,omitempty"`
	Entries     []DiscSetDecision `json:"entries,omitempty"`
	Scope       string            `json:"scope,omitempty"`
}

type DiscSetDecision struct {
	DefaultDisc   string          `json:"default_disc,omitempty"`
	DefaultOwners []string        `json:"default_owners,omitempty"`
	AddonFor      string          `json:"addon_for,omitempty"`
	Boot          *int            `json:"boot,omitempty"`
	Platform      string          `json:"platform"`
	Card          string          `json:"card"`
	Name          string          `json:"name,omitempty"`
	Status        string          `json:"status"`
	Members       []DiscSetMember `json:"members,omitempty"`
	Reason        string          `json:"reason"`
	Resolve       string          `json:"resolve,omitempty"`
}

type DiscSetMember struct {
	Main         bool     `json:"main,omitempty" yaml:"main,omitempty"`
	Optional     bool     `json:"optional,omitempty"`
	Alternatives []string `json:"alternatives,omitempty"`
	Card         string   `json:"card,omitempty"`
	Release      string   `json:"release"`
	Evidence     string   `json:"evidence,omitempty"`
	Slot         int      `json:"slot"`
	Token        string   `json:"token,omitempty"`
	Total        string   `json:"total,omitempty"`
}

type discEditionKey struct {
	name, scope string
}

type discEditionCandidate struct {
	folder     string
	members    []DiscSetMember
	unsafeRole bool
}

type discMemberKey struct{ card, release string }

func (report *DiscSetReport) add(decision DiscSetDecision) {
	switch decision.Status {
	case "candidate":
		report.Candidates++
	case "added":
		report.Added++
	case "unchanged":
		report.Unchanged++
	case "held":
		report.Held++
	}
	report.Entries = append(report.Entries, decision)
}

// Parse trailing authority qualifiers, preserving everything except the one disc
// marker. Other labels, including mastering and free-form subtitles, remain
// edition boundaries. Separate structured fields can impose further boundaries.
func readDiscMember(key string, release *yaml.Node) (discEditionKey, DiscSetMember, bool, bool) {
	authority := catalogyaml.Value(release, "authority")
	name := catalogyaml.Scalar(catalogyaml.Value(authority, "entry_name"))
	if name == "" || catalogrules.IsBIOSName(name) {
		return discEditionKey{}, DiscSetMember{}, false, false
	}
	base := strings.TrimSpace(name)
	tail := ""
	var token, total string
	for strings.HasSuffix(base, ")") || strings.HasSuffix(base, "]") {
		open := "("
		if strings.HasSuffix(base, "]") {
			open = "["
		}
		start := strings.LastIndex(base, open)
		if start < 0 {
			break
		}
		field := base[start:]
		if n, count, ok := catalogrules.DiscQualifier(field[1 : len(field)-1]); ok {
			if token != "" {
				return discEditionKey{}, DiscSetMember{Release: key, Evidence: name, Token: n, Total: count, Slot: -1}, true, true
			}
			token, total = n, count
		} else {
			tail = " " + field + tail
		}
		base = strings.TrimSpace(base[:start])
	}
	if token == "" {
		return discEditionKey{}, DiscSetMember{}, false, false
	}
	edition := strings.Join(strings.Fields(base+tail), " ")
	var scope []string
	for _, field := range []string{"regions", "languages", "tags"} {
		values := catalogyaml.Strings(catalogyaml.Value(release, field))
		slices.Sort(values)
		scope = append(scope, strings.Join(values, "\x1f"))
	}
	for _, field := range []string{"source", "version"} {
		scope = append(scope, catalogyaml.Scalar(catalogyaml.Value(authority, field)))
	}
	_, profile := contentidentity.Analyze(edition, catalogyaml.Strings(catalogyaml.Value(release, "tags"))...)
	unsafe := edition == "" || profile.Component != "" || (profile.Kind != "retail" && profile.Kind != "beta" && profile.Kind != "prototype" && profile.Kind != "debug")
	return discEditionKey{edition, strings.Join(scope, "\x00")}, DiscSetMember{Release: key, Evidence: name, Token: token, Total: total, Slot: -1}, true, unsafe
}

func discSlot(token string, scheme int) int {
	switch scheme {
	case 0:
		if n, err := strconv.Atoi(token); err == nil && n >= 0 && n <= 32 {
			return n
		}
	case 1:
		for n := 1; n <= 32; n++ {
			if token == catalogrules.RomanDisc(n) {
				return n
			}
		}
	case 2:
		if len(token) == 1 && token[0] >= 'A' && token[0] <= 'Z' {
			return int(token[0]-'A') + 1
		}
	}
	return -1
}

func proposedDiscSlots(members []DiscSetMember) ([]DiscSetMember, string) {
	var best []DiscSetMember
	reason := "mixed or unsupported disc numbering"
	reportedStart := false
	for scheme := 0; scheme < 3; scheme++ {
		proposed := slices.Clone(members)
		numbers := map[int]bool{}
		maxSlot, firstSlot, total := -1, 1, 0
		specified, duplicate, compatible := 0, -1, true
		for i, member := range proposed {
			n := discSlot(member.Token, scheme)
			if n < 0 {
				compatible = false
				break
			}
			proposed[i].Slot = n
			if numbers[n] {
				duplicate = n
			}
			numbers[n] = true
			maxSlot = max(maxSlot, n)
			if n == 0 {
				firstSlot = 0
			}
			if member.Total != "" {
				count := discSlot(member.Total, scheme)
				if count <= 0 {
					// DATs may express a Roman or letter slot with an Arabic total.
					count = discSlot(member.Total, 0)
				}
				specified++
				if count <= 0 || (total != 0 && total != count) {
					total = -1
				} else {
					total = count
				}
			}
		}
		if !compatible {
			continue
		}
		slices.SortStableFunc(proposed, func(a, b DiscSetMember) int { return a.Slot - b.Slot })
		lastSlot := max(maxSlot, firstSlot+total-1)
		var missing []string
		for n := firstSlot; n <= lastSlot; n++ {
			if !numbers[n] {
				missing = append(missing, strconv.Itoa(n))
			}
		}
		var issue string
		switch {
		case total < 0 || specified > 0 && specified != len(proposed) || total > 0 && maxSlot >= firstSlot+total:
			issue = "inconsistent declared disc totals"
		case duplicate >= 0:
			issue = fmt.Sprintf("multiple releases for slot %d", duplicate)
		case len(missing) > 0:
			issue = "missing disc slots " + strings.Join(missing, ", ")
		case len(proposed) < 2 || len(proposed) > 32:
			issue = "a playable set needs 2–32 discs"
		}
		if issue != "" {
			startsSequence := numbers[firstSlot]
			if !reportedStart {
				members, reason = proposed, issue
				reportedStart = startsSequence
			}
			continue
		}
		if best != nil {
			return members, "more than one contiguous numbering interpretation"
		}
		best = proposed
	}
	if best == nil {
		return members, reason
	}
	return best, ""
}

type existingDiscSet struct {
	owner string
	set   catalogyaml.DiscSet
}

func inferDiscSets(platform, revision string, cards map[string]*catalogyaml.Document, incoming map[string]map[string]bool, redumpOnly bool) (DiscSetReport, map[string]bool, error) {
	var report DiscSetReport
	changed := map[string]bool{}
	byEdition := map[discEditionKey][]*discEditionCandidate{}
	byMember := map[discMemberKey][]*existingDiscSet{}
	folders := slices.Sorted(maps.Keys(cards))
	hasOpticalEvidence := !redumpOnly
	for _, folder := range folders {
		root := cards[folder].Root()
		sets, err := catalogyaml.DiscSets(root)
		if err != nil {
			report.add(DiscSetDecision{Platform: platform, Card: folder, Status: "held", Reason: err.Error(), Resolve: "Review the existing disc_sets mapping"})
		}
		for _, set := range sets {
			declared := &existingDiscSet{owner: folder, set: set}
			node := catalogyaml.Value(catalogyaml.Value(root, "disc_sets"), set.Name)
			decision := DiscSetDecision{Platform: platform, Card: folder, Name: set.Name, Status: "unchanged", Reason: "Owner declaration preserved"}
			if provenance := catalogyaml.Value(node, "inference"); provenance != nil {
				if isInferredSet(set.Name, node, provenance) {
					decision.Reason = "Previously inferred declaration preserved"
				} else {
					decision.Reason = "Edited or unrecognized declaration preserved as owner-controlled"
				}
			}
			var missing, unresolved []string
			for _, slot := range set.Discs {
				target := folder
				if slot.Card != "" {
					target = slot.Card
				}
				for _, member := range append([]string{slot.Preferred}, slot.Alternatives...) {
					k := discMemberKey{target, member}
					byMember[k] = append(byMember[k], declared)
					decision.Members = append(decision.Members, DiscSetMember{Card: target, Release: member, Slot: slot.Number})
					if cards[target] == nil || catalogyaml.Value(catalogyaml.Value(cards[target].Root(), "releases"), member) == nil {
						unresolved = append(unresolved, target+" / "+member)
					}
					if current := incoming[target]; current != nil && !current[member] {
						missing = append(missing, member)
					}
				}
			}
			report.add(decision)
			if len(unresolved) > 0 {
				decision.Status, decision.Reason, decision.Resolve = "held", "Unresolved companion releases: "+strings.Join(unresolved, ", "), "Review the exact companion card and release keys"
				report.add(decision)
			}
			if len(missing) > 0 {
				decision.Status, decision.Reason, decision.Resolve = "held", "Current DAT omits known members: "+strings.Join(missing, ", "), "Check a complete DAT before changing the saved set"
				report.add(decision)
			}
		}
		if err != nil {
			// Malformed owner declarations must never be replaced by inference.
			continue
		}
		local := map[discEditionKey]*discEditionCandidate{}
		err = catalogyaml.Mapping(catalogyaml.Value(root, "releases"), func(key string, release *yaml.Node) error {
			authority := catalogyaml.Value(release, "authority")
			if redumpOnly && !strings.EqualFold(catalogyaml.Scalar(catalogyaml.Value(authority, "source")), "redump") {
				report.Skipped++
				return nil
			}
			hasOpticalEvidence = true
			edition, member, numbered, unsafe := readDiscMember(key, release)
			if !numbered {
				report.Skipped++
				if len(report.SkipSamples) < 8 {
					reason := "No explicit disc numbering in the authority name"
					name := catalogyaml.Scalar(catalogyaml.Value(authority, "entry_name"))
					if name == "" {
						reason = "No original authority entry name"
					}
					report.SkipSamples = append(report.SkipSamples, DiscSetDecision{Platform: platform, Card: folder, Name: key, Status: "skipped", Reason: reason})
				}
				return nil
			}
			member.Card = folder
			if edition.name == "" {
				report.add(DiscSetDecision{Platform: platform, Card: folder, Name: key, Status: "held", Members: []DiscSetMember{member}, Reason: "Ambiguous disc markers or missing edition title", Resolve: "Review the original authority name"})
				return nil
			}
			candidate := local[edition]
			if candidate == nil {
				candidate = &discEditionCandidate{folder: folder}
				local[edition] = candidate
				byEdition[edition] = append(byEdition[edition], candidate)
			}
			candidate.members = append(candidate.members, member)
			candidate.unsafeRole = candidate.unsafeRole || unsafe
			return nil
		})
		if err != nil {
			return report, nil, err
		}
	}
	if !hasOpticalEvidence {
		report.Scope = "No optical layout or Redump release authority found"
		return report, changed, nil
	}
	editions := slices.SortedFunc(maps.Keys(byEdition), func(a, b discEditionKey) int {
		if n := strings.Compare(a.name, b.name); n != 0 {
			return n
		}
		return strings.Compare(a.scope, b.scope)
	})
	for _, edition := range editions {
		candidates := byEdition[edition]
		for _, candidate := range candidates {
			proposed, issue := proposedDiscSlots(candidate.members)
			decision := DiscSetDecision{Platform: platform, Card: candidate.folder, Name: edition.name, Members: proposed}
			root := cards[candidate.folder].Root()
			sets := catalogyaml.Value(root, "disc_sets")
			overlaps := map[*existingDiscSet]bool{}
			for _, member := range proposed {
				for _, set := range byMember[discMemberKey{candidate.folder, member.Release}] {
					overlaps[set] = true
				}
			}
			switch {
			case issue == "" && identicalDiscMembership(overlaps, proposed):
				continue // already listed as preserved
			case len(overlaps) > 0 || catalogyaml.Value(sets, edition.name) != nil:
				var saved []string
				for set := range overlaps {
					saved = append(saved, set.owner+" / "+set.set.Name)
				}
				if catalogyaml.Value(sets, edition.name) != nil {
					saved = append(saved, candidate.folder+" / "+edition.name)
				}
				slices.Sort(saved)
				decision.Reason = "Conflicts with saved declarations: " + strings.Join(slices.Compact(saved), ", ")
				decision.Resolve = "Review the existing declarations and exact proposed slots together"
			case len(candidates) > 1:
				decision.Reason, decision.Resolve = "Edition numbering spans distinct catalog cards", "Establish shared card identity or declare reviewed companion slots"
			case candidate.unsafeRole:
				decision.Reason, decision.Resolve = "Disc role or content boundary needs review", "Confirm that these are required members of one playable edition"
			case issue != "":
				decision.Reason, decision.Resolve = issue, "Confirm a complete edition with one exact release per slot"
			}
			if decision.Reason != "" {
				decision.Status = "held"
				report.add(decision)
				continue
			}
			if err := addInferredSet(root, edition.name, revision, proposed); err != nil {
				return report, nil, err
			}
			changed[candidate.folder] = true
			decision.Status, decision.Reason = "added", "Contiguous same-card authority numbering"
			if current := incoming[candidate.folder]; current != nil && slices.ContainsFunc(proposed, func(member DiscSetMember) bool {
				return !current[member.Release]
			}) {
				decision.Reason += " with members retained from earlier DATs"
			}
			report.add(decision)
		}
	}
	for folder := range changed {
		if _, err := catalogyaml.DiscSets(cards[folder].Root()); err != nil {
			return report, nil, fmt.Errorf("%s: %w", folder, err)
		}
	}
	return report, changed, nil
}

func identicalDiscMembership(sets map[*existingDiscSet]bool, proposed []DiscSetMember) bool {
	if len(sets) != 1 {
		return false
	}
	for set := range sets {
		if len(set.set.Discs) != len(proposed) {
			return false
		}
		for i, slot := range set.set.Discs {
			if slot.Card != "" || slot.Number != proposed[i].Slot || slot.Preferred != proposed[i].Release || len(slot.Alternatives) != 0 {
				return false
			}
		}
	}
	return true
}

func addInferredSet(root *yaml.Node, name, revision string, members []DiscSetMember) error {
	type slot struct {
		Number    int    `yaml:"number"`
		Preferred string `yaml:"preferred"`
	}
	var discs []slot
	for _, member := range members {
		discs = append(discs, slot{member.Slot, member.Release})
	}
	entry := &yaml.Node{}
	// The digest identifies the generated declaration, including its key. Any
	// edit to the declaration outside inference makes it owner-controlled.
	digest, err := discSetDigest(name, map[string]any{"discs": discs})
	if err != nil {
		return err
	}
	provenance := map[string]string{"rule": "authority-disc-number-v1", "source_revision": revision, "declaration_sha256": digest}
	if err := entry.Encode(map[string]any{"discs": discs, "inference": provenance}); err != nil {
		return err
	}
	sets, err := catalogyaml.EnsureMapping(root, "disc_sets")
	if err != nil {
		return err
	}
	return catalogyaml.Set(sets, name, entry)
}

func isInferredSet(name string, node, provenance *yaml.Node) bool {
	if catalogyaml.Scalar(catalogyaml.Value(provenance, "rule")) != "authority-disc-number-v1" {
		return false
	}
	var declaration map[string]any
	if node.Decode(&declaration) != nil {
		return false
	}
	delete(declaration, "inference")
	digest, err := discSetDigest(name, declaration)
	return err == nil && digest == catalogyaml.Scalar(catalogyaml.Value(provenance, "declaration_sha256"))
}

func discSetDigest(name string, declaration any) (string, error) {
	node := &yaml.Node{}
	if err := node.Encode(declaration); err != nil {
		return "", err
	}
	var decoded any
	if err := node.Decode(&decoded); err != nil {
		return "", err
	}
	data, err := json.Marshal([]any{name, decoded})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
