package enrichment

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogedit"
	"rommeta/internal/catalogfold"
	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	cy "rommeta/internal/catalogyaml"
	"rommeta/internal/store"
	"rommeta/internal/taskprogress"
)

// Provider adapters own a single source block at a time. Never pass a native
// card to their flat writers. Each temporary view has exactly one edition,
// no derivative outputs and no unverified file-name rows.
type editionView struct {
	card             *cm.Card
	key, path, owner string
	before           []byte
	media            map[string][32]byte
	owners           map[string]string
}

func nativeScope(o Options) (bool, error) {
	root := cmp.Or(o.CatalogRoot, o.DataRoot)
	if o.Platform == "" {
		if o.Edition != "" {
			return false, fmt.Errorf("--edition requires one --platform")
		}
		dirs, err := os.ReadDir(filepath.Join(root, "platforms"))
		if err != nil && !os.IsNotExist(err) {
			return false, err
		}
		for _, dir := range dirs {
			if !dir.IsDir() || strings.HasPrefix(dir.Name(), ".") {
				continue
			}
			v, err := catalogschema.DetectPlatformVersion(filepath.Join(root, "platforms", dir.Name()))
			if err != nil {
				return false, err
			}
			if v == 2 {
				return false, fmt.Errorf("fetch with explicit providers on a schema 2 catalog requires --platform")
			}
		}
		return false, nil
	}
	if !catalogedit.Component(o.Platform) {
		return false, fmt.Errorf("unsafe platform %q", o.Platform)
	}
	v, err := catalogschema.DetectPlatformVersion(filepath.Join(root, "platforms", o.Platform))
	if err != nil {
		return false, err
	}
	if v != 2 && o.Edition != "" {
		return false, fmt.Errorf("--edition requires a native schema 2 platform")
	}
	return v == 2, nil
}

