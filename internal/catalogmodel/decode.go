package catalogmodel

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
)

// Decode reads exactly one game and an optional fingerprint document. Local
// validation cannot establish the presence of companions. Use ReadPlatform or
// Validate to check their ownership before presenting a complete inventory.
func Decode(folder string, game, fingerprints []byte) (*Card, error) {
	root, v, err := mapping(game)
	if err != nil {
		return nil, fmt.Errorf("game.yaml: %w", err)
	}
	if v == 0 {
		v = 1
	}
	var fp *yaml.Node
	if fingerprints != nil {
		var fv int
		fp, fv, err = mapping(fingerprints)
		if err != nil {
			return nil, fmt.Errorf("fingerprints.yaml: %w", err)
		}
		if fv != 0 && fv != v {
			return nil, fmt.Errorf("fingerprints.yaml schema %d conflicts with game schema %d", fv, v)
		}
	}
	c := &Card{Folder: folder, Version: v, gameBytes: bytes.Clone(game), fingerprintBytes: bytes.Clone(fingerprints)}
	switch v {
	case 1:
		if err := catalogschema.RequireV1Node(root); err != nil {
			return nil, fmt.Errorf("game.yaml: %w", err)
		}
		if fp != nil {
			if err := catalogschema.RequireV1Node(fp); err != nil {
				return nil, fmt.Errorf("fingerprints.yaml: %w", err)
			}
		}
		if err := projectLegacy(c, root, fp); err != nil {
			return nil, err
		}
	case 2:
		if err := decodeTyped(root, &c.Game, "game.yaml"); err != nil {
			return nil, err
		}
		if fp != nil {
			if err := decodeTyped(fp, &c.Fingerprints, "fingerprints.yaml"); err != nil {
				return nil, err
			}
		}
		if err := ValidateLocal(c); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported catalog schema %d", v)
	}
	return c, nil
}

func mapping(data []byte) (*yaml.Node, int, error) {
	doc, err := catalogyaml.Parse(data)
	if err != nil {
		return nil, 0, err
	}
	root := doc.Root()
	v, err := catalogschema.ExplicitNodeVersion(root)
	if err != nil {
		return nil, 0, err
	}
	if err = checkTree(root, 0); err != nil {
		return nil, 0, err
	}
	return root, v, nil
}

