package discreview

import (
	"bytes"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"rommeta/internal/dat"
)

func sampleDecisions(t *testing.T) Report {
	t.Helper()
	root := t.TempDir()
	putCard(t, root, "Console", "Orbit", evidenceGame, evidenceFP)
	report, err := Plan(root, []string{"Console"}, "", nil)
	if err != nil || report.Counts["candidate"] != 1 {
		t.Fatal(report, err)
	}
	key := "Lessons (UK) (Disc 2) (Water)"
	report.Cards = append(report.Cards, &Proposal{Platform: "Console", Folder: "Lessons (Water)", Source: strings.Repeat("a", 64), Status: "review", Volume: key, Default: key,
		Remaining: []string{key}, Fragments: []Member{DescribeKey(key)}, Related: []Related{{Folder: "Fire"}, {Folder: "Air"}}})
	return report
}

func TestDecisionTemplateAndSubset(t *testing.T) {
	report := sampleDecisions(t)
	raw, err := Template(report)
	if err != nil {
		t.Fatal(err)
	}
	var form decisionForm
	if err := yaml.Unmarshal(raw, &form); err != nil || len(form.Decisions) != 2 {
		t.Fatal(string(raw), err)
	}
	v, g := form.Decisions[0], form.Decisions[1]
	if form.Platform != "Console" || v.Game != "Lessons (Water)" || v.Confirmed || v.Edition != "base" || v.Default != v.Standalone || v.Standalone != report.Cards[1].Volume || len(v.Sets) != 0 ||
		g.Game != "Orbit" || g.Source != report.Cards[0].Source || g.Confirmed || g.Edition != "base" || g.Default != "Orbit" || len(g.Sets) != 1 || g.Sets[0].Name != "Orbit" || len(g.Sets[0].Discs) != 2 || g.Sets[0].Discs[0].Role != "install" || g.Sets[0].Discs[1].Label != "Play" {
		t.Fatal(string(raw))
	}
	for _, rows := range [][]cardDecision{{v}, {g}, {g, v}} {
		for i := range rows {
			rows[i].Confirmed = true
		}
		raw, err := yaml.Marshal(decisionForm{Platform: "Console", Decisions: rows})
		if err != nil {
			t.Fatal(err)
		}
		result, err := Confirm(report, raw)
		if err != nil || len(result) != len(rows) {
			t.Fatal(result, err)
		}
		for i, r := range result {
			if r.Folder != rows[i].Game || (r != report.Cards[0] && r != report.Cards[1]) {
				t.Fatal("expected original proposal", r)
			}
		}
	}
	again, err := Template(report)
	if err != nil || !bytes.Equal(raw, again) {
		t.Fatal("report changed", err)
	}
}

func TestConfirmRejectsIncompleteOrModifiedDecisions(t *testing.T) {
	report := sampleDecisions(t)
	pending, err := Template(report)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.ReplaceAll(string(pending), "confirmed: false", "confirmed: true")
	if _, err := Confirm(report, []byte(raw)); err != nil {
		t.Fatal(err)
	}
	reject := func(t *testing.T, input string) {
		t.Helper()
		if got, err := Confirm(report, []byte(input)); err == nil || got != nil {
			t.Fatalf("accepted %s", input)
		}
	}
	reject(t, string(pending))
	reject(t, raw+"---\nplatform: Console\ndecisions: []\n")
	reject(t, "platform: Console\ndecisions: []\n")
	reject(t, raw+"unexpected: true\n")
	reject(t, raw+"platform: Console\n")
	for _, change := range [][2]string{
		{"confirmed: true", "confirmed: false"}, {"confirmed: true", "confirmed: yes"}, {"confirmed: true", "confirmed: \"true\""},
		{"confirmed: true", "confirmed: null"}, {"confirmed: true", ""}, {"confirmed: true", "unknown: true"},
		{"source_sha256: ", "source_sha256: x"}, {"platform: Console", "platform: console"}, {"game: Orbit", "game: OrBit"},
		{"edition: base", "edition: other"}, {"default_release: Orbit", "default_release: Other"},
		{"default_release: Lessons", "default_release: Different"}, {"standalone: Lessons", "standalone: Different"},
		{"name: Orbit", "name: Other"}, {"number: 1", "number: 2"}, {"number: 1", "number: \"1\""},
		{"disc: Orbit", "disc: Other"}, {"role: install", "role: play"}, {"label: Play", "label: Other"},
		{"role: install", "optional: true"}, {"label: Play", "label: *unknown"},
	} {
		t.Run(change[1], func(t *testing.T) {
			changed := strings.Replace(raw, change[0], change[1], 1)
			if changed == raw {
				t.Fatalf("no match for %q", change[0])
			}
			reject(t, changed)
		})
	}
	for _, test := range []func(*decisionForm){
		func(f *decisionForm) { f.Decisions = append(f.Decisions, f.Decisions[0]) },
		func(f *decisionForm) { f.Decisions[1].Sets[0].Discs = f.Decisions[1].Sets[0].Discs[:1] },
		func(f *decisionForm) { f.Decisions[1].Sets = nil },
		func(f *decisionForm) { f.Decisions[1].Sets[0].Discs[1] = f.Decisions[1].Sets[0].Discs[0] },
		func(f *decisionForm) { f.Decisions[0].Sets = f.Decisions[1].Sets },
	} {
		var modified decisionForm
		if err := yaml.Unmarshal([]byte(raw), &modified); err != nil {
			t.Fatal(err)
		}
		test(&modified)
		data, err := yaml.Marshal(modified)
		if err != nil {
			t.Fatal(err)
		}
		reject(t, string(data))
	}
}

