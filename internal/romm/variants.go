package romm

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"path"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogmodel"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/exporter"
)

// DerivativeIdentity retains modification identity outside original provider data.
type DerivativeIdentity struct {
	OriginalTitle   string                  `json:"original_title,omitempty"`
	OriginalEdition *OriginalEdition        `json:"original_edition,omitempty"`
	DiscVariants    []DerivativeDiscVariant `json:"disc_variants,omitempty"`
	Variant         string                  `json:"variant"`
	MetadataRelease string                  `json:"metadata_release"`
	MatchedBy       string                  `json:"matched_by"`
	Info            *exporter.VariantInfo   `json:"variant_info"`
}

// OriginalEdition describes the role of the adjacent metadata_release key.
type OriginalEdition struct {
	Scope     string   `json:"scope"`
	Mastering []string `json:"mastering,omitempty"`
}

type DerivativeDiscVariant struct {
	exporter.DiscVariant
	OriginalEdition *OriginalEdition `json:"original_edition,omitempty"`
}

func emptyProof(p VerificationProof) bool {
	return p.Size == 0 && p.SHA1 == "" && p.SHA256 == "" && p.MD5 == "" && p.CRC32 == "" && len(p.Components) == 0
}

func snapshotVariant(r exporter.Record, gameRaw, fpRaw []byte, p VerificationProof, native bool) (*DerivativeIdentity, error) {
	if r.Status != "matched" || r.Variant == "" || r.Release != "" {
		return nil, fmt.Errorf("invalid derivative identity")
	}
	g, err := catalogyaml.Parse(gameRaw)
	if err != nil {
		return nil, err
	}
	chain, base, byName, err := catalogmodel.SelectedVariants(g.Root(), r.Variant, native)
	if err != nil {
		return nil, err
	}
	metadataRelease := base
	if metadataRelease == "" {
		metadataRelease = catalogyaml.DefaultRelease(g.Root())
	}
	if r.MetadataRelease != metadataRelease {
		return nil, fmt.Errorf("variant metadata release differs from its base or game metadata selection")
	}
	v := byName[r.Variant]
	info := &exporter.VariantInfo{Title: v.Title, Kind: v.Kind, BasedOn: v.BasedOn, Chain: chain, Group: v.Group, Version: v.Version}
	for _, name := range chain {
		ancestor := byName[name]
		if len(info.Languages) == 0 {
			info.Languages = ancestor.Languages
		}
		if name != r.Variant {
			info.Ancestors = append(info.Ancestors, ancestor)
		}
	}
	if !reflect.DeepEqual(info, r.VariantInfo) {
		return nil, fmt.Errorf("variant credits/chain differ from source YAML")
	}
	f, err := catalogyaml.Parse(fpRaw)
	if err != nil {
		return nil, err
	}
	items := catalogyaml.Value(f.Root(), "items")
	if items == nil {
		items = catalogyaml.Value(f.Root(), "roms")
	}
	var expected []exporter.PayloadProof
	headerMatch := false
	err = catalogyaml.Sequence(items, func(item *yaml.Node) error {
		// projectOwner already validated and selected native fingerprints.
		// The legacy checker expects a scalar based_on and a shared namespace.
		variant := catalogyaml.Scalar(catalogyaml.Value(item, "variant"))
		if !native {
			if _, _, err := catalogyaml.FingerprintTarget(g.Root(), item); err != nil {
				return err
			}
		}
		if variant != r.Variant {
			return nil
		}
		file := catalogyaml.Value(item, "file")
		value := func(key string) string { return strings.ToLower(catalogyaml.Scalar(catalogyaml.Value(file, key))) }
		size := catalogyaml.Int64(catalogyaml.Value(file, "size"))
		if value("kind") == "chd-combined-sha1" {
			if r.Disc != nil && len(r.Disc.Files) == 1 {
				h, e := hex.DecodeString(r.Disc.Files[0].Header)
				if e == nil && len(h) == 124 && value("sha1") == hex.EncodeToString(h[84:104]) && (size == 0 || size == int64(binary.BigEndian.Uint64(h[32:40]))) {
					headerMatch = true
				}
			}
			return nil
		}
		expected = append(expected, exporter.PayloadProof{Size: size, SHA1: value("sha1"), SHA256: value("sha256"), MD5: value("md5"), CRC32: value("crc32")})
		return nil
	})
	if err != nil {
		return nil, err
	}
	switch r.MatchedBy {
	case "hash":
		if r.Catalog != nil || r.Disc != nil || r.Payload == nil || r.Size != p.Size || r.SHA1 != p.SHA1 || len(p.SHA1) != 40 || len(p.SHA256) != 64 || len(p.MD5) != 32 || len(p.CRC32) != 8 ||
			r.Payload.Size != p.Size || r.Payload.SHA1 != p.SHA1 || r.Payload.SHA256 != p.SHA256 || r.Payload.MD5 != p.MD5 || r.Payload.CRC32 != p.CRC32 || !exporter.ExactPayloadSet(*r.Payload, expected) {
			return nil, fmt.Errorf("modified payload differs from variant fingerprints")
		}
	case "catalog-name":
		if !emptyProof(p) || r.Disc != nil || r.Payload != nil || r.SHA1 != "" || !exporter.ValidCatalogObservation(r.ROM, r.Size, r.Catalog) {
			return nil, fmt.Errorf("invalid variant name/stat observation")
		}
	case "variant-chd-header":
		if !emptyProof(p) || r.Catalog != nil || r.Payload != nil || r.SHA1 != "" || !exporter.ValidDiscObservation(r.ROM, r.Size, r.Disc) || !headerMatch {
			return nil, fmt.Errorf("variant CHD header differs from its declared representation")
		}
	default:
		return nil, fmt.Errorf("unsupported derivative proof %q", r.MatchedBy)
	}
	identity := &DerivativeIdentity{Variant: r.Variant, MetadataRelease: metadataRelease, MatchedBy: r.MatchedBy, Info: info}
	if translationIdentity(info) {
		title, mastering := exporter.OriginalGameDisplay(g.Root(), metadataRelease)
		identity.OriginalTitle = title
		switch {
		case base != "":
			identity.OriginalEdition = &OriginalEdition{Scope: "declared-base", Mastering: mastering}
		case metadataRelease != "":
			identity.OriginalEdition = &OriginalEdition{Scope: "metadata-default"}
		}
	}
	return identity, nil
}

