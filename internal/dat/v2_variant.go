package dat

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogrules"
	"rommeta/internal/catalogyaml"
)

// V2VariantInput is an owner-reviewed association. File is the output, never
// a patch or an assumed input. A named variant may have no file yet.
type V2VariantInput struct {
	Game         string              `yaml:"game"`
	NewGameTitle string              `yaml:"new_game_title,omitempty"`
	Key          string              `yaml:"key,omitempty"`
	Name         string              `yaml:"name,omitempty"`
	Kind         string              `yaml:"kind"`
	Version      string              `yaml:"version,omitempty"`
	Author       string              `yaml:"author,omitempty"`
	Languages    []string            `yaml:"languages,omitempty"`
	BasedOn      *catalogmodel.Base  `yaml:"based_on,omitempty"`
	File         catalogmodel.Extras `yaml:"file,omitempty"`
}

func variantComponent(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && !strings.HasPrefix(s, ".") && !strings.HasSuffix(s, ".") &&
		!strings.ContainsAny(s, "/\\:<>\"|?*") && strings.IndexFunc(s, unicode.IsControl) < 0 && filepath.IsLocal(s)
}

// A misspelling of an existing game is not authority to create another card.
// Collect requests first so a second variant can refer to the same new card.
func ensureV2VariantCards(cards []*catalogmodel.Card, inputs []V2VariantInput) ([]*catalogmodel.Card, error) {
	if len(inputs) == 0 {
		return cards, nil
	}
	existing := map[string]*catalogmodel.Card{}
	for _, c := range cards {
		existing[strings.ToLower(c.Folder)] = c
	}
	titles := map[string]string{}
	for _, in := range inputs {
		if !variantComponent(in.Game) || catalogrules.IsIgnoredGameFolder(in.Game) {
			return nil, fmt.Errorf("invalid variant game folder %q", in.Game)
		}
		if in.NewGameTitle == "" {
			continue
		}
		if strings.TrimSpace(in.NewGameTitle) == "" || titles[in.Game] != "" && titles[in.Game] != in.NewGameTitle {
			return nil, fmt.Errorf("invalid or conflicting variant game title for %q", in.Game)
		}
		titles[in.Game] = in.NewGameTitle
	}
	for _, folder := range slices.Sorted(maps.Keys(titles)) {
		lookup := strings.ToLower(folder)
		if old := existing[lookup]; old != nil {
			if old.Folder != folder || old.Game.Title != titles[folder] {
				return nil, fmt.Errorf("new variant game %q conflicts with an existing card", folder)
			}
			continue
		}
		c := &catalogmodel.Card{Folder: folder, Version: 2, Game: catalogmodel.Game{
			SchemaVersion: 2, Title: titles[folder], Editions: map[string]*catalogmodel.Edition{},
		}}
		cards = append(cards, c)
		existing[lookup] = c
	}
	return cards, nil
}

type reviewedVariant struct {
	V2VariantInput
	key  string
	file yaml.Node
}

func (v reviewedVariant) field(key string) string {
	return catalogyaml.Scalar(catalogyaml.Value(&v.file, key))
}

func (v reviewedVariant) qualifier() string {
	fields := []string{}
	for _, s := range []string{v.Version, v.Author, strings.Join(v.Languages, ",")} {
		if s != "" {
			fields = append(fields, s)
		}
	}
	if len(fields) == 0 {
		return ""
	}
	return " [" + safePathName(strings.Join(fields, " - ")) + "]"
}

func prepareV2Variant(in V2VariantInput) (reviewedVariant, error) {
	v := reviewedVariant{V2VariantInput: in}
	if strings.TrimSpace(in.Kind) == "" {
		return v, fmt.Errorf("variant kind is required")
	}
	if in.File != nil {
		for field, n := range in.File {
			switch field {
			case "name":
				if n.Kind != yaml.ScalarNode || n.Tag != "!!str" || strings.TrimSpace(n.Value) == "" {
					return v, fmt.Errorf("invalid variant filename")
				}
			case "size", "kind", "sha1", "sha256", "md5", "crc32":
			default:
				return v, fmt.Errorf("unknown variant file field %q", field)
			}
		}
		if err := v.file.Encode(in.File); err != nil {
			return v, err
		}
		// Validate the submitted evidence independently. Prior bytes cannot
		// supply a missing file size or make malformed digests look legitimate.
		c := catalogmodel.Card{Version: 2, Game: catalogmodel.Game{
			SchemaVersion: 2, Title: in.Game, Editions: map[string]*catalogmodel.Edition{},
			Variants: map[string]*catalogmodel.Variant{"output": {Kind: in.Kind}},
		}}
		c.Fingerprints.Items = []catalogmodel.Fingerprint{{Variant: "output", Extra: catalogmodel.Extras{"file": v.file}}}
		if err := catalogmodel.ValidateLocal(&c); err != nil {
			return v, err
		}
	}
	v.key = in.Key
	if v.key == "" {
		name := in.Name
		if name == "" {
			file := v.field("name")
			name = strings.TrimSuffix(file, filepath.Ext(file))
		}
		if strings.TrimSpace(name) == "" {
			return v, fmt.Errorf("variant needs a key, name or filename")
		}
		v.key = safePathName(name)
	}
	if !variantComponent(v.key) {
		return v, fmt.Errorf("unsafe variant key %q", v.key)
	}
	return v, nil
}

