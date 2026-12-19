package serveui

import (
	"strings"
	"sync"

	"rommeta/internal/appinfo"
	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogstate"
	"rommeta/internal/curation"
	"rommeta/internal/httpdocs"
	"rommeta/internal/librarysettings"
)

var browserSpecOnce sync.Once
var browserSpec any

func browserOpenAPI() any {
	browserSpecOnce.Do(func() {
		s := httpdocs.NewSchemas()
		str := httpdocs.Schema{"type": "string"}
		platform := httpdocs.Query("platform", "Exact platform folder; CLI aliases are fallback.", true, str)
		readFailure := httpdocs.Response("Read or parse failure.", s.Ref(errorResponse{}))
		op := func(summary, description string, parameters []httpdocs.Schema, response httpdocs.Schema) httpdocs.Schema {
			if parameters == nil {
				parameters = []httpdocs.Schema{}
			}
			return httpdocs.Schema{"summary": summary, "description": description, "parameters": parameters, "responses": httpdocs.Schema{"200": httpdocs.Response("Success", response), "400": httpdocs.Response("Invalid parameters", s.Ref(errorResponse{})), "404": httpdocs.Response("Resource not found", s.Ref(errorResponse{})), "500": readFailure}}
		}
		paths := httpdocs.Schema{
			"/api":           httpdocs.Schema{"get": op("Endpoint index", "Discover browser endpoints; the shared server adds consumer API v1 routes.", nil, httpdocs.Schema{"type": "object", "additionalProperties": true})},
			"/api/platforms": httpdocs.Schema{"get": op("List platform folders and game counts", "Directory enumeration only; does not read every game document.", nil, s.Ref([]platformItem{}))},
			"/api/games":     httpdocs.Schema{"get": op("List names or game summaries", "Use names=1 for fast folder discovery. Repeat game up to 32 times for bounded summaries. Without either, reads every game in the platform. Per-card errors use summary_error.", []httpdocs.Schema{platform, httpdocs.Query("names", "Use 1 for names only.", false, httpdocs.Schema{"type": "string", "enum": []string{"1"}}), httpdocs.Schema{"name": "game", "in": "query", "description": "Folders to summarize (repeat the query parameter).", "style": "form", "explode": true, "schema": httpdocs.Schema{"type": "array", "maxItems": 32, "items": str}}}, s.Ref(gamesResponse{}))},
			"/api/game":      httpdocs.Schema{"get": op("Read a game card", "Stored game fields over the source overview, full catalog YAML, original evidence and local media URLs. Reads only the selected card; no export policy is applied.", []httpdocs.Schema{platform, httpdocs.Query("game", "Exact game folder.", true, str)}, s.Ref(gameResponse{}))},
			"/api/stats":     httpdocs.Schema{"get": op("Scan catalog statistics", "Expensive metadata/media inventory scan; no writable acquisition cache or media payload reads. Omit platform to scan the whole catalog. Cancellation stops between bounded game batches after in-flight filesystem calls. stream=1 emits progress frames followed by one result or error frame; after streaming begins, errors retain HTTP 200.", []httpdocs.Schema{httpdocs.Query("platform", "Optional exact platform folder.", false, str), httpdocs.Query("stream", "1 enables newline-delimited progress/result/error frames.", false, httpdocs.Schema{"type": "string", "enum": []string{"1"}})}, s.Ref(catalogstate.Status{}))},
			"/media":         httpdocs.Schema{"get": httpdocs.Schema{"summary": "Read local media", "description": "Use a path returned by /api/game. Paths outside catalog media are rejected. Opening a packed video may materialize it; videos are opened only on explicit play.", "parameters": []httpdocs.Schema{httpdocs.Query("path", "Catalog-relative media path.", true, str)}, "responses": httpdocs.Schema{"200": httpdocs.Schema{"description": "Media bytes", "content": httpdocs.Schema{"application/octet-stream": httpdocs.Schema{"schema": httpdocs.Schema{"type": "string", "format": "binary"}}}}, "400": httpdocs.Response("Invalid media path", s.Ref(errorResponse{})), "404": httpdocs.Response("Media not found", s.Ref(errorResponse{}))}}},
		}
		paths["/api/fingerprints"] = httpdocs.Schema{"get": op("Read registered file fingerprints", "Read-only paged records for one named card. No writable cache, ROM reads or verification. Optional release/variant filters are exclusive; q searches file names and hashes. limit defaults to 100, maximum 200; offset starts at zero. Missing fingerprint documents return an empty page.", []httpdocs.Schema{httpdocs.Query("platform", "Catalog platform.", true, str), httpdocs.Query("game", "Catalog game folder.", true, str), httpdocs.Query("release", "Exact official release.", false, str), httpdocs.Query("variant", "Exact derived variant key.", false, str), httpdocs.Query("q", "Filename or hash search, up to 256 characters.", false, str), httpdocs.Query("offset", "Zero-based result offset.", false, str), httpdocs.Query("limit", "Page size, 1..200.", false, str)}, s.Ref(fingerprintsResponse{}))}
		preview := op("Preview catalog export selection", "Read-only computation for at most 32 explicitly named games. Returns a neutral profile YAML and selected fields/media descriptors. include_raw adds native XML templates and media paths with placeholder ROM inputs for named cards. media_roles explicitly selects frontend-supported types. artwork_preference is auto, original or reconstructed and ranks artwork type inside regional priority. Per-card media_reasons explain shared selector results without opening payloads. launchbox_regions ranks new LaunchBox primary versions and the preferred catalog release when no Edition is explicit. Existing native main launches remain unchanged; CLI selection depends on actual ROMs. With no games, returns only the profile. Does not match ROMs, open media payloads, save files or apply native export.", nil, s.Ref(exportPreviewResponse{}))
		preview["requestBody"] = httpdocs.Schema{"required": true, "content": httpdocs.Schema{"application/json": httpdocs.Schema{"schema": s.Ref(exportPreviewRequest{})}}}
		paths["/api/export-preview"] = httpdocs.Schema{"post": preview}
		paths["/api/export-options"] = httpdocs.Schema{"get": op("Read export source defaults", "Catalog-configured metadata/artwork/video source order, registered source namespaces, canonical region choices and frontend-supported media roles for the visual chooser. No game/media scan. Omitted settings use defaults; explicit empty arrays disable automatic providers while saved catalog overrides still apply.", nil, s.Ref(exportSourceOptions{}))}
		for path, item := range paths {
			method := "get"
			if path == "/api/export-preview" {
				method = "post"
			}
			get := item.(httpdocs.Schema)[method].(httpdocs.Schema)
			get["operationId"] = "browser" + strings.NewReplacer("/", "_", "-", "_").Replace(path)
		}

		paths["/api/catalog"] = httpdocs.Schema{"get": op("Catalog editing capability", "Reports whether serve --edit enables catalog actions; no writes.", nil, httpdocs.Schema{"type": "object", "additionalProperties": true})}
		editGet := op("Read editable card and source records", "Returns library fields, exact source record targets, named-source registry, current SHA256 revision, preserved YAML and browser profile.", []httpdocs.Schema{platform, httpdocs.Query("game", "Exact game folder.", true, str), httpdocs.Query("register", "Use 1 to include editable releases and fingerprints with their own revision.", false, str)}, s.Ref(editorCard{}))
		addWrite := func(path, summary, description string, request any) {
			action := op(summary, description, nil, httpdocs.Schema{"type": "object", "additionalProperties": true})
			action["operationId"] = "browser" + strings.NewReplacer("/", "_", "-", "_").Replace(path) + "_post"
			action["requestBody"] = httpdocs.Schema{"required": true, "content": httpdocs.Schema{"application/json": httpdocs.Schema{"schema": s.Ref(request)}}}
			responses := action["responses"].(httpdocs.Schema)
			responses["403"] = httpdocs.Response("Editing disabled or cross-origin action.", s.Ref(errorResponse{}))
			responses["409"] = httpdocs.Response("Stale input, expired preview, conflicting data or busy writer.", s.Ref(errorResponse{}))
			paths[path] = httpdocs.Schema{"post": action}
		}
		historyGet := op("Inspect local catalog history", "Requires editing. List platform transactions, or pass id alone for one detail with changed paths and before/after evidence. No file bodies or replay.", []httpdocs.Schema{
			httpdocs.Query("id", "Exact transaction ID for a path-level diff.", false, str),
			httpdocs.Query("platform", "Exact platform folder, ignoring case.", false, str),
			httpdocs.Query("card", "Case-insensitive card folder substring.", false, str),
		}, httpdocs.Schema{"oneOf": []httpdocs.Schema{s.Ref(historyListResponse{}), s.Ref(catalogfold.HistoryEntry{})}})
		historyGet["responses"].(httpdocs.Schema)["403"] = httpdocs.Response("Editing disabled.", s.Ref(errorResponse{}))
		paths["/api/catalog/history"] = httpdocs.Schema{"get": historyGet}
		paths["/api/catalog/history-usage"] = httpdocs.Schema{"get": op("Inspect journal storage", "Requires editing. Counts referenced, duplicate and orphaned bytes.", nil, s.Ref(cataloghistory.Usage{}))}
		addWrite("/api/catalog/history-expire", "Preview or confirm local history expiration", "Choose before as a UTC date or RFC3339 time. Preview by default. Require apply=true, confirm=true and matching revision for cleanup. Backups are independent.", historyExpireRequest{})
		paths["/api/catalog/history-expire"].(httpdocs.Schema)["post"].(httpdocs.Schema)["responses"].(httpdocs.Schema)["200"] = httpdocs.Response("Expiration preview or confirmed outcome.", s.Ref(cataloghistory.Expiration{}))
		addWrite("/api/catalog/history-preview", "Preview undo or redo", "Submit a transaction ID. Inspect eligible, hold, action and revision before confirming. Files describe the recorded operation. Reversal restores the before side. No publication.", historyPreviewRequest{})
		addWrite("/api/catalog/history-apply", "Confirm undo or redo", "Requires confirm=true and the ID, action and revision from a successful preview. Rechecks conflicts under the writer lock and records a new transaction. Optional keep_backup retains the original platform. Inspect result.published on error before any retry.", historyApplyRequest{})
		paths["/api/catalog/history-preview"].(httpdocs.Schema)["post"].(httpdocs.Schema)["responses"].(httpdocs.Schema)["200"] = httpdocs.Response("Preview or hold reason.", s.Ref(catalogfold.HistoryEntry{}))
		historyApply := paths["/api/catalog/history-apply"].(httpdocs.Schema)["post"].(httpdocs.Schema)["responses"].(httpdocs.Schema)
		historyApply["200"] = httpdocs.Response("Recorded reversal.", s.Ref(historyApplyResponse{}))
		historyApply["409"] = httpdocs.Response("Busy, conflict or incomplete publication.", httpdocs.Schema{"oneOf": []httpdocs.Schema{s.Ref(errorResponse{}), s.Ref(historyApplyResponse{})}})
		addWrite("/api/catalog/backups", "Delete a retained backup", "Requires editing, confirm=true, exact backup ID and current revision. Refuses links and deletion while a catalog writer is active. Removes only the selected retained original.", backupDeleteRequest{})
		paths["/api/catalog/backups"].(httpdocs.Schema)["get"] = op("List retained backups", "Editable mode only. Lists recognized RomMeta backups with logical size, file count, modification time and deletion revision.", nil, httpdocs.Schema{"type": "object", "additionalProperties": true})
		addWrite("/api/catalog/curation", "Create or rename a named source", "Explicit name and current registry revision required. Stable source IDs keep saved profile priorities valid. Does not copy metadata or enable a source.", curationRequest{})
		paths["/api/catalog/curation"].(httpdocs.Schema)["get"] = op("Read named sources", "Editable mode required; library-wide names and stable source IDs.", nil, s.Ref(curation.Registry{}))
		addWrite("/api/catalog/settings", "Save library settings", "Editable mode and current section revision required. Updates only submitted supported fields under the shared catalog writer lock; preserves other YAML and credentials. Saving does not start imports/downloads.", librarysettings.Request{})
		paths["/api/catalog/settings"].(httpdocs.Schema)["get"] = op("Read library settings", "Editable mode required. Source priorities, acquisition, connection options, fold regions, platform mappings and media policies. Credential values are never returned.", nil, s.Ref([]librarysettings.Section{}))
		addWrite("/api/export/destinations", "Save or remove a named export destination", "Requires current configuration revision and serve --edit. Stores server-local frontend/ROM paths and a saved profile reference or inline YAML in config/export-destinations.yaml. Delete removes only the saved entry.", exportDestinationRequest{})
		paths["/api/export/destinations"].(httpdocs.Schema)["get"] = op("List saved export destinations", "Editable mode only. Paths refer to the serve host; credentials and arbitrary files are not returned.", nil, s.Ref(exportDestinationsResponse{}))
		addWrite("/api/export/profiles", "Save or remove a named export profile", "Requires serve --edit and current revision. Validates and stores reusable policies in config/export-profiles.yaml. Referenced profiles cannot be removed. Prepared plans keep their own policy snapshot.", savedProfileRequest{})
		paths["/api/export/profiles"] = httpdocs.Schema{"get": op("List saved export profiles", "Library profiles shared with the CLI. Editable mode only.", nil, s.Ref(savedProfilesResponse{})), "post": paths["/api/export/profiles"].(httpdocs.Schema)["post"]}
		paths["/api/export/folders"] = httpdocs.Schema{"get": op("Browse server folders", "Editable mode only. Lists visible directories on the serve host; empty path lists Windows drives or Linux root. Does not upload ROMs or create folders.", []httpdocs.Schema{httpdocs.Query("path", "Absolute server folder.", false, str)}, s.Ref(exportFoldersResponse{}))}
		paths["/api/export/profile"] = httpdocs.Schema{"get": op("Inspect library export policy", "Resolved default selection policy including saved source priorities. No scan or writes.", []httpdocs.Schema{httpdocs.Query("target", "Frontend target.", false, str)}, httpdocs.Schema{"type": "object", "additionalProperties": true})}
		profileEdit := op("Validate and resolve export profile", "Read-only profile editing. Supply profile_yaml or a structured profile; returns validated portable YAML and resolved rules without scanning or writing files.", nil, s.Ref(exportPreviewResponse{}))
		profileEdit["requestBody"] = httpdocs.Schema{"required": true, "content": httpdocs.Schema{"application/json": httpdocs.Schema{"schema": httpdocs.Schema{"type": "object", "additionalProperties": false, "properties": httpdocs.Schema{"target": str, "profile_yaml": str, "profile": httpdocs.Schema{"type": "object", "additionalProperties": true}}}}}}
		paths["/api/export/profile"].(httpdocs.Schema)["post"] = profileEdit
		paths["/api/export/match-options"] = httpdocs.Schema{"get": op("Choose a manual export match", "Editable mode and a reviewable plan required. Search same-platform game folders in pages of 40, or read one card and its release keys with a pinned SHA256 revision. No ROM reads or writes.", []httpdocs.Schema{httpdocs.Query("id", "Operation ID.", true, str), httpdocs.Query("revision", "Plan revision.", true, str), httpdocs.Query("input", "Input ID from the plan.", true, str), httpdocs.Query("q", "Game folder search.", false, str), httpdocs.Query("offset", "Result offset.", false, str), httpdocs.Query("game", "Exact game path for card details.", false, str)}, s.Ref(exportMatchOptionsResponse{}))}
		addWrite("/api/export/review", "Revise problem inputs", "Exclude or manually assign unresolved, ambiguous or game-only inputs to a same-platform catalog card and optional release. Manual choices are operation-local, use the pinned card revision and are not fingerprint evidence. Rebuilds the native plan without scanning ROMs again or writing output. Current revision and unchanged inputs required.", exportReviewRequest{})
		addWrite("/api/export/prepare", "Prepare native export", "Asynchronous ROM scan and native plan using the same CLI exporter. Does not write the destination. Holds the catalog writer lock while planning. Profile bytes are frozen into this operation; no provider requests.", nativeExportRequest{})
		addWrite("/api/export/apply", "Apply reviewed native export", "Uses the retained plan and revalidates catalog/configuration, ROM stamps and destination files. Accepted retries are idempotent. The server owns progress after browser closure; completed writes remain if later writes fail. No restart recovery or cancellation.", importAction{})
		paths["/api/export/plan"] = httpdocs.Schema{"get": op("Download complete native export plan", "Available while a prepared plan is awaiting apply. Includes all game changes and destination filenames, never payload bytes.", []httpdocs.Schema{httpdocs.Query("id", "Export operation ID.", true, str)}, httpdocs.Schema{"type": "object", "additionalProperties": true})}
		paths["/api/operations"] = httpdocs.Schema{"get": op("List server operations", "Session-local DAT, enrichment and native export plans, running work and results. Closing the browser never cancels accepted work; reconnect using this list. Records expire after 24 hours or restart.", nil, s.Ref([]libraryOperation{}))}
		paths["/api/catalog/enrichment-options"] = httpdocs.Schema{"get": op("Read platform enrichment choices", "Configured source/type pairs, defaults, mapping and credential readiness for one exact platform. No provider requests; credentials and connection values stay on the server. Editable mode required.", []httpdocs.Schema{platform}, s.Ref(enrichmentOptions{}))}
		addWrite("/api/catalog/enrichment-plan", "Prepare platform enrichment", "Choose one platform or a platforms list, source/type pairs, concurrency (0 uses provider defaults; 1..32 explicit), and current source settings revision. Stores an ordered plan without provider calls or card writes. Unavailable jobs are recorded as skipped in multi-platform plans. history=true requires one exact platform. The offline plan estimates stage bytes. Applied jobs record separate transactions. Provider quotas, caches, reports and policies remain outside undo.", enrichmentRequest{})
		addWrite("/api/catalog/enrichment-retry", "Retry one failed enrichment stage", "Select an operation id and zero-based task index. Failed, incomplete and skipped stages can be retried. Revalidates current source settings and queues one normal source/type/platform pass, preserving concurrency and successful data. Duplicate requests return the same retry operation. No force overwrite.", enrichmentRetryRequest{})
		addWrite("/api/catalog/enrichment-start", "Start reviewed platform enrichment", "Requires the ready plan revision and unchanged source settings. Enqueues FIFO, then automatically acquires the shared catalog writer lock. Catalog data changes do not invalidate acquisition plans. Queued jobs survive browser closure; changed settings require review before execution. Accepted retries return the same operation, including failures. Independent tasks continue after errors; quota stops skip later tasks from that provider. Saved matches/media remain for another normal pass.", importAction{})
		addWrite("/api/operations/dismiss", "Dismiss inactive operation", "Removes an inactive plan/result and any task-owned upload. Queued enrichment can be removed before it starts. Running imports, enrichment and exports cannot be dismissed.", importAction{})
		addWrite("/api/catalog/import-plan", "Prepare uploaded DAT", "Select an uploaded ZIP member and optional platform. Returns the same server-owned operation; no card writes. Set history=true to preview journal cost. Repeated running requests do not start another worker.", datImportAction{})
		addWrite("/api/catalog/import-apply", "Import reviewed DAT", "Requires the current ready revision and unchanged library/settings. Starts one server-owned import under the shared CLI writer lock. History choice must match the plan. Repeated accepted commands return the same operation.", datImportAction{})
		addWrite("/api/catalog/import-dismiss", "Dismiss completed or pending import", "Removes the receipt and any uploaded input. Running operations cannot be dismissed.", importAction{})
		upload := op("Upload DAT", "Upload one ordinary XML DAT or ZIP (256 MiB, DAT members at most 512 MiB expanded). Requires editable mode and same-origin access. A server operation prepares the plan; multi-DAT ZIPs require member selection. MAME uses the classified CLI workflow.", nil, s.Ref(libraryOperation{}))
		upload["requestBody"] = httpdocs.Schema{"required": true, "content": httpdocs.Schema{"multipart/form-data": httpdocs.Schema{"schema": httpdocs.Schema{"type": "object", "required": []string{"file"}, "properties": httpdocs.Schema{"file": httpdocs.Schema{"type": "string", "format": "binary"}}}}}}
		paths["/api/catalog/import-upload"] = httpdocs.Schema{"post": upload}
		for _, path := range []string{"/api/export/review", "/api/export/prepare", "/api/export/apply", "/api/catalog/import-upload", "/api/catalog/import-plan", "/api/catalog/import-apply", "/api/catalog/enrichment-plan", "/api/catalog/enrichment-start", "/api/catalog/enrichment-retry"} {
			responses := paths[path].(httpdocs.Schema)["post"].(httpdocs.Schema)["responses"].(httpdocs.Schema)
			delete(responses, "200")
			responses["202"] = httpdocs.Response("Accepted operation snapshot; poll GET /api/operations.", s.Ref(libraryOperation{}))
		}
		addWrite("/api/catalog/edit", "Save card and source fields", "Requires serve --edit, JSON and same-origin requests. Revision covers game.yaml. Optional register requires its own fingerprint revision, release/fingerprint patches and optional materialized YAML. Both documents are validated before writing; packed files share one atomic replacement, loose files roll back ordinary write errors. Send edits with exact targets and changed fields; legacy fields/target is a single edit. Null removes a field. New manual targets require a registered source ID and optional existing release scope. Unsubmitted values are preserved. history=true records a local transaction and returns history.id, history.published and history.cost. Check saved and warning after publication.", editRequest{})
		paths["/api/catalog/edit"].(httpdocs.Schema)["get"] = editGet
		addWrite("/api/catalog/edit-preview", "Preview local card corrections", "Read-only preview against the current revision. Set history=true for local journal cost in history.cost. Does not save or acquire provider data.", editRequest{})
		paths["/api/catalog/edit-preview"].(httpdocs.Schema)["post"].(httpdocs.Schema)["parameters"] = []httpdocs.Schema{
			httpdocs.Query("scope", "Use card for a local v2 draft with register. Cross-card checks still run for explicit full previews, history estimates and saves.", false, str),
		}
		addWrite("/api/catalog/fold-plan", "Build a fold plan for selected platforms", "Choose platform or platforms (1..256 distinct names). Groups stay within their owning platform and share one review ID and final apply. Uses the same fold rules and catalog region priorities as CLI. Optional games selects 2..12 exact same-platform cards for explicit identity review. Reports ready/review/blocked groups; no mutations. stream=1 returns NDJSON progress and one result/error. Plans expire after 30 minutes, maximum four retained plans; MAME may use temporary prepared files.", foldPlanRequest{})
		addWrite("/api/catalog/fold-preview", "Inspect or correct a group", "Omit draft to inspect the current prepared result without resetting edits. A draft selects candidate folders, primary/local fields and optional owner confirmation. Explicit confirmation can resolve identity/content doubts; data/file conflicts remain blocking. Omitted folders preserve current membership. Returns a new group revision after changes.", foldPreviewRequest{})
		addWrite("/api/catalog/fold-history", "Estimate reviewed history costs", "Send plan and decisions to stage a read-only estimate for each selected platform without consuming the review. Does not publish or retain history.", foldApplyRequest{})
		addWrite("/api/catalog/fold-apply", "Apply selected reviewed groups", "Decisions contain exact group IDs, current revisions and merge/separate actions. All selected inputs are rechecked before writes. Uses shared writer lock, existing platform staging and MAME binding-aware apply. Every apply attempt consumes the plan; errors may report already completed platforms or ordinary groups before a later transaction/MAME failure. With continue=true, a successful apply returns next_plan with a fresh ID and revalidated unchanged drafts, or continuation_error without undoing saved work. history=true opts into local recovery records for ordinary groups. Unsupported files, unsafe archives and suspected secrets block the write. Recorded MAME groups include the accepted snapshot binding in the Arcade transaction. The default is off. keep_backup=true explicitly retains originals; default false removes temporary originals after success. Recovery locations are returned on failure. Existing backups are unchanged; no snapshots.", foldApplyRequest{})
		addWrite("/api/catalog/fold-discard", "Discard a plan", "Releases the in-memory plan and task-owned MAME staging without changing catalog data.", struct {
			Plan string `json:"plan"`
		}{})

		stats := paths["/api/stats"].(httpdocs.Schema)["get"].(httpdocs.Schema)["responses"].(httpdocs.Schema)["200"].(httpdocs.Schema)["content"].(httpdocs.Schema)
		stats["application/x-ndjson"] = httpdocs.Schema{"schema": httpdocs.Schema{"type": "string"}, "example": "{\"progress\":{\"Stage\":\"checking media\",\"Current\":1}}\n{\"result\":{\"GameCount\":1}}\n"}
		browserSpec = httpdocs.Document("RomMeta browser API", appinfo.Version, "Local catalog browser, read-only by default; serve --edit enables reviewed catalog changes. No authentication; keep on loopback or a trusted network. The serve runtime composes these browser routes with the portable /v1 consumer API and one OpenAPI document.", paths, s, false)
	})
	return browserSpec
}

// OpenAPI describes the browser routes for composition into the shared server.
func OpenAPI() any { return browserOpenAPI() }
