package exporter

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const singleDiscCard = `schema_version: 2
title: Orbit
editions:
  base:
    releases:
      pair:
        disc_set:
          discs:
            - {number: 1, disc: game}
            - {number: 2, disc: video, optional: true, role: preview}
discs: {game: {}, video: {}}
`

func TestOptionalDiscDirectCollision(t *testing.T) {
	for _, mode := range []string{"exact", "competing release", "shared core", "name only", "wrong hash"} {
		t.Run(mode, func(t *testing.T) {
			o, _, _ := fixture(t)
			o.Platform = "psx"
			data := []byte("synthetic disc")
			path := addPlatform(t, o, "psx", "Demo", data, "Core.iso")
			doc := singleDiscCard
			proof := fmt.Sprintf("name: Core.iso, size: %d, sha1: '%x'", len(data), sha1.Sum(data))
			var more string
			switch mode {
			case "competing release":
				doc = strings.Replace(doc, "      pair:", "      single: {}\n      pair:", 1)
				more = "  - {edition: base, release: single, file: {" + proof + "}}\n"
			case "shared core":
				doc = strings.Replace(doc, "      pair:", "      second:\n        disc_set:\n          discs: [{number: 1, disc: game}, {number: 2, disc: video, optional: true}]\n      pair:", 1)
			case "name only":
				proof = "name: Core.iso"
			case "wrong hash":
				proof = strings.Replace(proof, fmt.Sprintf("%x", sha1.Sum(data)), strings.Repeat("1", 40), 1)
			}
			put(t, filepath.Join(path, "game.yaml"), []byte(doc))
			put(t, filepath.Join(path, "fingerprints.yaml"), []byte("schema_version: 2\nitems:\n  - {disc: game, file: {"+proof+"}}\n"+more))
			put(t, filepath.Join(o.ROMRoot, "Core.iso"), data)
			for range 2 {
				plan, err := Build(o)
				if err != nil {
					t.Fatal(err)
				}
				if len(plan.Records) != 1 {
					t.Fatal(plan.Records)
				}
				r := plan.Records[0]
				if mode == "exact" {
					if r.MatchedBy != "disc-hash" || r.Release != "pair" || plan.HashMatches != 1 || r.DiscCoverage == nil || len(r.DiscCoverage.Missing) != 1 || r.DiscCoverage.Missing[0].Role != "preview" || !strings.Contains(strings.Join(r.Warnings, " "), "Missing optional disc 2 (preview)") || r.LaunchFile != "" || len(r.Playlist) > 0 {
						t.Fatalf("core: %+v", r)
					}
				} else if len(gamelistRecords(plan).Games) != 0 || r.Status == "matched" || r.Game != "" || r.Release != "" || len(r.Media) > 0 || (mode == "competing release" || mode == "shared core") && r.Status != "ambiguous" {
					t.Fatalf("unsafe binding: %+v", r)
				}
			}
		})
	}
}

func TestOptionalDiscLookupKeepsMetadataScope(t *testing.T) {
	o, _, _ := fixture(t)
	card := addPlatform(t, o, "3do", "Orbit", []byte("placeholder"), "Orbit.bin")
	put(t, filepath.Join(card, "game.yaml"), []byte(singleDiscCard))
	fps := "schema_version: 2\nitems:\n"
	for i, key := range []string{"game", "video"} {
		data := syntheticCHD()
		data[84] = byte(i + 1)
		name := fmt.Sprintf("Orbit (Disc %d).chd", i+1)
		fps += fmt.Sprintf("  - {disc: %s, file: {name: '%s', kind: chd-combined-sha1, sha1: '%x'}}\n", key, name, data[84:104])
		put(t, filepath.Join(o.ROMRoot, key+".chd"), data)
		put(t, filepath.Join(o.ROMRoot, "Both", name), data)
	}
	put(t, filepath.Join(card, "fingerprints.yaml"), []byte(fps))
	c, err := NewLookupCatalog(o.DataRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	resolver, err := c.Open("3DO Interactive Multiplayer")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"game.chd", "video.chd", "Both"} {
		obs, err := ObserveInput(o.ROMRoot, "3do", name)
		if err != nil {
			t.Fatal(err)
		}
		for _, allow := range []bool{false, true} {
			p, err := resolver.ResolveBindings([]ObservedInput{obs}, allow)
			if err != nil {
				t.Fatal(err)
			}
			r := p.Records[0]
			if !allow || name == "video.chd" {
				if r.Status == "matched" || r.Game != "" || len(r.Media) > 0 || allow && r.DiscCoverage == nil {
					t.Fatalf("unexpected binding: %+v", r)
				}
				continue
			}
			if r.Status != "matched" || r.MatchedBy != "game-name" || r.Release != "" || r.MetadataRelease != "pair" || r.DiscCoverage == nil || r.Payload != nil || (name == "Both") != (len(r.DiscCoverage.Missing) == 0) {
				t.Fatalf("wrong scope: %+v", r)
			}
		}
	}
}

func TestOptionalDiscLaunchProjection(t *testing.T) {
	o, _, _ := fixture(t)
	o.Platform = "psx"
	path := addPlatform(t, o, "psx", "Demo", []byte("demo"), "Demo.iso")
	put(t, filepath.Join(path, "game.yaml"), []byte(singleDiscCard))
	fps := "schema_version: 2\nitems:\n"
	for _, key := range []string{"game", "video"} {
		data := []byte(key)
		fps += fmt.Sprintf("  - {disc: %s, file: {name: %s.iso, size: %d, sha1: '%x'}}\n", key, key, len(data), sha1.Sum(data))
		put(t, filepath.Join(o.ROMRoot, key+".iso"), data)
	}
	put(t, filepath.Join(path, "fingerprints.yaml"), []byte(fps))
	plan, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Records) != 2 || plan.Matched != 1 || plan.Ambiguous != 1 {
		t.Fatal(plan.Records)
	}
	if list := gamelistRecords(plan); len(list.Games) != 1 || list.Games[0].Path != "./game.iso" {
		t.Fatal(list)
	}
	lb, err := buildLaunchBoxProjection(plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(lb.Groups) != 1 || len(lb.Groups[0].Versions) != 1 {
		t.Fatal(lb)
	}
	v := lb.Groups[0].Versions[0]
	if v.GeneratedPlaylist || filepath.Base(v.Path) != "game.iso" {
		t.Fatal(v)
	}
}