// Avoid yaml.v3's implicit string coercion, null-to-zero conversion and
// last-key-wins behavior. Extension values retain their original YAML type.
func checkTree(n *yaml.Node, depth int) error {
	if depth > 128 {
		return fmt.Errorf("YAML nesting exceeds 128 levels")
	}
	if n.Kind == yaml.AliasNode || n.Tag == "!!merge" {
		return fmt.Errorf("line %d: YAML aliases and merge keys are unsupported", n.Line)
	}
	if n.Kind == yaml.MappingNode {
		keys := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || strings.TrimSpace(k.Value) == "" || keys[k.Value] {
				return fmt.Errorf("line %d: empty, duplicate or complex mapping key", k.Line)
			}
			keys[k.Value] = true
		}
	}
	for _, child := range n.Content {
		if err := checkTree(child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func decodeTyped(n *yaml.Node, dest any, path string) error {
	if err := checkShape(n, reflect.TypeOf(dest).Elem(), path); err != nil {
		return err
	}
	if err := n.Decode(dest); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// The same yaml tags define decoding and the required structural fields.
// Unknown extension values are opaque. Legacy ownership fields are reserved.
func checkShape(n *yaml.Node, t reflect.Type, path string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	invalid := func(want string) error { return fmt.Errorf("%s (line %d): expected %s", path, n.Line, want) }
	switch t.Kind() {
	case reflect.Struct:
		if n.Kind != yaml.MappingNode {
			return invalid("mapping")
		}
		fields := map[string]reflect.Type{}
		required := map[string]bool{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, opt, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if name == "" || name == "-" {
				continue
			}
			fields[name] = f.Type
			if opt != "omitempty" {
				required[name] = true
			}
		}
		for i := 0; i < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Tag != "!!str" {
				return invalid("string field name")
			}
			if ft, ok := fields[k.Value]; ok {
				delete(required, k.Value)
				if err := checkShape(v, ft, path+"."+k.Value); err != nil {
					return err
				}
			} else if obsolete(t.Name(), k.Value) {
				return fmt.Errorf("%s: invalid legacy field %q", path, k.Value)
			}
		}
		for i := 0; i < t.NumField(); i++ {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ",")
			if required[name] {
				return fmt.Errorf("%s: missing %s", path, name)
			}
		}
	case reflect.Map:
		if n.Kind != yaml.MappingNode {
			return invalid("mapping")
		}
		if t == reflect.TypeFor[Extras]() {
			return nil
		}
		for i := 0; i < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Tag != "!!str" {
				return invalid("string key (quote numeric keys)")
			}
			if err := checkShape(v, t.Elem(), path+"."+k.Value); err != nil {
				return err
			}
		}
	case reflect.Slice:
		if n.Kind != yaml.SequenceNode {
			return invalid("sequence")
		}
		if t.Elem() == reflect.TypeFor[Target]() && len(n.Content) == 0 {
			return invalid("nonempty scope")
		}
		for i, item := range n.Content {
			if err := checkShape(item, t.Elem(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.String:
		if n.Kind != yaml.ScalarNode || n.Tag != "!!str" || strings.TrimSpace(n.Value) == "" {
			return invalid("nonempty string")
		}
	case reflect.Int:
		if n.Kind != yaml.ScalarNode || n.Tag != "!!int" {
			return invalid("integer")
		}
	case reflect.Bool:
		if n.Kind != yaml.ScalarNode || n.Tag != "!!bool" {
			return invalid("boolean")
		}
	}
	return nil
}

// Retired draft ownership fields must not slip into opaque evidence, where
// they would silently lose their meaning. Source IDs remain opaque metadata.
func obsolete(owner, field string) bool {
	// Reserve the link on owners, leaving provider evidence opaque.
	if field == "addon_for" {
		switch owner {
		case "Edition", "Release", "Entry", "Variant", "DiscSet", "Disc", "Fingerprint", "Fingerprints":
			return true
		}
	}
	switch owner {
	case "Game":
		return field == "entries" || field == "releases" || field == "disc_sets" || field == "default_release"
	case "Release", "Variant":
		return field == "rom" || field == "entry" || owner == "Variant" && (field == "mame" || field == "scummvm" || field == "other")
	case "Special":
		return field == "entry"
	case "Match":
		return field == "release" || field == "releases" || field == "variant" || field == "disc" || field == "edition" || field == "entry" || field == "entries"
	case "Target", "AddonFor":
		return true // No untyped fields on a comparable target key.
	case "Base", "Fingerprint":
		return field == "entry" || field == "entries" || field == "card" || field == "releases"
	case "Disc":
		return field == "preferred" || field == "entry"
	case "Fingerprints":
		return field == "roms"
	}
	return false
}

// OriginalDocuments returns detached source bytes, even for held v1 records.
// No migration is implied and comments and formatting are left intact.
func (c *Card) OriginalDocuments() ([]byte, []byte) {
	return bytes.Clone(c.gameBytes), bytes.Clone(c.fingerprintBytes)
}

// EncodeV2 serializes an in-memory v2 card for tests and future writers. It
// has no filesystem effects and refuses legacy projections and future schemas.
func EncodeV2(c *Card) ([]byte, []byte, error) {
	if c == nil || c.Version != 2 {
		return nil, nil, fmt.Errorf("encoding requires a native schema 2 card")
	}
	if err := ValidateLocal(c); err != nil {
		return nil, nil, err
	}
	game, err := yaml.Marshal(c.Game)
	if err != nil {
		return nil, nil, err
	}
	var fp []byte
	if c.fingerprintBytes != nil || c.Fingerprints.Items != nil || len(c.Fingerprints.Extra) > 0 || c.Fingerprints.SchemaVersion != 0 {
		fp, err = yaml.Marshal(c.Fingerprints)
		if err != nil {
			return nil, nil, err
		}
	}
	if _, err := Decode(c.Folder, game, fp); err != nil {
		return nil, nil, err
	}
	return game, fp, nil
}

// DecodeReview applies the same single-document, key and scalar checks to
// reviewed input as to the corresponding fields of a native card.
func DecodeReview(data []byte, dest any) error {
	root, _, err := mapping(data)
	if err != nil {
		return err
	}
	return decodeTyped(root, dest, "review")
}
