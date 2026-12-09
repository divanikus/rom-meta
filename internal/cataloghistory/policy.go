package cataloghistory

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"rommeta/internal/catalogfs"
	"rommeta/internal/zipnames"
)

// Only card-owned data may enter recovery storage. Do not include offending
// values, ZIP member names or parser errors in diagnostics.
var (
	errIneligible = errors.New("unsupported history payload: expected card metadata, notes or catalog media")
	errPrivate    = errors.New("history blocked by possible credentials or private configuration")
	errBadPack    = errors.New("history blocked by an unsafe or invalid catalog archive")
	packName      = regexp.MustCompile(`^(metadata|(?:artwork|video|media)\.(?:gamelist\.)?[a-z0-9_-]+)\.zip$`)
	privatePart   = regexp.MustCompile(`(?i)^(?:secrets?|credentials?|private[_-]?key|api[_-]?key|tokens?|passwords?|config|bios|roms?)(?:[._-]|$)`)
	// Inspect assignments, private URLs and common secret markers without recording their values.
	secret = regexp.MustCompile(`(?i)(?:^|[\s{\[,;&?])["\x27]?(?:[a-z0-9]+[._-])*` +
		`(?:api[_-]?key|(?:access|refresh|auth)?token|(?:client)?secret|password|passwd|credentials?|` +
		`authorization|devpassword|sspassword|cookie|private[_-]?key)["\x27]?\s*[:=]` +
		`|[?&](?:key|ssid|devid|username|signature|x-amz-signature)=|://[^/\s@]+@` +
		`|-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----|\bbearer\s+[a-z0-9._+/-]{8,}` +
		`|\b(?:github_pat_|gh[pousr]_)[a-z0-9_]{20,}`)
)

func validatePayloadName(rel string) error {
	if err := safeRel(rel); err != nil {
		return errIneligible
	}
	if secret.MatchString(rel) {
		return errPrivate
	}
	if PlatformFile(rel) {
		return nil
	}
	_, name, ok := strings.Cut(rel, "/")
	if !ok {
		return errIneligible
	}
	if packName.MatchString(name) {
		_, provider, _ := strings.Cut(name, ".")
		if privatePart.MatchString(provider) {
			return errPrivate
		}
		return nil
	}
	return validateMemberName(name)
}

func validateMemberName(name string) error {
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || privatePart.MatchString(part) {
			return errPrivate
		}
	}
	if strings.HasPrefix(name, "media/") {
		switch strings.ToLower(path.Ext(name)) {
		case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp",
			".mp4", ".webm", ".mkv", ".avi", ".mov", ".flv", ".wmv", ".mpg", ".mpeg",
			".pdf", ".mp3", ".wav", ".ogg", ".flac", ".m4a":
			return nil
		}
		return errIneligible
	}
	// Older catalog bundles can carry nested release metadata.
	if !strings.Contains(name, "/") || strings.HasPrefix(name, "releases/") {
		switch strings.ToLower(path.Base(name)) {
		case "game.yaml", "fingerprints.yaml", "notes.txt", "readme.txt", "readme.md":
			return nil
		}
	}
	return errIneligible
}

func validatePayload(platformDir, rel string) error {
	_, err := validatedDigest(platformDir, rel)
	return err
}

