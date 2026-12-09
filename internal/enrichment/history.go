package enrichment

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/store"
	"rommeta/internal/taskprogress"
)

func validateHistory(o Options) error {
	if !catalogedit.Component(o.Platform) {
		return fmt.Errorf("--history requires one exact --platform directory")
	}
	if o.RefreshLinks || o.RefreshRelations || o.LinkReview != "" || o.PlanPath != "" {
		return fmt.Errorf("--history does not support IGDB maintenance or external download plans")
	}
	return nil
}

// HistoryStageBytes estimates the initial logical copy size. Planning never
// starts a provider, spends quota, or initializes provider caches.
func HistoryStageBytes(o Options, jobs []Job) (int64, error) {
	if err := validateHistory(o); err != nil {
		return 0, err
	}
	if err := cataloghistory.CheckPlatformPath(o.DataRoot, o.Platform, false); err != nil {
		return 0, err
	}
	if _, err := nativeScope(o); err != nil {
		return 0, err
	}
	filters := make([]func(string) bool, len(jobs))
	totals := make([]int64, len(jobs))
	for i, j := range jobs {
		filters[i] = catalogfold.ProviderStageFilter(j.Source, j.Type)
	}
	var total int64
	base := filepath.Join(o.DataRoot, "platforms", o.Platform)
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file in platform: %q", d.Name())
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		for i, include := range filters {
			if include(filepath.ToSlash(rel)) {
				totals[i] += info.Size()
				total = max(total, totals[i])
			}
		}
		return nil
	})
	return total, err
}

type Runner func(Job, Options, store.SourcesConfig, taskprogress.Func) (any, error)

// RunRecorded publishes one complete provider job. A partial provider failure
// leaves the platform untouched. Quota, caches and reports stay outside history.
func RunRecorded(job Job, o Options, config store.SourcesConfig, progress taskprogress.Func, origin string, run Runner) (any, catalogfold.MutationResult, error) {
	var record catalogfold.MutationResult
	if err := validateHistory(o); err != nil {
		return nil, record, err
	}
	if !o.Apply || !Supported(job) || run == nil || job.Platform != "" && job.Platform != o.Platform {
		return nil, record, fmt.Errorf("recorded fetch requires one valid job for the selected platform and --apply")
	}
	kind := "provider"
	if job.Type != "metadata" {
		kind = "media"
	}
	var result any
	native, err := nativeScope(o)
	if err != nil {
		return nil, record, err
	}
	work := func(stage string) error {
		o.CatalogRoot = stage
		o.History = true
		var err error
		result, err = run(job, o, config, progress)
		return err
	}
	if kind == "media" {
		record, err = catalogfold.ProviderMediaMutation(context.Background(), o.DataRoot, o.Platform, origin, job.Source, job.Type, true, work)
	} else if native {
		record, err = catalogfold.NativeMutation(context.Background(), o.DataRoot, o.Platform, origin, kind, true, true, work)
	} else {
		record, err = catalogfold.RecordMutation(context.Background(), o.DataRoot, o.Platform, origin, kind, work)
	}
	if err != nil {
		if !record.Published {
			return nil, record, fmt.Errorf("fetch task was not published: %w", err)
		}
		return result, record, fmt.Errorf("fetch task was published, check history before retrying: %w", err)
	}
	return result, record, nil
}
