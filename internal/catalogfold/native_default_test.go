package catalogfold

import (
	"fmt"
	"path/filepath"
	"testing"

	cm "rommeta/internal/catalogmodel"
)

func TestNativeFoldPreservesDeferredDefault(t *testing.T) {
	for _, pending := range []string{"One", "Two", "Three", ""} {
		t.Run("pending-"+pending, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "platforms", "Console")
			for _, row := range []struct{ folder, region string }{{"One", "USA"}, {"Two", "World"}, {"Three", "Japan"}} {
				folder := row.folder
				raw := fmt.Sprintf(`schema_version: 2
title: Orbit
editions:
  base:
    releases:
      "Orbit (%s)": {}
sources:
  launchbox:
    matches:
      - database_id: "10"
        title: Orbit
`, row.region)
				if folder == pending {
					raw += `discs:
  pending:
    hold: disc fragment without an accepted set
migration_review:
  source: deferred-discs-v1
  reasons:
    - 'default_release: "pending" has no playable release'
    - 'entry "pending": disc fragment without an accepted set'
  default_release: pending
`
				}
				writeFoldFile(t, filepath.Join(dir, folder, "game.yaml"), raw)
			}
			result, err := Fold(Options{DataRoot: root, Platform: "Console", History: true, Apply: true})
			if err != nil || result.AppliedGroupCount != 1 {
				t.Fatalf("fold: %+v %v", result.Groups, err)
			}
			cards, err := cm.ReadNativePlatform(dir)
			if err != nil || len(cards) != 1 {
				t.Fatalf("read: %v, %v", cards, err)
			}
			card := cards[0]
			if card.Folder != "One" || len(card.Game.Editions["base"].Releases) != 3 {
				t.Fatalf("unexpected merged card: %+v", card.Game)
			}
			_, release, ok := card.Default()
			if pending == "" {
				if !ok || release != "Orbit (USA)" {
					t.Fatalf("lost prior singleton default: %q, %t", release, ok)
				}
			} else if ok || !card.HasDeferredDefault() || !card.DeferredFragment("pending") {
				t.Fatalf("lost deferred default or fragment: selected=%q (%t), marker=%t, fragment=%t", release, ok, card.HasDeferredDefault(), card.DeferredFragment("pending"))
			}
		})
	}
}
