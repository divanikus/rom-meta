package cataloghistory

import (
	"bytes"
	"io"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Only ordinary card documents are eligible for a second look. Keep the
// streaming, fail-closed check for large files and all other payload types.
const maxProviderTextCheck = 2 << 20

func checkMemberContent(r io.Reader, member string, size int64, media bool) error {
	if member != "game.yaml" || size > maxProviderTextCheck || media {
		return checkContent(r, media)
	}
	data, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil {
		return err
	}
	if int64(len(data)) != size || bytes.IndexByte(data, 0) >= 0 || bytes.IndexByte(data, 0x1a) >= 0 {
		return errIneligible
	}
	if secret.Match(data) && !onlyProviderText(data) {
		return errPrivate
	}
	return nil
}

var (
	codeCall      = regexp.MustCompile(`[[:alnum:]_]\(["']`)
	ambiguousText = regexp.MustCompile(`[ "](Cookie|secret|Secret|SECRET|password) ?:`)
	providerTitle = regexp.MustCompile(`^(?:[\pL'-]+(?: [\pL'-]+)+ (Cookie) ?: [\pL'-]+(?: [\pL'-]+)+|Top (Secret): [A-Z][\pL'-]+(?: [A-Z][\pL'-]+)+)$`)

	// Require language-specific narrative syntax on both sides. A setting,
	// a bare value and a title outside a provider field remain ineligible.
	storySecret = regexp.MustCompile(
		`\b(?:[A-Za-z]+ a|(?:a|an|the|his|her|its|their|your|our|my|one) (?:strange|ancient|amazing|special|unusual|guarded|dark|little|hidden|deep|powerful|curious|biggest|bizarre|shameful|magical|fearful|awesome|horrid|unhappy|great|dirty|small)) (secret): (?:he|she|you|they|the|it|we)(?:['\x{2019}][a-z]+)? [A-Za-z]+\b` +
			`|\b(?:their|his|her|the|its|one|our|my) (secret): a [a-z]+ [a-z]+ [a-z]+\b` +
			`|\b[A-Za-z]+ (?:ancient|special|startling|important|powerful|sinister|terrible|amazing|guarded|strange|awesome|little|shocking|dreadful) (secret): [A-Z][A-Za-z]+ [A-Za-z]+ [A-Za-z]+\b` +
			`|(?:\b(?:reads|called|named|titled)|\b[0-9]{2}[a-z] [a-z]+[),.]) "(Secret): [A-Z][\pL'-]+(?: [A-Z][\pL'-]+)+"` +
			`| - [A-Z][a-z]+ no (Secret): [A-Z][a-z]+ [a-z]+ [a-z]+\b` +
			`|\b[0-9]+[.)] (SECRET): (?:Down|Up|Left|Right)\(x[0-9]\), (?:Down|Up|Left|Right)\(x[0-9]\),`)
	frenchSecret = regexp.MustCompile(`\b(?:un|le|du|ce|de|au|en|son|la) (?:bien|dans|fort|plus|leur|tout|seul|plan|lieu|tenu|arme|pour|font|fait|doit|soit|terrible|lourd|grand|sombre|étrange|dernier|passage|mystère|endroit|pouvoir|terrifiant|horrible|curieux|nouveau|centre|double|monde|effroyable|projet|dossier|gardé) (secret) : [a-z][\pL'-]+ [\pL'-]+ [\pL'-]+` +
		`|\b(?:un|le|du|ce|de|au|en|son|la) [a-z]{7} (secret) : (?:les|des|une|son|ses|ils|est|que|qui|aux|par|sur|car) [a-z]+ [a-z]+\b`)
	italianGame    = regexp.MustCompile(`\b(?:Continua|Riprendi|Caricare|Funzione|Utilizza|Inserire|Inserite|Utilizzo) (password): salva [aeioè] [a-z]+ [a-z]+\b`)
	portugueseGame = regexp.MustCompile(`\b(?:Recurso|Suporte|Códigos|Seleção|Funções|Entrada|Suporta) de (password): (?:salve|salva|volte|jogue|entre|passe|grave|tenha|evite|ganhe|torne|tente|deixe|jogar|copie|anote|evita|ajude) [a-z]+ [a-z]+\b`)
)

// Compare the exact input with a probe that changes just the ambiguous
// words. Every change must be accounted for in an allowed scalar. This
// also catches comments, keys and text outside the YAML document without
// having to infer where a multiline or quoted scalar ends.
func onlyProviderText(data []byte) bool {
	probe, count := probeText(ambiguousText, string(data))
	if count == 0 || secret.MatchString(probe) {
		return false
	}
	original := providerDocument(bytes.NewReader(data))
	checked := providerDocument(strings.NewReader(probe))
	return original != nil && checked != nil && providerChanges(original, checked, nil) == count
}

func probeText(re *regexp.Regexp, text string) (string, int) {
	matches := re.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text, 0
	}
	probe := []byte(text)
	for _, m := range matches {
		// Each alternative captures only the ambiguous word.
		for i := 2; i < len(m); i += 2 {
			if m[i] >= 0 {
				probe[m[i]] = 'x'
				break
			}
		}
	}
	return string(probe), len(matches)
}

