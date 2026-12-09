package discreview

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func hintRow(keys ...string) *Proposal {
	r := &Proposal{}
	for _, k := range keys {
		r.Fragments = append(r.Fragments, DescribeKey(k))
	}
	r.Groups, r.Remaining = GroupKeys(keys)
	return r
}

func TestHypothesesExtraPairsPreserveEvidence(t *testing.T) {
	for _, tc := range []struct{ kind, a, b string }{
		{"asymmetric_language", "Orbit (World) (En,Ja,Fr,De,Es,It) (Disc 1) (Game Disc)", "Orbit (World) (Disc 2) (Install Disc)"},
		{"asymmetric_language", "Orbit (Europe) (Disc 1)", "Orbit (Europe) (En,Fr,De,Es,It) (Disc 2)"},
		{"asymmetric_language", "Blue Comet + Golden Sky (France) (Fr,Nl) (Disc 1) (Blue Comet)", "Blue Comet + Golden Sky (France) (Disc 2) (Golden Sky)"},
		{"serial_pair", "Tour (Japan) (Disc 1) (SLPS-12100)", "Tour (Japan) (Disc 2) (SLPS-12101)"},
		{"play_install", "Orbit (UAE) (En,Ar) (Game Disc)", "Orbit (UAE) (En,Ar) (Install Disc)"},
	} {
		r := hintRow(tc.b, tc.a)
		got := hypotheses(nil, r)
		if len(got) != 1 || got[0].Kind != tc.kind || got[0].Group != 0 || len(got[0].Members) != 2 || got[0].Members[0].Key != tc.a || got[0].Members[1].Key != tc.b {
			t.Errorf("%s => %+v", tc.kind, got)
			continue
		}
		if tc.kind == "play_install" && (got[0].Members[0].Position != -1 || got[0].Members[1].Position != -1) {
			t.Error("invented a slot")
		}
		if !reflect.DeepEqual(r, hintRow(tc.b, tc.a)) || r.classify() != "unresolved" {
			t.Error("modified proposal", r)
		}
	}
}

func TestHypothesesSeparateFamiliesAndServices(t *testing.T) {
	for _, tc := range []struct {
		kind string
		keys []string
	}{
		{"serial_pair", []string{"Tour (Japan) (Disc 1) (SLPS-12100)", "Tour (Japan) (Disc 2) (SLPM-11111)", "Tour (Japan) (Disc 1) (SLPM-11110)", "Tour (Japan) (Disc 2) (SLPS-12101)"}},
		{"provider_choice", []string{"Kit (Japan) (Disc 2) (OCN)", "Kit (Japan) (Disc 1)", "Kit (Japan) (Disc 2) (@nifty)"}},
	} {
		got := hypotheses(nil, hintRow(tc.keys...))
		slices.Reverse(tc.keys)
		if !reflect.DeepEqual(got, hypotheses(nil, hintRow(tc.keys...))) || len(got) != 2 || got[0].Name == got[1].Name {
			t.Fatal(got)
		}
		for _, h := range got {
			if h.Kind != tc.kind || len(h.Members) != 2 || h.Members[0].Position != 1 || h.Members[1].Position != 2 {
				t.Fatal(h)
			}
			if tc.kind == "provider_choice" && h.Members[0].Key != "Kit (Japan) (Disc 1)" {
				t.Fatal(h)
			}
			if tc.kind == "serial_pair" && strings.Contains(h.Members[0].Key, "SLPS") != strings.Contains(h.Members[1].Key, "SLPS") {
				t.Fatal(h)
			}
		}
	}
}

func TestHypothesesKeepBoundaries(t *testing.T) {
	for _, keys := range [][]string{
		{"Set (Japan) (Disc 1)", "Set (UK) (En,Fr) (Disc 2)"},
		{"Set (Japan) (Disc 1)", "Set (Japan) (Uk,Fr) (Disc 2)"},
		{"Set (Japan) (Disc 1)", "Set (Japan) (En,Fr) (Disc 2) (Rev 1)"},
		{"Set (Japan) (En,Ja) (Disc 1)", "Set (Japan) (En,Fr) (Disc 2)"},
		{"Set (Japan) (Disc 1)", "Set (Japan) (En,Fr) (Disc 2)", "Set (Japan) (De,Es) (Disc 2)"},
		{"Set (Japan) (Disc 1)", "Set (Japan) (En,Fr) (Disk 2)"},
		{"Set (Japan) (Disc 1 of 3)", "Set (Japan) (En,Fr) (Disc 2 of 3)"},
		{"Set (Japan) (Disc 1) (SLPM-00123)", "Set (Japan) (Disc 2) (SLPS-00124)"},
		{"Set (Japan) (Disc 1) (SLPM-00123)", "Set (Japan) (Disc 2) (SLPM-00125)"},
		{"Set (Japan) (Disc 1)", "Set (Japan) (Disc 2) (OCN)", "Set (Japan) (Disc 2) (Rev 1)"},
		{"Set (Japan) (Disc 1) (Beta) (2001-01-02)", "Set (Japan) (Disc 2) (Beta) (2001-02-01)"},
		{"Set (Japan) (Game Disc) (Voice A)", "Set (Japan) (Game Disc) (Voice B)", "Set (Japan) (Install Disc)"},
		{"Set (Japan) (Game Disc)", "Set (Japan) (Install Disc) (Rev 1)"},
		{"Set (Japan) (Game Disc)", "Set (Japan) (Play Disc)", "Set (Japan) (Install Disc)"},
	} {
		got := hypotheses(nil, hintRow(keys...))
		if len(got) != len(keys) || slices.ContainsFunc(got, func(h Hypothesis) bool { return len(h.Members) != 1 }) {
			t.Errorf("%v => %+v", keys, got)
		}
	}
}

