package romm

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/exporter"
)

// Name/stat observations can select metadata, never a payload verification.
// Recheck the qualified key (or exact MAME authority) against the source card.
func nativeMetadataBinding(r exporter.Record, key string, release *cm.Release, fps []cm.Fingerprint) bool {
	if r.Payload != nil || r.SHA1 != "" || (r.Catalog == nil) == (r.Disc == nil) {
		return false
	}
	if release.DiscSet != nil {
		return r.MatchedBy == "game-name" && r.Release == ""
	}
	name := filepath.Base(r.ROM)
	if r.Catalog == nil || !r.Catalog.Directory {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	if r.Catalog != nil {
		if r.MatchedBy != "catalog-name" || r.Release != key {
			return false
		}
		if release.MAME != nil || r.ArcadeSnapshot != "" || release.Authority["source"].Value == "mame" {
			return release.MAME != nil && r.ArcadeSnapshot != "" && release.Authority["source"].Value == "mame" &&
				release.Authority["entry_name"].Value == name && release.MAME.Extra["snapshot"].Value == r.ArcadeSnapshot
		}
		return strings.EqualFold(name, key)
	}
	if r.MatchedBy != "game-name" || r.Release != "" || r.Disc.Directory || len(r.Disc.Files) != 1 {
		return false
	}
	if strings.EqualFold(name, key) {
		return true
	}
	// A renamed PSP image may instead have a matching declared UMD raw stream.
	header, err := hex.DecodeString(r.Disc.Files[0].Header)
	if err != nil || len(header) != 124 || binary.BigEndian.Uint32(header[60:64]) != 2048 || release.Authority["source"].Value != "redump" {
		return false
	}
	for _, f := range fps {
		if f.Edition != r.Edition || f.Release != key || f.Variant != "" || f.Disc != "" || f.FilenameHint() {
			continue
		}
		file := f.Extra["file"]
		if catalogyaml.Scalar(catalogyaml.Value(&file, "kind")) == "" &&
			int64(binary.BigEndian.Uint64(header[32:40])) == catalogyaml.Int64(catalogyaml.Value(&file, "size")) &&
			strings.EqualFold(hex.EncodeToString(header[64:84]), catalogyaml.Scalar(catalogyaml.Value(&file, "sha1"))) {
			return true
		}
	}
	return false
}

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
		if r.MatchedBy != "hash" && !nativeMetadataBinding(r, key, ed.Releases[key], c.Fingerprints.Items) {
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