func snapshotVariantCHDGroup(r exporter.Record, gameRaw, fpRaw []byte, p VerificationProof, native bool) (*DerivativeIdentity, error) {
	if r.Status != "matched" || r.MatchedBy != "variant-chd-header" || r.Release != "" || r.Payload != nil || r.Catalog != nil || r.SHA1 != "" || len(r.Playlist) > 0 || !emptyProof(p) || !exporter.ValidDiscObservation(r.ROM, r.Size, r.Disc) || !r.Disc.Directory || len(r.DiscVariants) != len(r.Disc.Files) {
		return nil, fmt.Errorf("invalid derivative CHD group")
	}
	var first *DerivativeIdentity
	members := make([]DerivativeDiscVariant, 0, len(r.DiscVariants))
	for i, member := range r.DiscVariants {
		file := r.Disc.Files[i]
		if member.Name != file.Name {
			return nil, fmt.Errorf("derivative member differs from observed disc")
		}
		child := exporter.Record{Status: "matched", MatchedBy: "variant-chd-header", ROM: path.Join(r.ROM, file.Name), Size: file.Size, Game: r.Game, Variant: member.Variant, MetadataRelease: member.MetadataRelease, VariantInfo: member.Info, Disc: &exporter.DiscObservation{Kind: r.Disc.Kind, Files: []exporter.DiscFile{file}}}
		// Each member can have a distinct chain and fingerprint. The
		// first member's projected document cannot validate another one.
		game, fp := gameRaw, fpRaw
		if native {
			child.Edition = r.Edition
			var err error
			game, fp, err = projectOwner(child, gameRaw, fpRaw, VerificationProof{})
			if err != nil {
				return nil, fmt.Errorf("derivative disc %s: %w", file.Name, err)
			}
		}
		identity, err := snapshotVariant(child, game, fp, VerificationProof{}, native)
		if err != nil {
			return nil, fmt.Errorf("derivative disc %s: %w", file.Name, err)
		}
		if first == nil {
			first = identity
		}
		members = append(members, DerivativeDiscVariant{DiscVariant: member, OriginalEdition: identity.OriginalEdition})
	}
	if first == nil || r.Variant != first.Variant || r.MetadataRelease != first.MetadataRelease || !reflect.DeepEqual(r.VariantInfo, first.Info) {
		return nil, fmt.Errorf("CHD group metadata differs from its first member")
	}
	first.DiscVariants = members
	return first, nil
}

func translationIdentity(info *exporter.VariantInfo) bool {
	if info == nil {
		return false
	}
	if strings.EqualFold(info.Kind, "translation") {
		return true
	}
	for _, ancestor := range info.Ancestors {
		if strings.EqualFold(ancestor.Kind, "translation") {
			return true
		}
	}
	return false
}
