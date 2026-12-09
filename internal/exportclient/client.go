// Package exportclient builds frontend output from local ROMs and a remote catalog.
package exportclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"rommeta/internal/catalogapi"
	"rommeta/internal/exporter"
	"rommeta/internal/platformnames"
)

type Options struct {
	exporter.BatchOptions
	API, Token string
	HTTP       *http.Client
}

type Job struct {
	guards   []*exporter.InputGuard
	Batch    *exporter.BatchPlan
	Single   bool
	client   *client
	assets   map[string]catalogapi.ExportAsset
	progress func(string, string, int, int)
}

type client struct {
	chdHeaders    bool
	origin, token string
	http          *http.Client
	revision      string
}

func newClient(origin, token string, provided *http.Client) (*client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return nil, fmt.Errorf("--api must be an HTTP(S) origin without credentials, path, query or fragment")
	}
	if token != "" && len(token) < 32 {
		return nil, fmt.Errorf("ROMMETA_API_TOKEN, when set, needs at least 32 characters")
	}
	h := &http.Client{}
	if provided != nil {
		*h = *provided
	}
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return fmt.Errorf("API redirects are not followed") }
	return &client{origin: strings.TrimSuffix(origin, "/"), token: token, http: h}, nil
}

type apiError struct {
	status int
	catalogapi.ExportError
}

func (e *apiError) Error() string { return fmt.Sprintf("catalog API HTTP %d: %s", e.status, e.Message) }

