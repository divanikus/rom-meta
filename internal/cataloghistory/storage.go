package cataloghistory

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	// Bound allocation when history has been altered outside RomMeta. Apply
	// the same limit to writers so every published manifest remains readable.
	maxRecordBytes = 128 << 20
	historyRoot    = ".rommeta/history"
	transactions   = historyRoot + "/transactions"
	objects        = historyRoot + "/objects"
)

var recordName = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

// Validate the portable representation before converting it to host paths.
// Apply Windows aliases and stream restrictions on every host.
func safeRel(rel string) error {
	if rel == "." || !fs.ValidPath(rel) || strings.ContainsAny(rel, "\\:<>\"|?*") {
		return fmt.Errorf("unsafe history path %q", rel)
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.TrimSpace(part) != part || strings.HasSuffix(part, ".") || strings.IndexFunc(part, func(c rune) bool { return c < 32 }) >= 0 {
			return fmt.Errorf("unsafe history component %q", part)
		}
		stem, _, _ := strings.Cut(part, ".")
		stem = strings.ToUpper(strings.TrimRight(stem, " "))
		switch stem {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return fmt.Errorf("reserved history component %q", part)
		}
		if len(stem) > 3 && (stem[:3] == "COM" || stem[:3] == "LPT") && strings.Contains("123456789\u00b9\u00b2\u00b3", stem[3:]) && len([]rune(stem[3:])) == 1 {
			return fmt.Errorf("reserved history component %q", part)
		}
	}
	return nil
}

