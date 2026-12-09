package dat

import (
	"os"
	"path/filepath"
	"testing"

	"rommeta/internal/catalogfs"
)

func TestV2MediaMoves(t *testing.T) {
	for _, layout := range []string{"loose", "packed"} {
		t.Run(layout, func(t *testing.T) {
			parent := filepath.Join(t.TempDir(), "platforms")
			stage := filepath.Join(parent, "stage")
			game := filepath.Join(stage, "Orbit")
			if err := os.MkdirAll(game, 0755); err != nil {
				t.Fatal(err)
			}
			if layout == "packed" {
				if err := os.WriteFile(filepath.Join(stage, catalogfs.Marker), []byte(catalogfs.MarkerContent), 0644); err != nil {
					t.Fatal(err)
				}
			}
			path := func(key, file string) string { return filepath.Join(game, "media", key, file) }
			write := func(key, file, value string) {
				t.Helper()
				if layout == "loose" {
					if err := os.MkdirAll(filepath.Dir(path(key, file)), 0755); err != nil {
						t.Fatal(err)
					}
				}
				if err := catalogfs.WriteFile(path(key, file), []byte(value), 0644); err != nil {
					t.Fatal(err)
				}
			}
			check := func(key, file, want string) {
				t.Helper()
				got, err := catalogfs.ReadFile(path(key, file))
				if err != nil || string(got) != want {
					t.Fatalf("%s/%s = %q, %v, want %q", key, file, got, err, want)
				}
			}
			const cover = "box-front.igdb.jpg"
			const video = "trailer.manual.mp4"
			write("A", cover, "A")
			write("A", video, "movie")
			write("B", cover, "B")
			write("Old", cover, "old")
			write("Case", cover, "case")
			write("", cover, "game cover")
			for _, bad := range [][]v2MediaMove{
				{{"Orbit", "A", "b"}},
				{{"Orbit", "A", "../escape"}},
				{{"Orbit", "../outside", "X"}},
				{{"../outside", "A", "X"}},
				{{"Orbit", "A", "_fold"}},
				{{"Orbit", "a", "X"}},
				{{"Orbit", "A", "X"}, {"Orbit", "B", "x"}},
				{{"Orbit", "A", "X"}, {"Orbit", "A", "Y"}},
			} {
				for _, apply := range []bool{false, true} {
					if _, err := moveV2Media(stage, bad, apply); err == nil {
						t.Fatalf("accepted unsafe moves %#v", bad)
					}
				}
			}
			moves := []v2MediaMove{{"Orbit", "A", "B"}, {"Orbit", "B", "A"}, {"Orbit", "Old", "New"}, {"Orbit", "Case", "CASE"}, {"Orbit", "Absent", "A"}}
			for _, apply := range []bool{false, true} {
				check("A", cover, "A")
				check("B", cover, "B")
				check("A", video, "movie")
				check("Old", cover, "old")
				if n, err := moveV2Media(stage, moves, apply); err != nil || n != 4 {
					t.Fatalf("write=%v, moved %d, err=%v", apply, n, err)
				}
				if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 {
					t.Fatalf("unexpected stage siblings %v, %v", entries, err)
				}
			}
			check("A", cover, "B")
			check("B", cover, "A")
			check("B", video, "movie")
			check("New", cover, "old")
			check("CASE", cover, "case")
			check("", cover, "game cover")
			for _, missing := range []string{path("Old", cover), path("A", video)} {
				if _, err := catalogfs.Stat(missing); !os.IsNotExist(err) {
					t.Fatalf("stale %q: %v", missing, err)
				}
			}
			if layout == "packed" {
				if _, err := os.Lstat(filepath.Join(game, "media")); !os.IsNotExist(err) {
					t.Fatal("unpacked media leaked into stage")
				}
			}
		})
	}
}
