package catalogfold

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"rommeta/internal/catalogchanges"
	"rommeta/internal/dat"
)

// ImportStage gives the CLI and browser the same writer after platform
// detection. A plain preview reads the catalog without staging its media.
func ImportStage(ctx context.Context, root, origin string, schema int, apply, history bool, emit func(MutationResult)) dat.PlatformStage {
	if schema == 1 {
		if history {
			return DATStage(ctx, root, origin, "dat", apply, emit)
		}
		return nil
	}
	if !apply && !history {
		return nil
	}
	return func(platform string, mutate func(string) error) error {
		base := root
		if !apply {
			if _, err := os.Lstat(base); os.IsNotExist(err) {
				base, err = os.MkdirTemp("", "rommeta-v2-preview-")
				if err != nil {
					return err
				}
				defer os.RemoveAll(base)
			}
		}
		result, err := runMutation(ctx, base, platform, origin, "dat", apply, history, 2, mutate)
		if result.Published {
			// A new platform's header is visible only after the stage rename.
			err = errors.Join(err, catalogchanges.Touch(filepath.Join(base, "platforms", platform)))
		}
		if emit != nil && (err == nil || result.Published) {
			emit(result)
		}
		return err
	}
}

// DATStage adapts the DAT writer to one journal transaction per platform.
// The caller owns the catalog writer lock on apply. A later failure can leave
// earlier platforms published, so report each completed result immediately.
func DATStage(ctx context.Context, root, origin, kind string, apply bool, emit func(MutationResult)) dat.PlatformStage {
	run := PreviewMutation
	if apply {
		run = RecordMutation
	}
	return func(platform string, mutate func(string) error) error {
		result, err := run(ctx, root, platform, origin, kind, mutate)
		if err == nil || result.Published {
			emit(result)
		}
		return err
	}
}
