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

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
)

const editionApplyHelp = `rom-meta catalog edition-apply --platform <folder> [--data-root <root>] --template
rom-meta catalog edition-apply --platform <folder> [--data-root <root>] --decisions <file> [--json] [--apply --revision <token>]

Review suggested edition splits before supplying --decisions. Use exact
release keys from base. The preview binds the plan and current platform.
Apply records local history. Use catalog history undo / redo and catalog
migrate --recover for interrupted publication. No media files are moved.`

func runCatalogEditionApply(args []string) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Println(editionApplyHelp)
		return nil
	}
	fs := flag.NewFlagSet("catalog edition-apply", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintln(fs.Output(), editionApplyHelp) }
	var root, platform, decisions, revision string
	for k, dst := range map[string]*string{"data-root": &root, "platform": &platform, "decisions": &decisions, "revision": &revision} {
		fs.Func(k, "", func(v string) error {
			if *dst != "" || strings.TrimSpace(v) == "" {
				return fmt.Errorf("expected one nonempty --%s", k)
			}
			*dst = v
			return nil
		})
	}
	template := fs.Bool("template", false, "print proposed YAML")
	apply := fs.Bool("apply", false, "apply reviewed preview")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || !catalogedit.Component(platform) || catalogfs.IsBackupPlatform(platform) || *apply != (revision != "") || *template == (decisions != "") || *template && (*asJSON || *apply) {
		return fmt.Errorf("expected one --platform, either --template or --decisions, and --revision only with --apply")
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
		cards, err := cm.ReadNativePlatform(filepath.Join(root, "platforms", platform))
		if err != nil {
			return err
		}
		data, err := catalogfold.EditionTemplate(platform, cards)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(data)
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	result, err := catalogfold.EditEditions(ctx, root, platform, decisions, revision, *apply)
	if err != nil && result.ID == "" {
		return err
	}
	if *asJSON {
		return errors.Join(err, json.NewEncoder(os.Stdout).Encode(result))
	}
	fmt.Printf("%s: %d cards, %d new editions, %d changed documents\n", platform, len(result.Cards), result.Editions, result.Cost.Paths)
	for _, name := range result.Cards {
		fmt.Printf("  %s\n", name)
	}
	if result.ID != "" {
		fmt.Printf("Transaction %s, published %t\n", result.ID, result.Published)
	} else {
		fmt.Printf("Preview only. Repeat with --apply --revision %s\n", result.Revision)
	}
	return err
}
