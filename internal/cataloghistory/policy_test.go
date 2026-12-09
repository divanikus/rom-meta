package cataloghistory

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
)

func policyFixture(t *testing.T, base, rel string, data []byte) {
	t.Helper()
	target := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryPayloadLooseAndPacked(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"game.yaml":                             "title: The Secret of Orbit\nsources: {demo: {url: 'https://example.org/preview?q=title'}}\n",
		"fingerprints.yaml":                     "items: [{file: {name: 'Orbit (Japan).nes'}}]\n",
		"releases/Japan/game.yaml":              "title: Orbit\n",
		"notes.txt":                             "manual choice",
		"media/_fold/other/cover.launchbox.jpg": "\xff\xd8\xff\x00",
		"media/video.emumovies.mp4":             "\x00\x00\x00\x18ftypisom",
		"media/manual.test.pdf":                 "%PDF-1.4",
		"media/cover.jpg":                       "synthetic art",
	}
	base := filepath.Join(root, "platforms", "Console")
	for rel, content := range files {
		policyFixture(t, base, "Orbit/"+rel, []byte(content))
		if err := validatePayload(base, "Orbit/"+rel); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
	catalogfstest.Pack(t, base)
	for _, name := range []string{"metadata.zip", "artwork.launchbox.zip", "artwork.unattributed.zip", "video.emumovies.zip", "media.test.zip"} {
		if err := validatePayload(base, "Orbit/"+name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestHistoryMediaCredentialBoundaries(t *testing.T) {
	const noise = "://\x0e\x19\xff\x00\x93\x00@"
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"binary", noise, nil},
		{"before", "https://user:sentinel@example.org\x00" + noise, errPrivate},
		{"after", noise + "\x00https://user%00name@example.org", errPrivate},
		{"inside", "://\x00https://user@example.org", errPrivate},
		{"assignment", noise + "\x00password=sentinel", errPrivate},
		{"signature", noise + "\x00?signature=sentinel", errPrivate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := filepath.Join(t.TempDir(), "platforms", "Console")
			const member = "Orbit/media/cover.igdb.jpg"
			policyFixture(t, base, member, []byte("\xff\xd8\xff\x00"+tc.body))
			if got := validatePayload(base, member); got != tc.want {
				t.Errorf("loose: got %v, want %v", got, tc.want)
			}
			catalogfstest.Pack(t, base)
			if got := validatePayload(base, "Orbit/artwork.igdb.zip"); got != tc.want {
				t.Errorf("packed: got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHistoryPayloadRejectsPrivateData(t *testing.T) {
	root := t.TempDir()
	for i, body := range []string{
		"api_key: sentinel", "sources: {private_token: sentinel}", "Authorization: Bearer sentinel",
		"url: https://user:sentinel@example.org", "url: https://sentinel@example.org", "url: https://example.org/a?foo=x&client_secret=sentinel",
		"url: https://example.org/api?key=sentinel", "# ROMMETA_API_TOKEN=sentinel", "-----BEGIN OPENSSH PRIVATE KEY-----\nsentinel",
		strings.Repeat(" ", 65531) + "password: sentinel", "token: sentinel",
	} {
		policyFixture(t, root, "Game/game.yaml", []byte(body))
		err := validatePayload(root, "Game/game.yaml")
		if err == nil || strings.Contains(err.Error(), "sentinel") {
			t.Fatalf("secret # %d: %v", i, err)
		}
	}
	for _, rel := range []string{"Game/config.yaml", "Game/.env", "Game/secrets.yaml", "Game/media/token.png", "Game/unknown.bin", "Game/firmware.rom", "Game/media/boot.chd", "Game/media/BIOS/cover.jpg", "Game/rom.zip", "Game/notes.json", "Game/../game.yaml", "Game/media/image.png.exe", "Game/media/.private/cover.jpg", "_index.sqlite"} {
		if err := validatePayloadName(rel); err == nil {
			t.Fatalf("accepted %s", rel)
		}
	}
	for _, rel := range []string{"Game/media/cover.jpg", "Game/notes.txt", "Game/game.yaml"} {
		policyFixture(t, root, rel, []byte("NES\x1a\x00\x01\x02"))
		if err := validatePayload(root, rel); err == nil {
			t.Fatalf("accepted binary input in %s", rel)
		}
	}
}

func makePolicyPack(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range names {
		h := zip.FileHeader{Name: name, Method: zip.Store}
		if name == "releases/link/game.yaml" {
			h.SetMode(os.ModeSymlink | 0777)
		}
		target, err := w.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		content := "title: synthetic data\n"
		if name == "notes.txt" {
			content = "private_token: sentinel"
		}
		if _, err = target.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestHistoryPayloadArchiveChecksAllMembers(t *testing.T) {
	base := t.TempDir()
	test := func(label string, b []byte) {
		t.Helper()
		policyFixture(t, base, "Game/metadata.zip", b)
		err := validatePayload(base, "Game/metadata.zip")
		if err == nil || strings.Contains(err.Error(), "sentinel") {
			t.Fatalf("%s: %v", label, err)
		}
	}
	for _, names := range [][]string{
		{"game.yaml", "notes.txt"}, {"game.yaml", "game.nes"}, {"game.yaml", "secrets.yaml"},
		{"game.yaml", "/game.yaml"}, {"game.yaml", "../game.yaml"}, {"game.yaml", "releases/link/game.yaml"},
		{"game.yaml", "GAME.YAML"}, {"game.yaml", "game.yaml"}, {"releases/A/game.yaml", "releases/a/fingerprints.yaml"},
		{"game.yaml", "media/cover.jpg"}, {"game.yaml", "game.yaml/fingerprints.yaml"},
	} {
		test(strings.Join(names, ", "), makePolicyPack(t, names...))
	}
	test("truncated", []byte("PK\x03\x04"))
	test("prefixed", append([]byte("unrelated"), makePolicyPack(t, "game.yaml")...))
	b := makePolicyPack(t, "game.yaml")
	b[bytes.Index(b, []byte("synthetic data"))] ^= 1
	test("CRC", b)
}

func TestHistoryValidatedDigestCoversAllBytes(t *testing.T) {
	base := t.TempDir()
	for rel, data := range map[string][]byte{
		"Game/metadata.zip":    makePolicyPack(t, "game.yaml"),
		"Game/media/video.mp4": append([]byte("\x00\x00\x00\x18ftypisom"), make([]byte, 300000)...),
		"Game/notes.txt":       []byte(strings.Repeat("safe notes\n", 16000)),
	} {
		policyFixture(t, base, rel, data)
		got, err := validatedDigest(base, rel)
		if err != nil || got != fmt.Sprintf("%x", sha256.Sum256(data)) {
			t.Fatal(rel, got, err)
		}
	}
}
