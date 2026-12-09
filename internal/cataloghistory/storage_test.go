package cataloghistory

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func storageFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	platform := filepath.Join(root, "platforms", "Example")
	if err := os.MkdirAll(filepath.Join(platform, "game"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ensureStore(root); err != nil {
		t.Fatal(err)
	}
	return root, platform
}

func TestStorageRecords(t *testing.T) {
	root := t.TempDir()
	if ids, err := recordIDs(root); err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".rommeta")); !os.IsNotExist(err) {
		t.Fatal("inspection created history")
	}
	if err := ensureStore(root); err != nil {
		t.Fatal(err)
	}
	id := rand.Text()
	for _, body := range []string{"prepared", "done"} {
		if err := writeRecord(root, id, []byte(body)); err != nil {
			t.Fatal(err)
		}
		got, err := readRecord(root, id)
		if err != nil || string(got) != body {
			t.Fatalf("read %q: %v", got, err)
		}
	}
	if err := writeRecord(root, "Batch", []byte("second")); err != nil {
		t.Fatal(err)
	}
	if err := writeRecord(root, "batch", []byte("overwritten")); err == nil {
		t.Fatal("case alias accepted")
	}
	if err := os.WriteFile(filepath.Join(root, transactions, "record-orphan.tmp"), []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	ids, err := recordIDs(root)
	if err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	again, err := recordIDs(root)
	if err != nil || !reflect.DeepEqual(ids, again) {
		t.Fatal(again, err)
	}
	if runtime.GOOS != "windows" {
		for _, name := range []string{historyRoot, objects, transactions, transactions + "/" + id + ".json"} {
			stat, err := os.Stat(filepath.Join(root, name))
			if err != nil || stat.Mode().Perm()&0077 != 0 {
				t.Fatalf("private mode missing %q: %v %v", name, stat, err)
			}
		}
	}
}

