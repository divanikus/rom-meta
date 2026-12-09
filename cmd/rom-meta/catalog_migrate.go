package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/taskprogress"
)

const migrateHelp = `rom-meta catalog migrate --platform <folder> [--assemble-disc-sets] [--defer-disc-review] [--review <file>] [--data-root <root>] [--json] [--apply --revision <token>]
rom-meta catalog migrate --recover <id> [--data-root <root>] [--json] [--apply --revision <token>]

Preview one complete platform's v1 to v2 migration. Use the exact folder
and --assemble-disc-sets to include eligible local sets in the plan.
Use --defer-disc-review to keep unresolved discs for later review in v2.
This leaves their membership undecided. Pending or invalid decisions in
an explicit review still block migration.
For exceptions, use catalog inspect --preview-v2 --review-template to draft
disc sets, alternative pressings and standalone numbered releases.
Mark a bundled extra with optional: true on its slot. For a separate
inventory-only add-on, replace sets with addon_for naming the parent
card and all local release keys. Only the add-on game uses schema 3.
Check each add_alternatives slot against its preferred disc, which stays
in place. Check that each standalone disc works independently. Pass
confirmed decisions and optional same-card edition placements with --review.
If the old default disc belongs to multiple releases, set default_release
on the card's disc_sets review row to one exact owning release key.
This selects the metadata default and leaves boot order unchanged.
Use card and source_sha256 on an external slot to reference a sibling
fragment. Review the whole group in one row. For an unnumbered main
release with its local bonus, mark slot 1 with main: true.
Review the proposed releases, defaults, holds and cost before applying.
A held platform stays unchanged. Apply always records local history.
Migration, undo and redo stage only metadata and leave media in place.
Stop other writers and external readers before applying. Documents are
replaced one at a time. Keep .rommeta and the platform on one filesystem.

After interruption, inspect catalog history for the transaction ID. Preview
--recover <id> for that transaction, including an interrupted undo or redo.
A verified partial publication resumes in the original direction. Keep the
pending marker and all staging files until recovery completes.
Neither preview publishes changes. Confirm with --apply --revision using
the token from that preview and the same inputs.`

