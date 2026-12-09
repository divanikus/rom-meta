package cataloghistory

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"rommeta/internal/catalogaccess"
	"rommeta/internal/catalogtxn"
)

func TestSwitchProcessDeath(t *testing.T) {
	const env = "ROMMETA_TEST_PUBLICATION_EXIT"
	if root := os.Getenv(env); root != "" {
		r, err := load(root, os.Getenv(env+"_ID"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = publishFiles(t.Context(), root, filepath.Join(root, ".rommeta", "fold-sample"), r.Changes(), r,
			func() error { return nil }, func() error { os.Exit(79); return nil })
		t.Fatalf("child did not stop after the first rename: %v", err)
	}
	s := example(t, 1, true)
	s.prepare(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestSwitchProcessDeath$")
	cmd.Env = append(os.Environ(), env+"="+s.root, env+"_ID="+s.changes.ID)
	if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 79 {
		t.Fatalf("child: %v %s", err, out)
	}
	ctx := t.Context()
	plan, err := RecoverMigration(ctx, s.root, s.changes.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := RecoverMigration(ctx, s.root, s.changes.ID, plan.Revision, func(string) error { return nil })
	if err != nil || !got.Applied {
		t.Fatal(got, err)
	}
	r, err := load(s.root, s.changes.ID)
	if err != nil || !r.Committed() {
		t.Fatal("missing commit", err)
	}
	if err := r.CheckResult(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchResume(t *testing.T) {
	for _, history := range []bool{false, true} {
		for stop := 1; stop <= 5; stop++ {
			t.Run(fmt.Sprintf("history=%t/step=%d", history, stop), func(t *testing.T) {
				s := example(t, 1, true)
				var record *Record
				if history {
					record = s.prepare(t)
				}
				ctx := t.Context()
				interrupted := errors.New("interrupted")
				moves := 0
				hook := func() error {
					moves++
					if moves == stop {
						return interrupted
					}
					return nil
				}
				_, err := publishFiles(ctx, s.root, s.stage, s.changes, record, func() error { return interrupted }, hook)
				if !errors.Is(err, interrupted) {
					t.Fatalf("missed interruption %v", err)
				}
				if catalogaccess.Check(s.root) == nil || Reconcile(ctx, s.root, "") == nil {
					t.Fatal("allowed reader or writer during interrupted publication")
				}
				rows, err := Inspect(s.root)
				if err != nil || len(rows) != 1 || rows[0].ID != s.changes.ID {
					t.Fatal(rows, err)
				}
				plan, err := RecoverMigration(ctx, s.root, s.changes.ID, "", nil)
				if err != nil || plan.Revision == "" {
					t.Fatal(plan, err)
				}
				called := 0
				refresh := func(p string) error {
					if p != "Console" {
						t.Fatal(p)
					}
					called++
					return nil
				}
				if _, err := RecoverMigration(ctx, s.root, s.changes.ID, "stale", refresh); err == nil {
					t.Fatal("stale recovery")
				}
				got, err := RecoverMigration(ctx, s.root, s.changes.ID, plan.Revision, refresh)
				if err != nil || !got.Applied || called != 1 {
					t.Fatal(got, err, called)
				}
				if err = catalogaccess.Check(s.root); err != nil {
					t.Fatal(err)
				}
				if _, err = os.Stat(filepath.Join(s.root, switchDir(s.changes.ID))); !os.IsNotExist(err) {
					t.Fatal("slots left over", err)
				}
				actual, err := catalogtxn.Inspect(ctx, s.live)
				if err != nil || len(s.after.Diff(actual)) != 0 {
					t.Fatal("wrong endpoint", err, s.after.Diff(actual))
				}
				if history {
					r, err := load(s.root, s.changes.ID)
					if err != nil || !r.Committed() {
						t.Fatal("missing history", err)
					}
					if err = r.CheckResult(ctx); err != nil {
						t.Fatal(err)
					}
				} else if _, err := os.Stat(filepath.Join(s.root, historyRoot)); !os.IsNotExist(err) {
					t.Fatal("unrequested permanent history")
				}
			})
		}
	}
}
func TestSwitchRefusesDrift(t *testing.T) {
	s := example(t, 1, false)
	ctx := t.Context()
	_, err := publishFiles(ctx, s.root, s.stage, s.changes, s.prepare(t), func() error { return nil }, func() error { return fmt.Errorf("stop") })
	if err == nil {
		t.Fatal("expected interruption")
	}
	dst := filepath.Join(s.live, "Game000", "game.yaml")
	if err = os.WriteFile(dst, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = RecoverMigration(ctx, s.root, s.changes.ID, "", nil); err == nil {
		t.Fatal("accepted unrelated write")
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != "external" {
		t.Fatal("overwrote live edit")
	}
}
