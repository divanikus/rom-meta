package cataloghistory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/catalogfstest"
	"rommeta/internal/catalogtxn"
)

const providerStory = `sources:
  launchbox:
    matches:
      - title: "Milo and Cookie: The Lost Castle"
        titles:
          - title: "Milo and Cookie : The Glass Door"
        alternate_titles: [Milo, 'Milo and Cookie : The Golden Key']
        descriptions:
          en: |-
            Some things are hard to explain.
            The prince has a secret: he loves baking.
            Can his friends help?
  openvgdb:
    matches:
      - title: "Milo and Cookie: The Lost Castle"
  screenscraper:
    matches:
      - descriptions: {en: 'They share a secret: the castle can fly.'}
`

func TestHistoryProviderTextProjectionAndPreparation(t *testing.T) {
	for _, packed := range []bool{false, true} {
		for _, bad := range []string{"", "before", "after"} {
			name := "game.yaml"
			if packed {
				name = "metadata.zip"
			}
			t.Run(name+"/"+bad, func(t *testing.T) {
				s := migrationJournalSample(t)
				rel := "Game000/" + name
				for _, side := range []struct{ name, dir string }{{"before", s.live}, {"after", s.staged}} {
					file := filepath.Join(side.dir, "Game000", "game.yaml")
					body, err := os.ReadFile(file)
					if err != nil {
						t.Fatal(err)
					}
					body = append(body, providerStory...)
					if side.name == bad {
						body = append(body, "other: {secret: sentinel}\n"...)
					}
					policyFixture(t, side.dir, "Game000/game.yaml", body)
					if packed {
						catalogfstest.Pack(t, side.dir)
					}
					payload, err := os.ReadFile(filepath.Join(side.dir, rel))
					if err != nil {
						t.Fatal(err)
					}
					var want error
					if side.name == bad {
						want = errPrivate
					}
					if err = CheckProjection(rel, payload); !errors.Is(err, want) {
						t.Fatalf("projection %s: %v", side.name, err)
					}
				}
				var err error
				s.before, err = catalogtxn.InspectPayload(t.Context(), s.live)
				if err != nil {
					t.Fatal(err)
				}
				s.after, err = catalogtxn.InspectPayload(t.Context(), s.staged)
				if err != nil {
					t.Fatal(err)
				}
				s.changes.ExpectedRevision = s.before.Revision
				s.changes.Files = s.before.Diff(s.after)
				r, err := Prepare(t.Context(), s.root, s.stage, s.backup, false, s.changes, s.before, s.after)
				if bad != "" {
					if !errors.Is(err, errPrivate) || r != nil {
						t.Fatalf("accepted private %s: %v", bad, err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if err = r.VerifyBefore(); err != nil {
					t.Fatal(err)
				}
				if err = r.objectsOK(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestHistoryProviderTextScope(t *testing.T) {
	for _, member := range []string{"notes.txt", "readme.md", "fingerprints.yaml", "releases/old/game.yaml"} {
		if err := CheckProjection("Game/"+member, []byte(providerStory)); !errors.Is(err, errPrivate) {
			t.Errorf("%s: %v", member, err)
		}
	}
	replace := func(s string) string {
		return strings.Replace(providerStory, "The prince has a secret: he loves baking.", s, 1)
	}
	for label, body := range map[string]string{
		"key":               providerStory + "extra: {nested: {secret: sentinel}}\n",
		"credential key":    providerStory + "extra: {private_cookie: sentinel}\n",
		"title child":       providerStory + "  igdb: {matches: [{title: {secret: sentinel}}]}\n",
		"notes":             providerStory + "notes: 'The prince has a secret: he loves baking.'\n",
		"comment":           providerStory + "# The prince has a secret: he loves baking.\n",
		"same line comment": strings.Replace(providerStory, "en: |-", "en: |- # They have a secret: the castle flies.", 1),
		"unknown provider":  strings.Replace(providerStory, "launchbox:", "custom:", 1),
		"unknown field":     strings.Replace(providerStory, "alternate_titles:", "custom:", 1),
		"nested field":      strings.Replace(providerStory, "        titles:", "        other:\n          titles:", 1),
		"extra document":    providerStory + "---\ntitle: Other\n",
		"bad YAML":          providerStory + "error: [\n",
		"duplicate key":     providerStory + "sources: {}\n",
		"alias":             strings.Replace(providerStory, "en: |-", "en: &copy |-", 1) + "note: *copy\n",
		"plain assignment":  replace("secret: sentinel"),
		"equals":            replace("The prince has a secret=sentinel"),
		"code":              replace(`print("The prince has a secret: he loves baking.")`),
		"code block":        replace("```The prince has a secret: he loves baking.```"),
		"token":             replace("The prince has a secret: abc123xyz"),
		"single word":       replace("The prince has a secret: sentinel."),
		"setting":           replace("My client secret: never reveal this"),
		"shell title":       replace(`echo "Secret: Blue River Stone"`),
		"header title":      replace(`Header: "Secret: Blue River Stone"`),
		"bare value":        replace("important secret: Blue River Stone"),
		"plain password":    replace("password: save my progress"),
		"next line":         replace("The prince has a secret: he loves baking.\n            secret: sentinel"),
		"URL":               replace("The prince has a secret: he loves https://example.org/a?signature=sentinel"),
		"userinfo":          replace("The prince has a secret: he loves https://user:sentinel@example.org"),
		"bearer":            replace("The prince has a secret: he loves Bearer sentinel"),
		"cookie":            strings.Replace(providerStory, "The Lost Castle", "Session ID=sentinel", 1),
		"cookie header":     replace("Cookie: session=sentinel"),
		"escaped key":       providerStory + `extra: {"se\u0063ret": sentinel}`,
		"escaped value":     providerStory + `extra: "tok\u0065n: sentinel"`,
		"wrong locale":      strings.Replace(providerStory, "en: |-", "fr: |-", 1),
		"merge key":         providerStory + "extra: {<<: {item: value}}\n",
		"too large":         providerStory + strings.Repeat(" ", maxProviderTextCheck),
	} {
		t.Run(label, func(t *testing.T) {
			if err := CheckProjection("Game/game.yaml", []byte(body)); !errors.Is(err, errPrivate) {
				t.Fatalf("unsafe provider text: %v", err)
			}
		})
	}
	for _, body := range []string{
		strings.ReplaceAll(providerStory, "\n", "\r\n"),
		strings.Replace(providerStory, "en: |-", "en: >-", 1),
		replace("Milo has a secret: she's actually a magician."),
		replace("You've got a secret: you love sailing."),
		replace("A visitor with a secret: she remembers everything."),
		replace(`The prince ("The Baker") has a secret: he loves baking.`),
		"# " + strings.Repeat("x", 65530) + "\n" + providerStory,
	} {
		if err := CheckProjection("Game/game.yaml", []byte(body)); err != nil {
			t.Fatalf("valid story: %v", err)
		}
	}
	if err := CheckProjection("Game/game.yaml", append([]byte(providerStory), 0)); !errors.Is(err, errIneligible) {
		t.Fatalf("binary input: %v", err)
	}
}

func TestMigrationProviderPhrases(t *testing.T) {
	for _, tc := range []struct{ field, phrase string }{
		{"en", "The village has a dark secret: they live underground."},
		{"en", "A shocking secret: Aliens Have Landed."},
		{"en", "She reads \"Secret: The Golden Key\" before bedtime."},
		{"en", "Moves 2. SECRET: Down(x2), Up(x2), Left."},
		{"fr", "Un prince cherche un passage secret : derrière cette porte se cache une ville."},
		{"it", "Continua password: salva e poi riprendi la partita."},
		{"pt", "Recurso de password: salve seus dados antes de sair."},
	} {
		good := "sources:\n  screenscraper:\n    matches:\n      - descriptions:\n          " + tc.field + ": |-\n            " + tc.phrase + "\n"
		if err := CheckProjection("Game/game.yaml", []byte(good)); err != nil {
			t.Fatalf("%s: %v", tc.field, err)
		}
		for _, bad := range []string{
			good + "password: sentinel\n",
			good + "# secret: sentinel\n",
			good + "            client secret: never reveal this\n",
			good + "            password: sentinel\n",
			good + "            authorization: Bearer sentinel\n",
			strings.Replace(good, "screenscraper:", "unknown:", 1),
			strings.Replace(good, tc.field+": |-", "notes: |-", 1),
		} {
			if err := CheckProjection("Game/game.yaml", []byte(bad)); !errors.Is(err, errPrivate) {
				t.Errorf("accepted unrelated credential or field for %s", tc.field)
			}
		}
	}
	for _, tc := range []struct {
		title string
		allow bool
	}{
		{"Top Secret: The Lost Castle", true}, {"Top Secret: sentinel", false},
		{"Client Secret: The Lost Castle", false}, {"Top Secret: Key_A3X7", false},
	} {
		b := []byte("sources: {igdb: {matches: [{alternate_titles: ['" + tc.title + "']}]}}\n")
		if err := CheckProjection("Game/game.yaml", b); (err == nil) != tc.allow {
			t.Fatal(tc.title, err)
		}
	}
}
