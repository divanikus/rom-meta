package catalogyaml

import "testing"

func TestGamelistMediaAcrossEditions(t *testing.T) {
	const card = `schema_version: 2
sources:
  gamelist.demo:
    matches: [{media: {logo: [{url: media/shared.png}]}}]
editions:
  base:
    sources:
      gamelist.demo:
        matches: [{media: {box_front: [{url: media/USA/cover.png}]}}]
  plus:
    sources:
      gamelist.demo:
        matches: [{media: {box_front: [{url: media/plus/cover.png}]}}]
`
	doc, err := Parse([]byte(card))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := GamelistMediaReferences(doc.Root())
	paths := refs["gamelist.demo"]
	if err != nil || len(paths) != 3 || !paths["media/shared.png"] || !paths["media/USA/cover.png"] || !paths["media/plus/cover.png"] {
		t.Fatal(refs, err)
	}
	bad, err := Parse([]byte(card + "      gamelist.other:\n        matches: [{media: {logo: [{url: media/../escape.png}]}}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := GamelistMediaReferences(bad.Root()); err == nil {
		t.Fatal("unsafe edition URL accepted")
	}
}

func TestGamelistReferencesUnionAndBoundaries(t *testing.T) {
	doc, err := Parse([]byte("sources:\n  gamelist.first:\n    matches:\n      - media: {box_front: [{url: media/A/old.png}]}\n      - media: {box_front: [{url: media/A/new.png}]}\n  gamelist.other:\n    matches: []\n  launchbox:\n    matches:\n      - media: {box_front: [{url: 'https://example.test/image.png'}]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := GamelistMediaReferences(doc.Root())
	if err != nil || len(refs["gamelist.first"]) != 2 || len(refs["gamelist.other"]) != 0 || len(refs) != 2 {
		t.Fatal(refs, err)
	}
	for _, p := range []string{"../outside.png", "media/A/../../outside.png", "C:/outside.png", "https://example.test/image.png"} {
		bad, _ := Parse([]byte("sources:\n  gamelist.first:\n    matches:\n      - media: {box_front: [{url: '" + p + "'}]}\n"))
		if _, err := GamelistMediaReferences(bad.Root()); err == nil {
			t.Fatal("unsafe reference accepted", p)
		}
	}
}
