package catalogedit

import (
	"bytes"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"
	cm "rommeta/internal/catalogmodel"
	cy "rommeta/internal/catalogyaml"
)

func rewriteNativeSources(root, editions *yaml.Node, prior *cm.Game, moves map[nativeReleaseID]nativeReleaseID) error {
	// Rewrite exact references at the game and release scopes in place.
	// A release source already traveled with its release record.
	rewriteExact := func(node *yaml.Node) error {
		return cy.Mapping(cy.Value(node, "sources"), func(_ string, source *yaml.Node) error {
			return cy.Sequence(cy.Value(source, "matches"), func(match *yaml.Node) error {
				return cy.Sequence(cy.Value(match, "targets"), func(target *yaml.Node) error {
					rewriteNativeRef(target, moves)
					return nil
				})
			})
		})
	}
	if err := rewriteExact(root); err != nil {
		return err
	}
	if err := cy.Mapping(editions, func(_ string, ed *yaml.Node) error {
		return cy.Mapping(cy.Value(ed, "releases"), func(_ string, release *yaml.Node) error {
			return rewriteExact(release)
		})
	}); err != nil {
		return err
	}

	// Edition sources can contain observations of a single release or
	// observations whose scope is the whole edition. Rehome an observation
	// only when its original scope selects one release unambiguously.
	crosses := map[string]bool{}
	for from, to := range moves {
		if from.edition != to.edition {
			crosses[from.edition] = true
		}
	}
	return cy.Mapping(editions, func(edition string, ed *yaml.Node) error {
		if !crosses[edition] {
			return rewriteExact(ed)
		}
		sources := cy.Value(ed, "sources")
		var movedProviders []string
		if err := cy.Mapping(sources, func(provider string, source *yaml.Node) error {
			matches := cy.Value(source, "matches")
			if matches == nil {
				return nil
			}
			kept := matches.Content[:0]
			for _, match := range matches.Content {
				targets := cy.Value(match, "targets")
				destination, err := sourceMatchDestination(edition, prior.Editions[edition], targets, moves)
				if err != nil {
					return fmt.Errorf("edition %q source %q: %w", edition, provider, err)
				}
				if destination.name == "" {
					kept = append(kept, match)
				}
				if err := cy.Sequence(targets, func(target *yaml.Node) error {
					if !rewriteNativeRef(target, moves) && destination.name != "" && nativeRef(target) == (nativeReleaseID{edition: edition}) {
						cy.Value(target, "edition").Value = destination.edition
						return cy.Set(target, "release", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: destination.name})
					}
					return nil
				}); err != nil {
					return err
				}
				if destination.name != "" {
					release := cy.Value(cy.Value(cy.Value(editions, destination.edition), "releases"), destination.name)
					if err := appendNativeSourceMatch(release, provider, source, match); err != nil {
						return err
					}
				}
			}
			if len(kept) == 0 && len(matches.Content) != 0 {
				movedProviders = append(movedProviders, provider)
			}
			matches.Content = kept
			return nil
		}); err != nil {
			return err
		}
		for _, provider := range movedProviders {
			Delete(sources, provider)
		}
		return nil
	})
}

func sourceMatchDestination(edition string, old *cm.Edition, targets *yaml.Node, moves map[nativeReleaseID]nativeReleaseID) (nativeReleaseID, error) {
	var candidate nativeReleaseID
	var stays bool
	// All targets must move together. Keeping an edition-scoped match over a
	// split could change the audience or widen saved source evidence.
	consider := func(keys []string) error {
		for _, key := range keys {
			to := moves[nativeReleaseID{edition, key}]
			if to.name == "" || to.edition == edition {
				stays = true
				continue
			}
			if candidate.name != "" && candidate != to {
				return fmt.Errorf("provider match covers several releases being moved")
			}
			candidate = to
		}
		return nil
	}
	if targets == nil {
		if err := consider(sourceTargetReleases(old, "", "")); err != nil {
			return nativeReleaseID{}, err
		}
	} else if err := cy.Sequence(targets, func(target *yaml.Node) error {
		return consider(sourceTargetReleases(old, nativeRef(target).name, cy.Scalar(cy.Value(target, "disc"))))
	}); err != nil {
		return nativeReleaseID{}, err
	}
	if candidate.name != "" && stays {
		return nativeReleaseID{}, fmt.Errorf("provider match covers both the moved and remaining releases")
	}
	return candidate, nil
}

func sourceTargetReleases(edition *cm.Edition, release, disc string) []string {
	if release != "" {
		return []string{release}
	}
	var names []string
	for key, r := range edition.Releases {
		if disc == "" {
			names = append(names, key)
		} else if r.DiscSet != nil && slices.ContainsFunc(r.DiscSet.Discs, func(slot cm.Disc) bool {
			return slot.Card == "" && (slot.Disc == disc || slices.Contains(slot.Alternatives, disc))
		}) {
			names = append(names, key)
		}
	}
	return names
}

func appendNativeSourceMatch(release *yaml.Node, provider string, original, match *yaml.Node) error {
	sources, err := cy.EnsureMapping(release, "sources")
	if err != nil {
		return err
	}
	source, err := ensureNativeMapping(sources, provider)
	if err != nil {
		return err
	}
	if err := cy.Mapping(original, func(key string, extra *yaml.Node) error {
		if key == "matches" {
			return nil
		}
		if old := cy.Value(source, key); old != nil {
			a, aErr := yaml.Marshal(old)
			b, bErr := yaml.Marshal(extra)
			if aErr != nil || bErr != nil || !bytes.Equal(a, b) {
				return fmt.Errorf("provider %q has conflicting %s at the destination release", provider, key)
			}
			return nil
		}
		if err := cy.Set(source, key, extra); err != nil {
			return err
		}
		source.Content[len(source.Content)-2].Tag = "!!str"
		return nil
	}); err != nil {
		return err
	}
	matches := cy.Value(source, "matches")
	if matches == nil {
		matches = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		if err := cy.Set(source, "matches", matches); err != nil {
			return err
		}
	}
	matches.Content = append(matches.Content, match)
	return nil
}
