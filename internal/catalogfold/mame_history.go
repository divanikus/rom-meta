package catalogfold

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/arcaderepair"
	"rommeta/internal/cataloghistory"
	"rommeta/internal/catalogtxn"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/dat"
)

// Re-run the normal manifest-bound Arcade repair on a private root. Both
// ordinary changes and the selected native groups enter one platform swap.
func (tx *platformTransaction) stageMAME(plan *mameFoldPlan, targets []string) error {
	if plan == nil || plan.work == "" || tx.changes.Platform != "Arcade" || !tx.history {
		return fmt.Errorf("missing MAME history scope")
	}
	report := plan.report
	root := filepath.Dir(filepath.Dir(tx.originalPath))
	absolute, err := filepath.Abs(root)
	if err != nil || !strings.EqualFold(filepath.Clean(report.DataRoot), absolute) {
		return fmt.Errorf("MAME plan root mismatch")
	}
	rel := "bindings/romsets/mame/" + report.Snapshot + "/catalog.yaml"
	if err := cataloghistory.CopyBinding(root, tx.stageRoot, rel); err != nil {
		return err
	}
	// The review is disposable. Never rewrite the user's root or a supplied
	// review file. ApplySelected can change its binding projection in place.
	review, err := os.MkdirTemp("", "rommeta-mame-history-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(review)
	if err := copyMutationTree(tx.ctx, filepath.Join(plan.work, "review"), review); err != nil {
		return err
	}
	report.DataRoot, err = filepath.Abs(tx.stageRoot)
	if err != nil {
		return err
	}
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	file := filepath.Join(review, "review.json")
	if err = os.WriteFile(file, data, 0600); err != nil {
		return err
	}
	if len(targets) > 0 {
		_, err = arcaderepair.ApplySelected(tx.stageRoot, file, targets, false)
	} else {
		_, err = arcaderepair.ApplyWithBackup(tx.stageRoot, file, false)
	}
	if err != nil {
		return err
	}
	tx.changes.Binding, err = cataloghistory.BindingChange(root, tx.stageRoot, rel)
	if err != nil {
		return err
	}
	if tx.changes.Binding.Before.SHA256 != report.BindingBefore {
		return fmt.Errorf("MAME binding changed during review")
	}
	for _, g := range report.Groups {
		if len(targets) > 0 && !slices.Contains(targets, g.Target) {
			continue
		}
		tx.changes.Actions = append(tx.changes.Actions, catalogtxn.Action{Kind: "mame", Inputs: g.Sources, Targets: []string{g.Target}})
	}
	return validateBindingCards(tx.stageRoot, tx.changes.Binding, cataloghistory.Cards(tx.changes))
}

func validateBindingCards(root string, b *catalogtxn.Change, cards []string) error {
	if b == nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(b.Path)))
	if err != nil {
		return err
	}
	var doc struct{ Sets map[string]dat.ArcadeBinding }
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Sets) == 0 {
		return fmt.Errorf("invalid MAME binding document %s", b.Path)
	}
	selected := map[string]bool{}
	for _, card := range cards {
		selected[card] = true
	}
	releases := map[string]*yaml.Node{}
	for id, set := range doc.Sets {
		if !selected[set.Game] || set.Platform != "Arcade" {
			continue
		}
		if releases[set.Game] == nil {
			game, err := reversalYAML(filepath.Join(root, "platforms", "Arcade", set.Game), "game.yaml")
			if err != nil {
				return fmt.Errorf("MAME set %s card %s: %w", id, set.Game, err)
			}
			releases[set.Game] = catalogyaml.Value(game, "releases")
		}
		if catalogyaml.Value(releases[set.Game], set.Release) == nil {
			return fmt.Errorf("MAME set %s requires %s/%s", id, set.Game, set.Release)
		}
	}
	return nil
}
