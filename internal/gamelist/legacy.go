package gamelist

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
	"rommeta/internal/catalogfs"
	"rommeta/internal/catalogschema"
	"rommeta/internal/catalogyaml"
)

func readLegacyCards(platform string, add func(string, target), hashes map[string][]target, sizes map[target]int64, useMD5 bool) (map[string]*card, error) {
	folders, err := catalogfs.ReadDir(platform)
	if err != nil {
		return nil, err
	}
	cards := map[string]*card{}
	for _, folder := range folders {
		if !folder.IsDir() || strings.HasPrefix(folder.Name(), ".") {
			continue
		}
		game := filepath.Join(platform, folder.Name())
		body, err := catalogfs.ReadFile(filepath.Join(game, "game.yaml"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		doc, err := catalogyaml.Parse(body)
		if err == nil {
			err = catalogschema.RequireV1Node(doc.Root())
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", game, err)
		}
		cards[game] = &card{original: body, doc: doc, media: map[string]asset{}}
		if useMD5 {
			if err = addMD5Targets(hashes, sizes, game, doc); err != nil {
				return nil, err
			}
		}
		err = catalogyaml.Mapping(catalogyaml.Value(doc.Root(), "releases"), func(release string, node *yaml.Node) error {
			t := target{game: game, release: release}
			add(release, t)
			for _, alias := range catalogyaml.Strings(catalogyaml.Value(node, "aliases")) {
				add(alias, t)
			}
			add(catalogyaml.Scalar(catalogyaml.Value(catalogyaml.Value(node, "authority"), "entry_name")), t)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return cards, nil
}

func (c *card) planLegacyMedia(root string, t target, source, kind, ext string, a asset) (string, error) {
	// In-memory content key only; normalizeMedia assigns readable paths before staging.
	dest := path.Join("media", t.release, kind+".unspecified.und."+a.digest[:12]+"."+source+ext)
	if !safeRelative(dest) {
		return "", fmt.Errorf("release key cannot be used as a media folder: %q", t.release)
	}
	targetPath := filepath.Join(t.game, filepath.FromSlash(dest))
	if err := checkParents(root, filepath.Dir(targetPath)); err != nil {
		return "", err
	}
	oldHash, _, err := catalogDigest(targetPath)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err == nil && oldHash != a.digest {
		return "", fmt.Errorf("media collision at %s", targetPath)
	}
	if os.IsNotExist(err) {
		if _, ok := c.media[dest]; !ok {
			c.media[dest] = a
		}
	}
	return dest, nil
}
