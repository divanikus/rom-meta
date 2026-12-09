package catalogfold

import (
	"context"
	"fmt"
	"path/filepath"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogedit"
	"rommeta/internal/cataloghistory"
)

// RecoverMigration is the only writer allowed to resolve a pending schema
// swap. A preview never takes a lock or creates runtime or derived files.
func RecoverMigration(ctx context.Context, root, id, revision string, apply bool) (cataloghistory.MigrationRecovery, error) {
	var empty cataloghistory.MigrationRecovery
	if id == "" || apply != (revision != "") {
		return empty, fmt.Errorf("recovery requires a transaction and a preview revision only for apply")
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return empty, err
	}
	if !apply {
		return cataloghistory.RecoverMigration(ctx, abs, id, "", nil)
	}
	// Validate the existing history namespace before creating a guard.
	migration, err := cataloghistory.IsMigration(abs, id)
	if err != nil {
		return empty, err
	}
	if !migration {
		return empty, fmt.Errorf("expected a migration transaction")
	}
	release, err := catalogedit.LockRecovery(abs)
	if err != nil {
		return empty, err
	}
	defer release()
	if metadata, err := cataloghistory.IsMetadataMigration(abs, id); err != nil {
		return empty, err
	} else if metadata {
		unlock, err := catalogaccess.Exclusive(abs)
		if err != nil {
			return empty, err
		}
		defer unlock()
	}
	return cataloghistory.RecoverMigration(ctx, abs, id, revision, func(platform string) error { return refreshMetadata(abs, platform) })
}