// Opening a Root confines subsequent filesystem calls, even if a name changes
// after validation. Reject links within the root too, including junctions.
func checkedRoot(base string) (*os.Root, error) {
	path, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	for p := path; ; p = filepath.Dir(p) {
		st, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() || reparse(st) {
			return nil, fmt.Errorf("unsafe history directory %q", p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return os.OpenRoot(path)
}

// Check each history namespace component for case aliases, even on a
// case-sensitive share. Source tree collisions are checked by the caller.
func exactName(r *os.Root, name string) error {
	dir, leaf := filepath.Split(name)
	if dir == "" {
		dir = "."
	}
	f, err := r.Open(filepath.Clean(dir))
	if err != nil {
		return err
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, other := range names {
		if other != leaf && strings.EqualFold(other, leaf) {
			return fmt.Errorf("history name collision: %q and %q", other, leaf)
		}
	}
	return nil
}

func walkDir(r *os.Root, rel string, create bool) error {
	return (*metadataFlush)(nil).walkDir(r, rel, create)
}

func (b *metadataFlush) walkDir(r *os.Root, rel string, create bool) error {
	if rel == "." {
		return nil
	}
	if err := safeRel(rel); err != nil {
		return err
	}
	p := "."
	for _, part := range strings.Split(rel, "/") {
		p = filepath.Join(p, part)
		if create || strings.HasPrefix(rel, historyRoot+"/") {
			if err := exactName(r, p); err != nil {
				return err
			}
		}
		st, err := r.Lstat(p)
		if create && errors.Is(err, fs.ErrNotExist) {
			if err = r.Mkdir(p, 0700); err != nil {
				return err
			}
			if err = b.directory(filepath.Dir(filepath.Join(r.Name(), p))); err != nil {
				return err
			}
			st, err = r.Lstat(p)
		}
		if err != nil {
			return err
		}
		if !st.IsDir() || reparse(st) {
			return fmt.Errorf("unsafe history directory %q", p)
		}
		if p != ".rommeta" && strings.HasPrefix(rel, historyRoot+"/") && !privateMode(st) {
			return fmt.Errorf("history directory must be private: %s", p)
		}
	}
	return nil
}

func checkDir(root, rel string) error {
	r, err := checkedRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	return walkDir(r, rel, false)
}

func openRegular(base, rel string) (*os.File, error) {
	if err := safeRel(rel); err != nil {
		return nil, err
	}
	r, err := checkedRoot(base)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if err = walkDir(r, filepath.ToSlash(filepath.Dir(rel)), false); err != nil {
		return nil, err
	}
	name := filepath.FromSlash(rel)
	if strings.HasPrefix(rel, objects+"/") {
		if err = exactName(r, name); err != nil {
			return nil, err
		}
	}
	st, err := r.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || reparse(st) {
		return nil, fmt.Errorf("expected a regular file at %q", rel)
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(st, actual) {
		f.Close()
		return nil, fmt.Errorf("file changed while opening %q", rel)
	}
	if strings.HasPrefix(rel, historyRoot+"/") {
		if err := checkPrivateFile(f, actual); err != nil {
			f.Close()
			return nil, err
		}
	}
	return f, nil
}

func ensureStore(root string) error {
	r, err := checkedRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	if err = walkDir(r, transactions, true); err != nil {
		return err
	}
	return walkDir(r, objects, true)
}

func manifestPath(id string) (string, error) {
	if !recordName.MatchString(id) {
		return "", fmt.Errorf("invalid history transaction ID %q", id)
	}
	rel := transactions + "/" + id + ".json"
	return rel, safeRel(rel)
}

func recordIDs(root string) ([]string, error) {
	// A portable catalog without history needs no private storage capabilities.
	if _, err := os.Lstat(filepath.Join(root, historyRoot)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	r, err := checkedRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if err = walkDir(r, transactions, false); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	d, err := r.Open(filepath.FromSlash(transactions))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ids []string
	for _, entry := range entries {
		name := entry.Name()
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || reparse(info) {
			return nil, fmt.Errorf("unsafe transaction file %q", name)
		}
		if strings.HasPrefix(name, "record-") && strings.HasSuffix(name, ".tmp") {
			continue
		}
		id, ok := strings.CutSuffix(name, ".json")
		_, err = manifestPath(id)
		key := strings.ToLower(id)
		if !ok || err != nil || seen[key] {
			return nil, fmt.Errorf("unexpected or colliding history record %q", name)
		}
		seen[key] = true
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func readRecord(root, id string) ([]byte, error) {
	rel, err := manifestPath(id)
	if err != nil {
		return nil, err
	}
	f, err := openRegular(root, rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > maxRecordBytes {
		return nil, fmt.Errorf("history manifest exceeds %d bytes", maxRecordBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRecordBytes+1))
	if err == nil && len(data) > maxRecordBytes {
		return nil, fmt.Errorf("history manifest exceeds %d bytes", maxRecordBytes)
	}
	return data, err
}

// Flush a private, exclusive sibling before publishing its name. Orphaned
// temporaries from a process crash never appear as prepared records.
func stageBytes(r *os.Root, dir, prefix string, src io.Reader) (string, int64, error) {
	return (*metadataFlush)(nil).stageBytes(r, dir, prefix, src)
}

func (b *metadataFlush) stageBytes(r *os.Root, dir, prefix string, src io.Reader) (string, int64, error) {
	name := filepath.Join(dir, prefix+rand.Text()+".tmp")
	f, err := r.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", 0, err
	}
	n, err := io.Copy(f, src)
	if err == nil {
		err = b.flush(f)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = r.Remove(name)
		return "", 0, err
	}
	return name, n, nil
}

func writeRecord(root, id string, data []byte) error {
	if len(data) > maxRecordBytes {
		return fmt.Errorf("history manifest exceeds %d bytes", maxRecordBytes)
	}
	rel, err := manifestPath(id)
	if err != nil {
		return err
	}
	r, err := checkedRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	if err = walkDir(r, transactions, false); err != nil {
		return err
	}
	target := filepath.FromSlash(rel)
	if err = exactName(r, target); err != nil {
		return err
	}
	st, err := r.Lstat(target)
	if err == nil {
		if !st.Mode().IsRegular() || reparse(st) {
			return fmt.Errorf("unsafe manifest target %q", id)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp, _, err := stageBytes(r, transactions, "record-", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer r.Remove(tmp)
	if err = r.Rename(tmp, target); err != nil {
		return err
	}
	return syncDir(filepath.Join(root, transactions))
}

func hashFile(base, rel string) (string, error) {
	return (*metadataFlush)(nil).hashFile(base, rel)
}

func (b *metadataFlush) hashFile(base, rel string) (string, error) {
	f, err := openRegular(base, rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if b != nil {
		if err := b.check(f); err != nil {
			return "", err
		}
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func objectPath(digest string) (string, error) {
	if !digestOK(digest) {
		return "", fmt.Errorf("invalid history digest")
	}
	return objects + "/" + digest[:2] + "/" + digest, nil
}

func verifyObject(root, digest string) error {
	return (*metadataFlush)(nil).verifyObject(root, digest)
}

func (b *metadataFlush) verifyObject(root, digest string) error {
	rel, err := objectPath(digest)
	if err != nil {
		return err
	}
	actual, err := b.hashFile(root, rel)
	if err != nil {
		return err
	}
	if actual != digest {
		return fmt.Errorf("history object %s failed integrity check", digest)
	}
	return nil
}

// Publish a private preimage with create-only semantics. Some
// filesystems reject hard links. Copy exclusively there, never renaming over
// an unknown destination. In either case the caller removes the temporary
// name and verifies the final object before it can enter a manifest.
func publishObject(r *os.Root, tmp, target string, link func(string, string) error) error {
	if err := link(tmp, target); err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	src, err := openRegular(r.Name(), filepath.ToSlash(tmp))
	if err != nil {
		return err
	}
	defer src.Close()
	return copyObject(r, target, src)
}

func copyObject(r *os.Root, target string, src io.Reader) error {
	f, err := r.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err == nil {
		_, err = io.Copy(f, src)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil && st != nil {
		// On an I/O failure remove only the object that we created. Never
		// repair a damaged pre-existing or externally replaced object.
		if current, e := r.Lstat(target); e == nil && os.SameFile(st, current) {
			err = errors.Join(err, r.Remove(target))
		}
	}
	return err
}

func storeObject(root, platformDir, rel, expected string) (string, int64, bool, error) {
	return (*metadataFlush)(nil).storeObject(root, platformDir, rel, expected)
}

func (b *metadataFlush) storeObject(root, platformDir, rel, expected string) (string, int64, bool, error) {
	src, err := openRegular(platformDir, rel)
	if err != nil {
		return "", 0, false, err
	}
	defer src.Close()
	r, err := checkedRoot(root)
	if err != nil {
		return "", 0, false, err
	}
	defer r.Close()
	if err = walkDir(r, objects, false); err != nil {
		return "", 0, false, err
	}
	// Skip writing a duplicate temporary payload when a verified object already
	// exists. Rehash the source as well, to detect drift after the plan.
	if expected != "" {
		name, err := objectPath(expected)
		if err != nil {
			return "", 0, false, err
		}
		if _, err = r.Lstat(filepath.FromSlash(name)); err == nil {
			if err := b.verifyObject(root, expected); err != nil {
				return "", 0, false, err
			}
			h := sha256.New()
			size, err := io.Copy(h, src)
			if err != nil {
				return "", 0, false, err
			}
			if hex.EncodeToString(h.Sum(nil)) != expected {
				return "", 0, false, fmt.Errorf("history source content changed: %q", rel)
			}
			return expected, size, false, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", 0, false, err
		}
	}
	h := sha256.New()
	tmp, size, err := b.stageBytes(r, objects, "object-", io.TeeReader(src, h))
	if err != nil {
		return "", 0, false, err
	}
	defer func() {
		if tmp != "" {
			_ = r.Remove(tmp)
		}
	}()
	digest := hex.EncodeToString(h.Sum(nil))
	if expected != "" && digest != expected {
		return "", 0, false, fmt.Errorf("history source content changed: %q", rel)
	}
	name, _ := objectPath(digest)
	dir := filepath.Dir(name)
	if err = b.walkDir(r, filepath.ToSlash(dir), true); err != nil {
		return "", 0, false, err
	}
	target := filepath.FromSlash(name)
	if err = exactName(r, target); err != nil {
		return "", 0, false, err
	}
	err = publishObject(r, tmp, target, r.Link)
	fresh := err == nil
	if !fresh && !errors.Is(err, fs.ErrExist) {
		return "", 0, false, fmt.Errorf("publish immutable history object: %w", err)
	}
	if err = r.Remove(tmp); err != nil {
		return "", 0, false, err
	}
	tmp = ""
	if err = b.verifyObject(root, digest); err != nil {
		return "", 0, false, err
	}
	if err = b.directory(filepath.Join(root, dir)); err != nil {
		return "", 0, false, err
	}
	if err = b.directory(filepath.Join(root, objects)); err != nil {
		return "", 0, false, err
	}
	return digest, size, fresh, nil
}
