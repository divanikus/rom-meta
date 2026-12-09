package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
)

const historyCoverage = "Local history saves prior card metadata, notes and media when changes are applied. Unsupported files, unsafe archives or suspected secrets block the write. Preview undo with catalog history undo <id>."

const historyHelp = `Inspect local transaction status, recovery paths and changes.

rom-meta catalog history usage
rom-meta catalog history expire --before <YYYY-MM-DD|RFC3339> [--apply --revision <preview revision>]
rom-meta catalog history [list] [--platform <platform>] [--card <text>]
rom-meta catalog history show|diff <id>
rom-meta catalog history undo|redo <id> [--apply [--revision <revision>] [--keep-backup]]

All forms accept --data-root <root> and --json. Use the platform transaction ID.
Undo and redo preview one whole transaction by default.
Add --apply to confirm. Supply --revision from a preview to pin that review.
Redo takes the transaction ID returned by undo. Stop external writers before apply.
Metadata-only migration undo and redo cannot use --keep-backup.
Expiration is catalog-wide and irreversible. It keeps audit records and backups.
There is no automatic expiry or quota. Dates without times use midnight UTC.`

func historyArguments(command string) string {
	if command == "usage" {
		return "[--data-root <root>] [--json]"
	}
	if command == "expire" {
		return "--before <date> [--apply --revision <revision>] [--data-root <root>] [--json]"
	}
	if command == "list" {
		return "[--platform <platform>] [--card <text>] [--data-root <root>] [--json]"
	}
	return "<transaction-id> [options]"
}

func runCatalogHistory(args []string) error {
	command, id := "list", ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	switch command {
	case "list", "usage", "expire":
	case "show", "diff", "undo", "redo":
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			id, args = args[0], args[1:]
		}
	default:
		return fmt.Errorf("unknown catalog history command %q", command)
	}
	flags := flag.NewFlagSet("catalog history "+command, flag.ContinueOnError)
	root := flags.String("data-root", ".", "Catalog root containing .rommeta/history/")
	asJSON := flags.Bool("json", false, "Print machine-readable JSON")
	var platform, card, revision, before string
	var apply, keep bool
	reverse := command == "undo" || command == "redo"
	if command == "list" {
		flags.StringVar(&platform, "platform", "", "Filter by platform folder (case-insensitive)")
		flags.StringVar(&card, "card", "", "Match part of a card folder (case-insensitive)")
	}
	if command == "expire" {
		flags.StringVar(&before, "before", "", "Expire eligible history strictly before a UTC date or RFC3339 timestamp")
	}
	if reverse || command == "expire" {
		flags.BoolVar(&apply, "apply", false, "Confirm the reviewed operation")
		flags.Func("revision", "Require the specified preview revision on apply", func(v string) error {
			if strings.TrimSpace(v) == "" || revision != "" {
				return fmt.Errorf("expected one nonempty preview revision")
			}
			revision = v
			return nil
		})
		if reverse {
			flags.BoolVar(&keep, "keep-backup", false, "Retain the current platform as a backup on apply")
		}
	}
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), historyHelp)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || strings.TrimSpace(*root) == "" || (reverse || command == "show" || command == "diff") && strings.TrimSpace(id) == "" {
		return fmt.Errorf("expected catalog history %s %s", command, historyArguments(command))
	}
	if !apply && (keep || revision != "") {
		return fmt.Errorf("--revision and --keep-backup require --apply")
	}
	dir, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a catalog directory")
	}
	ctx := context.Background()
	enc := json.NewEncoder(os.Stdout)
	switch command {
	case "usage":
		usage, err := cataloghistory.StorageUsage(ctx, dir)
		if err != nil {
			return err
		}
		if *asJSON {
			return enc.Encode(usage)
		}
		fmt.Printf("%d records (%d expired), %d manifest bytes\n%d objects, %d stored bytes, %d logical bytes, %d deduplicated bytes, %d unreferenced bytes\nNo automatic expiry or quota.\n", usage.Records, usage.Expired, usage.ManifestBytes, usage.Objects, usage.ObjectBytes, usage.LogicalBytes, usage.DeduplicatedBytes, usage.OrphanBytes)
		return nil
	case "expire":
		release, err := catalogaccess.Read(dir)
		if err != nil {
			return err
		}
		defer release()
		cutoff, err := cataloghistory.ParseCutoff(before)
		if err != nil {
			return err
		}
		var plan cataloghistory.Expiration
		if apply {
			if revision == "" {
				return fmt.Errorf("--apply requires --revision from the expiration preview")
			}
			unlock, err := catalogedit.Lock(dir)
			if err != nil {
				return err
			}
			defer unlock()
			plan, err = cataloghistory.ApplyExpiration(ctx, dir, cutoff, revision)
			if err != nil {
				return err
			}
		} else {
			plan, err = cataloghistory.PreviewExpiration(ctx, dir, cutoff)
			if err != nil {
				return err
			}
		}
		if *asJSON {
			return enc.Encode(plan)
		}
		if plan.Applied {
			fmt.Println("History cleanup complete.")
		} else {
			fmt.Println("Catalog-wide preview. Expiration permanently removes undo and redo data. No changes applied.")
		}
		fmt.Printf("Before %s UTC, %d transactions, %d objects (%d bytes), %d protected transactions. Backups are unchanged.\n", cutoff.Format("2006-01-02 15:04:05.999999999"), len(plan.IDs), plan.Objects, plan.Bytes, plan.Protected)
		for _, id := range plan.IDs {
			fmt.Println(" ", id)
		}
		if !apply && (len(plan.IDs) > 0 || plan.Objects > 0) {
			fmt.Printf("To confirm, repeat with --apply --revision %s\n", plan.Revision)
		}
		return nil
	}

	if command == "list" {
		rows, err := catalogfold.HistoryList(ctx, dir, platform, card)
		if err != nil {
			return err
		}
		if *asJSON {
			if rows == nil {
				rows = []catalogfold.HistoryEntry{}
			}
			return enc.Encode(rows)
		}
		if len(rows) == 0 {
			fmt.Println("No local transaction history.")
		}
		for _, row := range rows {
			printHistoryEntry(row)
		}
		return nil
	}
	var row catalogfold.HistoryEntry
	if reverse {
		release, e := catalogaccess.Read(dir)
		if e != nil {
			return e
		}
		row, err = catalogfold.PreviewReverse(ctx, dir, id)
		release()
	} else {
		row, err = catalogfold.HistoryDetail(ctx, dir, id)
	}
	if err != nil {
		return err
	}
	if reverse && row.Action != "" && row.Action != command {
		return fmt.Errorf("transaction %s requires %s instead of %s", id, row.Action, command)
	}
	if apply {
		if !row.Eligible || row.Revision == "" || row.Action != command {
			return fmt.Errorf("%s blocked for %s: %s", command, id, row.Hold)
		}
		if revision == "" {
			revision = row.Revision
		}
		result, applyErr := catalogfold.ApplyReverse(ctx, dir, id, command, revision, "cli", keep)
		// A cleanup or index failure can follow a successful swap.
		if result.Published {
			if *asJSON {
				return errors.Join(applyErr, enc.Encode(result))
			}
			fmt.Printf("Published %s of %s on %s. New transaction %s\n", result.Action, result.Reverses, result.Platform, result.ID)
			if result.Backup != "" {
				fmt.Println("  Backup", result.Backup)
			}
		}
		return applyErr
	}
	if *asJSON {
		return enc.Encode(row)
	}
	if reverse {
		fmt.Printf("Preview %s of %s. No changes applied.\n", command, id)
	}
	printHistoryEntry(row)
	for _, f := range row.Files {
		if command == "show" {
			fmt.Printf("  %s  %s\n", f.Change, f.Path)
			continue
		}
		from, to := f.Before, f.After
		fromMode, toMode := f.BeforeMode, f.AfterMode
		if reverse {
			from, to = to, from
			fromMode, toMode = toMode, fromMode
		}
		fmt.Printf("  %s  %s -> %s", f.Path, from, to)
		if fromMode != toMode {
			fmt.Printf("  (mode %s -> %s)", fallbackMode(fromMode), fallbackMode(toMode))
		}
		fmt.Println()
	}
	if reverse && row.Eligible {
		fmt.Printf("To confirm, repeat with --apply --revision %s\n", row.Revision)
	}
	return nil
}

