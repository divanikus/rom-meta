package dat

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

const addonRule = "reviewed-addon-disc-v1"

type reviewAddon struct {
	Card     string   `yaml:"card"`
	Releases []string `yaml:"releases"`
}

// One decision covers the entire card. Hash the target and the exact local
// keys in storage-independent order so edition placement and map iteration
// cannot change the declaration that a journal inverse must reconstruct.
func resolveAddon(c *cm.Card, ref reviewAddon) (*cm.Card, []DiscSetDecision, error) {
	ref.Releases = slices.Sorted(slices.Values(ref.Releases))
	next, err := c.WithReviewedAddon(ref.Card, ref.Releases)
	if err != nil {
		return nil, nil, err
	}
	digest, err := discSetDigest(c.Folder, ref)
	if err != nil {
		return nil, nil, err
	}
	var decisions []DiscSetDecision
	for _, key := range ref.Releases {
		if err := checkIndependentDisc(c, key); err != nil {
			return nil, nil, err
		}
		r := next.Game.Editions["base"].Releases[key]
		for _, field := range []string{"addon_review", "standalone_review"} {
			if _, exists := r.Extra[field]; exists {
				return nil, nil, fmt.Errorf("add-on review conflicts with %s on %q", field, key)
			}
		}
		var meta yaml.Node
		if err := meta.Encode(map[string]string{"rule": addonRule, "declaration_sha256": digest}); err != nil {
			return nil, nil, err
		}
		if r.Extra == nil {
			r.Extra = cm.Extras{}
		}
		r.Extra["addon_review"] = meta
		decisions = append(decisions, DiscSetDecision{Card: c.Folder, Name: key, Status: "addon", AddonFor: ref.Card, Reason: addonRule})
	}
	return next, decisions, nil
}

func replayAddon(old, native *cm.Card) (*cm.Card, []DiscSetDecision, error) {
	ref := reviewAddon{Card: native.Game.AddonFor.Card}
	for _, ed := range native.Game.Editions {
		ref.Releases = slices.AppendSeq(ref.Releases, maps.Keys(ed.Releases))
	}
	next, decisions, err := resolveAddon(old, ref)
	if err != nil {
		return nil, nil, err
	}
	for _, ed := range native.Game.Editions {
		for key, rel := range ed.Releases {
			want := next.Game.Editions["base"].Releases[key]
			if v2Field(rel.Extra, "addon_review", "rule") != addonRule || v2Field(rel.Extra, "addon_review", "declaration_sha256") != v2Field(want.Extra, "addon_review", "declaration_sha256") {
				return nil, nil, fmt.Errorf("add-on review provenance differs for %q", key)
			}
		}
	}
	return next, decisions, nil
}
