// Package catalogmodel reads portable card documents without consulting an
// index, journal, provider or server. It never publishes catalog files.
package catalogmodel

import "gopkg.in/yaml.v3"

// Extras keeps owner extensions and provider evidence as YAML, including tags.
type Extras map[string]yaml.Node

// Card keeps the document location and v1-only review inventory out of YAML.
type Card struct {
	nativeReview                bool // detached v2 inventory, independent of the normalized game schema
	Inventory                   map[string]*Entry
	legacyCandidates            map[string]*Entry
	reviewedCompanions          map[string]bool
	Folder                      string
	Version                     int // Reader family. Game.SchemaVersion preserves the wire number.
	Game                        Game
	Fingerprints                Fingerprints
	Holds                       []string
	gameBytes, fingerprintBytes []byte
}

// AddonFor names the exact folder of the base game on this platform.
// It does not import the game's metadata, media or release identity.
type AddonFor struct {
	Card string `yaml:"card"`
}

type Game struct {
	SchemaVersion  int                 `yaml:"schema_version"`
	Title          string              `yaml:"title"`
	AddonFor       *AddonFor           `yaml:"addon_for,omitempty"`
	DefaultEdition string              `yaml:"default_edition,omitempty"`
	Editions       map[string]*Edition `yaml:"editions"`
	Discs          map[string]*Entry   `yaml:"discs,omitempty"`
	Variants       map[string]*Variant `yaml:"variants,omitempty"`
	Sources        map[string]Source   `yaml:"sources,omitempty"`
	LegacyKeys     []string            `yaml:"legacy_keys,omitempty"`
	Extra          Extras              `yaml:",inline"`
}
type Edition struct {
	Title          string              `yaml:"title,omitempty"`
	DefaultRelease string              `yaml:"default_release,omitempty"`
	Releases       map[string]*Release `yaml:"releases"`
	Sources        map[string]Source   `yaml:"sources,omitempty"`
	Extra          Extras              `yaml:",inline"`
}
type Release struct {
	Authority  Extras            `yaml:"authority,omitempty"`
	Aliases    []string          `yaml:"aliases,omitempty"`
	Title      string            `yaml:"title,omitempty"`
	Regions    []string          `yaml:"regions,omitempty"`
	Languages  []string          `yaml:"languages,omitempty"`
	Revision   string            `yaml:"revision,omitempty"`
	Status     string            `yaml:"status,omitempty"`
	DiscSet    *DiscSet          `yaml:"disc_set,omitempty"`
	MAME       *Special          `yaml:"mame,omitempty"`
	ScummVM    *Special          `yaml:"scummvm,omitempty"`
	Other      *Special          `yaml:"other,omitempty"`
	Sources    map[string]Source `yaml:"sources,omitempty"`
	LegacyKeys []string          `yaml:"legacy_keys,omitempty"`
	Extra      Extras            `yaml:",inline"`
}
type Special struct {
	Kind  string `yaml:"kind,omitempty"`
	Extra Extras `yaml:",inline"`
}
type DiscSet struct {
	Discs []Disc `yaml:"discs"`
	Boot  *int   `yaml:"boot,omitempty"`
	Extra Extras `yaml:",inline"`
}
type Disc struct {
	Number       int      `yaml:"number"`
	Label        string   `yaml:"label,omitempty"`
	Role         string   `yaml:"role,omitempty"`
	Optional     bool     `yaml:"optional,omitempty"`
	Disc         string   `yaml:"disc"`
	Card         string   `yaml:"card,omitempty"`
	Alternatives []string `yaml:"alternatives,omitempty"`
	Extra        Extras   `yaml:",inline"`
}

// Entry describes a separately addressable disc or held v1 record.
type Entry struct {
	Title      string   `yaml:"title,omitempty"`
	Aliases    []string `yaml:"aliases,omitempty"`
	LegacyKeys []string `yaml:"legacy_keys,omitempty"`
	Authority  Extras   `yaml:"authority,omitempty"`
	Hold       string   `yaml:"hold,omitempty"`
	Extra      Extras   `yaml:",inline"`
}
type Variant struct {
	LegacyKeys []string `yaml:"legacy_keys,omitempty"`
	Kind       string   `yaml:"kind"`
	Title      string   `yaml:"title,omitempty"`
	Version    string   `yaml:"version,omitempty"`
	Languages  []string `yaml:"languages,omitempty"`
	BasedOn    *Base    `yaml:"based_on,omitempty"`
	DiscSet    *DiscSet `yaml:"disc_set,omitempty"`
	Extra      Extras   `yaml:",inline"`
}

// Target names a card-local owner. Inventory is reserved for held v1 evidence.
type Target struct {
	Edition   string `yaml:"edition,omitempty"`
	Release   string `yaml:"release,omitempty"`
	Disc      string `yaml:"disc,omitempty"`
	Variant   string `yaml:"variant,omitempty"`
	Inventory string `yaml:"-"`
}
type Base struct {
	Edition   string `yaml:"edition,omitempty"`
	Release   string `yaml:"release,omitempty"`
	Disc      string `yaml:"disc,omitempty"`
	Variant   string `yaml:"variant,omitempty"`
	Inventory string `yaml:"-"`
	Extra     Extras `yaml:",inline"`
}
type Source struct {
	Matches []Match `yaml:"matches,omitempty"`
	Extra   Extras  `yaml:",inline"`
}
type Match struct {
	Targets        []Target `yaml:"targets,omitempty"`
	TargetEvidence Extras   `yaml:"target_evidence,omitempty"`
	Scoped         bool     `yaml:"-"`
	Extra          Extras   `yaml:",inline"`
}
type Fingerprints struct {
	SchemaVersion int           `yaml:"schema_version,omitempty"`
	Items         []Fingerprint `yaml:"items"`
	Extra         Extras        `yaml:",inline"`
}
type Fingerprint struct {
	ID        string `yaml:"id,omitempty"`
	Edition   string `yaml:"edition,omitempty"`
	Release   string `yaml:"release,omitempty"`
	Disc      string `yaml:"disc,omitempty"`
	Variant   string `yaml:"variant,omitempty"`
	Inventory string `yaml:"-"`
	Extra     Extras `yaml:",inline"`
}
