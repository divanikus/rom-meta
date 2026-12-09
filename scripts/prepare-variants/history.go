package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogschema"
)

// The source is read-only. Only the unpublished output root can own a
// transaction. Each new platform has a separate undo boundary. Its receipt
// and the catalog-wide source policy stay outside platform history.
func stageWithHistory(o options, r *report, root string) error {
	stage := catalogfold.PreviewMutation
	if o.Apply {
		release, err := catalogedit.Lock(root)
		if err != nil {
			return err
		}
		defer release()
		stage = catalogfold.RecordMutation
	}
	byPlatform := map[string][]*copyFile{}
	var shared report
	for _, file := range r.Files {
		if file.Path == "source-policies.yaml" {
			shared.Files = append(shared.Files, file)
			continue
		}
		prefix, tail, ok := strings.Cut(file.Path, "/")
		platform, _, child := strings.Cut(tail, "/")
		if !ok || prefix != "platforms" || !child || !catalogedit.Component(platform) {
			return fmt.Errorf("unexpected staging path %q", file.Path)
		}
		byPlatform[platform] = append(byPlatform[platform], file)
	}
	if o.Apply {
		if err := materialize(o, &shared, root); err != nil {
			return err
		}
	}
	names := make([]string, 0, len(byPlatform))
	for name := range byPlatform {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, platform := range names {
		version, err := catalogschema.DetectPlatformVersion(filepath.Join(o.Catalog, "platforms", platform))
		if err != nil {
			return err
		}
		write := func(private string) error {
			return materialize(o, &report{Files: byPlatform[platform]}, private)
		}
		var result catalogfold.MutationResult
		if version == 2 {
			result, err = catalogfold.NativeMutation(context.Background(), root, platform, "cli", "variants", o.Apply, true, write)
		} else {
			result, err = stage(context.Background(), root, platform, "cli", "variants", write)
		}
		if err != nil {
			return fmt.Errorf("variant history for %s: %w", platform, err)
		}
		if o.Apply && !result.Published {
			return fmt.Errorf("no recorded platform creation for %s", platform)
		}
		r.History = append(r.History, result)
		cost := result.Cost
		progress(o, "Variant history %s: %d paths, %d changed bytes, %d new object bytes, %d estimated peak bytes, %d ms", platform, cost.Paths, cost.ChangedBytes, cost.NewBytes, cost.PeakBytes, cost.ElapsedMS)
		if result.Published {
			progress(o, "History transaction %s for %s", result.ID, platform)
		}
	}
	return nil
}

func checkHistoryReceipt(o options, old *report) error {
	expected := map[string]bool{}
	for _, file := range old.Files {
		if file == nil {
			return fmt.Errorf("incomplete output receipt")
		}
		if path, ok := strings.CutPrefix(file.Path, "platforms/"); ok {
			platform, _, _ := strings.Cut(path, "/")
			expected[platform] = true
		}
	}
	if len(expected) == 0 || len(old.History) != len(expected) {
		return fmt.Errorf("this output has no matching history receipt, choose a new output directory")
	}
	reviews, err := cataloghistory.Reviews(context.Background(), o.Out)
	if err != nil {
		return err
	}
	records := map[string]cataloghistory.Review{}
	for _, row := range reviews {
		records[row.ID] = row
	}
	for _, saved := range old.History {
		row, ok := records[saved.ID]
		if !ok || !saved.Published || !expected[saved.Platform] || row.Platform != saved.Platform || row.OperationID != saved.OperationID || row.Record == nil || row.State != "committed" && row.State != "expired" {
			return fmt.Errorf("missing or unresolved history receipt for %s", saved.Platform)
		}
		c := row.Record.Changes()
		if c.PlatformDelta != 1 || len(c.Actions) != 1 || c.Actions[0].Kind != "variants" {
			return fmt.Errorf("not a variant staging transaction: %s", saved.ID)
		}
		delete(expected, saved.Platform)
		progress(o, "Original staging transaction %s for %s (%s)", saved.ID, saved.Platform, row.State)
	}
	return nil
}
