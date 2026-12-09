package catalogfs

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCardDocumentsMixedOrInvalidStorage(t *testing.T) {
	for _, test := range []string{"duplicate", "loose", "unmarked", "missing game", "wrong case", "unsafe", "broken"} {
		t.Run(test, func(t *testing.T) {
			dir := t.TempDir()
			var b bytes.Buffer
			z := zip.NewWriter(&b)
			add := func(name string) {
				w, err := z.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write([]byte("title: example")); err != nil {
					t.Fatal(err)
				}
			}
			if test != "missing game" && test != "wrong case" {
				add("game.yaml")
			}
			switch test {
			case "duplicate":
				add("game.yaml")
			case "unsafe":
				add("../other")
			case "wrong case":
				add("Game.yaml")
			case "loose":
				if err := os.WriteFile(filepath.Join(dir, "fingerprints.yaml"), []byte("items: []"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			if test == "broken" {
				b.Truncate(5)
			}
			if err := os.WriteFile(filepath.Join(dir, "metadata.zip"), b.Bytes(), 0644); err != nil {
				t.Fatal(err)
			}
			if _, _, err := ReadCardDocuments(dir, test != "unmarked"); err == nil {
				t.Fatal("accepted ambiguous or broken input")
			}
		})
	}
}
