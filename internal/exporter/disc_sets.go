package exporter

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"rommeta/internal/catalogyaml"
)

func discSetMemberName(name string) string {
	return discNumber.ReplaceAllStringFunc(name, func(tag string) string {
		match := discNumber.FindStringSubmatch(tag)
		number, err := strconv.Atoi(match[1])
		if err != nil {
			return tag
		}
		suffix := ""
		if match[2] != "" {
			count, err := strconv.Atoi(match[2])
			if err != nil {
				return tag
			}
			suffix = " of " + strconv.Itoa(count)
		}
		return " (Disc " + strconv.Itoa(number) + suffix + ")"
	})
}

func discSetMemberKey(name string) string {
	return strings.ToLower(discSetMemberName(name))
}

func (resolver *LookupResolver) bindDeclaredDiscSet(record *Record, names []string) (bool, error) {
	if resolver.index != nil && resolver.index.native != nil {
		if done, err := bindNativeSet(resolver.Catalog.Root, resolver.index, record, names, resolver.Catalog.Profile, resolver.Platform.System); done || err != nil {
			return done, err
		}
	}
	if len(names) < 2 {
		return false, nil
	}
	// Catalog observations may sort a companion filename before the local disc.
	// Keep track of the first member so ordinary sets retain their existing fallback.
	candidates := map[*game]bool{}
	for i, name := range names {
		matches := resolver.index.ByCompleteName[completeNameKey(name)]
		if len(matches) == 0 {
			matches = resolver.index.nameCandidates(discSetMemberName(name))
		}
		for _, c := range matches {
			if c.variant == "" {
				candidates[c.game] = candidates[c.game] || i == 0
			}
		}
	}
	var found *game
	setName := ""
	declared := false
	for candidate, firstCandidate := range candidates {
		if err := loadGameDocument(resolver.Catalog.Root, candidate); err != nil {
			return false, err
		}
		sets, err := catalogyaml.DiscSets(candidate.root)
		if err != nil {
			return false, fmt.Errorf("%s: %w", candidate.name, err)
		}
		for _, set := range sets {
			local := map[string]int{}
			companions := map[[2]string]int{}
			for i, slot := range set.Discs {
				for _, release := range append([]string{slot.Preferred}, slot.Alternatives...) {
					if slot.Card == "" {
						local[discSetMemberKey(release)] = i
					} else {
						companions[[2]string{slot.Card, release}] = i
					}
				}
			}
			if len(companions) == 0 && !firstCandidate {
				continue
			}
			slotFor := func(name string) (int, bool) {
				if slot, ok := local[discSetMemberKey(name)]; ok {
					return slot, true
				}
				// Require an exact, unique release or alias for every companion.
				// Local aliases also use the exact index, without compact-name fallback.
				var target fingerprint
				for _, match := range resolver.index.ByCompleteName[completeNameKey(name)] {
					if match.variant != "" || match.release == "" ||
						(target.game != nil && target.targetKey() != match.targetKey()) {
						return 0, false
					}
					target = match
				}
				if target.game == nil {
					return 0, false
				}
				if target.game == candidate {
					slot, ok := local[discSetMemberKey(target.release)]
					return slot, ok
				}
				if filepath.Dir(target.game.path) != filepath.Dir(candidate.path) {
					return 0, false
				}
				slot, ok := companions[[2]string{filepath.Base(target.game.path), target.release}]
				return slot, ok
			}
			if _, ok := slotFor(names[0]); ok {
				declared = true
			} else if len(companions) == 0 {
				continue
			}
			if len(set.Discs) != len(names) {
				continue
			}
			seen := map[int]bool{}
			for _, name := range names {
				if i, ok := slotFor(name); ok {
					seen[i] = true
				}
			}
			if len(seen) != len(names) {
				continue
			}
			if found != nil {
				record.Status, record.Reason = "ambiguous", "members fit multiple declared disc sets"
				return true, nil
			}
			found, setName = candidate, set.Name
		}
	}
	if found != nil {
		record.Status, record.MatchedBy, record.Reason = "matched", "game-name", "declared disc set "+setName+"; payload remains unverified"
		return true, attachRecord(resolver.Catalog.Root, found, "", record, resolver.Catalog.Profile, resolver.Platform.System)
	}
	if declared {
		record.Status, record.Reason = "ambiguous", "members do not complete one declared disc set"
	}
	return declared, nil
}