func (c *client) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var data io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		if len(encoded) > 32<<20 {
			return nil, fmt.Errorf("export request exceeds 32 MiB")
		}
		data = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, data)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("catalog API request failed: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		defer response.Body.Close()
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		result := &apiError{status: response.StatusCode}
		if json.Unmarshal(message, &result.ExportError) != nil || result.Message == "" {
			result.Message = strings.TrimSpace(string(message))
		}
		return nil, result
	}
	return response, nil
}
func (c *client) json(ctx context.Context, method, path string, body, result any) error {
	response, err := c.request(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	limited := &io.LimitedReader{R: response.Body, N: (64 << 20) + 1}
	decoder := json.NewDecoder(limited)
	if err = decoder.Decode(result); err != nil {
		return fmt.Errorf("invalid catalog response: %w", err)
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF || limited.N == 0 {
		return fmt.Errorf("catalog response has trailing or excessive JSON")
	}
	return nil
}

func real(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func outputPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	parent := absolute
	tail := []string{}
	for {
		_, err = os.Lstat(parent)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		next := filepath.Dir(parent)
		if next == parent {
			return "", err
		}
		tail = append(tail, filepath.Base(parent))
		parent = next
	}
	parent, err = real(parent)
	if err != nil {
		return "", err
	}
	for i := len(tail) - 1; i >= 0; i-- {
		parent = filepath.Join(parent, tail[i])
	}
	return parent, nil
}

func (c *client) platforms(ctx context.Context) (*exporter.PlatformSelector, error) {
	var capabilities struct {
		SchemaVersion  int                       `json:"schema_version"`
		ExportVersion  int                       `json:"export_schema_version"`
		ExportFeatures []string                  `json:"export_features"`
		Mode           string                    `json:"mode"`
		Platforms      []exporter.LookupPlatform `json:"platforms"`
	}
	if err := c.json(ctx, "GET", "/v1/platforms", nil, &capabilities); err != nil {
		return nil, err
	}
	if capabilities.SchemaVersion != 1 || capabilities.ExportVersion != 1 || capabilities.Mode != "catalog" || capabilities.Platforms == nil {
		return nil, fmt.Errorf("API must serve catalog mode with network export capabilities")
	}
	for _, feature := range capabilities.ExportFeatures {
		if feature == "chd-header-v1" {
			c.chdHeaders = true
		}
	}
	return exporter.NewPlatformSelector(platformnames.DefaultRegistry(), capabilities.Platforms), nil
}

// ListPlatforms reads capabilities only; it never observes ROMs or fetches assets.
func ListPlatforms(ctx context.Context, options Options) (*exporter.PlatformSelector, error) {
	c, err := newClient(options.API, options.Token, options.HTTP)
	if err != nil {
		return nil, err
	}
	return c.platforms(ctx)
}

func Build(ctx context.Context, options Options) (*Job, error) {
	target, err := exporter.NormalizeTarget(options.Target)
	if err != nil {
		return nil, err
	}
	modes := 0
	if options.Platform != "" {
		modes++
	}
	if options.All {
		modes++
	}
	if len(options.Systems) > 0 {
		modes++
	}
	if modes != 1 || options.ROMRoot == "" || options.Out == "" || options.Limit < 0 {
		return nil, fmt.Errorf("network export needs --rom-root, --out and exactly one of --platform, --platforms or --all")
	}
	c, err := newClient(options.API, options.Token, options.HTTP)
	if err != nil {
		return nil, err
	}
	root, err := real(options.ROMRoot)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("ROM root must be a directory")
	}
	out, err := outputPath(options.Out)
	if err != nil {
		return nil, err
	}
	if within(root, out) || within(out, root) {
		return nil, fmt.Errorf("output must be outside ROM trees")
	}
	selector, err := c.platforms(ctx)
	if err != nil {
		return nil, err
	}
	profile := ""
	if options.ProfilePath != "" {
		data, err := os.ReadFile(options.ProfilePath)
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("export profile is empty")
		}
		if len(data) > 1<<20 {
			return nil, fmt.Errorf("export profile exceeds 1 MiB")
		}
		profile = string(data)
	}
	profile, launchBoxPolicy, err := exporter.ClientExportProfile(profile)
	if err != nil {
		return nil, err
	}
	batch := &exporter.BatchPlan{SchemaVersion: 1, Target: target, ROMRoot: root, Out: out, Plans: []*exporter.Plan{}, Skipped: []exporter.SkippedSystem{}}
	job := &Job{Batch: batch, Single: options.Platform != "", client: c, assets: map[string]catalogapi.ExportAsset{}, progress: options.Progress}
	var selectedFolders []exporter.FolderSelection
	if job.Single {
		selection, catalog, err := selector.Single(options.Platform, root)
		if err != nil {
			return nil, err
		}
		selectedFolders = []exporter.FolderSelection{{Selection: selection, Catalog: catalog}}
	} else {
		selectedFolders, batch.Skipped, err = selector.Folders(root, options.Systems, options.All)
		if err != nil {
			return nil, err
		}
	}
	for _, chosen := range selectedFolders {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		selection := chosen.Selection
		system, folder := selection.System, selection.Folder
		selected := struct{ platform, system string }{chosen.Catalog, system}
		skip := func(reason string) {
			batch.Skipped = append(batch.Skipped, exporter.SkippedSystem{System: filepath.Base(folder), Reason: reason})
		}
		child := options.Options
		child.Context = ctx
		child.ROMRoot, child.System = folder, system
		child.LegacyOnly = !selector.GenericExportAvailable(chosen.Catalog)
		child.HashROMs = options.HashROMs || !c.chdHeaders
		if options.Progress != nil {
			child.Progress = func(stage, name string, current, total int) {
				options.Progress(system+" / "+stage, name, current, total)
			}
		}
		observations, err := exporter.ObserveExport(child)
		if err != nil {
			if !job.Single && exporter.IsEmptyExport(err) {
				skip(err.Error())
				continue
			}
			return nil, err
		}
		plan := &exporter.Plan{PlatformName: selection.Name, PlatformSelection: selection, SchemaVersion: 1, Target: "es-de", Platform: selected.platform, System: system, ROMRoot: folder, Out: out, SourceAPI: c.origin, Records: []exporter.Record{}}
		for offset := 0; offset < len(observations); offset += 100 {
			end := offset + 100
			if end > len(observations) {
				end = len(observations)
			}
			if options.Progress != nil {
				options.Progress(system+" / API", selected.platform, offset, len(observations))
			}
			request := catalogapi.ExportRequest{Platform: selected.platform, System: system, Inputs: observations[offset:end], ArcadeSnapshot: options.ArcadeSnapshot, Profile: profile, Revision: c.revision}
			response, observed, requestErr := c.exportBatch(ctx, request, child)
			if err = requestErr; err != nil {
				var apiErr *apiError
				if !job.Single && offset == 0 && errors.As(err, &apiErr) && apiErr.status == http.StatusConflict && apiErr.Code == "snapshot_required" {
					skip("MAME snapshot selection required; use --arcade-snapshot")
					plan = nil
					break
				}
				return nil, err
			}
			if offset == 0 {
				plan.Profile = response.Plan.Profile
			} else if !reflect.DeepEqual(plan.Profile, response.Plan.Profile) {
				return nil, fmt.Errorf("export policy changed between batches")
			}
			for i, record := range response.Plan.Records {
				if err = job.remember(folder, system, observed[i]); err != nil {
					return nil, err
				}
				plan.Records = append(plan.Records, record)
				for _, media := range record.Media {
					asset := response.Assets[media.SourcePath]
					if old, ok := job.assets[media.SourcePath]; ok && old != asset {
						return nil, fmt.Errorf("selected source asset changed during export")
					}
					job.assets[media.SourcePath] = asset
				}
			}
			if options.Progress != nil {
				options.Progress(system+" / API", selected.platform, end, len(observations))
			}
		}
		if plan != nil {
			if options.Progress != nil {
				options.Progress("frontend projection", system, 0, 0)
			}
			plan.Profile.LaunchBox = launchBoxPolicy
			if err = exporter.FinalizeExport(plan); err != nil {
				return nil, err
			}
			if err = exporter.ProjectTarget(plan, target); err != nil {
				return nil, err
			}
			batch.Plans = append(batch.Plans, plan)
		}
	}
	return job, nil
}

