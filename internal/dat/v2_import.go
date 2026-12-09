package dat

import (
	"fmt"
	"os"
	"path/filepath"

	"rommeta/internal/catalogfs"
	cm "rommeta/internal/catalogmodel"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
)

// Both preview and apply build the same native graph. Only the transaction
// adapter can supply a writable root. No v1 card is rendered or upgraded.
func importV2(root, dir string, plan Plan, bundles []gameBundle, opts ImportOptions) (ImportResult, error) {
	result := ImportResult{Schema: 2, Plan: plan, DataRoot: root, PlatformPath: dir, Apply: opts.Apply, Changes: ImportChanges{Action: "create"}}
	if len(bundles) == 0 {
		return result, fmt.Errorf("empty authority snapshot for schema 2")
	}
	review, err := loadV2Review(opts.ReviewPath, plan.PlatformName)
	if err != nil {
		return result, err
	}
	incoming, report, err := buildV2(plan, bundles, opts)
	result.DiscSets = report
	if err != nil {
		return result, err
	}
	incoming, err = placeV2Editions(incoming, review.Editions, plan, opts)
	if err != nil {
		return result, err
	}
	var existing []*cm.Card
	if _, err = os.Lstat(dir); err == nil {
		existing, err = cm.ReadNativePlatform(dir)
		if err != nil {
			return result, err
		}
		result.Changes.Action = "merge"
	} else if !os.IsNotExist(err) {
		return result, err
	}
	write := opts.Stage != nil
	emit := func(name string, old, data []byte) error {
		if !write || data == nil || old != nil && equivalentImportYAML(old, string(data)) {
			return nil
		}
		if err := catalogfs.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return err
		}
		if err := catalogfs.WriteFile(name, data, 0644); err != nil {
			return err
		}
		result.WrittenFileCount++
		return nil
	}
	headers := map[string][]byte{}
	for _, name := range []string{"_platform.yaml", "_catalog.yaml"} {
		path := filepath.Join(dir, name)
		old, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return result, err
		}
		data, err := nativeHeader(old, name, plan)
		if err != nil {
			return result, fmt.Errorf("%s: %w", name, err)
		}
		if old == nil || !equivalentImportYAML(old, string(data)) {
			headers[path] = data
		}
	}
	cards, moves, conflicts, err := refreshV2(existing, incoming, review.Editions...)
	if err != nil {
		return result, err
	}
	if len(conflicts) > 0 {
		result.Changes.Conflicts = conflicts
		if opts.Apply {
			return result, mergeConflictError(conflicts)
		}
		return result, nil
	}
	cards, err = ensureV2VariantCards(cards, review.Variants)
	if err != nil {
		return result, err
	}
	if err = attachV2Variants(cards, review.Variants); err != nil {
		return result, err
	}
	if err = cm.Validate(cards); err != nil {
		return result, err
	}
	result.GameBundleCount = len(cards)
	result.Changes.Added = len(cards) - len(existing)
	result.Changes.Reconciled = len(existing)
	result.MediaMoveCount, err = moveV2Media(dir, moves, write)
	if err != nil {
		return result, err
	}
	for path, data := range headers {
		if err := emit(path, nil, data); err != nil {
			return result, err
		}
	}
	for i, c := range cards {
		if !variantComponent(c.Folder) {
			return result, fmt.Errorf("unsafe card folder %q", c.Folder)
		}
		result.EditionCount += len(c.Game.Editions)
		result.VariantCount += len(c.Game.Variants)
		result.DiscCount += len(c.Game.Discs)
		for _, e := range c.Game.Editions {
			result.ReleaseCount += len(e.Releases)
		}
		result.FingerprintCount += len(c.Fingerprints.Items)
		reportProgress(opts.Progress, ImportProgress{Stage: "validating v2", Current: i + 1, Total: len(cards), Item: c.Folder})
		g, f, err := cm.EncodeV2(c)
		if err != nil {
			return result, fmt.Errorf("%s: %w", c.Folder, err)
		}
		oldG, oldF := c.OriginalDocuments()
		if err := emit(filepath.Join(dir, c.Folder, "game.yaml"), oldG, g); err != nil {
			return result, err
		}
		if err := emit(filepath.Join(dir, c.Folder, "fingerprints.yaml"), oldF, f); err != nil {
			return result, err
		}
	}
	return result, nil
}

// Only generated provenance changes during a refresh. Owner labels, notes,
// layout and extensions belong to the existing platform.
func nativeHeader(old []byte, name string, plan Plan) ([]byte, error) {
	data := renderPlatformYAML(plan)
	system, section := "name", "authority"
	if name == "_catalog.yaml" {
		data = renderCatalogYAML(plan)
		system, section = "platform", "generated_from"
	}
	fresh := []byte("schema_version: 2\n" + data)
	if old == nil {
		return fresh, nil
	}
	version, err := catalogschema.HeaderVersion(old)
	if err != nil {
		return nil, err
	}
	if version != 2 {
		return nil, fmt.Errorf("schema 2 import cannot upgrade an existing v1 platform")
	}
	doc, err := catalogyaml.Parse(old)
	if err != nil {
		return nil, err
	}
	root := doc.Root()
	info := catalogyaml.Value(root, section)
	if catalogyaml.Scalar(catalogyaml.Value(root, system)) != plan.PlatformName || catalogyaml.Scalar(catalogyaml.Value(info, "source")) != authorityKey(plan) || section == "authority" && catalogyaml.Scalar(catalogyaml.Value(info, "system")) != plan.PlatformName {
		return nil, fmt.Errorf("different platform or authority, review before importing")
	}
	if section == "authority" {
		return old, nil
	}
	generated, err := catalogyaml.Parse(fresh)
	if err != nil {
		return nil, err
	}
	fields := catalogyaml.Value(generated.Root(), section)
	for _, k := range []string{"dataset", "version", "layout_hint"} {
		if v := catalogyaml.Value(fields, k); v != nil {
			if err := catalogyaml.Set(info, k, v); err != nil {
				return nil, err
			}
		} else {
			for i := 0; i < len(info.Content); i += 2 {
				if info.Content[i].Value == k {
					info.Content = append(info.Content[:i], info.Content[i+2:]...)
					break
				}
			}
		}
	}
	return doc.Marshal()
}
