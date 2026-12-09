package exportclient

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogapi"
	"rommeta/internal/exporter"
	"rommeta/internal/romm"
)

func TestRemoteOptionalDiscParity(t *testing.T) {
	for _, tc := range []struct {
		name, proof string
		members     []string
	}{
		{"required ISO alone", "disc-hash", []string{"main.iso"}},
		{"required CHD alone", "disc-chd-header", []string{"main.chd"}},
		{"CHD container hash retry", "disc-hash", []string{"main.chd"}},
		{"bonus alone", "", []string{"bonus.iso"}},
		{"complete playlist", "playlist-hash", []string{"main.iso", "bonus.iso"}},
		{"missing middle bonus", "playlist-hash", []string{"main.iso", "ending.iso"}},
		{"mixed playlist without bonus", "playlist-chd-header", []string{"main.chd", "ending.iso"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, roms := t.TempDir(), t.TempDir()
			platform(t, root, "psx")
			dir := filepath.Join(root, "platforms", "psx", "Orbit")
			files := map[string][]byte{
				"main.iso":   []byte("main image"),
				"main.chd":   exportCHDBytes(),
				"bonus.iso":  []byte("video disc"),
				"ending.iso": []byte("ending image"),
			}
			game := `schema_version: 2
title: Orbit
sources:
  igdb:
    matches:
      - {targets: [{edition: base, release: boxed}], igdb_id: 42}
editions:
  base:
    releases:
      boxed:
        disc_set:
          discs:
            - {number: 1, disc: main}
            - {number: 2, disc: bonus, optional: true, role: video}
`
			keys := []string{"main", "bonus"}
			if tc.members[len(tc.members)-1] == "ending.iso" {
				game += "            - {number: 3, disc: ending}\n"
				keys = append(keys, "ending")
			}
			game += "discs:\n"
			fp := "schema_version: 2\nitems:\n"
			if tc.members[0] == "main.chd" {
				data := files["main.chd"]
				if tc.proof == "disc-hash" {
					fp += fmt.Sprintf("  - disc: main\n    file: {name: main.chd, size: %d, sha1: '%x'}\n", len(data), sha1.Sum(data))
				} else {
					fp += fmt.Sprintf("  - disc: main\n    file: {name: main.chd, kind: chd-combined-sha1, sha1: '%x'}\n", data[84:104])
				}
			}
			for _, key := range keys {
				game += "  " + key + ": {}\n"
				data := files[key+".iso"]
				fp += fmt.Sprintf("  - disc: %s\n    file: {name: %s.iso, size: %d, sha1: '%x'}\n", key, key, len(data), sha1.Sum(data))
			}
			put(t, filepath.Join(dir, "game.yaml"), []byte(game))
			put(t, filepath.Join(dir, "fingerprints.yaml"), []byte(fp))
			launch := tc.members[0]
			location := roms
			if len(tc.members) > 1 {
				launch = "Orbit.m3u"
				location = filepath.Join(roms, launch)
				put(t, filepath.Join(location, launch), []byte(strings.Join(tc.members, "\n")+"\n"))
			}
			for _, name := range tc.members {
				put(t, filepath.Join(location, name), files[name])
			}
			srv := server(t, root, nil)
			assertLocalParity(t, root, roms, "psx", srv.URL)
			plan, err := exporter.Build(exporter.Options{DataRoot: root, ROMRoot: roms, Platform: "psx", Out: filepath.Join(t.TempDir(), "check")})
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Records) != 1 {
				t.Fatal(plan.Records)
			}
			r := plan.Records[0]
			coverage := r.DiscCoverage
			if coverage == nil || len(coverage.Present) != len(tc.members) || len(coverage.Missing) != len(keys)-len(tc.members) {
				t.Fatalf("unexpected coverage: %+v", coverage)
			}
			xml, err := exporter.RenderGamelist(plan)
			if err != nil {
				t.Fatal(err)
			}
			if tc.proof == "" {
				if bytes.Contains(xml, []byte("<game>")) {
					t.Fatalf("bonus exported as a game: %s", xml)
				}
				if !coverage.Present[0].Optional || coverage.Missing[0].Optional || coverage.Missing[0].Number != 1 {
					t.Fatalf("bonus marked as required: %+v", coverage)
				}
				if r.Status == "matched" || r.Release != "" || r.MetadataRelease != "" || len(r.Media) != 0 {
					t.Fatalf("bonus acquired a game binding: %+v", r)
				}
				return
			}
			if bytes.Count(xml, []byte("<game>")) != 1 || !bytes.Contains(xml, []byte("<path>./"+launch+"</path>")) {
				t.Fatalf("wrong launch: %s", xml)
			}
			if tc.proof == "playlist-chd-header" && (len(r.Playlist) != 2 || r.Playlist[0].MatchedBy != "disc-chd-header" || r.Playlist[0].SHA1 != "" || r.Playlist[1].MatchedBy != "hash") {
				t.Fatalf("wrong mixed playlist evidence: %+v", r.Playlist)
			}
			if r.Status != "matched" || r.MatchedBy != tc.proof || r.ROM != launch || r.Release != "boxed" || r.Edition != "base" {
				t.Fatalf("unexpected set binding: %+v", r)
			}
			if len(coverage.Missing) > 0 {
				missing := coverage.Missing[0]
				if missing.Number != 2 || !missing.Optional || missing.Role != "video" || missing.Disc != "" {
					t.Fatalf("incorrect missing bonus: %+v", missing)
				}
			}
			if len(tc.members) == 1 && (r.LaunchFile != "" || len(r.Playlist) != 0) {
				t.Fatalf("single image became a playlist: %+v", r)
			}
			if tc.proof == "disc-hash" && (r.Payload == nil || r.SHA1 != fmt.Sprintf("%x", sha1.Sum(files[launch]))) {
				t.Fatalf("missing payload proof: %+v", r)
			}
			if tc.proof == "disc-chd-header" {
				if r.Disc == nil || r.Payload != nil || r.SHA1 != "" {
					t.Fatalf("CHD header became payload proof: %+v", r)
				}
				checkOptionalDiscLookup(t, srv.URL, roms, launch)
			}
		})
	}
}

