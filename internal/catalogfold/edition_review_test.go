package catalogfold

import (
	"bytes"
	cm "rommeta/internal/catalogmodel"
	"testing"
)

func TestEditionTemplateAndDecisionChecks(t *testing.T) {
	const game = `schema_version: 2
title: Orbit Plus
default_edition: base
editions:
  base:
    default_release: A
    releases: {A: {}, B: {}, C: {}}
sources:
  launchbox:
    matches:
      - database_id: "20"
        targets: [{edition: base, release: C}, {edition: base, release: B}]
      - database_id: "10"
        targets: [{edition: base, release: A}]
  igdb:
    matches:
      - igdb_id: 2
        title: Orbit Plus
        relationships: [{type: expanded_edition_of, target_id: "1"}]
        targets: [{edition: base, release: B}]
      - igdb_id: 1
        title: Orbit
        targets: [{edition: base, release: A}]
`
	c, err := cm.Decode("Orbit", []byte(game), nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := []*cm.Card{c}
	data, err := EditionTemplate("System", cards)
	if err != nil {
		t.Fatal(err)
	}
	edited, count, err := projectEditions("System", cards, data)
	if err != nil || count != 1 || len(edited) != 1 {
		t.Fatalf("%v %d %s", err, count, data)
	}
	g := edited[0].Game
	if g.Editions["base"].Title != "Orbit" || g.Editions["expanded"].Title != "Orbit Plus" || len(g.Editions["expanded"].Releases) != 2 || len(c.Game.Editions) != 1 {
		t.Fatal(string(data))
	}
	for _, bad := range [][]byte{
		bytes.ReplaceAll(data, []byte("System"), []byte("Other")),
		append(bytes.Clone(data), []byte("misspelled: true\n")...),
		append(bytes.Clone(data), []byte("---\nplatform: Other\n")...),
		bytes.ReplaceAll(data, []byte("game: Orbit"), []byte("game: Else")),
		bytes.ReplaceAll(data, []byte("Orbit"), []byte("Missing")),
	} {
		if _, _, err := projectEditions("System", cards, bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, pair := range [][2]string{{"expanded_edition_of", "port_of"}, {"release: C", "release: A"}, {"release: B}]\n      - igdb_id", "release: A}]\n      - igdb_id"}, {"target_id: \"1\"", "target_id: \"9\""}, {"database_id: \"20\"", "database_id: \"10\""}} {
		src := bytes.Replace([]byte(game), []byte(pair[0]), []byte(pair[1]), 1)
		card, err := cm.Decode("Orbit", src, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := suggestEdition(card); ok {
			t.Errorf("accepted %v", pair)
		}
	}
}