func TestStorageIndependentCopiesDedupAndCorruption(t *testing.T) {
	root, dir := storageFixture(t)
	const rel = "game/metadata.zip"
	body := bytes.Repeat([]byte("archive bytes"), 12345)
	initial := fmt.Sprintf("%x", sha256.Sum256(body))
	p := filepath.Join(dir, rel)
	if err := os.WriteFile(p, body, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := storeObject(root, dir, rel, strings.Repeat("a", 64)); err == nil {
		t.Fatal("source change not detected")
	}
	for _, fresh := range []bool{true, false} {
		digest, n, created, err := storeObject(root, dir, rel, initial)
		if err != nil || fresh != created || n != int64(len(body)) || digest != initial {
			t.Fatal(digest, n, created, err)
		}
	}
	if err := os.WriteFile(p, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := verifyObject(root, initial); err != nil {
		t.Fatal(err)
	}
	name, err := objectPath(initial)
	if err != nil {
		t.Fatal(err)
	}
	object := filepath.Join(root, name)
	if runtime.GOOS != "windows" {
		st, err := os.Stat(object)
		if err != nil || st.Mode().Perm()&0077 != 0 {
			t.Fatal(st, err)
		}
	}
	if err := os.WriteFile(object, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyObject(root, initial); err == nil {
		t.Fatal("corrupt object passed")
	}
	if err := os.WriteFile(p, body, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := storeObject(root, dir, rel, initial); err == nil {
		t.Fatal("reused corrupt object")
	}
	if b, err := os.ReadFile(object); err != nil || string(b) != "corrupt" {
		t.Fatal("unexpected repair", err)
	}
}

func TestStorageRejectsUnsafeInputs(t *testing.T) {
	root, dir := storageFixture(t)
	for _, p := range []string{"", ".", "..", "../out", "C:/out", "/abs", "game//file", "game/./file", "game/../file", "game/a:b", "game\\alias", "game/file.", "game/COM3.txt", "game/aux", "NUL.txt", " bad ", "game/\x00"} {
		if safeRel(p) == nil {
			t.Errorf("accepted %q", p)
		}
	}
	for _, p := range []string{"../x", "NUL", "/abs", "id.json", "a/b", "x:y", ""} {
		if writeRecord(root, p, []byte("bad")) == nil {
			t.Errorf("invalid record name %q", p)
		}
	}
	for _, p := range []string{"0", "../outside", strings.Repeat("A", 64), strings.Repeat("z", 64)} {
		if verifyObject(root, p) == nil {
			t.Errorf("bad object name %q", p)
		}
	}
	if _, err := hashFile(dir, "game"); err == nil {
		t.Fatal("read directory as a file")
	}
	if err := os.Mkdir(filepath.Join(root, transactions, "id.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := recordIDs(root); err == nil {
		t.Fatal("manifest is directory")
	}
	if err := writeRecord(root, "id", nil); err == nil {
		t.Fatal("overwrote directory")
	}
}

func TestStorageRejectsLinkedAncestorsAndFiles(t *testing.T) {
	root, dir := storageFixture(t)
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "secret"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, "link")); err != nil {
		t.Skip(err)
	}
	if _, err := openRegular(dir, "link/secret"); err == nil {
		t.Fatal("read through linked directory")
	}
	if err := checkDir(dir, "link"); err == nil {
		t.Fatal("accepted linked directory")
	}
	if _, err := openRegular(filepath.Join(dir, "link"), "secret"); err == nil {
		t.Fatal("accepted linked base")
	}
	if err := os.Symlink(filepath.Join(other, "secret"), filepath.Join(root, transactions, "id.json")); err != nil {
		t.Fatal(err)
	}
	if err := writeRecord(root, "id", []byte("overwrite")); err == nil {
		t.Fatal("overwrote linked record")
	}
	if _, err := readRecord(root, "id"); err == nil {
		t.Fatal("read linked record")
	}
	if _, err := recordIDs(root); err == nil {
		t.Fatal("listed linked record")
	}
	if err := os.Symlink(other, filepath.Join(dir, ".rommeta")); err != nil {
		t.Fatal(err)
	}
	if err := ensureStore(dir); err == nil {
		t.Fatal("wrote through linked runtime directory")
	}
	if data, err := os.ReadFile(filepath.Join(other, "secret")); err != nil || string(data) != "private" {
		t.Fatal(data, err)
	}
}

type storageFailureReader struct{}

func (storageFailureReader) Read([]byte) (int, error) { return 0, io.ErrShortWrite }

func TestStorageCleansFailedWrite(t *testing.T) {
	root, _ := storageFixture(t)
	r, err := checkedRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, _, err := stageBytes(r, transactions, "record-", io.MultiReader(strings.NewReader("partial"), storageFailureReader{})); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}
	names, err := os.ReadDir(filepath.Join(root, transactions))
	if err != nil || len(names) != 0 {
		t.Fatal(names, err)
	}
}

func TestStorageRejectsHardlinkedEvidence(t *testing.T) {
	root, dir := storageFixture(t)
	const rel = "game/game.yaml"
	src := filepath.Join(dir, rel)
	if err := os.WriteFile(src, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, n, _, err := storeObject(root, dir, rel, "")
	if err != nil || n != 7 {
		t.Fatal(n, err)
	}
	path, _ := objectPath(digest)
	obj := filepath.Join(root, path)
	if err := os.Remove(obj); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(src, obj); err != nil {
		t.Fatal(err)
	}
	if err := verifyObject(root, digest); err == nil {
		t.Fatal("trusted a mutable working link")
	}
	if _, _, _, err := storeObject(root, dir, rel, digest); err == nil {
		t.Fatal("reused a mutable source inode")
	}
}

func TestStorageManifestBound(t *testing.T) {
	root, _ := storageFixture(t)
	if err := writeRecord(root, "record", []byte("small")); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(root, transactions, "record.json"), maxRecordBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := readRecord(root, "record"); err == nil {
		t.Fatal("read oversized history record")
	}
}
