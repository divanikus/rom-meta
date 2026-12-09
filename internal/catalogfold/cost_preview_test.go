package catalogfold

import (
	"reflect"
	"testing"
)

func TestHistoryCostPreviewIsolated(t *testing.T) {
	for _, kind := range []string{"fold", "split", "mixed arcade"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			var plan string
			if kind == "split" {
				_, plan = splitFixture(t, root)
			} else {
				platform := "Console"
				if kind == "mixed arcade" {
					platform = "Arcade"
					root, _ = mameFixture(t, false, nil)
				}
				writeFoldGame(t, root, platform, "Orbit USA", "orbit_us", "Orbit", "991")
				writeFoldGame(t, root, platform, "Orbit Japan", "orbit_jp", "Orbit", "991")
			}
			before := physicalTree(t, root)
			var cost *MutationCost
			if kind == "split" {
				result, err := Split(SplitOptions{DataRoot: root, ReviewPlan: plan, History: true, KeepBackup: true})
				if err != nil || result.Apply || result.TransactionID != "" || result.Backup != "" || result.LinkedFiles != 0 || result.CopiedFiles != 0 {
					t.Fatal(result, err)
				}
				cost = result.HistoryCost
			} else {
				result, err := Fold(Options{DataRoot: root, History: true, KeepBackup: true})
				if err != nil || len(result.PlatformResults) != 1 || result.AppliedGroupCount != 0 || result.MovedFileCount != 0 || len(result.Backups) != 0 || result.PlatformResults[0].TransactionID != "" {
					t.Fatal(result, err)
				}
				for _, group := range result.Groups {
					if group.Applied || group.MovedFileCount != 0 {
						t.Fatal("preview reported applied group", group)
					}
				}
				cost = result.PlatformResults[0].HistoryCost
			}
			if cost == nil || cost.Paths == 0 || cost.ChangedBytes <= 0 || cost.NewBytes <= 0 || cost.StageBytes <= 0 || cost.PeakBytes < cost.NewBytes+cost.StageBytes {
				t.Fatal("incomplete preview", cost)
			}
			if !reflect.DeepEqual(before, physicalTree(t, root)) {
				t.Fatal("preview changed the catalog, bindings or runtime")
			}
		})
	}
}
