package catalogapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/atomicfile"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogfstest"
	"rommeta/internal/catalogyaml"
)

func TestProviderOwnershipRefreshAndPinnedLookup(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(map[bool]string{false: "loose", true: "packed"}[packed], func(t *testing.T) {
			s, query, game, _ := lookupFixture(t)
			token := strings.Repeat("s", 32)
			platform := filepath.Dir(game)
			rival := filepath.Join(platform, "_Rival")
			if err := os.Mkdir(rival, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(rival, "game.yaml"), []byte("title: Rival\nsources:\n  hasheous:\n    matches: [{igdb_id: 23, thegamesdb_id: 55}]\n"), 0600); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(game, "game.yaml")
			if packed {
				catalogfstest.Pack(t, platform)
			}
			read := func() ProviderOwnership {
				t.Helper()
				resp := lookupRequest(s, "POST", "/v1/provider-ownership", token, ProviderOwnershipRequest{Platform: query.Platform})
				var report ProviderOwnership
				if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &report) != nil {
					t.Fatal(resp.Code, resp.Body.String())
				}
				return report
			}
			if resp := lookupRequest(s, "POST", "/v1/provider-ownership", "", ProviderOwnershipRequest{Platform: query.Platform}); resp.Code != 401 {
				t.Fatal(resp.Code)
			}
			before := read()
			if len(before.Platforms) != 1 || before.Platforms[0] != query.Platform || len(before.Collisions[query.Platform]) != 0 {
				t.Fatal(before)
			}
			automaticWrite(t, func() {
				raw, err := catalogfs.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				card, err := catalogyaml.Parse(raw)
				if err != nil {
					t.Fatal(err)
				}
				evidence, err := catalogyaml.Parse([]byte("sources:\n  igdb:\n    matches: [{igdb_id: '23'}, {igdb_id: 23}]\n  hasheous:\n    matches: [{thegamesdb_id: '55'}]\n"))
				if err != nil {
					t.Fatal(err)
				}
				if err := catalogyaml.Set(card.Root(), "sources", catalogyaml.Value(evidence.Root(), "sources")); err != nil {
					t.Fatal(err)
				}
				next, err := card.Marshal()
				if err != nil {
					t.Fatal(err)
				}
				if err := atomicfile.WriteFile(name, next, 0600); err != nil {
					t.Fatal(err)
				}
			})
			after := read()
			claims := after.Collisions[query.Platform]
			card := "platforms/" + query.Platform + "/" + filepath.Base(game)
			if before.Revision == after.Revision || len(claims) != 2 {
				t.Fatalf("ownership did not refresh: %+v", after)
			}
			if got := claims[0]; got.ID != 23 || got.Field != "igdb_id" || got.Owner == nil || *got.Owner != card || len(got.Direct) != 1 || len(got.Derived) != 1 {
				t.Fatalf("unexpected direct owner: %+v", got)
			}
			if got := claims[1]; got.ID != 55 || got.Field != "tgdb_id" || got.Owner != nil || len(got.Derived) != 2 {
				t.Fatalf("unexpected indirect ownership: %+v", got)
			}
			query.Revision = before.Revision
			if resp := lookupRequest(s, "POST", "/v1/lookup", token, query); resp.Code != 409 {
				t.Fatal(resp.Code, resp.Body.String())
			}
			query.Revision = after.Revision
			if resp := lookupRequest(s, "POST", "/v1/lookup", token, query); resp.Code != 200 {
				t.Fatal(resp.Code, resp.Body.String())
			}
		})
	}
}