// Group unresolved collisions set-wide. No candidate gets the bare key
// merely because it was encountered first. Explicit keys never change.
func disambiguateV2Variants(rows []reviewedVariant) error {
	for pass := 0; pass < 3; pass++ {
		groups := map[string][]int{}
		for i, r := range rows {
			k := strings.ToLower(r.key)
			groups[k] = append(groups[k], i)
		}
		for _, k := range slices.Sorted(maps.Keys(groups)) {
			group := groups[k]
			if len(group) < 2 {
				continue
			}
			if pass == 2 {
				return fmt.Errorf("ambiguous variant key %q", k)
			}
			alg := "sha1"
			if pass == 1 {
				// A short suffix is allowed only for distinct, comparable digests.
				first := rows[group[0]]
				if slices.ContainsFunc(group, func(i int) bool { return rows[i].field("sha1") == "" }) {
					alg = "sha256"
				}
				seen := map[string]bool{}
				for _, i := range group {
					row := rows[i]
					hash := strings.ToLower(row.field(alg))
					if len(hash) < 12 || seen[hash] || row.field("kind") != first.field("kind") {
						return fmt.Errorf("ambiguous variant %q, supply distinct reviewed keys", k)
					}
					seen[hash] = true
				}
			}
			for _, i := range group {
				r := &rows[i]
				if r.Key != "" {
					continue
				}
				if pass == 0 {
					r.key += r.qualifier()
				} else {
					r.key += " [" + strings.ToLower(r.field(alg)[:12]) + "]"
				}
			}
		}
	}
	return nil
}

func (row reviewedVariant) conflictsWith(v *catalogmodel.Variant) bool {
	return v.Kind != row.Kind || v.DiscSet != nil ||
		row.Version != "" && v.Version != "" && row.Version != v.Version ||
		row.Author != "" && v.Extra["author"].Value != "" && row.Author != v.Extra["author"].Value ||
		len(row.Languages) > 0 && len(v.Languages) > 0 && !slices.Equal(row.Languages, v.Languages)
}

// Direct media for older layouts lives in a single card-wide namespace.
func variantMediaTaken(g *catalogmodel.Game, key string) bool {
	matches := func(name string) bool { return strings.EqualFold(name, key) }
	for _, e := range g.Editions {
		for name, r := range e.Releases {
			if matches(name) || slices.ContainsFunc(r.LegacyKeys, matches) {
				return true
			}
		}
	}
	for name, d := range g.Discs {
		if matches(name) || slices.ContainsFunc(d.LegacyKeys, matches) {
			return true
		}
	}
	for name, v := range g.Variants {
		if matches(name) || slices.ContainsFunc(v.LegacyKeys, matches) {
			return true
		}
	}
	return false
}

func attachV2Variants(cards []*catalogmodel.Card, inputs []V2VariantInput) error {
	if len(inputs) == 0 {
		return nil
	}
	index := map[string]*catalogmodel.Card{}
	for _, c := range cards {
		index[c.Folder] = c
	}
	groups := map[string][]reviewedVariant{}
	for _, in := range inputs {
		c := index[in.Game]
		if c == nil || c.Version != 2 {
			return fmt.Errorf("variant requires an exact schema 2 game folder %q", in.Game)
		}
		row, err := prepareV2Variant(in)
		if err != nil {
			return fmt.Errorf("game %q: %w", in.Game, err)
		}
		if suffix := row.qualifier(); in.Key == "" && suffix != "" {
			// A partial refresh may include just one of several previously qualified
			// outputs. Conversely, do not displace an earlier unqualified owner.
			variants := c.Game.Variants
			old := variants[row.key]
			if variants[row.key+suffix] != nil || old != nil && row.conflictsWith(old) || old == nil && variantMediaTaken(&c.Game, row.key) {
				row.key += suffix
			}
		}
		groups[in.Game] = append(groups[in.Game], row)
	}
	for _, folder := range slices.Sorted(maps.Keys(groups)) {
		c := index[folder]
		rows := groups[folder]
		if err := disambiguateV2Variants(rows); err != nil {
			return fmt.Errorf("game %q: %w", folder, err)
		}
		slices.SortFunc(rows, func(a, b reviewedVariant) int { return strings.Compare(a.key, b.key) })
		claimed := map[string]bool{}
		for _, row := range rows {
			if err := putV2Variant(c, row, claimed); err != nil {
				return fmt.Errorf("game %q variant %q: %w", folder, row.key, err)
			}
		}
		if err := catalogmodel.ValidateLocal(c); err != nil {
			return fmt.Errorf("game %q: %w", folder, err)
		}
	}
	return nil
}