func providerDocument(r io.Reader) *yaml.Node {
	dec := yaml.NewDecoder(r)
	var doc, trailing yaml.Node
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || dec.Decode(&trailing) != io.EOF {
		return nil
	}
	return doc.Content[0]
}

// Empty path elements denote sequence items. Reject ambiguous paths, YAML
// indirection, and credentials that become visible after decoding escapes.
func providerChanges(a, b *yaml.Node, path []string) int {
	if a.Kind != b.Kind || len(a.Content) != len(b.Content) || a.Tag != b.Tag || a.Anchor != "" || a.Kind == yaml.AliasNode {
		return -1
	}
	if a.Kind == yaml.ScalarNode {
		if secret.MatchString(b.Value) {
			return -1
		}
		if a.Value == b.Value {
			return 0
		}
		re := providerPhrase(path)
		if re == nil || a.Tag != "!!str" ||
			strings.ContainsAny(a.Value, "={}`") || codeCall.MatchString(a.Value) {
			return -1
		}
		probe, n := probeText(re, a.Value)
		if probe != b.Value {
			return -1
		}
		return n
	}

	total := 0
	seen := map[string]bool{}
	for i := 0; i < len(a.Content); i++ {
		key := ""
		if a.Kind == yaml.MappingNode {
			k := a.Content[i]
			key = k.Value
			if k.Kind != yaml.ScalarNode || k.Anchor != "" || key == "" || seen[key] || key != b.Content[i].Value ||
				k.Tag == "!!merge" || secret.MatchString(key+":") {
				return -1
			}
			seen[key] = true
			i++
		}
		n := providerChanges(a.Content[i], b.Content[i], append(path, key))
		if n < 0 {
			return -1
		}
		total += n
	}
	return total
}

func providerPhrase(path []string) *regexp.Regexp {
	if len(path) < 5 || path[0] != "sources" || path[2] != "matches" || path[3] != "" {
		return nil
	}
	switch path[1] {
	case "launchbox", "screenscraper", "igdb", "openvgdb":
		field := path[4:]
		switch {
		case slices.Equal(field, []string{"title"}), slices.Equal(field, []string{"titles", "", "title"}), slices.Equal(field, []string{"alternate_titles", ""}):
			return providerTitle
		case slices.Equal(field, []string{"descriptions", "en"}):
			return storySecret
		case slices.Equal(field, []string{"descriptions", "fr"}):
			return frenchSecret
		case slices.Equal(field, []string{"descriptions", "it"}):
			return italianGame
		case slices.Equal(field, []string{"descriptions", "pt"}):
			return portugueseGame
		}
	}
	return nil
}
