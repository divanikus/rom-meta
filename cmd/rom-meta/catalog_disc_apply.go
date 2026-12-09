package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/discreview"
)

const discApplyHelp = `rom-meta catalog disc-apply --platform <folder> [--data-root <root>] --template
rom-meta catalog disc-apply --platform <folder> [--data-root <root>] --decisions <file> [--json] [--apply --revision <token>]
rom-meta catalog disc-apply --platform <folder> [--data-root <root>] --reviewed <file> [--json] [--apply --revision <token>]

Use --template to prepare pending candidates and independent volumes for
--decisions. Use --reviewed for explicit disc_sets rows bound to the current
v2 source hashes. For a partial local set review list every untouched key
in remaining_discs. Set confirmed to true on every retained row, then preview
and repeat with the exact revision.
Publication requires local history. Use catalog history undo / redo and
catalog migrate --recover for interrupted metadata publication.`

func runCatalogDiscApply(args []string) error {
	fs := flag.NewFlagSet("catalog disc-apply", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintln(fs.Output(), discApplyHelp) }
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Println(discApplyHelp)
		return nil
	}
	var root, platform, decision, reviewed, rev string
	str := func(k string, dst *string) {
		fs.Func(k, "", func(v string) error {
			if *dst != "" || strings.TrimSpace(v) == "" {
				return fmt.Errorf("expected one nonempty --%s", k)
			}
			*dst = v
			return nil
		})
	}
	str("data-root", &root)
	str("platform", &platform)
	str("decisions", &decision)
	str("reviewed", &reviewed)
	str("revision", &rev)
	template := fs.Bool("template", false, "print unconfirmed YAML")
	apply := fs.Bool("apply", false, "apply reviewed preview")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || !catalogedit.Component(platform) || *apply != (rev != "") {
		return fmt.Errorf("expected one --platform and --apply only with --revision")
	}
	if *template {
		if decision != "" || reviewed != "" || *asJSON || *apply {
			return fmt.Errorf("--template cannot be combined with --decisions, --reviewed, --json or --apply")
		}
	} else if (decision == "") == (reviewed == "") {
		return fmt.Errorf("expected exactly one of --template, --decisions or --reviewed")
	}
	if root == "" {
		root = "."
	}
	if *template {
		release, err := catalogaccess.Read(root)
		if err != nil {
			return err
		}
		defer release()
		report, err := discreview.Plan(root, []string{platform}, "", nil)
		if err != nil {
			return err
		}
		data, err := discreview.Template(report)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(data)
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	edit := catalogfold.EditDiscs
	if reviewed != "" {
		edit, decision = catalogfold.EditReviewedDiscs, reviewed
	}
	result, err := edit(ctx, root, platform, decision, rev, *apply)
	if err != nil && result.ID == "" {
		return err
	}
	if *asJSON {
		return errors.Join(err, json.NewEncoder(os.Stdout).Encode(result))
	}
	fmt.Printf("%s: %d selected cards, %d sets, %d standalone volumes, %d changed documents\n", platform, len(result.Cards), result.Sets, result.Volumes, result.Cost.Paths)
	if reviewed != "" {
		fmt.Printf("Plan resolves %d deferred cards, partially processes %d, extends %d existing sets and adds %d add-on releases.\n", result.Deferred, result.Partial, result.Extended, result.Addons)
	}
	for _, card := range result.Cards {
		fmt.Printf("  %s\n", card)
		for _, key := range result.Remaining[card] {
			fmt.Printf("    still deferred: %q\n", key)
		}
	}
	if result.ID != "" {
		fmt.Printf("Transaction %s, published %t\n", result.ID, result.Published)
	} else {
		fmt.Printf("Preview only. Repeat with --apply --revision %s\n", result.Revision)
	}
	return err
}