// Reuse an exact reviewed output even if an earlier importer chose an opaque
// variant key. A bare filename can never claim a different existing owner.
func putV2Variant(c *catalogmodel.Card, row reviewedVariant, claimed map[string]bool) error {
	key := row.key
	matched := -1
	var owned []int
	for i, f := range c.Fingerprints.Items {
		if f.Variant == "" {
			continue
		}
		if f.Variant == key {
			owned = append(owned, i)
		}
		file := f.Extra["file"]
		if catalogyaml.Scalar(catalogyaml.Value(&file, "kind")) != row.field("kind") {
			continue
		}
		for _, alg := range []string{"sha1", "sha256"} {
			if h := row.field(alg); h != "" && strings.EqualFold(h, catalogyaml.Scalar(catalogyaml.Value(&file, alg))) {
				if matched != -1 && matched != i {
					return fmt.Errorf("multiple existing output records match")
				}
				matched = i
			}
		}
	}
	if matched >= 0 {
		actual := c.Fingerprints.Items[matched].Variant
		if actual != key && (row.Key != "" || c.Game.Variants[key] != nil) {
			return fmt.Errorf("output already belongs to %q", actual)
		}
		key = actual
	} else if row.File != nil && len(owned) > 0 {
		for _, i := range owned {
			file := c.Fingerprints.Items[i].Extra["file"]
			if row.field("name") != "" && row.field("name") == catalogyaml.Scalar(catalogyaml.Value(&file, "name")) {
				if matched != -1 {
					return fmt.Errorf("ambiguous filename within variant")
				}
				matched = i
			}
		}
		if matched < 0 {
			return fmt.Errorf("output differs from the existing record, review its key")
		}
		// A name alone cannot link two strong but disjoint hash inventories.
		if !c.Fingerprints.Items[matched].FilenameHint() && (row.field("sha1") != "" || row.field("sha256") != "") {
			return fmt.Errorf("no common strong digest for this output")
		}
	}
	if claimed[key] {
		return fmt.Errorf("multiple review rows select variant %q", key)
	}
	claimed[key] = true
	v := c.Game.Variants[key]
	if v == nil {
		if !variantComponent(key) {
			return fmt.Errorf("unsafe key %q", key)
		}
		if variantMediaTaken(&c.Game, key) {
			return fmt.Errorf("variant would take an existing media key, provide a unique key")
		}
		if c.Game.Variants == nil {
			c.Game.Variants = map[string]*catalogmodel.Variant{}
		}
		v = &catalogmodel.Variant{Kind: row.Kind, Title: row.Name}
		c.Game.Variants[key] = v
	}
	if row.conflictsWith(v) {
		return fmt.Errorf("conflicting variant metadata or payload")
	}
	if v.Version == "" {
		v.Version = row.Version
	}
	if len(v.Languages) == 0 {
		v.Languages = slices.Clone(row.Languages)
	}
	if row.Author != "" {
		if v.Extra == nil {
			v.Extra = catalogmodel.Extras{}
		}
		if _, ok := v.Extra["author"]; !ok {
			v.Extra["author"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: row.Author}
		}
	}
	if b := row.BasedOn; b != nil {
		if v.BasedOn == nil {
			v.BasedOn = b
		} else if old := v.BasedOn; old.Edition != b.Edition || old.Release != b.Release || old.Disc != b.Disc || old.Variant != b.Variant {
			return fmt.Errorf("conflicting declared bases")
		}
	}
	return mergeV2VariantOutput(c, row, key, matched)
}

func mergeV2VariantOutput(c *catalogmodel.Card, row reviewedVariant, key string, matched int) error {
	if row.File == nil {
		return nil
	}
	if matched < 0 {
		c.Fingerprints.Items = append(c.Fingerprints.Items, catalogmodel.Fingerprint{Variant: key, Extra: catalogmodel.Extras{"file": row.file}})
		c.Fingerprints.SchemaVersion = 2
		return nil
	}
	dst := &c.Fingerprints.Items[matched]
	file := dst.Extra["file"]
	// Merge only compatible facts. Preserve original evidence, including
	// unknown extensions and the earlier spelling of a hash-confirmed name.
	oldKind := catalogyaml.Scalar(catalogyaml.Value(&file, "kind"))
	if oldKind != row.field("kind") {
		// A size on a CHD record describes the logical image, unlike the
		// ordinary byte count on an untyped filename.
		if oldKind == "chd-combined-sha1" && row.field("size") == "" && row.field("kind") == "" {
			return nil
		}
		if !dst.FilenameHint() || row.field("kind") != "chd-combined-sha1" || catalogyaml.Value(&file, "size") != nil {
			return fmt.Errorf("conflicting output representations")
		}
	}
	for i := 0; i < len(row.file.Content); i += 2 {
		field, n := row.file.Content[i].Value, row.file.Content[i+1]
		if old := catalogyaml.Value(&file, field); old != nil {
			if field != "name" && !strings.EqualFold(old.Value, n.Value) {
				return fmt.Errorf("conflicting output %s", field)
			}
			continue
		}
		if err := catalogyaml.Set(&file, field, n); err != nil {
			return err
		}
	}
	dst.Extra["file"] = file
	return nil
}
