package dat

import (
	"fmt"
	"maps"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
)

const reviewedDefaultRule = "reviewed-disc-default-v1"

func existingDefaultSuggestion(c *cm.Card) (DiscSetDecision, bool) {
	owners := c.LegacyDefaultOwners()
	if len(owners) < 2 || len(InferV2DiscKeys(c).Entries) > 0 {
		return DiscSetDecision{}, false
	}
	return defaultSuggestion(c, c.Game.Extra["default_release"].Value, owners), true
}

func defaultSuggestion(c *cm.Card, disc string, owners []string) DiscSetDecision {
	return DiscSetDecision{
		Card: c.Folder, Status: "ambiguous_default", DefaultDisc: disc, DefaultOwners: owners,
		Reason: fmt.Sprintf("Physical default %q is shared. Set default_release to one of %q before confirming.", disc, owners),
	}
}

// Bind the choice to the complete set of owners after assembly. The v1
// default remains available for physical references until projection.
func markReviewedDefault(c *cm.Card, choice string) (DiscSetDecision, error) {
	if _, exists := c.Game.Extra["default_review"]; exists {
		return DiscSetDecision{}, fmt.Errorf("default_review already exists on %q", c.Folder)
	}
	disc, owners := c.Game.Extra["default_release"].Value, c.LegacyDefaultOwners()
	digest, err := discSetDigest(c.Folder, []any{disc, owners, choice})
	if err != nil {
		return DiscSetDecision{}, err
	}
	var marker yaml.Node
	if err := marker.Encode(map[string]string{
		"rule": reviewedDefaultRule, "disc": disc, "release": choice, "declaration_sha256": digest,
	}); err != nil {
		return DiscSetDecision{}, err
	}
	c.Game.Extra = maps.Clone(c.Game.Extra)
	c.Game.Extra["default_review"] = marker
	return DiscSetDecision{
		Card: c.Folder, Name: choice, Status: "default", Reason: reviewedDefaultRule,
		DefaultDisc: disc, DefaultOwners: owners,
	}, nil
}

// An existing v1 extension is opaque. Only a new marker may authorize a
// choice. Replay recomputes its digest from the reconstructed v1 view.
func replayDefault(old, native *cm.Card) (string, string, error) {
	marker, exists := native.Game.Extra["default_review"]
	if _, original := old.Game.Extra["default_review"]; original || !exists {
		return "", "", nil
	}
	bad := fmt.Errorf("invalid default_review on %q", old.Folder)
	if marker.Kind != yaml.MappingNode || len(marker.Content) != 8 || native.Game.AddonFor != nil {
		return "", "", bad
	}
	for _, node := range marker.Content {
		if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" {
			return "", "", bad
		}
	}
	var data map[string]string
	if err := marker.Decode(&data); err != nil || data["rule"] != reviewedDefaultRule ||
		data["disc"] == "" || data["disc"] != old.Game.Extra["default_release"].Value || data["declaration_sha256"] == "" {
		return "", "", bad
	}
	if _, key, ok := native.Default(); !ok || key != data["release"] {
		return "", "", bad
	}
	return data["release"], data["declaration_sha256"], nil
}