func fallbackMode(mode string) string {
	if mode == "" {
		return "-"
	}
	return mode
}

func printHistoryEntry(row catalogfold.HistoryEntry) {
	fmt.Printf("%s  %s  %s  %s  %s  %s  %d stored bytes\n", row.ID, row.State, row.Platform, row.Kind, row.Origin, row.Created.UTC().Format("2006-01-02 15:04:05Z"), row.StoredBytes)
	if row.OperationID != "" {
		fmt.Println("  Operation", row.OperationID)
	}
	if row.BeforeSchema != 0 {
		fmt.Printf("  Recorded schema change v%d -> v%d\n", row.BeforeSchema, row.CatalogSchema)
		switch row.State {
		case "unapplied", "recovery_required", "partially_published", "published_unfinalized", "cleanup_pending":
			fmt.Println("  Preview recovery with catalog migrate --recover", row.ID)
		}
	}
	if row.Reverses != "" {
		fmt.Println("  Reverses", row.Reverses)
	}
	if len(row.Cards) > 0 {
		fmt.Println("  Cards", strings.Join(row.Cards, ", "))
	}
	if row.Detail != "" {
		fmt.Println("  ", row.Detail)
	}
	switch {
	case row.Backup != "":
		fmt.Println("  Backup", row.Backup)
	case row.KeepBackup:
		fmt.Println("  Backup requested, none present")
	default:
		fmt.Println("  No backup retained")
	}
	if row.Stage != "" {
		fmt.Println("  Stage", row.Stage)
	}
	if row.Eligible {
		fmt.Println("  Available for review", row.Action)
	} else if row.Hold != "" && row.Hold != row.Detail {
		fmt.Println("  Held", row.Hold)
	}
}
