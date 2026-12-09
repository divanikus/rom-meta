package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/discreview"
)

func runCatalogDiscReview(args []string) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Println(`rom-meta catalog disc-review --platform <folder> [--platform <folder> ...] [--data-root <root>] [--json]
  [--draft-sets]  Print unconfirmed YAML for --reviewed on one native platform.
  [--original-root <isolated-v1-root> --review <pending.yaml> [--review <pending.yaml> ...]]

Prepare read-only v2 disc suggestions. Select exact platform folders.
Reports held fragments, possible groups, roles, defaults and conflicting evidence.
Hypotheses and inventory links include unconfirmed clues from already resolved
releases. They never assign membership, optionality or launch order.
Optional pending v1 reviews require their original document pairs. They never
supply approval. No files are written and there is no --apply mode.`)
		return nil
	}
	fs := flag.NewFlagSet("catalog disc-review", flag.ContinueOnError)
	root := fs.String("data-root", ".", "v2 catalog root")
	original := fs.String("original-root", "", "original v1 catalog root for pending reviews")
	draftSets := fs.Bool("draft-sets", false, "print unconfirmed native set drafts")
	js := fs.Bool("json", false, "print detailed JSON")
	var platforms, paths []string
	fs.Func("platform", "exact platform folder (repeatable)", func(s string) error { platforms = append(platforms, s); return nil })
	fs.Func("review", "pending v1 review (repeatable)", func(s string) error { paths = append(paths, s); return nil })
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || len(platforms) == 0 {
		return fmt.Errorf("catalog disc-review requires at least one --platform and no positional arguments")
	}
	if *draftSets && (*js || len(platforms) != 1 || *original != "" || len(paths) != 0) {
		return fmt.Errorf("--draft-sets requires one native platform without --json or historical reviews")
	}
	drafts := map[string][]string{}
	for _, p := range paths {
		// Routing only. The planner strictly decodes and checks the platform again.
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var header struct {
			Platform string `yaml:"platform"`
		}
		if err := yaml.Unmarshal(raw, &header); err != nil {
			return err
		}
		drafts[header.Platform] = append(drafts[header.Platform], p)
	}
	report, err := discreview.Plan(*root, platforms, *original, drafts)
	if err != nil {
		return err
	}
	if *draftSets {
		b, err := discreview.DraftTemplate(report)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(b)
		return err
	}
	if *js {
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	fmt.Printf("Read-only proposals: %d platforms, %d deferred cards, %d fragments, %d unresolved defaults\n", len(report.Platforms), len(report.Cards), report.Fragments, report.Defaults)
	for _, r := range report.Cards {
		fmt.Printf("%s / %s [%s]\n", r.Platform, r.Folder, r.Status)
		if r.Default != "" {
			fmt.Printf("  physical default (unresolved): %q\n", r.Default)
		}
		if r.Edition != "" {
			fmt.Printf("  projected edition: %q, explicit default: %q\n", r.Edition, r.LogicalDefault)
		}
		if r.Volume != "" {
			fmt.Printf("  possible standalone: %q\n", r.Volume)
		}
		if r.Draft != nil {
			fmt.Printf("  pending draft: %q (%d actions)\n", r.Draft.Parent, len(r.Draft.Actions))
		}
		for i, g := range r.Groups {
			fmt.Printf("  group %d (%s) %q\n", i+1, g.Kind, g.Name)
			for _, m := range g.Members {
				fmt.Printf("    %d %q %s\n", m.Position, m.Key, m.Role)
			}
		}
		for _, k := range r.Remaining {
			fmt.Printf("  ungrouped: %q %s\n", k, discreview.DescribeKey(k).Role)
		}
		for _, f := range r.Findings {
			group := ""
			if f.Group != 0 {
				group = fmt.Sprintf(" (group %d)", f.Group)
			}
			fmt.Printf("  %s %s%s %s\n", f.Severity, f.Code, group, strings.TrimSpace(f.Key+" "+f.Detail))
		}
		if d := r.LocalDraft; d != nil {
			fmt.Printf("  pending draft: %d sets, %d standalone, %d pressings, %d remaining discs\n", len(d.Sets), len(d.Standalone), len(d.Alternatives), len(d.Remaining))
		}
		if r.DraftIssue != "" {
			fmt.Printf("  draft withheld: %s\n", r.DraftIssue)
		}
		for _, h := range r.Hypotheses {
			fmt.Printf("  hint %s %q (holds %v, differing fields %v, checks %v)\n", h.Kind, h.Name, h.Holds, h.Differences, h.Details)
			if h.Group == 0 && len(h.Members) > 1 {
				for _, m := range h.Members {
					fmt.Printf("    %q\n", m.Key)
				}
			}
		}
		for _, h := range r.Inventory {
			fmt.Printf("  inventory %s %q -> %s / %s / %s / %s %s (check languages %t)\n", h.Kind, h.Fragment, h.Platform, h.Folder, h.Edition, h.Release, h.Key, h.CheckLanguages)
		}
		for _, h := range r.Extensions {
			fmt.Printf("  possible next position %q for %s / %s\n", h.Key, h.Folder, h.Group)
		}
		for _, x := range r.Related {
			fmt.Printf("  %s: %s / %s %s\n", x.Kind, x.Platform, x.Folder, x.Key)
		}
	}
	return nil
}