func runCatalogMigrate(args []string) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Println(migrateHelp)
		return nil
	}
	flags := flag.NewFlagSet("catalog migrate", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprintln(flags.Output(), migrateHelp) }
	var root, platform, review, recoverID, revision string
	// Reject duplicate selectors. A confirmation must name exactly one scope.
	value := func(name string, dest *string) {
		flags.Func(name, "", func(s string) error {
			if strings.TrimSpace(s) == "" || *dest != "" {
				return fmt.Errorf("expected one nonempty value for --%s", name)
			}
			*dest = s
			return nil
		})
	}
	value("data-root", &root)
	value("platform", &platform)
	value("review", &review)
	value("recover", &recoverID)
	value("revision", &revision)
	assemble := flags.Bool("assemble-disc-sets", false, "include eligible local disc sets in the migration")
	deferReview := flags.Bool("defer-disc-review", false, "preserve unresolved discs for later review in v2")
	apply := flags.Bool("apply", false, "confirm the reviewed operation")
	asJSON := flags.Bool("json", false, "print machine-readable JSON")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if *deferReview && recoverID != "" {
		return fmt.Errorf("--defer-disc-review cannot be used with --recover")
	}
	if *assemble && recoverID != "" {
		return fmt.Errorf("--assemble-disc-sets cannot be used with --recover")
	}
	if flags.NArg() != 0 || recoverID == "" && !catalogedit.Component(platform) || recoverID != "" && (platform != "" || review != "") {
		return fmt.Errorf("catalog migrate requires one exact --platform folder with optional --review, --assemble-disc-sets and --defer-disc-review, or --recover <id> alone")
	}
	if *apply != (revision != "") {
		return fmt.Errorf("use --apply and --revision together after preview")
	}
	if root == "" {
		root = "."
	}
	dir, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if recoverID != "" {
		r, err := catalogfold.RecoverMigration(ctx, dir, recoverID, revision, *apply)
		if err != nil && !r.Applied {
			return err
		}
		if *asJSON {
			return errors.Join(err, json.NewEncoder(os.Stdout).Encode(r))
		}
		fmt.Printf("Recovery %s on %s (%s). Action %s.\n", r.ID, r.Platform, r.State, r.Action)
		if r.Applied {
			fmt.Println("Recovery applied.")
		} else if r.Revision != "" {
			fmt.Printf("Preview only. To confirm, repeat with --apply --revision %s\n", r.Revision)
		}
		return err
	}
	opts := catalogfold.MigrationOptions{Apply: *apply, Revision: revision, ReviewPath: review, AssembleDiscSets: *assemble, DeferDiscReview: *deferReview}
	if !*asJSON {
		opts.Progress = func(p taskprogress.Snapshot) {
			if p.Current == 1 || p.Current%100 == 0 || p.Current == p.Total {
				fmt.Fprintf(os.Stderr, "progress: %s %d/%d | %s\n", p.Stage, p.Current, p.Total, p.Item)
			}
		}
	}
	r, err := catalogfold.Migrate(ctx, dir, platform, opts)
	if err != nil && !r.Published {
		if r.ID != "" {
			return fmt.Errorf("%w\nCheck catalog history show %s before retrying", err, r.ID)
		}
		return err
	}
	if *asJSON {
		return errors.Join(err, json.NewEncoder(os.Stdout).Encode(r))
	}
	fmt.Printf("Schema 2 migration on %s. %d cards, %d conversions, %d already native.\n", r.Platform, r.Cards, r.Converted, r.Native)
	for _, folder := range r.Deferred {
		fmt.Printf("  Deferred disc review for %q\n", folder)
	}
	for _, d := range r.Defaults {
		action := "Planned"
		if r.Published {
			action = "Migrated"
		}
		fmt.Printf("  %s metadata default for %q: %q -> %q\n", action, d.Card, d.DefaultDisc, d.Name)
		fmt.Printf("    Owning releases: %q\n", d.DefaultOwners)
	}
	for _, d := range r.Addons {
		action := "Planned"
		if r.Published {
			action = "Migrated"
		}
		fmt.Printf("  %s add-on release %q / %q for %q (inventory only)\n", action, d.Card, d.Name, d.AddonFor)
	}
	for _, d := range r.Standalone {
		action := "Planned"
		if r.Published {
			action = "Migrated"
		}
		fmt.Printf("  %s standalone release %q / %q\n", action, d.Card, d.Name)
	}
	for _, set := range r.AddedAlternatives {
		action := "Planned alternatives for"
		if r.Published {
			action = "Added alternatives to"
		}
		fmt.Printf("  %s disc set %q / %q\n", action, set.Card, set.Name)
		printAlternativePressings(set.Members)
	}
	for _, set := range r.Assembled {
		action := "Planned"
		if r.Published {
			action = "Assembled"
		}
		fmt.Printf("  %s disc set %q / %q (%d discs)\n", action, set.Card, set.Name, len(set.Members))
		if set.Boot != nil {
			fmt.Printf("    Boot slot %d\n", *set.Boot)
		}
		for _, member := range set.Members {
			printDiscSlot(member, set.Card)
			for _, alt := range member.Alternatives {
				fmt.Printf("      Alternative %q\n", alt)
			}
		}
	}
	switch {
	case r.Published:
		printHistoryCost(r.Platform, r.Cost)
		fmt.Printf("Published. History transaction %s\nPreview undo with catalog history undo %s and the same --data-root.\n", r.ID, r.ID)
	case len(r.Holds) > 0:
		fmt.Println("Migration held. No changes applied.")
		for _, hold := range r.Holds {
			fmt.Println("  Review", hold)
		}
	case r.Noop:
		fmt.Println("No changes needed.")
	default:
		printHistoryCost(r.Platform, r.Cost)
		fmt.Printf("Preview only. To confirm and record history, repeat with --apply --revision %s\n", r.Revision)
	}
	return err
}
