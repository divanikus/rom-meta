package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
	"rommeta/internal/dat"
)

// Missing native fingerprints are represented as an explicit absence
// precondition until a reviewed output creates the first evidence document.
func planFingerprints(root, rel string, game []byte) (*copyFile, error) {
	f, err := planFile(root, rel, true)
	if !os.IsNotExist(err) {
		return f, err
	}
	v, versionErr := catalogschema.ExplicitVersion(game)
	if versionErr != nil || v != 2 {
		return nil, err
	}
	data := []byte("schema_version: 2\nitems: []\n")
	return &copyFile{Path: filepath.ToSlash(rel), source: filepath.Join(root, rel), Size: int64(len(data)), SHA256: digest(data), data: data, generated: true}, nil
}

func checkAbsent(f *copyFile) error {
	if f.source != "" {
		if _, err := catalogfs.Lstat(f.source); !os.IsNotExist(err) {
			return fmt.Errorf("expected absent catalog document: %s", f.Path)
		}
	}
	return nil
}

func nativeDoc(d *catalogyaml.Document) bool {
	v, err := catalogschema.ExplicitNodeVersion(d.Root())
	return err == nil && v == 2
}
func requireLegacyPair(g, f *catalogyaml.Document) error {
	if err := catalogschema.RequireV1Node(g.Root()); err != nil {
		return err
	}
	return catalogschema.RequireV1Node(f.Root())
}
func nativeCard(folder string, g, f *catalogyaml.Document) (*cm.Card, error) {
	game, err := g.Marshal()
	if err != nil {
		return nil, err
	}
	fp, err := f.Marshal()
	if err != nil {
		return nil, err
	}
	return cm.Decode(folder, game, fp)
}
func eachRelease(g *catalogyaml.Document, visit func(string, string, *yaml.Node) error) error {
	walk := func(ed string, n *yaml.Node) error {
		return catalogyaml.Mapping(catalogyaml.Value(n, "releases"), func(k string, r *yaml.Node) error { return visit(ed, k, r) })
	}
	if !nativeDoc(g) {
		return walk("", g.Root())
	}
	return catalogyaml.Mapping(catalogyaml.Value(g.Root(), "editions"), walk)
}

// An unqualified exact key must resolve uniquely, never via a default.
func resolveVariantBase(g *catalogyaml.Document, e *entry) error {
	v := &e.Variant
	if !nativeDoc(g) {
		if v.Edition != "" {
			return fmt.Errorf("edition requires schema_version 2")
		}
		return nil
	}
	if v.BasedOn == "" {
		return nil
	}
	candidates := []string{}
	if err := eachRelease(g, func(ed, key string, _ *yaml.Node) error {
		if key == v.BasedOn && (v.Edition == "" || v.Edition == ed) {
			candidates = append(candidates, ed)
		}
		return nil
	}); err != nil {
		return err
	}
	if v.Edition == "" && catalogyaml.Value(catalogyaml.Value(g.Root(), "variants"), v.BasedOn) != nil && e.Evidence.Relationship == "reviewed" {
		candidates = append(candidates, "")
	}
	if len(candidates) != 1 {
		return fmt.Errorf("base %q needs exactly one owner, specify variant.edition for a release", v.BasedOn)
	}
	v.Edition = candidates[0]
	return nil
}

// Validate the selected output graph, including companion dependencies, before
// creating the output root. Missing companions must be selected explicitly.
func validateNativeOutput(bundles map[string]*bundle) error {
	byPlatform := map[string][]*cm.Card{}
	for _, key := range slices.Sorted(maps.Keys(bundles)) {
		b := bundles[key]
		if b.game == nil || b.fp == nil || !nativeDoc(b.game) {
			continue
		}
		c, err := nativeCard(filepath.Base(key), b.game, b.fp)
		if err != nil {
			return err
		}
		for _, e := range b.entries {
			if k := e.Variant.Key; c.Game.MediaOwners("", k)[k] != k {
				return fmt.Errorf("variant %q needs a unique media key", k)
			}
		}
		p := filepath.Dir(key)
		byPlatform[p] = append(byPlatform[p], c)
	}
	for _, p := range slices.Sorted(maps.Keys(byPlatform)) {
		if err := cm.Validate(byPlatform[p]); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
	}
	return nil
}

// Only automatic manifests allocate keys. Replaying a reviewed links file
// never turns a later digest into a new identity.
func nativeKeys(o options, m *manifest) error {
	versions := map[string]int{}
	groups := map[string][]int{}
	for i, e := range m.Entries {
		if versions[e.Platform] == 0 {
			v, err := catalogschema.DetectPlatformVersion(filepath.Join(o.Catalog, "platforms", e.Platform))
			if err != nil {
				return err
			}
			versions[e.Platform] = v
		}
		if versions[e.Platform] == 2 {
			id := gameID(e.Platform, e.Game)
			groups[id] = append(groups[id], i)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		var rows []dat.V2VariantInput
		for _, i := range groups[id] {
			e := m.Entries[i]
			v := e.Variant
			file := cm.Extras{}
			for k, x := range map[string]string{"name": e.File.Name, "sha1": e.File.SHA1, "sha256": e.File.SHA256, "kind": e.File.Kind} {
				if x != "" {
					file[k] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: x}
				}
			}
			if e.File.Size > 0 {
				file["size"] = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprint(e.File.Size)}
			}
			rows = append(rows, dat.V2VariantInput{Game: e.Game, Name: strings.TrimSpace(v.Title), Author: v.Group, Version: v.Version, Languages: v.Languages, Kind: v.Kind, File: file})
		}
		keys, err := dat.V2VariantKeys(rows)
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		for n, i := range groups[id] {
			m.Entries[i].Variant.Key = keys[n]
		}
	}
	return nil
}
