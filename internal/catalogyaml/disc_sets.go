package catalogyaml

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// DiscSet identifies a playable edition using exact catalog release keys.
type DiscSet struct {
	Boot  *int          `json:"boot,omitempty" yaml:"-"`
	Name  string        `json:"name"`
	Discs []DiscSetSlot `json:"discs"`
}

type DiscSetSlot struct {
	Label        string   `json:"label,omitempty" yaml:"-"`
	Role         string   `json:"role,omitempty" yaml:"-"`
	Card         string   `json:"card,omitempty" yaml:"card,omitempty"`
	Number       int      `json:"number"`
	Preferred    string   `json:"preferred"`
	Alternatives []string `json:"alternatives,omitempty"`
}

// DiscSets reads optional explicit grouping without changing dump records.
func DiscSets(root *yaml.Node) ([]DiscSet, error) {
	var sets []DiscSet
	releases := Value(root, "releases")
	err := Mapping(Value(root, "disc_sets"), func(name string, entry *yaml.Node) error {
		discs := Value(entry, "discs")
		if strings.TrimSpace(name) == "" || discs == nil || discs.Kind != yaml.SequenceNode || len(discs.Content) < 2 || len(discs.Content) > 32 {
			return fmt.Errorf("disc_sets.%s needs 2–32 disc slots", name)
		}
		set := DiscSet{Name: name}
		used := map[string]bool{}
		for i, node := range discs.Content {
			number := Value(node, "number")
			var slot DiscSetSlot
			if number == nil || number.Tag != "!!int" || node.Decode(&slot) != nil ||
				i == 0 && (slot.Number < 0 || slot.Number > 1) ||
				i > 0 && slot.Number != set.Discs[i-1].Number+1 {
				return fmt.Errorf("disc_sets.%s has invalid or noncontiguous disc numbers", name)
			}
			if card := Value(node, "card"); card != nil &&
				(card.Tag != "!!str" || slot.Card == "" || strings.TrimSpace(slot.Card) != slot.Card ||
					strings.HasPrefix(slot.Card, ".") || strings.ContainsAny(slot.Card, "/\\:<>|?*\x00\"") || i == 0) {
				return fmt.Errorf("disc_sets.%s has an invalid companion card in slot %d", name, slot.Number)
			}
			for _, member := range append([]string{slot.Preferred}, slot.Alternatives...) {
				key := strings.ToLower(slot.Card) + "\x00" + strings.ToLower(member)
				if strings.TrimSpace(member) == "" || (slot.Card == "" && Value(releases, member) == nil) || used[key] {
					return fmt.Errorf("disc_sets.%s has an unknown or repeated release %q", name, member)
				}
				used[key] = true
			}
			set.Discs = append(set.Discs, slot)
		}
		sets = append(sets, set)
		return nil
	})
	return sets, err
}
