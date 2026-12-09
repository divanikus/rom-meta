// Package catalogschema negotiates the version of portable catalog documents.
// Storage markers, provider configuration and runtime files use other schemas.
package catalogschema

import (
	"errors"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogyaml"
)

// AddonVersion makes old readers reject an add-on before they can treat its
// images as ordinary games. Only game.yaml changes its wire discriminator.
// The card still uses the native schema 2 model and fingerprint register.
const AddonVersion = 3

type documentMode int

const (
	portableDocument documentMode = iota
	legacyWriter
	platformHeader
)

// Version returns the reader family, with 1 for an unversioned legacy card.
func Version(data []byte) (int, error) {
	version, err := ExplicitVersion(data)
	if err == nil && version == 0 {
		version = 1
	}
	return version, err
}

// ExplicitVersion returns zero for an omitted version. A companion document
// can inherit the schema of its game only in that case.
func ExplicitVersion(data []byte) (int, error) {
	return parse(data, portableDocument)
}

// HeaderVersion rejects a card-only discriminator in a platform header.
func HeaderVersion(data []byte) (int, error) {
	version, err := parse(data, platformHeader)
	if err == nil && version == 0 {
		version = 1
	}
	return version, err
}

func parse(data []byte, mode documentMode) (int, error) {
	doc, err := catalogyaml.Parse(data)
	if errors.Is(err, io.EOF) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("cannot determine schema_version: %w", err)
	}
	return nodeVersion(doc.Root(), mode)
}

// ExplicitNodeVersion negotiates an already parsed document's mapping root.
// A result of zero means the schema_version field was omitted.
func ExplicitNodeVersion(root *yaml.Node) (int, error) {
	return nodeVersion(root, portableDocument)
}

func nodeVersion(root *yaml.Node, mode documentMode) (int, error) {
	if root == nil || root.Kind != yaml.MappingNode || len(root.Content)%2 != 0 {
		return 0, fmt.Errorf("schema_version requires a document mapping")
	}
	version := 0
	addon := false
	for i := 0; i < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.ShortTag() == "!!merge" {
			return 0, fmt.Errorf("schema_version requires explicit top-level keys")
		}
		if k.Value == "addon_for" {
			if addon || mode != portableDocument || k.ShortTag() != "!!str" || v.Kind != yaml.MappingNode {
				return 0, fmt.Errorf("addon_for requires one mapping on an add-on game with schema_version 3")
			}
			addon = true
		}
		if mode == legacyWriter {
			switch k.Value {
			case "editions", "default_edition", "discs", "entries":
				return 0, fmt.Errorf("field %q requires schema_version 2 and a compatible writer", k.Value)
			case "items", "roms":
				if err := checkV1Owners(v); err != nil {
					return 0, err
				}
			}
		}
		if k.Value != "schema_version" {
			continue
		}
		if version != 0 {
			return 0, fmt.Errorf("duplicate schema_version")
		}
		if k.ShortTag() != "!!str" || v.Kind != yaml.ScalarNode || v.ShortTag() != "!!int" {
			return 0, fmt.Errorf("unsupported schema_version at line %d (expected integer)", v.Line)
		}
		switch v.Value {
		case "1":
			version = 1
		case "2":
			version = 2
		case "3":
			version = AddonVersion
		default:
			return 0, fmt.Errorf("unsupported schema_version at line %d", v.Line)
		}
	}
	if addon || version == AddonVersion {
		if !addon || version != AddonVersion || catalogyaml.Value(root, "editions") == nil || catalogyaml.Value(root, "title") == nil {
			return 0, fmt.Errorf("schema_version 3 requires an add-on game with addon_for, title and editions")
		}
		return 2, nil
	}
	if mode == legacyWriter && version == 2 {
		return 0, fmt.Errorf("schema_version %d is read-only for this v1 writer", version)
	}
	return version, nil
}

// A v2 release row still carries a valid v1 release key. Reject the extra
// ownership scope before a v1 writer can silently bind it to a different edition.
// Source evidence below each row remains opaque.
func checkV1Owners(items *yaml.Node) error {
	if items.Kind == yaml.AliasNode {
		return fmt.Errorf("schema_version requires explicit fingerprint rows")
	}
	if items.Kind != yaml.SequenceNode {
		return nil
	}
	for i, item := range items.Content {
		if item.Kind == yaml.AliasNode {
			return fmt.Errorf("schema_version requires explicit ownership for fingerprint %d", i)
		}
		if item.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j < len(item.Content); j += 2 {
			field := item.Content[j]
			if field.Kind != yaml.ScalarNode || field.ShortTag() == "!!merge" {
				return fmt.Errorf("schema_version requires explicit ownership for fingerprint %d", i)
			}
			switch field.Value {
			case "edition", "disc", "entry":
				return fmt.Errorf("fingerprint %d field %q requires schema_version 2 and a compatible writer", i, field.Value)
			}
		}
	}
	return nil
}

// RequireV1Node checks a parsed game or fingerprint root before projecting
// unversioned documents into the legacy model.
func RequireV1Node(root *yaml.Node) error {
	_, err := nodeVersion(root, legacyWriter)
	return err
}

// RequireV1 protects writes through an adapter that only understands v1.
func RequireV1(data []byte) error {
	_, err := parse(data, legacyWriter)
	return err
}