// Validate coverage against the inputs the client actually observed.
// Slot membership is a catalog decision, never permission to add files.
func validateDiscCoverage(input exporter.ExportInput, record *exporter.Record) error {
	c := record.DiscCoverage
	single := record.MatchedBy == "disc-hash" || record.MatchedBy == "disc-chd-header"
	if single && (c == nil || record.Status != "matched" || record.MatchedBy == "disc-hash" && input.Kind != "payload" || record.MatchedBy == "disc-chd-header" && input.Disc == nil) {
		return fmt.Errorf("API changed single-disc evidence")
	}
	if c == nil {
		return nil
	}
	if c.Unresolved {
		if record.Status != "ambiguous" || len(c.Present)+len(c.Missing) != 0 {
			return fmt.Errorf("invalid unresolved disc coverage")
		}
		return nil
	}
	count := 1
	switch input.Kind {
	case "playlist":
		count = len(input.Parts)
	case "catalog":
		count = len(input.Catalog.Files)
	case "payload", "disc":
		if record.Status == "matched" && !single {
			return fmt.Errorf("API changed disc coverage proof")
		}
	default:
		return fmt.Errorf("unexpected disc coverage")
	}
	total := len(c.Present) + len(c.Missing)
	if count == 0 || len(c.Present) != count || total > 32 {
		return fmt.Errorf("API changed disc coverage count")
	}
	seen := [33]bool{}
	required, optional := false, false
	for i, group := range [][]exporter.DiscPosition{c.Present, c.Missing} {
		for _, slot := range group {
			if slot.Number < 0 || slot.Number > total || seen[slot.Number] || i == 1 && (slot.Disc != "" || record.Status == "matched" && !slot.Optional) {
				return fmt.Errorf("invalid disc coverage slot")
			}
			seen[slot.Number] = true
			optional = optional || slot.Optional
			required = required || !slot.Optional
		}
	}
	if total == 1 && c.Present[0].Card != "" {
		return fmt.Errorf("single disc must be local")
	}
	// Required-only pairs can report an isolated installer as incomplete.
	incomplete := count == 1 && record.Status == "ambiguous" && len(c.Missing) > 0
	if (!optional && total > 1 && !incomplete) || !required || seen[0] && seen[total] || record.Status == "matched" && input.Kind == "playlist" && c.Present[0].Optional {
		return fmt.Errorf("invalid disc coverage")
	}
	return nil
}

