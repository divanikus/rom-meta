package exporter

import "path/filepath"

// Compare a standalone observation with set membership only at the top
// level. Playlist members are evidence for their group, never separate launches.
func (r *ExportResolver) resolve(input ExportInput, profile Profile) (Record, error) {
	rec, err := r.resolveInput(input, profile)
	if err != nil || rec.Status == "unsupported" || len(rec.HashRequired) != 0 || (input.Kind != "payload" && input.Kind != "disc") {
		return rec, err
	}
	return compareSingleDisc(r.Root, r.index, rec, profile, r.System)
}

// Keep the direct result intact unless the set matcher handles the input.
// In particular an ambiguous result must not inherit a direct owner's artwork.
func compareSingleDisc(root string, idx *catalogIndex, direct Record, profile Profile, system string) (Record, error) {
	if idx == nil || idx.native == nil || len(idx.native.singleSets) == 0 {
		return direct, nil
	}
	d := discEvidence{name: filepath.Base(direct.ROM), size: direct.Size, payload: direct.Payload}
	if direct.Member != "" {
		d.name = filepath.Base(direct.Member)
	}
	if direct.Disc != nil && len(direct.Disc.Files) == 1 {
		d.header = direct.Disc.Files[0].Header
	}
	strong := direct.MatchedBy == "hash" || direct.MatchedBy == "variant-chd-header" || direct.Status == "ambiguous"
	rec := exportRecord(ExportInput{ROM: direct.ROM, Representation: direct.Representation})
	rec.Payload, rec.Disc = direct.Payload, direct.Disc
	rec.Size, rec.Member, rec.SHA1 = direct.Size, direct.Member, direct.SHA1
	handled, err := selectNativeSingleton(root, idx, &rec, d, profile, system, strong)
	if !handled || err != nil {
		return direct, err
	}
	if rec.Disc != nil {
		rec.Warnings = append(rec.Warnings, "CHD header evidence does not verify decompressed tracks or image integrity")
	}
	return rec, nil
}

// The lookup/consumer contract has no release-level proof for physical discs.
// Retain the selected metadata basis without claiming a direct release hash.
func discMetadataBinding(rec Record) Record {
	if rec.Status == "matched" && rec.DiscCoverage != nil && rec.Variant == "" {
		rec.Release = ""
		rec.MatchedBy = "game-name"
		rec.Reason = "required disc set members identified for metadata only; no release payload proof"
	}
	return rec
}