// Consumer lookup can report a metadata basis. It has no proof for a direct release.
func checkOptionalDiscLookup(t *testing.T, api, roms, name string) {
	t.Helper()
	observed, err := exporter.ObserveInput(roms, "psx", name)
	if err != nil {
		t.Fatal(err)
	}
	for _, allow := range []bool{false, true} {
		request := catalogapi.LookupRequest{Platform: "psx", GameBinding: allow, Inputs: []exporter.ObservedInput{observed}}
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.Post(api+"/v1/lookup", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		var sel catalogapi.Selection
		err = json.NewDecoder(resp.Body).Decode(&sel)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("lookup: %s %v", resp.Status, err)
		}
		if !allow {
			if len(sel.Inputs) != 0 {
				t.Fatal("CHD selected without game binding")
			}
			continue
		}
		if len(sel.Inputs) != 1 {
			t.Fatal(sel.Coverage)
		}
		input := sel.Inputs[0]
		r := input.Record
		if r.MatchedBy != "game-name" || r.MetadataRelease != "boxed" || r.Release != "" || r.Edition != "base" || r.DiscCoverage == nil || input.Disc == nil || !input.Payload.Equal(exporter.PayloadProof{}) {
			t.Fatalf("invalid consumer binding: %+v", input)
		}
		card := sel.Cards[r.Game]
		evidence, form, err := romm.ProjectSnapshot(r, []byte(card.Game.YAML), []byte(card.Fingerprints.YAML), romm.VerificationProof{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if form["igdb_id"] != "42" || evidence.Verification.SHA1 != "" || evidence.Verification.SHA256 != "" || len(evidence.Verification.Flags) > 0 {
			t.Fatalf("unexpected metadata or dump verification: %+v", evidence)
		}
	}
}

func TestOptionalDiscCoverageGuards(t *testing.T) {
	input := exporter.ExportInput{Kind: "payload"}
	pos := exporter.DiscPosition{Number: 1, Disc: "main"}
	missing := exporter.DiscPosition{Number: 2, Optional: true}
	good := exporter.DiscCoverage{Present: []exporter.DiscPosition{pos}, Missing: []exporter.DiscPosition{missing}}
	check := func(proof string, c *exporter.DiscCoverage) error {
		return validateDiscCoverage(input, &exporter.Record{Status: "matched", MatchedBy: proof, DiscCoverage: c})
	}
	if err := check("disc-hash", &good); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []*exporter.DiscCoverage{
		nil, {Unresolved: true},
		{Present: []exporter.DiscPosition{pos, missing}},
		{Present: good.Present, Missing: []exporter.DiscPosition{{Number: 1, Optional: true}}},
		{Present: good.Present, Missing: []exporter.DiscPosition{{Number: 2}}},
		{Present: good.Present, Missing: []exporter.DiscPosition{{Number: 2, Optional: true, Disc: "imaginary"}}},
		{Present: good.Present, Missing: []exporter.DiscPosition{{Number: 3, Optional: true}}},
	} {
		if check("disc-hash", bad) == nil {
			t.Fatalf("invalid coverage accepted: %+v", bad)
		}
	}
	if check("disc-chd-header", &good) == nil {
		t.Fatal("header without observation")
	}
	input.Kind = "disc"
	if check("disc-hash", &good) == nil {
		t.Fatal("header promoted to payload hash")
	}
}
