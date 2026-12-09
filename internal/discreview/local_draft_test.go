package discreview

import (
	"strings"
	"testing"

	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/dat"
)

func TestDraftsArePendingAndSeparate(t *testing.T) {
	root := t.TempDir()
	putCard(t, root, "Console", "Orbit", evidenceGame, evidenceFP)
	report, err := Plan(root, []string{"Console"}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	form, err := DraftTemplate(report)
	if err != nil || !strings.Contains(string(form), "confirmed: false") {
		t.Fatal(err, string(form))
	}
	c, err := cm.Decode("Orbit", []byte(evidenceGame), []byte(evidenceFP))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := dat.ProjectReviewedDiscs("Console", []*cm.Card{c}, form); err == nil {
		t.Fatal("draft supplied consent")
	}
	accepted := []byte(strings.Replace(string(form), "confirmed: false", "confirmed: true", 1))
	if _, err := dat.PreviewLocalDiscDraft("Console", c, accepted); err == nil {
		t.Fatal("preview accepted confirmed input")
	}
	if _, _, err := dat.ProjectReviewedDiscs("Console", []*cm.Card{c}, accepted); err != nil {
		t.Fatal(err)
	}
	report.Cards[0].LocalDraft.Confirmed = true
	if _, err := DraftTemplate(report); err == nil {
		t.Fatal("template published a confirmation")
	}
	if _, err := DraftTemplate(Report{Platforms: []string{"A", "B"}}); err == nil {
		t.Fatal("multiple platforms")
	}
}

func TestDraftExceptions(t *testing.T) {
	r := hintRow("Orbit (USA) (Bonus Disc)")
	r.Folder = "Orbit"
	r.Platform = "Console"
	r.Inventory = []InventoryHint{{Kind: "possible_owner", Folder: r.Folder, Platform: r.Platform, Edition: "base", Fragment: r.Fragments[0].Key, Release: "Orbit (USA)"}}
	d := localDraft(r)
	if d == nil || !d.Sets[0].Discs[1].Optional || !d.Sets[0].Discs[0].Main {
		t.Fatal(d)
	}
	r.Inventory[0].CheckLanguages = true
	if localDraft(r) != nil {
		t.Fatal("uncertain main release")
	}
	r.Inventory[0].CheckLanguages = false
	r.Default = r.Fragments[0].Key
	if localDraft(r) != nil {
		t.Fatal("implicit default choice")
	}
	r = hintRow("Course (USA) (Disc 2) (Speech)")
	r.Folder = "Course (Speech)"
	r.Platform = "Philips - CD-i"
	r.Default = r.Fragments[0].Key
	r.Hypotheses = hypotheses(nil, r)
	if d := localDraft(r); d == nil || len(d.Standalone) != 1 {
		t.Fatal(d)
	}
	r.Platform = "Console"
	if localDraft(r) != nil {
		t.Fatal("assumed independent use")
	}
	r = hintRow("Orbit (USA) (Disc 1) (Game Disc)", "Orbit (USA) (En,Fr) (Disc 2) (Install Disc)")
	r.Hypotheses = hypotheses(nil, r)
	h := &r.Hypotheses[0]
	h.Differences = []string{"languages"}
	h.Holds = []string{"group_metadata_mismatch"}
	if d := localDraft(r); d == nil || len(d.Sets) != 1 || d.Sets[0].Discs[1].Optional {
		t.Fatal(d)
	}
	h.Differences = append(h.Differences, "version")
	if localDraft(r) != nil {
		t.Fatal("ignored build mismatch")
	}
}

func TestNoPressingFallbackOnCountConflict(t *testing.T) {
	r := hintRow("Orbit (Disc 1) (1M)", "Orbit (Disc 2) (1M)")
	r.Groups = []Group{{Name: "Orbit", Members: r.Fragments}}
	r.Findings = []Finding{{Severity: "hold", Code: "disc_count_mismatch", Group: 1}}
	r.Hypotheses = hypotheses(nil, r)
	for _, m := range r.Fragments {
		r.Inventory = append(r.Inventory, InventoryHint{Kind: "same_position", Fragment: m.Key, Release: "Orbit", Edition: "base"})
	}
	if d := localDraft(r); d != nil {
		t.Fatal(d)
	}
}
