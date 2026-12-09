package serveui

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"rommeta/internal/catalogchanges"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/dat"
	"rommeta/internal/exporter"
)

const maxDATUpload = 256 << 20
const maxDATExpanded = 512 << 20

type importSummary struct {
	History      *catalogfold.MutationResult `json:"history,omitempty"`
	inputStamp   string
	Schema       int               `json:"schema"`
	Editions     int               `json:"editions,omitempty"`
	Discs        int               `json:"discs,omitempty"`
	Variants     int               `json:"variants,omitempty"`
	Dataset      string            `json:"dataset"`
	Format       string            `json:"format"`
	Authority    string            `json:"authority"`
	Platform     string            `json:"platform"`
	Games        int               `json:"games"`
	Releases     int               `json:"releases"`
	Fingerprints int               `json:"fingerprints"`
	Added        int               `json:"added"`
	Reconciled   int               `json:"reconciled"`
	Action       string            `json:"action"`
	Conflicts    []string          `json:"conflicts,omitempty"`
	Samples      []dat.GameSample  `json:"samples,omitempty"`
	Written      int               `json:"written"`
	DiscSets     dat.DiscSetReport `json:"disc_sets"`
}

// DAT history is an import option, never accepted on unrelated operation routes.
type datImportAction struct {
	ID       string `json:"id"`
	Revision int    `json:"revision"`
	Member   string `json:"member,omitempty"`
	Platform string `json:"platform,omitempty"`
	History  bool   `json:"history,omitempty"`
}

type importAction struct {
	ID       string `json:"id"`
	Revision int    `json:"revision"`
	Member   string `json:"member,omitempty"`
	Platform string `json:"platform,omitempty"`
}