func runNative(job Job, o Options, config store.SourcesConfig, progress taskprogress.Func, runner Runner) (any, error) {
	var result any
	work := func(root string) error {
		dir := filepath.Join(root, "platforms", o.Platform)
		cards, err := cm.ReadNativePlatform(dir)
		if err != nil {
			return err
		}
		if o.RefreshLinks || o.RefreshRelations {
			result, err = runNativeIGDB(job, o, config, progress, runner, root, cards)
			return err
		}
		scratch, err := os.MkdirTemp("", "rommeta-provider-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(scratch)
		o.CatalogRoot = filepath.Join(scratch, ".rommeta", "view")
		view := filepath.Join(o.CatalogRoot, "platforms", o.Platform)
		if err = os.MkdirAll(view, 0700); err != nil {
			return err
		}
		var views []editionView
		for _, c := range cards {
			for _, key := range slices.Sorted(maps.Keys(c.Game.Editions)) {
				if o.Edition != "" && o.Edition != key {
					continue
				}
				v := editionView{card: c, key: key, path: filepath.Join(view, fmt.Sprintf("edition-%08d", len(views))), owner: filepath.Join(dir, c.Folder)}
				if err := v.project(job, o.PlanPath != "" && !o.Apply); err != nil {
					return fmt.Errorf("%s / %s: %w", c.Folder, key, err)
				}
				views = append(views, v)
			}
		}
		if len(views) == 0 {
			return fmt.Errorf("no matching playable edition %q in %s", o.Edition, o.Platform)
		}
		if job.Type != "metadata" {
			o.reportRow = mediaReport(views)
		}
		result, err = runner(job, o, config, progress)
		if err != nil || !o.Apply {
			return err
		}
		for _, v := range views {
			if err := v.merge(job); err != nil {
				return fmt.Errorf("%s / %s: %w", v.card.Folder, v.key, err)
			}
		}
		return nil
	}
	if o.CatalogRoot != "" || !o.Apply {
		err := work(cmp.Or(o.CatalogRoot, o.DataRoot))
		return result, err
	}
	kind := "provider"
	if job.Type != "metadata" {
		_, err := catalogfold.ProviderMediaMutation(context.Background(), o.DataRoot, o.Platform, "cli", job.Source, job.Type, false, work)
		return result, err
	}
	_, err := catalogfold.NativeMutation(context.Background(), o.DataRoot, o.Platform, "cli", kind, true, false, work)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (v *editionView) project(job Job, planOnly bool) error {
	body, err := cm.Projection(v.card, v.key, "")
	if err != nil {
		return err
	}
	// Projection omits negative observations. Keep existing edition-local
	// attempts visible to providers so a repeat respects their skip policy.
	sources := cy.Value(body, "sources")
	for _, provider := range slices.Sorted(maps.Keys(v.card.Game.Editions[v.key].Sources)) {
		src := v.card.Game.Editions[v.key].Sources[provider]
		if len(src.Matches) != 0 || cy.Value(sources, provider) != nil {
			continue
		}
		var node yaml.Node
		if err := node.Encode(src); err != nil {
			return err
		}
		if err := cy.Set(sources, provider, &node); err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(body); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	v.before = buf.Bytes()
	if err := os.Mkdir(v.path, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(v.path, "game.yaml"), v.before, 0600); err != nil {
		return err
	}
	var fp []cm.Fingerprint
	for _, f := range v.card.Fingerprints.Items {
		if f.Edition != v.key || f.Release == "" || f.FilenameHint() {
			continue
		}
		f.Edition = ""
		fp = append(fp, f)
	}
	data, err := yaml.Marshal(map[string]any{"items": fp})
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(v.path, "fingerprints.yaml"), data, 0600); err != nil {
		return err
	}
	if job.Type != "metadata" {
		return v.projectMedia(planOnly)
	}
	return nil
}

func (v editionView) merge(job Job) error {
	if job.Type != "metadata" {
		if err := v.mergeMedia(); err != nil || job.Type != "video" {
			return err
		}
	}
	after, err := os.ReadFile(filepath.Join(v.path, "game.yaml"))
	if err != nil {
		return err
	}
	if bytes.Equal(after, v.before) {
		return nil
	}
	view, err := cy.Parse(after)
	if err != nil {
		return err
	}
	source := cy.Value(cy.Value(view.Root(), "sources"), job.Source)
	if source == nil {
		return fmt.Errorf("provider did not return sources.%s", job.Source)
	}
	updated, err := nativeSource(v.key, source)
	if err != nil {
		return err
	}
	path := filepath.Join(v.owner, "game.yaml")
	raw, err := catalogfs.ReadFile(path)
	if err != nil {
		return err
	}
	doc, err := cy.Parse(raw)
	if err != nil {
		return err
	}
	ed := cy.Value(cy.Value(doc.Root(), "editions"), v.key)
	sources, err := cy.EnsureMapping(ed, "sources")
	if err != nil {
		return err
	}
	if job.Type == "video" {
		// Video acquisition appends observations. Never copy inherited or
		// flattened matches back over the edition's original source block.
		prior, err := cy.Parse(v.before)
		if err != nil {
			return err
		}
		known := cy.Value(cy.Value(cy.Value(prior.Root(), "sources"), job.Source), "matches")
		n := 0
		if known != nil {
			n = len(known.Content)
		}
		matches := cy.Value(updated, "matches")
		if matches == nil || len(matches.Content) <= n {
			return fmt.Errorf("invalid video append")
		}
		dest, err := cy.EnsureMapping(sources, job.Source)
		if err != nil {
			return err
		}
		existing := cy.Value(dest, "matches")
		if existing == nil {
			existing = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			if err = cy.Set(dest, "matches", existing); err != nil {
				return err
			}
		}
		existing.Content = append(existing.Content, matches.Content[n:]...)
	} else if err = cy.Set(sources, job.Source, updated); err != nil {
		return err
	}
	output, err := doc.Marshal()
	if err != nil {
		return err
	}
	return catalogfs.WriteFile(path, output, 0644)
}

func nativeSource(edition string, source *yaml.Node) (*yaml.Node, error) {
	src, err := cm.ProviderSource(edition, source)
	if err != nil {
		return nil, err
	}
	var node yaml.Node
	if err := node.Encode(src); err != nil {
		return nil, err
	}
	return &node, nil
}