func validateRecord(input exporter.ExportInput, record *exporter.Record, system string, assets map[string]catalogapi.ExportAsset) error {
	record.InputGuard = input.Guard
	if record.ROM != input.ROM || !exporter.ValidInputPath(record.ROM) {
		return fmt.Errorf("API changed ROM identity")
	}
	switch record.Status {
	case "matched", "unmatched", "ambiguous", "unsupported":
	default:
		return fmt.Errorf("invalid export status")
	}
	if (record.Addon != nil || record.AddonFor != "") && (record.Status != "unsupported" || record.Game != "" || record.Edition != "" || record.Release != "" || record.MetadataRelease != "" || record.Variant != "" || record.MatchedBy != "" || len(record.Media) > 0) {
		return fmt.Errorf("API promoted an add-on to a game")
	}
	if err := validateDiscCoverage(input, record); err != nil {
		return err
	}
	if input.Kind == "unsupported" {
		if record.Status != "unsupported" || record.SHA1 != "" || len(record.Playlist) > 0 || len(record.Media) > 0 {
			return fmt.Errorf("API changed unsupported input")
		}
	} else if input.Kind == "disc" {
		if record.Representation != "chd-container" || record.Payload != nil || !reflect.DeepEqual(input.Disc, record.Disc) || record.Size != discInputSize(input) || record.SHA1 != "" || record.Member != "" || record.Catalog != nil || record.Status == "matched" && record.MatchedBy != "name" && record.MatchedBy != "game-name" && record.MatchedBy != "variant-chd-header" && record.MatchedBy != "disc-chd-header" {
			return fmt.Errorf("API changed bounded CHD evidence")
		}
	} else if input.Kind == "catalog" {
		if record.Representation != "catalog-name-stat" || record.SourceOnly != exporter.ROMSetSourceOnly(input) || !reflect.DeepEqual(input.Catalog, record.Catalog) || record.Size != catalogInputSize(input) || record.Payload != nil || record.Disc != nil || record.SHA1 != "" || record.Member != "" || record.Status == "matched" && record.MatchedBy != "catalog-name" && record.MatchedBy != "game-name" {
			return fmt.Errorf("API changed ROM-set name/stat evidence")
		}
	} else {
		if record.Size != input.Proof.Size || record.SHA1 != input.Proof.SHA1 || record.Member != input.Proof.Member {
			return fmt.Errorf("API changed local input proof")
		}
		switch input.Kind {
		case "payload":
			if !reflect.DeepEqual(input.Disc, record.Disc) {
				return fmt.Errorf("API changed CHD header observation")
			}
			if record.Payload == nil || !record.Payload.Equal(input.Proof) {
				return fmt.Errorf("API changed payload evidence")
			}
		case "arcade":
			if record.Status == "matched" && record.MatchedBy != "arcade-set-name" {
				return fmt.Errorf("MAME set name cannot become payload proof")
			}
		case "serial":
			if record.Status == "matched" && record.MatchedBy != "name" && record.MatchedBy != "game-name" {
				return fmt.Errorf("serial title cannot become payload proof")
			}
		}
	}
	if input.Kind == "playlist" {
		record.LaunchFile = filepath.ToSlash(filepath.Join(input.ROM, filepath.Base(input.ROM)))
		if len(record.Playlist) > len(input.Parts) || record.Status == "matched" && len(record.Playlist) != len(input.Parts) {
			return fmt.Errorf("API changed playlist membership")
		}
		for i, part := range record.Playlist {
			proof := input.Parts[i]
			if part.ROM != proof.ROM {
				return fmt.Errorf("API changed playlist member")
			}
			if proof.Kind == "disc" {
				if part.Size != discInputSize(proof) || part.SHA1 != "" || !reflect.DeepEqual(part.Disc, proof.Disc) || part.MatchedBy != "name" && part.MatchedBy != "game-name" && part.MatchedBy != "variant-chd-header" && part.MatchedBy != "disc-chd-header" {
					return fmt.Errorf("API changed playlist CHD evidence")
				}
			} else if part.Size != proof.Proof.Size || part.SHA1 != proof.Proof.SHA1 || part.Disc != nil {
				return fmt.Errorf("API changed playlist member")
			}
		}
	} else if record.LaunchFile != "" || len(record.Playlist) > 0 {
		return fmt.Errorf("unexpected API playlist")
	}
	for role, media := range record.Media {
		if record.Status != "matched" || !exporter.ValidInputPath(record.Game) || !exporter.ValidInputPath(media.SourcePath) || !strings.HasPrefix(media.SourcePath, record.Game+"/") {
			return fmt.Errorf("invalid selected media source")
		}
		asset, ok := assets[media.SourcePath]
		digest, err := hex.DecodeString(asset.SHA256)
		id := strings.TrimPrefix(asset.URI, "/v1/assets/")
		if !ok || len(digest) != 32 || err != nil || len(id) != 64 || asset.URI != "/v1/assets/"+id || asset.Size != media.Size || asset.Size < 0 || media.SHA256 != asset.SHA256 {
			return fmt.Errorf("invalid SHA-bound export asset")
		}
		if _, err = hex.DecodeString(id); err != nil {
			return fmt.Errorf("invalid asset URI")
		}
		media.OutputPath, err = exporter.ExportOutputPath(system, *record, role, filepath.Ext(media.SourcePath))
		if err != nil {
			return err
		}
		record.Media[role] = media
	}
	return nil
}