func TestDecisionEligibilityRechecked(t *testing.T) {
	report := sampleDecisions(t)
	raw, err := Template(report)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.ReplaceAll(raw, []byte("confirmed: false"), []byte("confirmed: true"))
	for _, test := range []func(*Proposal){
		func(p *Proposal) { p.Status = "blocked" },
		func(p *Proposal) { p.Volume = ""; p.Status = "review"; p.Related = []Related{{Folder: "Other"}} },
		func(p *Proposal) { p.Findings = append(p.Findings, Finding{Severity: "hold"}) },
		func(p *Proposal) { p.Draft = &dat.DraftProjection{} },
	} {
		next := report
		next.Cards = nil
		for _, p := range report.Cards {
			c := *p
			test(&c)
			next.Cards = append(next.Cards, &c)
		}
		empty, err := Template(next)
		if err != nil || !strings.Contains(string(empty), "decisions: []") {
			t.Fatal(string(empty), err)
		}
		if got, err := Confirm(next, raw); err == nil || got != nil {
			t.Fatal("stale eligibility accepted")
		}
	}
	for _, invalid := range []Report{{}, {Platforms: []string{"Console", "Handheld"}}, {Platforms: []string{"Console"}, Cards: []*Proposal{report.Cards[0], report.Cards[0]}}, {Platforms: []string{"Other"}, Cards: report.Cards}} {
		if _, err := Template(invalid); err == nil {
			t.Fatal("invalid report produced template")
		}
		if _, err := Confirm(invalid, raw); err == nil {
			t.Fatal("invalid report confirmed")
		}
	}
}

func TestConfirmRechecksBothSourceDocuments(t *testing.T) {
	root := t.TempDir()
	plan := func(game, fp string) Report {
		putCard(t, root, "Console", "Orbit", game, fp)
		report, err := Plan(root, []string{"Console"}, "", nil)
		if err != nil || report.Counts["candidate"] != 1 {
			t.Fatal(report, err)
		}
		return report
	}
	before := plan(evidenceGame, evidenceFP)
	raw, err := Template(before)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("confirmed: false"), []byte("confirmed: true"), 1)
	for _, changed := range []Report{
		plan(evidenceGame+"# game changed\n", evidenceFP),
		plan(evidenceGame, evidenceFP+"# register changed\n"),
	} {
		if selected, err := Confirm(changed, raw); err == nil || selected != nil {
			t.Fatal("old decisions accepted after source edit")
		}
	}
}

func TestUnknownReviewFieldBlocksConfirmation(t *testing.T) {
	root := t.TempDir()
	putCard(t, root, "Console", "Orbit", strings.Replace(evidenceGame, "migration_review:", "migration_review:\n  owner_note: keep", 1), evidenceFP)
	report, err := Plan(root, []string{"Console"}, "", nil)
	if err != nil || report.Counts["blocked"] != 1 {
		t.Fatal(report, err)
	}
}