func summarizeImport(result dat.ImportResult) *importSummary {
	return &importSummary{Schema: result.Schema, Editions: result.EditionCount, Discs: result.DiscCount, Variants: result.VariantCount, Dataset: result.Plan.DatasetName, Format: result.Plan.Format, Authority: result.Plan.Authority,
		Platform: filepath.Base(result.PlatformPath), Games: result.GameBundleCount, Releases: result.ReleaseCount, Fingerprints: result.FingerprintCount,
		Added: result.Changes.Added, Reconciled: result.Changes.Reconciled, Action: result.Changes.Action, Conflicts: result.Changes.Conflicts, Samples: result.SampleGames, Written: result.WrittenFileCount, DiscSets: result.DiscSets}
}
func uploadMembers(path string) ([]string, error) {
	if strings.ToLower(filepath.Ext(path)) != ".zip" {
		return nil, nil
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read ZIP: %w", err)
	}
	defer archive.Close()
	var members []string
	seen := map[string]bool{}
	for _, file := range archive.File {
		ext := strings.ToLower(filepath.Ext(file.Name))
		if file.FileInfo().IsDir() || (ext != ".dat" && ext != ".xml") {
			continue
		}
		if file.UncompressedSize64 > maxDATExpanded {
			return nil, fmt.Errorf("DAT member exceeds the 512 MiB expanded limit")
		}
		if seen[file.Name] {
			return nil, fmt.Errorf("ZIP contains duplicate DAT member names")
		}
		seen[file.Name] = true
		members = append(members, file.Name)
		if len(members) > 256 {
			return nil, fmt.Errorf("ZIP contains more than 256 DAT members; upload a smaller archive")
		}
	}
	if len(members) == 0 {
		return nil, fmt.Errorf("ZIP contains no .dat or .xml files")
	}
	sort.Strings(members)
	return members, nil
}
func (s *server) importUpload(w http.ResponseWriter, r *http.Request) {
	if !s.catalogWriteAllowed(w, r) {
		return
	}
	// A slower local upload must not inherit the listener's short request timeout.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(30 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, maxDATUpload+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, 415, fmt.Errorf("upload one DAT/XML/ZIP file as multipart/form-data"))
		return
	}
	s.operationsMu.Lock()
	s.expireOperationsLocked()
	if len(s.operations)+s.uploads >= maxLibraryOperations {
		s.operationsMu.Unlock()
		writeError(w, 409, fmt.Errorf("dismiss an old operation before uploading another DAT"))
		return
	}
	s.uploads++
	s.operationsMu.Unlock()
	defer func() { s.operationsMu.Lock(); s.uploads--; s.operationsMu.Unlock() }()
	runtime := filepath.Join(s.realRoot, ".rommeta")
	if err = os.MkdirAll(runtime, 0755); err != nil {
		writeError(w, 500, err)
		return
	}
	info, err := os.Lstat(runtime)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		writeError(w, 400, fmt.Errorf("catalog runtime directory is unavailable or a symlink"))
		return
	}
	dir, err := os.MkdirTemp(runtime, "web-import-")
	if err != nil {
		writeError(w, 500, err)
		return
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	var filename, path string
	for {
		part, e := reader.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			writeError(w, 400, e)
			return
		}
		if part.FormName() != "file" || part.FileName() == "" || filename != "" {
			_ = part.Close()
			writeError(w, 400, fmt.Errorf("send exactly one file"))
			return
		}
		filename = part.FileName()
		if len(filename) > 180 || strings.ContainsAny(filename, "/\\\x00\r\n") || filename == "." || filename == ".." {
			writeError(w, 400, fmt.Errorf("invalid upload filename"))
			return
		}
		ext := strings.ToLower(filepath.Ext(filename))
		if ext != ".dat" && ext != ".xml" && ext != ".zip" {
			writeError(w, 400, fmt.Errorf("choose a supported XML DAT (.dat or .xml), or ZIP"))
			return
		}
		path = filepath.Join(dir, filename)
		file, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			writeError(w, 500, e)
			return
		}
		n, e := io.Copy(file, io.LimitReader(part, maxDATUpload+1))
		closeErr := file.Close()
		_ = part.Close()
		if e != nil || closeErr != nil || n == 0 || n > maxDATUpload {
			writeError(w, 400, fmt.Errorf("upload failed or exceeded 256 MiB; send the file again"))
			return
		}
	}
	if filename == "" {
		writeError(w, 400, fmt.Errorf("choose a file to upload"))
		return
	}
	members, err := uploadMembers(path)
	if err != nil {
		writeError(w, 400, err)
		return
	}
	op := &libraryOperation{ID: operationID(), Kind: "dat-import", Filename: filename, State: "needs_selection", Created: time.Now().UTC(), Updated: time.Now().UTC(), Revision: 1, Members: members, path: path, dir: dir}
	if len(members) == 1 {
		op.Member = members[0]
	}
	s.operationsMu.Lock()
	if s.operations == nil {
		s.operations = map[string]*libraryOperation{}
	}
	s.operations[op.ID] = op
	s.operationsMu.Unlock()
	keep = true
	if len(members) < 2 {
		if err := s.beginImport(op.ID, 1, op.Member, "", false, false); err != nil {
			s.changeOperation(op.ID, func(current *libraryOperation) { current.Error = s.importError(err, *current) })
		}
	}
	snapshot, _ := s.operationSnapshot(op.ID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, snapshot)
}
func (s *server) importPlan(w http.ResponseWriter, r *http.Request) {
	var input datImportAction
	if !s.editRequest(w, r, &input) {
		return
	}
	if err := s.beginImport(input.ID, input.Revision, input.Member, input.Platform, false, input.History); err != nil {
		writeError(w, 409, err)
		return
	}
	op, _ := s.operationSnapshot(input.ID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, op)
}
func (s *server) importApply(w http.ResponseWriter, r *http.Request) {
	var input datImportAction
	if !s.editRequest(w, r, &input) {
		return
	}
	if err := s.beginImport(input.ID, input.Revision, "", "", true, input.History); err != nil {
		writeError(w, 409, err)
		return
	}
	op, _ := s.operationSnapshot(input.ID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, op)
}
func (s *server) beginImport(id string, revision int, member, platform string, apply, history bool) error {
	s.operationsMu.Lock()
	op := s.operations[id]
	if op == nil {
		s.operationsMu.Unlock()
		return fmt.Errorf("operation no longer exists; upload the DAT again")
	}
	if op.Kind != "dat-import" {
		s.operationsMu.Unlock()
		return fmt.Errorf("this operation is not a DAT import")
	}
	// A repeated accepted command is a lookup, never a second worker.
	if operationBusyState(op.State) || (apply && op.State == "succeeded") {
		s.operationsMu.Unlock()
		return nil
	}
	if op.Revision != revision {
		s.operationsMu.Unlock()
		return fmt.Errorf("the plan changed; review the current operation")
	}
	if apply && op.State != "ready" {
		s.operationsMu.Unlock()
		return fmt.Errorf("prepare and review the import plan first")
	}
	if apply && history != (op.Summary != nil && op.Summary.History != nil) {
		s.operationsMu.Unlock()
		return fmt.Errorf("history option changed; prepare and review the import plan again")
	}
	if !apply {
		if strings.TrimSpace(platform) != "" && !catalogedit.Component(platform) {
			s.operationsMu.Unlock()
			return fmt.Errorf("invalid platform name")
		}
		if len(op.Members) > 0 {
			found := false
			for _, name := range op.Members {
				if name == member {
					found = true
				}
			}
			if !found {
				s.operationsMu.Unlock()
				return fmt.Errorf("select a DAT from this ZIP")
			}
		} else if member != "" {
			s.operationsMu.Unlock()
			return fmt.Errorf("this file is not a ZIP")
		}
	}
	if !s.editMu.TryLock() {
		s.operationsMu.Unlock()
		return fmt.Errorf("another catalog operation is running; try again when it finishes")
	}
	unlock, err := catalogedit.Lock(s.root)
	if err != nil {
		s.editMu.Unlock()
		s.operationsMu.Unlock()
		return err
	}
	stamp, stampErr := s.importStamp()
	if stampErr != nil || (apply && stamp != op.stamp) {
		unlock()
		s.editMu.Unlock()
		s.operationsMu.Unlock()
		return fmt.Errorf("library or import settings changed; prepare the plan again")
	}
	if !apply {
		op.Member = member
		op.Platform = strings.TrimSpace(platform)
		op.Revision++
		op.Summary = nil
		op.stamp = stamp
		op.State = "planning"
	} else {
		op.State = "importing"
	}
	op.Error = ""
	op.Warning = ""
	op.Progress = dat.ImportProgress{Stage: op.State}
	op.Updated = time.Now().UTC()
	snapshot := *op
	s.operationsMu.Unlock()
	go func() {
		// A client can apply as soon as it observes "ready". Finish releasing
		// both writer locks before publishing a terminal or actionable state.
		finish := s.runImport(snapshot, apply, history, unlock)
		s.changeOperation(snapshot.ID, finish)
	}()
	return nil
}
func (s *server) runImport(op libraryOperation, apply, history bool, unlock func()) func(*libraryOperation) {
	defer s.editMu.Unlock()
	defer unlock()
	// Test seam uses the same progress callback and deterministic disconnect checks.
	run := s.datImport
	if run == nil {
		run = dat.Import
	}
	options, err := dat.LibraryOptions(dat.ImportOptions{DataRoot: s.root, MemberPath: op.Member, PlatformOverride: op.Platform, Apply: apply})
	var result dat.ImportResult
	var recorded catalogfold.MutationResult
	var stamp string
	var batch *catalogchanges.Batch
	if err == nil {
		options.Progress = func(p dat.ImportProgress) {
			s.changeOperation(op.ID, func(current *libraryOperation) { current.Progress = p })
		}
		format, e := dat.DetectFormat(op.path, op.Member)
		err = e
		if err == nil && format == "mame-listxml" {
			err = fmt.Errorf("MAME listxml needs the classified arcade workflow. Use rom-meta dat import with the CLI; this browser importer accepts ordinary XML DATs")
		}
	}
	if err == nil {
		if apply {
			batch = catalogchanges.Begin(exporter.RefreshPlatformIndex)
		}
		options.Prepare = func(platform string, schema int) (dat.PlatformStage, error) {
			var e error
			stamp, e = s.recordedImportStamp(op.path, platform)
			if e != nil {
				return nil, e
			}
			if apply && (op.Summary == nil || op.Summary.inputStamp != stamp || op.Summary.Schema != schema) {
				return nil, fmt.Errorf("DAT or destination changed; prepare the import plan again")
			}
			return catalogfold.ImportStage(context.Background(), s.root, "web", schema, apply, history, func(r catalogfold.MutationResult) { recorded = r }), nil
		}
		result, err = run(op.path, options)
		if history && apply && !recorded.Published {
			result.WrittenFileCount = 0
		}
	}
	warning := ""
	if batch != nil {
		if e := batch.Finish(); e != nil {
			warning = e.Error()
		}
	}
	if apply {
		s.summaryMu.Lock()
		s.summaries = nil
		s.summaryMu.Unlock()
	}
	if err == nil && !apply {
		err = dat.ValidateImportPlan(result.Plan)
	}
	if recorded.Published && err != nil {
		// Publication already happened. A retry must not start a new import.
		warning += " " + s.importError(err, op)
		err = nil
	}
	if apply && err == nil {
		if cleanupErr := os.RemoveAll(op.dir); cleanupErr != nil {
			warning += " Uploaded file cleanup: " + s.importError(cleanupErr, op)
		}
	}
	return func(current *libraryOperation) {
		current.Warning = warning
		if result.PlatformPath != "" {
			current.Summary = summarizeImport(result)
			current.Summary.inputStamp = stamp
			if history {
				current.Summary.History = &recorded
			}
		}
		if err != nil {
			current.Error = s.importError(err, op)
			current.State = "failed"
			return
		}
		if len(result.Changes.Conflicts) > 0 {
			current.State = "needs_review"
			return
		}
		if !apply {
			current.State = "ready"
			return
		}
		current.State = "succeeded"
		current.Progress = dat.ImportProgress{Stage: "complete", Current: result.GameBundleCount, Total: result.GameBundleCount}
	}
}
func (s *server) importError(err error, op libraryOperation) string {
	message := err.Error()
	message = strings.ReplaceAll(message, op.dir, "uploaded DAT")
	message = strings.ReplaceAll(message, s.realRoot, "library")
	message = strings.ReplaceAll(message, s.root, "library")
	return message
}

func (s *server) importStamp() (string, error) {
	hash := sha256.New()
	for _, name := range []string{catalogchanges.RevisionFile, "config/catalog.yaml", "config/platforms.yaml"} {
		data, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(name)))
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		hash.Write([]byte(name))
		hash.Write(data)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// The ordinary operation stamp detects RomMeta writes and settings changes.
// DAT approval also binds the exact uploaded file and manual edits to
// platform inputs, even when no revision marker has changed.
func (s *server) recordedImportStamp(path, platform string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	rev, err := catalogtxn.Revision(context.Background(), filepath.Join(s.root, "platforms", platform))
	if os.IsNotExist(err) {
		rev = "absent"
	} else if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x/%s/%s", h.Sum(nil), platform, rev), nil
}
