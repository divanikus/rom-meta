package cataloghistory

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"rommeta/internal/catalogtxn"
)

// CheckProjection applies the same privacy policy during read-only planning
// as Prepare does later on the independent physical stage.
func CheckProjection(name string, data []byte) error {
	if err := validatePayloadName(name); err != nil {
		return err
	}
	if strings.HasSuffix(name, "/metadata.zip") {
		return validatePack(bytes.NewReader(data), int64(len(data)), "metadata.zip")
	}
	_, member, _ := strings.Cut(name, "/")
	return checkMemberContent(bytes.NewReader(data), member, int64(len(data)), false)
}

func CheckTreeNames(t catalogtxn.Tree) error { return t.CheckNames(safeRel) }

// CheckMigrationReady prevents presenting an interrupted publication as an
// already-completed migration, even when the new platform is visible.
func CheckMigrationReady(ctx context.Context, root, platform string) error {
	ids, err := recordIDs(root)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, err := load(root, id)
		if err != nil {
			return fmt.Errorf("cannot establish history scope for %s: %w", id, err)
		}
		if !strings.EqualFold(r.m.Changes.Platform, platform) {
			continue
		}
		if err := r.checkMigrationPending(); err != nil {
			return err
		}
		if r.Committed() {
			if err := r.objectsOK(); err != nil {
				return fmt.Errorf("history %s uncertain: %w", id, err)
			}
		}
	}
	return nil
}
