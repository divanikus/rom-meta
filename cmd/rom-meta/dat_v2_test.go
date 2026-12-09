package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogmodel"
)

const v2DATFixture = `<datafile><header><name>Console</name><author>No-Intro</author><version>1</version></header>
<game id="1" name="Orbit (USA)"><rom name="Orbit.bin" size="1" crc="12345678"/></game>
<game id="2" name="Orbit Plus (USA)"><rom name="Plus.bin"/></game>
</datafile>`

const v2ReviewFixture = `platform: Console
editions:
  - from: Orbit Plus
    game: Orbit
    edition: plus
    title: Orbit Plus
variants:
  - game: Orbit
    kind: translation
    languages: [en]
    file: {name: 'Plus English.bin'}
    based_on: {edition: plus, release: 'Orbit Plus (USA)'}
`

func TestDATV2ReviewAndRefresh(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "new")
	dat, review := filepath.Join(dir, "input.dat"), filepath.Join(dir, "review.yaml")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	write(dat, v2DATFixture)
	write(review, v2ReviewFixture)
	run := func(ok bool, args ...string) string {
		t.Helper()
		code, s := commandOutput(t, append([]string{"dat", "import", dat, "--platform", "Console", "--data-root", root}, args...)...)
		if (code == 0) != ok {
			t.Fatalf("got code %d: %s", code, s)
		}
		return s
	}
	args := []string{"--schema=2", "--review", review}
	if s := run(true, args...); !strings.Contains(s, "2 editions, 0 discs, 1 variant") {
		t.Fatal(s)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("preview created new root: %v", err)
	}
	run(false, "--schema", "1", "--review", review, "--apply")
	run(false, "--schema", "3")
	run(true, append(args, "--apply")...)
	platform := filepath.Join(root, "platforms", "Console")
	game := filepath.Join(platform, "Orbit", "game.yaml")
	fp := filepath.Join(platform, "Orbit", "fingerprints.yaml")
	cards, err := catalogmodel.ReadNativePlatform(platform)
	if err != nil || len(cards) != 1 {
		t.Fatal(cards, err)
	}
	c := cards[0]
	if c.Game.Editions["plus"] == nil || c.Game.Editions["plus"].Releases["Orbit Plus (USA)"] == nil || c.Game.Variants["Plus English"] == nil || len(c.Fingerprints.Items) != 3 {
		t.Fatal(string(read(game)), string(read(fp)))
	}
	if rows, err := catalogfold.HistoryList(t.Context(), root, "Console", ""); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	write(game, "# Owner\n"+strings.Replace(string(read(game)), "title: Orbit", "title: My Orbit", 1)+"owner: keep\n")
	g, f := read(game), read(fp)
	assertIntact := func() {
		t.Helper()
		if !bytes.Equal(g, read(game)) || !bytes.Equal(f, read(fp)) {
			t.Fatalf("changed card:\n%s\n%s", read(game), read(fp))
		}
	}
	run(true, append(args, "--apply", "--history")...)
	assertIntact()
	run(true, "--schema", "2", "--apply")
	assertIntact()
	run(true, "--apply")
	assertIntact()
	run(false, "--schema", "1", "--apply")
	assertIntact()
	for _, bad := range []string{"platform: Another\n" + strings.TrimPrefix(v2ReviewFixture, "platform: Console\n"), v2ReviewFixture + "typo: true\n", v2ReviewFixture + "---\n{}\n", strings.Replace(v2ReviewFixture, "from: Orbit Plus", "from: Missing", 1), strings.Replace(v2ReviewFixture, "edition: plus", "edition: 123", 1)} {
		write(review, bad)
		run(false, append(args, "--apply")...)
		assertIntact()
	}
	write(dat, strings.Replace(v2DATFixture, "12345678", "87654321", 1))
	if out := run(true, "--schema", "2"); !strings.Contains(out, "Unresolved matches") {
		t.Fatal(out)
	}
	run(false, "--schema", "2", "--apply", "--history")
	assertIntact()
	if rows, err := catalogfold.HistoryList(t.Context(), root, "Console", ""); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	root = filepath.Join(dir, "legacy")
	run(true, "--schema", "1", "--apply")
	run(true, "--apply")
	run(false, "--schema", "2", "--apply")
}
