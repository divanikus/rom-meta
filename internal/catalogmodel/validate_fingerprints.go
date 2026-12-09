package catalogmodel

import (
	"encoding/hex"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogyaml"
)

// Fingerprints belong to one direct payload or one disc. Set membership
// can change independently and the same disc can serve multiple releases.
func (g *graph) fingerprintOwner(c *Card, f Fingerprint) (key string, derivative, known bool, err error) {
	if err := checkTarget(&c.Game, f.Edition, f.Release, f.Disc, f.Variant); err != nil {
		return "", false, false, err
	}
	if f.Inventory != "" {
		return "", false, false, fmt.Errorf("inventory targets are reserved for v1")
	}
	switch {
	case f.Disc != "":
		owner, ok := g.owners[c.Game.Discs[f.Disc]]
		return "disc:" + f.Disc, owner != "", ok, nil
	case f.Variant != "":
		if c.Game.Variants[f.Variant].DiscSet == nil {
			return "variant:" + f.Variant, true, true, nil
		}
	case f.Release != "":
		if c.Game.Editions[f.Edition].Releases[f.Release].DiscSet == nil {
			return "release:" + f.Edition + "\x00" + f.Release, false, true, nil
		}
	}
	return "", false, false, fmt.Errorf("expected edition with direct release, disc or direct variant")
}

// FilenameHint reports a name with optional size and no declared digest.
// Consumers must keep these rows out of verified payload and collision indexes.
func (f Fingerprint) FilenameHint() bool {
	file := f.Extra["file"]
	hint, err := filenameHint(&file)
	return err == nil && hint
}

// Presence matters. A null or malformed checksum must never be interpreted
// as a missing checksum, even when the same row also supplies a usable name.
func filenameHint(file *yaml.Node) (bool, error) {
	if file.Kind != yaml.MappingNode {
		return false, fmt.Errorf("expected a file mapping")
	}
	if kind := catalogyaml.Value(file, "kind"); kind != nil {
		if kind.Kind != yaml.ScalarNode || kind.Tag != "!!str" || !localKey(kind.Value) {
			return false, fmt.Errorf("invalid file kind")
		}
		// Typed representations (including CHD) keep their own requirements.
		return false, nil
	}
	hasDigest := false
	for _, alg := range []struct {
		key   string
		bytes int
	}{{"sha1", 20}, {"sha256", 32}, {"md5", 16}, {"crc32", 4}} {
		if n := catalogyaml.Value(file, alg.key); n != nil {
			if !validDigest(n, alg.bytes) {
				return false, fmt.Errorf("invalid file %s", alg.key)
			}
			hasDigest = true
		}
	}
	if hasDigest {
		return false, nil
	}
	name := catalogyaml.Value(file, "name")
	if name == nil || name.Kind != yaml.ScalarNode || name.Tag != "!!str" ||
		!localKey(name.Value) || name.Value == "." || name.Value == ".." || strings.ContainsAny(name.Value, "/\\:") {
		return false, fmt.Errorf("expected a filename without a path or a file digest")
	}
	if n := catalogyaml.Value(file, "size"); n != nil {
		var size int64
		if n.Tag != "!!int" || n.Decode(&size) != nil || size <= 0 {
			return false, fmt.Errorf("filename hint requires a positive size when supplied")
		}
	}
	return true, nil
}

func validDigest(n *yaml.Node, length int) bool {
	text := catalogyaml.Scalar(n)
	if len(text) != length*2 {
		return false
	}
	_, err := hex.DecodeString(text)
	return err == nil
}

func (g *graph) checkFingerprints(c *Card) error {
	fp := &c.Fingerprints
	if fp.SchemaVersion != 0 && fp.SchemaVersion != 2 {
		return fmt.Errorf("unexpected fingerprint schema version %d", fp.SchemaVersion)
	}
	ids := map[string]bool{}
	owners := map[fingerprintIdentity]fingerprintOwner{}
	for i, f := range fp.Items {
		key, derivative, known, err := g.fingerprintOwner(c, f)
		if err != nil {
			return fmt.Errorf("fingerprint %d: %w", i, err)
		}
		if f.ID != "" {
			if !localKey(f.ID) || ids[f.ID] {
				return fmt.Errorf("invalid or duplicate fingerprint ID %q", f.ID)
			}
			ids[f.ID] = true
		}
		file := f.Extra["file"]
		hint, err := filenameHint(&file)
		if err != nil {
			return fmt.Errorf("fingerprint %d: %w", i, err)
		}
		if hint {
			continue
		}
		kind := catalogyaml.Scalar(catalogyaml.Value(&file, "kind"))
		if derivative || kind == "chd-combined-sha1" {
			// An otherwise unclaimed local disc may belong to a companion
			// set. Full platform validation must prove its actual owner.
			allowCHD := derivative || !g.full && !known || f.Disc != "" && g.headerMembers[c.Game.Discs[f.Disc]]
			if err := validateTypedHash(&file, allowCHD); err != nil {
				return fmt.Errorf("fingerprint %d: %w", i, err)
			}
		}
		if err := claimFingerprint(owners, &file, key, derivative); err != nil {
			return fmt.Errorf("fingerprint %d: %w", i, err)
		}
	}
	return nil
}

type fingerprintIdentity struct {
	kind, algorithm, digest string
	size                    int64
}

type fingerprintOwner struct {
	entry   string
	variant bool
}

// Use the same collision rule for both readers. A shared original is
// possible, but a derivative cannot verify a different target.
func claimFingerprint(owners map[fingerprintIdentity]fingerprintOwner, file *yaml.Node, entry string, variant bool) error {
	field := func(name string) string { return catalogyaml.Scalar(catalogyaml.Value(file, name)) }
	size := catalogyaml.Int64(catalogyaml.Value(file, "size"))
	kind := field("kind")
	for _, algorithm := range []string{"sha1", "sha256"} {
		hash := strings.ToLower(field(algorithm))
		if hash == "" {
			continue
		}
		k := fingerprintIdentity{kind, algorithm, hash, size}
		if prior, ok := owners[k]; ok && prior.entry != entry && (variant || prior.variant) {
			return fmt.Errorf("same fingerprint identifies conflicting variant and payload targets")
		}
		owners[k] = fingerprintOwner{entry, variant}
	}
	return nil
}

func validateTypedHash(file *yaml.Node, allowCHD bool) error {
	value := func(name string) string { return catalogyaml.Scalar(catalogyaml.Value(file, name)) }
	sha1 := catalogyaml.Value(file, "sha1")
	sha256 := catalogyaml.Value(file, "sha256")
	var size int64
	n := catalogyaml.Value(file, "size")
	if n != nil && (n.Tag != "!!int" || n.Decode(&size) != nil || size < 0) {
		return fmt.Errorf("invalid fingerprint size")
	}
	switch value("kind") {
	case "chd-combined-sha1":
		if !allowCHD || !validDigest(sha1, 20) || strings.Trim(value("sha1"), "0") == "" || catalogyaml.Value(file, "md5") != nil || sha256 != nil || catalogyaml.Value(file, "crc32") != nil {
			return fmt.Errorf("CHD combined identity requires a separate SHA1 for a variant or a disc in a single-slot or optional set")
		}
	case "":
		if size <= 0 || sha1 == nil && sha256 == nil {
			return fmt.Errorf("variant fingerprint requires size and a strong payload hash")
		}
	default:
		return fmt.Errorf("unknown variant fingerprint kind")
	}
	return nil
}