func (j *Job) remember(root, system string, input exporter.ExportInput) error {
	guard := input.Guard
	if guard == nil {
		var err error
		guard, err = exporter.CaptureInputGuard(root, input)
		if err != nil {
			return err
		}
	}
	j.guards = append(j.guards, guard)
	return nil
}
func (j *Job) fresh(ctx context.Context) error {
	for _, guard := range j.guards {
		if err := guard.Check(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Apply streams only selected media into a temporary cache and reuses the normal
// staged writer. It never installs a frontend or changes input files.
func (j *Job) Apply(ctx context.Context) error {
	if len(j.Batch.Plans) == 0 {
		return fmt.Errorf("no systems with selected inputs; no package created")
	}
	if _, err := os.Lstat(j.Batch.Out); err == nil {
		return fmt.Errorf("output already exists; choose a new directory")
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := j.fresh(ctx); err != nil {
		return err
	}
	cache, err := os.MkdirTemp("", "rommeta-export-media-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(cache)
	paths := make([]string, 0, len(j.assets))
	for path := range j.assets {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	mediaPaths := map[string]string{}
	downloaded := map[string]int64{}
	for i, path := range paths {
		if err = ctx.Err(); err != nil {
			return err
		}
		asset := j.assets[path]
		if j.progress != nil {
			j.progress("download", path, i+1, len(paths))
		}
		if size, ok := downloaded[asset.SHA256]; ok {
			if size != asset.Size {
				return fmt.Errorf("inconsistent asset size")
			}
		} else {
			response, err := j.client.request(ctx, "GET", asset.URI, nil)
			if err != nil {
				return err
			}
			file, err := os.OpenFile(filepath.Join(cache, asset.SHA256), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				response.Body.Close()
				return err
			}
			hash := sha256.New()
			n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, asset.Size+1))
			closeErr := file.Close()
			response.Body.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if n != asset.Size || hex.EncodeToString(hash.Sum(nil)) != asset.SHA256 {
				return fmt.Errorf("asset size/SHA256 differs from export plan")
			}
			downloaded[asset.SHA256] = asset.Size
		}
		mediaPaths[path] = asset.SHA256
	}
	if err = j.fresh(ctx); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	for _, plan := range j.Batch.Plans {
		plan.MediaRoot, plan.MediaPaths, plan.Context = cache, mediaPaths, ctx
	}
	if j.Single {
		return exporter.Apply(j.Batch.Plans[0], j.progress)
	}
	return exporter.ApplyBatch(j.Batch, j.progress)
}

func catalogInputSize(input exporter.ExportInput) int64 {
	var size int64
	for _, file := range input.Catalog.Files {
		size += file.Size
	}
	return size
}