func TestHypothesesKeepGroupBoundaries(t *testing.T) {
	r := hintRow("Orbit (Disc 1)", "Orbit (Disc 2)", "Orbit (Disc 3)", "Orbit (Disc 1) (Beta) (2001-02-03)", "Orbit (Disc 2) (Beta) (2001-02-03)")
	r.Findings = []Finding{
		{Severity: "hold", Code: "non_retail", Key: r.Groups[1].Members[0].Key, Group: 2},
		{Severity: "hold", Code: "non_retail", Key: r.Groups[1].Members[1].Key, Group: 2},
		{Severity: "hold", Code: "disc_count_mismatch", Group: 1},
		{Severity: "hold", Code: "disc_count_mismatch", Group: 2},
		{Severity: "hold", Code: "stale_review"},
	}
	got := hypotheses(nil, r)
	if len(got) != 2 || got[0].Group != 1 || got[1].Group != 2 || got[1].Kind != "dated_beta" || !slices.Equal(got[0].Holds, []string{"disc_count_mismatch", "stale_review"}) || !slices.Equal(got[1].Holds, []string{"disc_count_mismatch", "non_retail", "stale_review"}) || !slices.Contains(got[1].Details, "check_build_completeness") || r.classify() != "blocked" {
		t.Fatalf("%+v", got)
	}
}

func TestHypothesesDifferingFields(t *testing.T) {
	body := strings.Replace(evidenceGame, "serial: G2", "serial: G2, version: 1.01", 1)
	body = strings.Replace(body, "    authority: {source: redump, entry_name: Orbit (Disc 2)", "    languages: [De]\n    revision: A\n    authority: {source: redump, entry_name: Orbit (Disc 2)", 1)
	c := evidenceCard(t, "Orbit", body, evidenceFP)
	r := hintRow("Orbit (Disc 1) (Install)", "Orbit (Disc 2) (Play)")
	r.Findings = evidencePair(c)
	r.Default = r.Fragments[0].Key
	h := hypotheses(c, r)[0]
	if !slices.Equal(h.Differences, []string{"languages", "revision", "version"}) || !slices.Contains(h.Holds, "group_metadata_mismatch") || !slices.Contains(h.Details, "physical_default") || !slices.Contains(h.Details, "risky_default") {
		t.Fatal(h)
	}
}

func TestHypothesesIsolatedPositions(t *testing.T) {
	for _, tc := range []struct {
		kind, detail string
		keys         []string
	}{
		{"second_disc_only", "check_content_or_installer", []string{"Set (USA) (Disc 2)", "Set (Europe) (Disc 2) (Rev 1)"}},
		{"single_position", "only_one_position", []string{"Set (Japan) (Disc 0)", "Set (Japan) (Disc 0) (Rev 1)"}},
		{"bonus_owner", "check_main_release", []string{"Set (USA) (Bonus Disc)"}},
		{"role_only", "check_role", []string{"Set (USA) (Install Disc)"}},
		{"volume", "check_independent_use", []string{"Set (Germany) (Disc 2) (Lektion 3)"}},
	} {
		r := hintRow(tc.keys...)
		r.Folder = "Set (Lektion 3)"
		got := hypotheses(nil, r)
		if len(got) != len(tc.keys) {
			t.Fatal(got)
		}
		for _, h := range got {
			if h.Kind != tc.kind || !slices.Contains(h.Details, tc.detail) {
				t.Error(h)
			}
		}
	}
}

func TestHypothesesPlanReportsEveryFragment(t *testing.T) {
	root := t.TempDir()
	body := strings.ReplaceAll(evidenceGame, "Orbit (Disc 1)", "Orbit (World) (Disc 1)")
	body = strings.ReplaceAll(body, "Orbit (Disc 2)", "Orbit (World) (En,Ja) (Disc 2)")
	for _, field := range []string{"entry_name: ", "disc: "} {
		k := "Orbit (World) (En,Ja) (Disc 2) (Play)"
		body = strings.ReplaceAll(body, field+k, field+"'"+k+"'")
	}
	reg := strings.ReplaceAll(evidenceFP, "Orbit (Disc 1)", "Orbit (World) (Disc 1)")
	reg = strings.ReplaceAll(reg, "Orbit (Disc 2)", "Orbit (World) (En,Ja) (Disc 2)")
	putCard(t, root, "Console", "Orbit", body, reg)
	report, err := Plan(root, []string{"Console"}, "", nil)
	if err != nil || len(report.Cards) != 1 {
		t.Fatal(report, err)
	}
	row := report.Cards[0]
	if row.Status != "unresolved" || len(row.Groups) != 0 || len(row.Remaining) != 2 || len(row.Hypotheses) != 1 || row.Hypotheses[0].Kind != "asymmetric_language" || !slices.Equal(row.Hypotheses[0].Members, row.Fragments) {
		t.Fatalf("%+v", row)
	}
}
