package catalogmodel

// MediaDirectories returns all unambiguous owner names for an entire card,
// including individually preserved technical discs and their legacy keys.
func (g *Game) MediaDirectories() map[string]bool {
	result := map[string]bool{}
	for ed := range g.Editions {
		for key := range g.MediaOwners(ed, "") {
			result[key] = true
		}
	}
	for v := range g.Variants {
		for key := range g.MediaOwners("", v) {
			result[key] = true
		}
	}
	for key, d := range g.Discs {
		for _, name := range append([]string{key}, d.LegacyKeys...) {
			if g.Editions[name] == nil && len(g.MediaKeys(name)) != 0 {
				result[name] = true
			}
		}
	}
	return result
}
