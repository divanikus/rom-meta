package catalogfold

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"rommeta/internal/catalogedit"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
)

// Files always describe the recorded forward delta, even when previewing
// its inverse. A preview revision is issued only after validating the inverse.
type HistoryEntry struct {
	cataloghistory.Status
	BeforeSchema  int           `json:"before_schema,omitempty"`
	CatalogSchema int           `json:"catalog_schema,omitempty"`
	Origin        string        `json:"origin"`
	Kind          string        `json:"kind"`
	Reverses      string        `json:"reverses,omitempty"`
	Action        string        `json:"action"`
	Hold          string        `json:"hold,omitempty"`
	Revision      string        `json:"revision,omitempty"`
	Eligible      bool          `json:"eligible"`
	KeepBackup    bool          `json:"keep_backup"`
	Cards         []string      `json:"cards"`
	Files         []HistoryFile `json:"files,omitempty"`
}

type HistoryFile struct {
	Path       string `json:"path"`
	Change     string `json:"change"`
	Before     string `json:"before"`
	After      string `json:"after"`
	BeforeMode string `json:"before_mode,omitempty"`
	AfterMode  string `json:"after_mode,omitempty"`
}

type ReverseResult struct {
	ID        string `json:"id,omitempty"`
	Reverses  string `json:"reverses"`
	Action    string `json:"action"`
	Platform  string `json:"platform"`
	Backup    string `json:"backup,omitempty"`
	Published bool   `json:"published"`
}

func historySide(st *catalogtxn.State) (string, string) {
	if st == nil {
		return "absent", ""
	}
	mode := fmt.Sprintf("%04o", st.Mode.Perm())
	if st.Mode.IsDir() {
		return "directory", mode
	}
	return st.SHA256, mode
}

func historyEntry(row cataloghistory.Review, detail bool) HistoryEntry {
	e := HistoryEntry{Status: row.Status}
	if row.Record == nil {
		e.Hold = row.Detail
		return e
	}
	c := row.Record.Changes()
	if c.BeforeSchema != 0 {
		e.BeforeSchema, e.CatalogSchema = c.BeforeSchema, c.CatalogSchema
	}
	e.Cards = cataloghistory.Cards(c)
	e.Origin, e.Reverses, e.Kind, e.KeepBackup = c.Origin, c.Reverses, c.Actions[0].Kind, row.Record.KeptBackup()
	for _, a := range c.Actions {
		if e.Kind != a.Kind {
			e.Kind = "mixed"
			break
		}
	}
	e.Action = "undo"
	if e.Kind == "undo" {
		e.Action = "redo"
	}
	if detail {
		for _, f := range c.AllFiles() {
			x := HistoryFile{Path: f.Path, Change: "modify"}
			x.Before, x.BeforeMode = historySide(f.Before)
			x.After, x.AfterMode = historySide(f.After)
			if f.Before == nil {
				x.Change = "create"
			} else if f.After == nil {
				x.Change = "remove"
			}
			e.Files = append(e.Files, x)
		}
	}
	return e
}

func historyBlock(ctx context.Context, rows []cataloghistory.Review, i int, e HistoryEntry) error {
	row := rows[i]
	if row.Record == nil || row.State != "committed" && row.State != "cleanup_pending" {
		if row.Detail != "" {
			return fmt.Errorf("%s: %s", row.State, row.Detail)
		}
		return fmt.Errorf("transaction is %s", row.State)
	}
	if row.State == "cleanup_pending" && e.BeforeSchema != 0 {
		return fmt.Errorf("resolve migration %s with catalog migrate --recover before reversal", e.ID)
	}
	if !catalogedit.Component(e.Platform) || len(e.Cards) == 0 && !hasPlatformFiles(row.Record.Changes()) {
		return fmt.Errorf("invalid platform or empty scope")
	}
	for _, name := range e.Cards {
		if !catalogedit.Component(name) {
			return fmt.Errorf("invalid card scope %q", name)
		}
	}
	// A predecessor is single use forever. A later inverse pair cancels its
	// dependency on older units, but never re-enables the consumed ID.
	cancelled := map[string]bool{}
	parentOK := e.Reverses == ""
	var blocker string
	for _, other := range rows {
		if other.ID == e.ID {
			continue
		}
		if other.Record == nil || other.Record.Prepared() || other.State == "cleanup_pending" && other.Record.Changes().BeforeSchema != 0 {
			return fmt.Errorf("resolve history %s (%s) before writing", other.ID, other.State)
		}
		if !other.Record.Committed() && other.State != "expired" || !strings.EqualFold(other.Platform, e.Platform) {
			continue
		}
		if other.State == "uncertain" {
			return fmt.Errorf("damaged history %s: %s", other.ID, other.Detail)
		}
		c := other.Record.Changes()
		if c.Reverses == e.ID {
			return fmt.Errorf("already reversed by transaction %s", other.ID)
		}
		if other.ID == e.Reverses {
			parentOK = !other.Created.After(e.Created) && (e.Kind == "redo") == (c.Actions[0].Kind == "undo") &&
				slices.Equal(e.Cards, cataloghistory.Cards(c)) && other.Record.VerifyInverse(row.Record.Changes()) == nil
		}
		if other.Created.Before(e.Created) || cancelled[other.ID] {
			continue
		}
		if c.Reverses != "" {
			cancelled[c.Reverses] = true
			continue
		}
		for _, name := range cataloghistory.Cards(c) {
			if slices.ContainsFunc(e.Cards, func(card string) bool { return strings.EqualFold(card, name) }) {
				blocker = fmt.Sprintf("card %q overlaps later transaction %s (operation %s)", name, other.ID, other.OperationID)
				break
			}
		}
	}
	if !parentOK {
		return fmt.Errorf("missing or invalid predecessor %s", e.Reverses)
	}
	if blocker != "" {
		return fmt.Errorf("%s", blocker)
	}
	return row.Record.CheckResult(ctx)
}

func HistoryList(ctx context.Context, root, platform, card string) ([]HistoryEntry, error) {
	rows, err := cataloghistory.Reviews(ctx, root)
	if err != nil {
		return nil, err
	}
	out := make([]HistoryEntry, 0, len(rows))
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if platform != "" && !strings.EqualFold(row.Platform, platform) {
			continue
		}
		e := historyEntry(row, false)
		if card != "" && !slices.ContainsFunc(e.Cards, func(s string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(card)) }) {
			continue
		}
		if err := historyBlock(ctx, rows, i, e); err != nil {
			e.Hold = err.Error()
		} else {
			e.Eligible = true
		}
		out = append(out, e)
	}
	return out, nil
}

func historyTarget(ctx context.Context, root, id string) (HistoryEntry, *cataloghistory.Record, error) {
	rows, err := cataloghistory.Reviews(ctx, root)
	if err != nil {
		return HistoryEntry{}, nil, err
	}
	for i, row := range rows {
		if row.ID != id {
			continue
		}
		e := historyEntry(row, true)
		if err := historyBlock(ctx, rows, i, e); err != nil {
			e.Hold = err.Error()
		} else {
			e.Eligible = true
		}
		return e, row.Record, nil
	}
	return HistoryEntry{}, nil, fmt.Errorf("history transaction not found: %w", os.ErrNotExist)
}

func HistoryDetail(ctx context.Context, root, id string) (HistoryEntry, error) {
	e, _, err := historyTarget(ctx, root, id)
	return e, err
}
