package catalogapi

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
)

// ProviderOwnership reports cross-card claims across a lookup platform's published catalogs.
type ProviderOwnershipRequest struct {
	Platform string `json:"platform"`
}
type ProviderOwnership struct {
	SchemaVersion int                            `json:"schema_version"`
	Revision      string                         `json:"revision"`
	Platforms     []string                       `json:"platforms"`
	Collisions    map[string][]ProviderCollision `json:"collisions"`
}

type ProviderCollision struct {
	Field   string   `json:"field"`
	ID      uint64   `json:"id"`
	Direct  []string `json:"direct"`
	Derived []string `json:"derived"`
	Owner   *string  `json:"owner"`
}

type providerKey struct {
	field string
	id    uint64
}

type providerClaims struct {
	direct, derived []string
}

var indexedProviderFields = map[string]struct{ source, field string }{
	"igdb":          {"igdb_id", "igdb_id"},
	"screenscraper": {"screenscraper_id", "ss_id"},
	"launchbox":     {"database_id", "launchbox_id"},
	"hasheous":      {"hasheous_id", "hasheous_id"},
}

func readProviderClaims(path, card string, claims map[providerKey]*providerClaims) error {
	raw, err := catalogfs.ReadFile(path)
	if err != nil {
		return err
	}
	doc, err := catalogyaml.Parse(raw)
	if err != nil {
		return err
	}
	if title := catalogyaml.Value(doc.Root(), "title"); title == nil || title.Value == "" {
		return fmt.Errorf("card has no title")
	}
	blocks := []*yaml.Node{catalogyaml.Value(doc.Root(), "sources")}
	version, err := catalogschema.ExplicitNodeVersion(doc.Root())
	if err != nil {
		return err
	}
	if catalogyaml.Value(doc.Root(), "addon_for") != nil {
		return nil
	}
	if version == 2 {
		err := catalogyaml.Mapping(catalogyaml.Value(doc.Root(), "editions"), func(_ string, ed *yaml.Node) error {
			blocks = append(blocks, catalogyaml.Value(ed, "sources"))
			return catalogyaml.Mapping(catalogyaml.Value(ed, "releases"), func(_ string, r *yaml.Node) error {
				blocks = append(blocks, catalogyaml.Value(r, "sources"))
				return nil
			})
		})
		if err != nil {
			return err
		}
	}
	add := func(match *yaml.Node, source, field string, direct bool) {
		node := catalogyaml.Value(match, source)
		if node == nil || node.Kind != yaml.ScalarNode || node.Tag != "!!str" && node.Tag != "!!int" {
			return
		}
		id, err := strconv.ParseUint(node.Value, 10, 63)
		if err != nil || id == 0 {
			return
		}
		key := providerKey{field, id}
		if claims[key] == nil {
			claims[key] = &providerClaims{direct: []string{}, derived: []string{}}
		}
		names := &claims[key].derived
		if direct {
			names = &claims[key].direct
		}
		if len(*names) == 0 || (*names)[len(*names)-1] != card {
			*names = append(*names, card)
		}
	}
	for _, sources := range blocks {
		for provider, fields := range indexedProviderFields {
			source := catalogyaml.Value(sources, provider)
			err := catalogyaml.Sequence(catalogyaml.Value(source, "matches"), func(match *yaml.Node) error {
				add(match, fields.source, fields.field, true)
				if provider == "hasheous" {
					add(match, "igdb_id", "igdb_id", false)
					add(match, "thegamesdb_id", "tgdb_id", false)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func collectProviderOwnership(ctx context.Context, catalogRoot, revision string, folders []string) (*ProviderOwnership, error) {
	index := &ProviderOwnership{
		SchemaVersion: 1, Revision: revision, Platforms: []string{}, Collisions: map[string][]ProviderCollision{},
	}
	for _, folder := range folders {
		claims := map[providerKey]*providerClaims{}
		root := filepath.Join(catalogRoot, "platforms", folder)
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			name := entry.Name()
			if !catalogfs.IsCardDir(root, entry) {
				continue
			}
			card := "platforms/" + folder + "/" + name
			err := readProviderClaims(filepath.Join(root, name, "game.yaml"), card, claims)
			if err != nil && !os.IsNotExist(err) {
				return nil, fmt.Errorf("%s: %w", card, err)
			}
		}
		index.Platforms = append(index.Platforms, folder)
		for key, claim := range claims {
			if len(claim.direct)+len(claim.derived) < 2 ||
				len(claim.direct) == 1 && len(claim.derived) == 1 && claim.direct[0] == claim.derived[0] {
				continue
			}
			collision := ProviderCollision{Field: key.field, ID: key.id, Direct: claim.direct, Derived: claim.derived}
			if len(claim.direct) == 1 {
				collision.Owner = &claim.direct[0]
			}
			index.Collisions[folder] = append(index.Collisions[folder], collision)
		}
		slices.SortFunc(index.Collisions[folder], func(a, b ProviderCollision) int {
			if a.Field != b.Field {
				return strings.Compare(a.Field, b.Field)
			}
			return cmp.Compare(a.ID, b.ID)
		})
	}
	return index, nil
}

func (s *LookupServer) providerOwnership(ctx context.Context, platform string) (*ProviderOwnership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.refresh(); err != nil {
		return nil, err
	}
	if index := s.ownership[platform]; index != nil {
		return index, nil
	}
	var folders []string
	for _, entry := range s.catalog.Platforms {
		if entry.Platform == platform {
			folders = entry.Catalogs
			if len(folders) == 0 {
				folders = []string{platform}
			}
			break
		}
	}
	if len(folders) == 0 {
		return nil, fmt.Errorf("unknown catalog platform")
	}
	index, err := collectProviderOwnership(ctx, s.catalog.Root, s.version, folders)
	if err != nil {
		return nil, err
	}
	after, err := s.signature()
	if err != nil {
		return nil, err
	}
	if after != s.version {
		return nil, fmt.Errorf("catalog changed while building provider ownership; retry after the write completes")
	}
	if s.ownership == nil {
		s.ownership = map[string]*ProviderOwnership{}
	}
	s.ownership[platform] = index
	return index, nil
}

func (s *LookupServer) serveProviderOwnership(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		http.Error(w, "provider ownership requires POST", http.StatusMethodNotAllowed)
		return
	}
	var request ProviderOwnershipRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	var trailing any
	if err := decoder.Decode(&request); err != nil || decoder.Decode(&trailing) != io.EOF || request.Platform == "" {
		http.Error(w, "invalid provider ownership request", http.StatusBadRequest)
		return
	}
	index, err := s.providerOwnership(r.Context(), request.Platform)
	if err != nil {
		http.Error(w, "provider ownership unavailable: "+err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(index)
}
