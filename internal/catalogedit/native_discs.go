package catalogedit

import (
	"fmt"
	"maps"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	cy "rommeta/internal/catalogyaml"
)

func nativeDiscTitles(c *cm.Card) map[string]string {
	titles := make(map[string]string, len(c.Game.Discs))
	for key, disc := range c.Game.Discs {
		titles[key] = disc.Title
	}
	return titles
}

// Physical keys can also be referenced by other cards. Only update titles
// in place. The complete graph check after editing guards removals.
func applyDiscEdits(root *yaml.Node, edits []DiscEdit) error {
	if len(edits) == 0 {
		return nil
	}
	discs, err := cy.EnsureMapping(root, "discs")
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, e := range edits {
		if !registerText(e.Name) || strings.TrimSpace(e.Name) != e.Name || seen[e.Name] || e.Original != "" && e.Original != e.Name {
			return fmt.Errorf("invalid or duplicate disc key %q", e.Name)
		}
		seen[e.Name] = true
		entry := cy.Value(discs, e.Name)
		if (entry == nil) != (e.Original == "") || e.Delete && entry == nil {
			return fmt.Errorf("disc %q already exists or is missing", e.Name)
		}
		if e.Delete {
			Delete(discs, e.Name)
			continue
		}
		if entry == nil {
			entry, err = ensureNativeMapping(discs, e.Name)
			if err != nil {
				return err
			}
		}
		if e.Title != nil {
			if *e.Title != "" && !registerText(*e.Title) {
				return fmt.Errorf("invalid title for disc %q", e.Name)
			}
			if err := setNativeDefault(entry, "title", *e.Title); err != nil {
				return err
			}
		}
	}
	if len(discs.Content) == 0 {
		Delete(root, "discs")
	}
	return nil
}

// Slot origins are positions in the revision-checked draft. Reuse those
// YAML nodes when a slot moves so notes and typed extensions follow it.
func patchNativeRelease(node *yaml.Node, fields Patch, origins []int) error {
	for _, key := range []string{"sources", "authority", "legacy_keys", "mame", "scummvm", "other"} {
		if _, exists := fields[key]; exists {
			return fmt.Errorf("cannot change %s in the release form", key)
		}
	}
	if fields["disc_set"] == nil {
		if len(origins) > 0 {
			return fmt.Errorf("slot origins require a disc set")
		}
		return patchRegisterNode(node, fields)
	}
	set, ok := fields["disc_set"].(map[string]any)
	if !ok {
		return fmt.Errorf("disc_set must be a mapping")
	}
	rows, ok := set["discs"].([]any)
	if !ok || len(rows) < 1 || len(rows) > 32 {
		return fmt.Errorf("disc_set needs 1-32 slots")
	}
	current, err := cy.EnsureMapping(node, "disc_set")
	if err != nil {
		return err
	}
	list := cy.Value(current, "discs")
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		if err := cy.Set(current, "discs", list); err != nil {
			return err
		}
	}
	if len(origins) != len(rows) && (len(origins) != 0 || len(list.Content) > 0) {
		return fmt.Errorf("provide the original position of each edited disc slot")
	}
	next := make([]*yaml.Node, 0, len(rows))
	seen := map[int]bool{}
	for i, raw := range rows {
		values, ok := raw.(map[string]any)
		if !ok || values["number"] == nil || values["disc"] == nil {
			return fmt.Errorf("choose a disc and number for position %d", i+1)
		}
		slot := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if len(origins) > 0 && origins[i] != -1 {
			at := origins[i]
			if at < 0 || at >= len(list.Content) || seen[at] {
				return fmt.Errorf("invalid original disc slot %d", at)
			}
			seen[at] = true
			slot = list.Content[at]
		}
		patch := Patch{}
		for _, k := range []string{"number", "disc", "label", "role", "optional", "card", "alternatives"} {
			patch[k] = values[k]
		}
		if err := patchRegisterNode(slot, patch); err != nil {
			return err
		}
		next = append(next, slot)
	}
	list.Content = next
	if err := patchRegisterNode(current, Patch{"boot": set["boot"]}); err != nil {
		return err
	}
	rest := maps.Clone(fields)
	delete(rest, "disc_set")
	return patchRegisterNode(node, rest)
}