// Keep one confined handle from payload validation through hashing. The
// resulting digest also pins the separate recovery-object copy.
func validatedDigest(platformDir, rel string) (string, error) {
	if err := validatePayloadName(rel); err != nil && !bindingName(rel) {
		return "", err
	}
	f, err := openRegular(platformDir, rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return "", err
	}
	_, name, _ := strings.Cut(rel, "/")
	h := sha256.New()
	stream := io.TeeReader(f, h)
	if packName.MatchString(name) {
		// zip.NewReader uses ReadAt and leaves the digest stream at byte zero.
		if err := validatePack(f, before.Size(), name); err != nil {
			return "", err
		}
	} else if err := checkMemberContent(stream, name, before.Size(), strings.HasPrefix(name, "media/")); err != nil {
		return "", err
	}
	if _, err = io.Copy(io.Discard, stream); err != nil {
		return "", err
	}
	after, err := f.Stat()
	if err != nil {
		return "", err
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return "", errors.New("history input changed during inspection")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validatePack(r io.ReaderAt, size int64, name string) error {
	// Reject prepended payloads accepted by the generic self-extracting ZIP reader.
	var sig [4]byte
	if _, err := r.ReadAt(sig[:], 0); err != nil || string(sig[:]) != "PK\x03\x04" {
		return errBadPack
	}
	z, err := zip.NewReader(r, size)
	if err != nil || len(z.File) == 0 || secret.MatchString(z.Comment) {
		return errBadPack
	}
	// Use the same CP437/UTF-8 decoding and source routing as catalogfs.
	seen := make(map[string]bool)
	names := make(map[string]string)
	dirs := make(map[string]bool)
	var total uint64
	var regular bool
	for _, m := range z.File {
		n := strings.TrimSuffix(zipnames.Name(m), "/")
		if secret.MatchString(n) {
			return errPrivate
		}
		if !utf8.ValidString(n) || safeRel(n) != nil || seen[n] || m.Flags&1 != 0 || m.Method != zip.Store && m.Method != zip.Deflate || secret.MatchString(m.Comment) {
			return errBadPack
		}
		seen[n] = true
		dir := m.Mode().IsDir()
		if !dir && !m.Mode().IsRegular() || m.UncompressedSize64 > uint64(catalogfs.MaxMemberSize) {
			return errBadPack
		}
		for p := n; p != "."; p = path.Dir(p) {
			k := strings.ToLower(p)
			wantDir := dir || p != n
			if prev, ok := names[k]; ok && (prev != p || dirs[k] != wantDir) {
				return errBadPack
			}
			names[k], dirs[k] = p, wantDir
		}
		if dir {
			if m.UncompressedSize64 != 0 || m.CompressedSize64 != 0 {
				return errBadPack
			}
			continue
		}
		want, err := catalogfs.PackName(n)
		if err != nil || want != name {
			return errBadPack
		}
		if err := validateMemberName(n); err != nil {
			return err
		}
		// Bound expansion across the entire pack as well as per member.
		regular = true
		total += m.UncompressedSize64
		if total > 4*uint64(catalogfs.MaxMemberSize) {
			return errBadPack
		}
		src, err := m.Open()
		if err != nil {
			return errBadPack
		}
		// Read through EOF so corrupt compressed data and CRC failures cannot be
		// accepted solely on the strength of the central directory.
		limited := &io.LimitedReader{R: src, N: int64(m.UncompressedSize64) + 1}
		err = checkMemberContent(limited, n, int64(m.UncompressedSize64), name != "metadata.zip")
		if err == nil {
			_, err = io.Copy(io.Discard, limited)
		}
		closeErr := src.Close()
		if err == errPrivate {
			return err
		}
		if err != nil || closeErr != nil || limited.N != 1 {
			return errBadPack
		}
	}
	if !regular {
		return errBadPack
	}
	return nil
}

func checkContent(r io.Reader, media bool) error {
	// Inspect the header of recognized binary media. Keep memory bounded for
	// videos and validate the entire text of YAML and note files.
	if media {
		head, err := io.ReadAll(io.LimitReader(r, 8192))
		if err != nil {
			return err
		}
		// A raw NUL cannot occur in URL userinfo. Scan every fragment so
		// unrelated :// and @ bytes in compressed media cannot form a URL.
		for fragment := range bytes.SplitSeq(head, []byte{0}) {
			if secret.Match(fragment) {
				return errPrivate
			}
		}
		typ := http.DetectContentType(head)
		switch {
		case strings.HasPrefix(typ, "image/"), strings.HasPrefix(typ, "audio/"), strings.HasPrefix(typ, "video/"), typ == "application/pdf",
			bytes.HasPrefix(head, []byte("FLV")), bytes.HasPrefix(head, []byte("fLaC")), bytes.HasPrefix(head, []byte("ID3")),
			bytes.HasPrefix(head, []byte{0x1a, 0x45, 0xdf, 0xa3}), bytes.HasPrefix(head, []byte{0x30, 0x26, 0xb2, 0x75}),
			bytes.HasPrefix(head, []byte{0, 0, 1, 0xba}), len(head) >= 8 && string(head[4:8]) == "ftyp":
			return nil
		case strings.HasPrefix(typ, "text/plain"):
			// Text placeholders follow the same credential checks as notes.
			r = io.MultiReader(bytes.NewReader(head), r)
		default:
			return errIneligible
		}
	}
	// Carry an overlap across blocks for keys, URLs and private-key markers.
	const overlap = 512
	block := make([]byte, 64*1024)
	carry := 0
	for {
		n, err := io.ReadFull(r, block[carry:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return err
		}
		chunk := block[:carry+n]
		if bytes.IndexByte(chunk, 0) >= 0 || bytes.IndexByte(chunk, 0x1a) >= 0 {
			return errIneligible
		}
		if secret.Match(chunk) {
			return errPrivate
		}
		if err != nil {
			return nil
		}
		carry = copy(block, chunk[len(chunk)-overlap:])
	}
}
