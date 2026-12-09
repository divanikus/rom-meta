package catalogmodel

import (
	"fmt"
	"strings"

	"rommeta/internal/catalogschema"
)

// WithReviewedAddon promotes the entire numbered inventory of a resolved v1
// card. The link applies to every release and variant, so a partial review
// must never turn unrelated games into add-ons. The caller verifies the exact
// parent on the same platform before publishing the native preview.
func (c *Card) WithReviewedAddon(card string, keys []string) (*Card, error) {
	if c == nil || !cardFolder(card) || strings.EqualFold(card, c.Folder) {
		return nil, fmt.Errorf("invalid addon_for card %q", card)
	}
	if _, exists := c.Game.Extra["addon_for"]; exists || c.Game.AddonFor != nil {
		return nil, fmt.Errorf("addon_for would overwrite an existing field")
	}

	// Independent volumes use the same local owner and reference mapping as
	// standalone releases. Only the resulting card's publication policy differs.
	next, err := c.WithStandaloneDiscs(keys)
	if err != nil {
		return nil, err
	}
	if len(next.Game.Editions) != 1 || len(next.Game.Editions["base"].Releases) != len(keys) || len(next.Game.Discs) != 0 || len(next.Inventory) != 0 {
		return nil, fmt.Errorf("addon_for requires all and only the numbered fragments on %q", c.Folder)
	}
	if len(next.Holds) != 0 {
		return nil, fmt.Errorf("unresolved addon_for records on %q: %v", c.Folder, next.Holds)
	}
	next.Game.SchemaVersion = catalogschema.AddonVersion
	next.Game.AddonFor = &AddonFor{Card: card}
	return next, nil
}
