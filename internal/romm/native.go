package romm

import (
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/exporter"
)

// Keep the shared provider adapter unaware of the storage schema. Only a
// qualified owner may supply verification facts. The original SHA-bound snapshot
// remains intact for clients and for change detection.
func projectOwner(r exporter.Record, game, fps []byte, p VerificationProof) ([]byte, []byte, error) {
	version, err := catalogschema.Version(game)
	if err != nil {
		return nil, nil, err
	}
	if version == 1 {
		if r.Edition != "" {
			return nil, nil, fmt.Errorf("edition on an unqualified card")
		}
		return game, fps, nil
	}
	if len(fps) == 0 {
		fps = nil
	}
	c, err := cm.Decode(filepath.Base(r.Game), game, fps)
	if err != nil {
		return nil, nil, err
	}
	if c.Game.AddonFor != nil {
		return nil, nil, fmt.Errorf("add-on cards are inventory only")
	}
	node, err := cm.Projection(c, r.Edition, r.Variant)
	if err != nil {
		return nil, nil, err
	}
	if r.Variant == "" {
		ed := c.Game.Editions[r.Edition]
		key := r.Release
		if key == "" {
			key = r.MetadataRelease
		}
		if ed == nil || ed.Releases[key] == nil || r.Release != "" && r.MetadataRelease != "" && r.Release != r.MetadataRelease {
			return nil, nil, fmt.Errorf("missing qualified release")
		}
		if r.MatchedBy != "hash" && (r.MatchedBy != "game-name" || ed.Releases[key].DiscSet == nil || r.Release != "" || r.Catalog == nil && r.Disc == nil) {
			return nil, nil, fmt.Errorf("unverified native binding")
		}
	} else if r.MatchedBy != "hash" && r.MatchedBy != "variant-chd-header" {
		return nil, nil, fmt.Errorf("unverified native variant")
	}
	var items []cm.Fingerprint
	verified := false
	for _, f := range c.Fingerprints.Items {
		if f.FilenameHint() || f.Disc != "" || f.Variant != r.Variant || r.Variant == "" && (f.Edition != r.Edition || f.Release != r.Release) {
			continue
		}
		f.Edition = ""
		items = append(items, f)
		file := f.Extra["file"]
		h := func(k string) string { return strings.ToLower(catalogyaml.Scalar(catalogyaml.Value(&file, k))) }
		if h("kind") != "" {
			continue
		}
		expected := exporter.PayloadProof{Size: catalogyaml.Int64(catalogyaml.Value(&file, "size")), SHA1: h("sha1"), SHA256: h("sha256"), MD5: h("md5"), CRC32: h("crc32")}
		actual := exporter.PayloadProof{Size: p.Size, SHA1: p.SHA1, SHA256: p.SHA256, MD5: p.MD5, CRC32: p.CRC32}
		if exporter.ExactPayloadSet(actual, []exporter.PayloadProof{expected}) {
			verified = true
		}
	}
	// Compound and derivative evidence is checked as a complete set below.
	if r.MatchedBy == "hash" && r.Variant == "" && (r.Payload == nil || len(r.Payload.Components) == 0) && !verified {
		return nil, nil, fmt.Errorf("fingerprints do not verify selected edition and release")
	}
	game, err = yaml.Marshal(node)
	if err != nil {
		return nil, nil, err
	}
	fps, err = yaml.Marshal(cm.Fingerprints{Items: items})
	return game, fps, err
}
