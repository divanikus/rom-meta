# Portable catalog schema 2

For a first upgrade, start with [the v1 to v2 walkthrough](upgrade-to-v2.md).
For the YAML fields, see the [document pair](#document-pair) and
[interpretation rules](#interpretation).

## Inspect a platform

```shell
rom-meta catalog inspect --data-root /catalog --platform Console --json
```

Supply the exact folder name under `platforms/`. Inspection reads a whole
platform, including companion cards. Each row reports the folder, input
schema, title, edition, release, official set, disc, variant and fingerprint
counts, metadata defaults and review holds. A hold keeps evidence visible.
Broken references or a missing companion stop inspection.

Inspection needs no index, settings, network, journal
or platform header and makes no changes. It holds the platform in memory.
To inspect a [v1 catalog](portable-metadata.md), use the same command.
Earlier v2 examples
using `entries` must be updated. Inspection JSON now reports `discs` and
omits the former `id` and `entries` fields.

## Preview v1 reference migration

Run the preview on an isolated platform. It resolves companion cards before
converting each document pair in memory, then checks the projected platform.
The preview does not accept `--apply`. It never writes cards, media, profile
settings, indexes or history.

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --json
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --review split.yaml --profile export.yaml --json
```

The optional review can combine [disc exceptions](#review-disc-exceptions)
with edition rows from DAT import. Only same-card
placements of existing v1 releases are supported here. For example, given
a card with one standard release and two expanded releases, use this file
to move the two expanded releases first and rename the remaining edition.

```yaml
platform: Console
editions:
  - from: Orbit
    game: Orbit
    edition: expanded
    title: Orbit Plus
    releases: [Orbit Plus (USA), Orbit Plus (Europe)]
  - {from: Orbit, game: Orbit, edition: original}
```

The outer inspection fields still describe the input. Read `preview_v2` for
the proposal. A successful command can contain `held` cards. Check every
status and hold before using the report.

- `native` retains an existing v2 card. `projected` passed an in-memory
  encode and read. `held` keeps the v1 card in the graph for review. A
  dangling reference, a conflicting source observation or an unresolved
  default cannot silently become a game-wide claim or a singleton default.
  Other cards may depend on a held companion. This check grants no write
  permission and does not establish recovery coverage.
- Exact keys move with provider targets, the original metadata default,
  fingerprints and declared variant bases. Game-only scope stays game-only.
  A split can select direct releases. A whole edition can include sets.
  A reviewed split never creates a new boot choice. Repeated No-Intro and
  Redump IDs are reported within a platform and authority. They do not merge
  entries, strengthen evidence or select an edition.
- In `renamed_sets`, the original key still identifies its physical owner.
  A colliding set gets an available suffix such as ` (set 2)`. Its old name
  is provenance in `legacy_disc_set_key`. The `disc_review` list contains
  candidates and held fragments by default. See [opt-in assembly](#assemble-local-disc-sets).
- `--profile` reports the selected platform's reviewed `media_overrides`.
  It qualifies unique direct releases and keeps paths unchanged. Review the
  proposed rows separately. Other platforms' overrides stay in the original
  file. Missing or ambiguous owners, unqualified disc/set choices and
  duplicate results require review. The preview does not open artwork.
  Use an explicit `edition` for official v2 release overrides at export.
- A leading underscore is valid in a game folder containing card documents.
  Hidden dot folders and underscore service directories without documents
  are excluded. The same folder rule applies to fold previews, variant
  preparation and the RomM provider ownership index.

A legacy source match can have shared fields and nested observations for
individual releases. Simple lists become unique `targets`. When individual
fields exist, each distinct owner gets a separate match with the shared
fields and its own optional `target_evidence`. Compare owners and evidence
when reconciling, since the number of matches can grow.

```yaml
sources:
  openvgdb:
    matches:
      - title: Orbit Plus
        targets: [{edition: expanded, release: Orbit Plus (USA)}]
        target_evidence:
          region: USA
          openvgdb_rom: {serial: "0008"}
```

`target_evidence` must be a nonempty mapping on one release or disc target.
It cannot redefine the release. Conflicting repeated observations within
a single legacy match require review.

## Assemble local disc sets

By default, migration leaves unassigned discs on hold. On an isolated
copy, compare the ordinary preview with the opt-in projection.

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --assemble-disc-sets --json
rom-meta catalog migrate --data-root ./trial --platform Console --assemble-disc-sets --json
```

Check each `preview_v2.disc_review` and the plan's `assembled_disc_sets`.
An `assembled` entry describes proposed slots. Only `published: true`
confirms a write. If the entire plan is clear and the proposed membership
is correct, repeat the second command with the same options plus
`--apply --revision <preview-revision>`. Use ordinary history commands
for undo and redo. Recovery takes the transaction ID alone.

- The rule works within one resolved v1 card. Every remaining fragment
  must belong to exactly one candidate. Existing sets stay intact. All
  proposed and declared sets on the card must agree on disc count.
- Require Redump authority names identical to the release keys. Only
  the numbered token can vary within a group. A single interpretation
  must give 2–32 consecutive slots beginning at zero or one. Numeric,
  alphabetic and Roman labels survive. Declared totals must agree.
- Require matching titles, ordered regions and languages, version,
  revision, status and tags. Regions are required. Development builds,
  supplements and unsupported tags stay on hold. The accepted tags are
  `retail`, `revision` and `unlicensed`.
- Each slot needs a checksum unique among that group's discs using a
  common algorithm, SHA-1 or SHA-256. Shared audio tracks are allowed.
  Catalog hashes do not establish that a local ROM has been verified.
- Review missing final discs, mastering differences and special media
  explicitly. A complete prefix can still be incomplete. The rule never
  chooses a boot slot or fabricates a companion or alternate pressing.

The new set records `inference.rule` and `declaration_sha256`. Files,
provider evidence and variant bases stay on their original disc keys.
A physical default selects its unique logical set. Other holds still
block publication.

## Defer disc review

Use `--defer-disc-review` on a trial copy when a physical disc has no
accepted set or its metadata default has several owners. The default
migration policy still blocks on those cases. Assembly is independent.
Use `--assemble-disc-sets` to try complete local sets first. Omit it to
preserve unassigned discs without trying automatic assembly.

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --assemble-disc-sets --defer-disc-review --json
rom-meta catalog migrate --data-root ./trial --platform Console --assemble-disc-sets --defer-disc-review --json
rom-meta catalog migrate --data-root ./trial --platform Console --assemble-disc-sets --defer-disc-review --apply --revision <preview-revision>
rom-meta catalog inspect --data-root ./trial --platform Console --json
```

Check `preview_v2.deferred_disc_review` on projected cards and the list
of folders in the migration plan's `deferred_disc_reviews`. Review the
plan and replace `<preview-revision>` only if no blocking holds remain.
After conversion, look for `deferred_disc_review: true` and `holds` on
the inspection rows. Text output labels these cards `Deferred disc review`.

For example, a card containing only an unassigned second disc keeps
its physical key and original display choice. Its `game.yaml` includes
the following fields.

```yaml
editions: {}
discs:
  Orbit (Disc 2):
    legacy_keys: [Orbit (Disc 2)]
    hold: disc fragment without an accepted set
migration_review:
  source: deferred-discs-v1
  reasons:
    - 'default_release: "Orbit (Disc 2)" has no playable release'
    - 'entry "Orbit (Disc 2)": disc fragment without an accepted set'
  default_release: Orbit (Disc 2)
```

Existing releases and declared sets stay intact. If assembly cannot
resolve the whole card, the migration keeps the original disc inventory
without adding partial sets. The held disc retains its fingerprints,
provider references and variant links. It cannot fill a playable slot.
An unresolved physical default remains in `migration_review` even if
only one unrelated playable release exists. The marker travels with the
card and needs no journal to be read. Folding cards together preserves this
pending choice regardless of which card carried it.

Explicit [review decisions](#review-disc-exceptions) take precedence.
Pending, stale or invalid reviews still block migration, including
reviews involving another card. Resolve a card's outstanding discs
before applying any same-card edition placement to it. Broken links,
unrelated holds and conflicting owner fields still require correction.
Generate `--review-template` separately. Preview recovery with `--recover`
and the transaction ID, omitting migration flags and review files.

## Split editions inside a native card

Use this when two content editions already share a schema 2 card. The
read-only template looks for two disjoint LaunchBox groups covering all
ordinary releases and a direct IGDB edition relationship whose endpoints
belong to opposite groups. It skips unscoped matches, known auxiliary disc
labels and ambiguous assignments. A proposal still requires review. Check
the actual content, regional aliases and artwork before accepting it.

```shell
rom-meta catalog edition-apply --data-root ./catalog --platform Console --template > editions.yaml
rom-meta catalog edition-apply --data-root ./catalog --platform Console --decisions editions.yaml --json
rom-meta catalog edition-apply --data-root ./catalog --platform Console --decisions editions.yaml --apply --revision <preview-token>
```

Edit the template or supply exact placements directly. Pick a readable
local key and a full display title. Optional `base_title` sets the original
edition's title when the shared game title describes the expanded edition.

```yaml
platform: Console
editions:
  - from: Orbit
    game: Orbit
    edition: plus
    title: Orbit Plus
    base_title: Orbit
    releases: [Orbit Plus (USA), Orbit Plus (Europe)]
```

Each row moves a nonempty selection from `base` into a new edition on
the same card. At least one release must remain in `base`. Composite
sets, specialized bindings and unresolved ownership need separate review.
The command preserves the selected release, retargets qualified provider
matches, fingerprints and variant ancestry, and leaves media paths alone.
Check explicit edition references in external export profiles separately.
The preview binds the decisions and platform documents. Apply publishes
one metadata-only transaction per platform with mandatory local history.
Use `catalog history undo` and `redo` with the respective transaction IDs.
Interrupted publication uses the same `catalog migrate --recover` workflow
as disc edits. A repeated template skips cards already split.

## Prepare v2 disc proposals

Use a stable metadata copy. Select exact platform folders and repeat
`--platform` to look for related titles across systems. Each platform
must be native v2 and include its companion cards. The command checks
one platform at a time in memory and prints to stdout. It has no
`--apply` mode and needs no index, transaction history, ROMs or media.

```shell
rom-meta catalog disc-review --data-root ./trial --platform Console
rom-meta catalog disc-review --data-root ./trial --platform Console --platform Handheld --json
```

Only cards carrying the deferred migration marker enter the report.
The JSON includes the exact folder and a SHA-256 binding to both card
documents, original reasons, physical fragments, groups, ungrouped keys,
related cards and findings. A fragment position of -1 means the name
alone does not establish a numeric position. Zero is a real slot.
Group references in findings start at 1.

| Status | Meaning |
| --- | --- |
| `candidate` | All deferred keys group locally. A detached native projection passed the structural and evidence checks. Check physical completeness and purpose before making a decision. |
| `review` | A historical proposal, possible standalone volume or related card requires review. |
| `partial` | Some fragments group locally. Keep every remaining key visible. |
| `unresolved` | No reliable grouping or other proposal was found. |
| `blocked` | At least one finding has severity `hold`. Inspect the evidence even when a group or an earlier proposal is available. |

The planner keeps edition, region, language and build boundaries. It can
compare Arabic, alphabetic, Roman and zero-based sequences, totals,
subtitles and roles. It checks existing memberships, Redump authority,
neighboring set lengths and competing fingerprint owners across the
platform. Filename hints and cue sheets cannot establish distinct payloads.
A provider reference or variant link remains attached to its physical owner.
Cross-platform matches are navigation hints only.

A proposed metadata default identifies a logical release. The original
physical default remains visible even when it names an installer. A
contiguous sequence cannot establish the last disc, independent use,
optional status or boot order. For example, a two-disc beta may be
incomplete beside a three-disc retail release. The planner makes no
launch choice and never confirms a proposal.

### Recheck earlier pending reviews

With the original isolated v1 metadata available, add one or more
`--review` files from the earlier migration workflow. Omit these flags
for ordinary native analysis.

```shell
rom-meta catalog disc-review --data-root ./trial --platform Console --original-root ./original --review pending.yaml --review companions.yaml --json
```

Supply pending disc rows only. The command rejects confirmed rows,
edition changes, stale sources, competing participants and unrelated
platforms. It reproduces the original assembly and deferral policy and
compares both documents of each affected native card byte for byte.
Even a later formatting edit can invalidate that comparison. On drift,
run without the historical files and reassess the changed evidence.

The optional `historical_proposal` includes the parent, participant
bindings and proposed actions. A donor can share the same proposal
as the parent. Count an action once per parent and platform. Historical
decisions can model standalone volumes, alternative pressings, shared
defaults, optional members, companion references and add-ons. Current
local groups and findings are independent checks. An imported proposal
never dismisses a hold. The JSON is a report and cannot authorize migration.

### Apply confirmed v2 disc proposals

Use a separate UTF-8 form for each platform. Save it outside the data root.

```shell
rom-meta catalog disc-apply --platform Console --data-root ./trial --template > decisions.yaml
```

All rows start with `confirmed: false`. Compare each row with the physical
inventory and any earlier reviews. Delete every row you want to postpone.
For each remaining card, verify all sets, member order, roles, labels and
the logical default, or verify that the standalone volume works independently.
Change only its `confirmed` value to `true`. Each volume needs its own row.
A form with no selected cards, an unconfirmed row or a changed proposal fails
as a whole. A native template uses today's platform alone. It cannot see
private historical decisions or hints from other platforms.

```shell
rom-meta catalog disc-apply --platform Console --data-root ./trial --decisions decisions.yaml --json
rom-meta catalog disc-apply --platform Console --data-root ./trial --decisions decisions.yaml --apply --revision <preview-revision> --json
```

Check the preview's card names, counts and cost. Changes to the form or
platform metadata require a fresh preview. Regenerate the template if a
proposal changed. Publication records one local transaction per platform.
Sets keep physical fingerprints. A standalone release takes over its
fingerprints and references. No boot disc or optional status is inferred.
Partial sets, custom combinations and cross-card changes remain outside
this command.

Save the returned transaction ID. Preview and apply each reversal with
its own revision. Redo takes the transaction ID printed by undo.

```shell
rom-meta catalog history undo <apply-id> --data-root ./trial --json
rom-meta catalog history undo <apply-id> --data-root ./trial --apply --revision <undo-revision> --json
rom-meta catalog history redo <undo-id> --data-root ./trial --json
rom-meta catalog history redo <undo-id> --data-root ./trial --apply --revision <redo-revision> --json
```

Keep local history for [reversal and recovery](catalog-backups.md#recover-an-interrupted-migration).
Neither requires keeping the decision file.

### Publish explicit native disc decisions

To prepare local decisions from the current v2 inventory, run

```shell
rom-meta catalog disc-review --data-root ./trial --platform Console --draft-sets > pending.yaml
```

This output mode accepts one platform without JSON or historical reviews.
Each row starts with `confirmed: false`. Use a separate `--json` scan
to see `hypotheses`, differing fields, holds and `inventory_hints`.
Select related platforms together to see links across them.
`possible_extensions` can suggest additional discs to investigate.
A `local_draft` has passed a simulated edit and platform graph check.
A `draft_issue` explains a rejected simulation. Missing evidence may
leave a card without either field. Check release identity, compatibility
of pressings, language lists, independence of volumes and bonus roles.
A matching release plus an unnumbered Redump `(Bonus Disc)` can suggest
an optional slot. This does not change automatic migration.

Use `--reviewed` for a manually verified decision outside the
simple template. Choose exactly one of `--template`, `--decisions` and
`--reviewed`. The latter reads an explicit platform and `disc_sets` rows.
Use the source hash from the current native `disc-review --json`. A historical
draft is useful for comparison only. Recheck every participant and exact key.
For an already playable parent absent from the queue, compute SHA-256 of
the ASCII string consisting of the lowercase game document SHA-256, one
space and the lowercase fingerprint document SHA-256. Hash the uncompressed
document bytes. Use empty bytes for an absent register.

```yaml
platform: Console
disc_sets:
  - game: Story
    source_sha256: "<current native document pair hash>"
    confirmed: false
    sets:
      - name: Complete
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (Disc 1)}
          - {number: 2, disc: Story (Disc 2), optional: true}
```

Keep all affected slots and sibling sets in the row. The same
[disc review fields](#review-disc-exceptions) support `standalone`,
`add_alternatives`, a reviewed `main` and a logical `default_release` for
a shared physical default. Explicit boot selection is outside this mode.
A companion slot requires both `card` and its own native `source_sha256`.
A previously inferred local set can acquire optional external slots only
when every original slot is preserved. Keep the donor out of other rows.
An exclusive `addon_for` decision requires a top-level `addon_sources`
mapping from the exact parent folder to its native pair hash. The parent
stays unchanged. Use single base-edition cards or deferred inventories
without playable releases.

For an explicitly reviewed native card, check distribution independently
before using these Redump roles.

- An unnumbered `(Trailer Disc)`, `(Movie Disc)` or `(Install Disc)` may
  be a separate `standalone` release. An installer may end in `(Rev N)`
  with a decimal number. Keep replacement installers separate.
- A sole two-slot set can join a deferred `(Game Disc)` to an ordinary
  `(Data Install Senyou Disc)` with the same stem, title, region list,
  languages, revision and authority version. Use positions 1 and 2,
  both mandatory, without `main`, alternatives or boot overrides. The
  game is first. References to the installer follow its physical key.
- An ordinary `main` may have the exact same-stem optional
  `(Disc 2) (Kinect Sensor Taiou Title Update Disc)` in slot 2.
- For `add_alternatives`, a named matrix family may coexist with one
  plain issue. Specify the marked destination. Multiple matching marked
  sets remain ambiguous. Typed CHD variants cannot supply raw tracks.

For a partial decision, list every deferred local key left over in
`remaining_discs` alongside the new complete sets. For example,

```yaml
platform: Console
disc_sets:
  - game: Story
    source_sha256: "<current native document pair hash>"
    confirmed: false
    sets:
      - name: Story (USA)
        expected_discs: 2
        discs:
          - {number: 1, disc: Story (USA) (Disc 1)}
          - {number: 2, disc: Story (USA) (Disc 2)}
    remaining_discs:
      - Story (Japan) (Disc 1)
```

Omit this field for a full decision. Empty, duplicate, overlapping or
incomplete lists fail. Partial rows allow only complete sets of local
deferred members. They exclude main releases, companions, boot selection,
standalone conversions, pressings and add-ons. Remaining keys keep their
holds. A physical default on one of them stays unresolved. Inspect
`partial` and `remaining_discs` separately from the count of fully
resolved cards in `deferred`. Rescan for a fresh hash before processing
the remainder.

Set `confirmed: true` only after review. Preview the full batch and check
the named owners. A companion may change a playable parent in addition to
the deferred cards. Any changed source or decision requires a fresh preview.

```shell
rom-meta catalog disc-apply --platform Console --data-root ./trial --reviewed reviewed.yaml --json
rom-meta catalog disc-apply --platform Console --data-root ./trial --reviewed reviewed.yaml --apply --revision <preview-revision> --json
```

The same journal, undo, redo and recovery commands apply.

## Review disc exceptions

For a platform with unresolved local discs, generate a draft outside the
data root. Use UTF-8 output redirection. With `--assemble-disc-sets` only
cards that fail automatic assembly appear. Without it, the draft includes
all local fragments. Both modes also include shared defaults on complete
sets. An empty queue prints a comment. Omit the review
file in that case.

```shell
rom-meta catalog inspect --data-root ./trial --platform Console --preview-v2 --assemble-disc-sets --review-template > review.yaml
rom-meta catalog migrate --data-root ./trial --platform Console --assemble-disc-sets --review review.yaml --json
```

1. For each card, read `reason` and check all proposed sets against the
   release evidence. Keep `platform`, `game` and `source_sha256` unchanged.
   Generate a fresh draft if the game or fingerprints document changed.
2. Keep the exact local keys. Resolve missing numbers, gaps and duplicate
   slots. A number of -1 needs a choice. The suggested `expected_discs`
   considers other sets on the card. Only change it with evidence of a
   different complete edition. Printed totals must still match. A shared
   disc shown in the hints needs an explicit slot in the new set.
3. Set `confirmed: true` only after checking the whole card. Pending or
   invalid decisions block publication even with automatic assembly.
   You can add same-card `editions` to the same file. Disc decisions
   apply before edition placement. DAT import rejects these decisions.
4. Check the second command's plan, including all assembled members and
   the platform holds. Only for a clear plan, repeat with identical flags
   and `--apply --revision <preview-revision>`. History can reverse the
   migration without the external file.

For example, one generated item under `sets` can use an alternate pressing
in slot one and share a local second disc already in another set.

```yaml
- name: Orbit (Japan) (1M)
  expected_discs: 2
  boot: 1
  discs:
    - number: 1
      disc: Orbit (Japan) (Disc 1) (1M)
      alternatives: [Orbit (Japan) (Disc 1) (1M Alt)]
    - number: 2
      disc: Orbit (Japan) (Disc 2) (1M, 2M)
```

Both `boot` and `alternatives` are optional. Each new set must use at
least one unresolved fragment. All fragments on the card must be covered.
An unresolved default, another card's member, a missing disc or an
unrelated hold still blocks migration. A confirmed set records
`reviewed-local-disc-set-v1`.

### Reference a disc on another card

Inspect the platform with `catalog inspect --preview-v2 --json`. Use the
exact folder, physical key and `preview_v2.source_sha256` for each v1
participant. The hash covers game metadata and fingerprints. A parent
with an automatic set may be absent from the exception template.
Replace the participating draft rows with one row on the parent. Keep
the review pending until the entire group and optional roles are verified.

```yaml
platform: Console
disc_sets:
  - game: Orbit
    source_sha256: <Orbit digest>
    confirmed: false
    sets:
      - name: Orbit (France)
        expected_discs: 2
        discs:
          - {number: 1, disc: Orbit (France) (Disc 1)}
          - number: 2
            card: Orbit Guide
            source_sha256: <Orbit Guide digest>
            disc: Orbit (France) (Disc 2) (Documentation)
            optional: true
```

The other card retains its physical metadata, files and fingerprints.
It can keep independent releases. A sole companion can preserve its old
display key in `legacy_default_release`. Each external key must be an
unresolved disc on the same platform. The group must account for every
remaining fragment. An external optional zero may precede a required
local slot 1. Preserve the printed numbering and leave boot unset unless
known. The parent must contribute a local fragment and a required local
position.

Use one parent per companion. A separate review on the companion, edition
moves, alternatives, `main`, explicit default selection and other
simultaneous operations on this group are unsupported. Stale source
hashes, unconfirmed rows or an incomplete card prevent publication.

### Make an unnumbered release the primary disc

Use `main: true` only for an ordinary unnumbered retail release with
local supplemental media from the same issue. Keep the original key on
disc 1 and give the set a different key. For example, use the following
under the confirmed card's `sets` list.

```yaml
- name: Orbit (USA) (set 2)
  expected_discs: 2
  discs:
    - {number: 1, disc: Orbit (USA), main: true}
    - {number: 2, disc: Orbit (USA) (Bonus Disc), optional: true}
```

Position 1 must be required. Every subsequent disc must be an explicitly
optional supplement with a recognized role and matching Redump name.
The original default follows the set. Fingerprints, variant bases and
provider evidence follow the physical disc. Neither this conversion nor
a cross-card choice is automatic. After confirmation check the owner and
role of each position in the preview and plan.

### Choose a logical default for a shared disc

When several releases contain the old physical default, check the exact
keys with `catalog inspect --preview-v2 --review review.yaml`. For a
confirmed proposal that still lacks a choice, look for `ambiguous_default`
and `default_owners` in the JSON preview. The list includes existing and
proposed sets, including local alternative pressings. A renamed set uses
its projected key. Choose the release whose metadata should represent
the card and run the preview again.

Here the existing `Original` set and the new `Revised` set both include
the old default `Orbit (Disc 1)`. Keep the digest from the draft.

```yaml
platform: Console
disc_sets:
  - game: Orbit
    source_sha256: <digest from the draft>
    confirmed: true
    default_release: Revised
    sets:
      - name: Revised
        expected_discs: 2
        discs:
          - {number: 1, disc: Orbit (Disc 1)}
          - {number: 2, disc: Orbit (Disc 2) (Rev 1)}
```

If all sets already exist and no fragments remain, omit `sets`. The
template includes a row for the shared default and leaves the choice
open. Omit `default_release` when the physical default has a unique owner.
A missing choice for a shared default, a non-owner or an unnecessary
override blocks the migration. The choice leaves every `boot` value,
slot and physical reference intact.

Check `reviewed_defaults` in the migration plan before applying. Changing
the choice requires a new preview. The migrated card records the decision
in `default_review`. History can verify and replay it without the review
file.

### Bundled extras and separate add-ons

Check how the media was sold or distributed. A title or a printed number
alone cannot establish whether a second disc belongs to the same issue.
The draft never selects optional positions or a parent automatically.
If automatic assembly would omit a card from the draft, generate it again
without `--assemble-disc-sets` and keep the rows you need.

The following entries go under `disc_sets` in the review file. Use the
generated platform, folder names, hashes and exact local keys. Keep each
row pending until you have checked its complete inventory.

```yaml
- game: Orbit
  source_sha256: <generated digest for Orbit>
  confirmed: false
  sets:
    - name: Orbit (Japan)
      expected_discs: 2
      discs:
        - {number: 1, disc: Orbit (Japan) (Disc 1)}
        - {number: 2, disc: Orbit (Japan) (Disc 2) (Photo Album), optional: true}
- game: Voices
  source_sha256: <generated digest for Voices>
  confirmed: false
  addon_for:
    card: Orbit
    releases:
      - Voices (Japan) (Disc 1) (Amber)
      - Voices (Japan) (Disc 2) (Beryl)
```

For Orbit, count both positions even when one is optional. Only a
boolean is accepted. Keep a required position for the main content.
An explicit boot must also be required. The
[optional slot](#optional-disc-slots) applies to all of its pressings.
Check `assembled_disc_sets[].members[].optional` in the migration plan.

For Voices, replace the proposed sets with a single `addon_for` mapping.
Name the exact ordinary parent folder on the same platform. List each
local numbered fragment once. A mixture with ordinary releases,
`standalone`, `sets` or `add_alternatives` requires separate review.
Keep an explicit printed total or contradictory numbers pending.

After setting `confirmed: true`, inspect `preview_v2.addon_for` and
the plan's `addon_releases`. Expect one independent release per volume.
Only the [add-on game](#separately-distributed-add-ons) uses schema 3.
Its native `addon_for` contains only `card`. Reviewed volumes have their
own defaults and evidence on that card and remain outside game exports.
Check the parent before applying. Changes to either card or to the
review invalidate the plan.

### Alternate pressings in an existing set

For a different pressing of a disc already in a local set, check the
existing release and its preferred disc. Keep `game`, `source_sha256`
and `confirmed` on the same review row. For example, a row can include
the following field alongside any new sibling `sets`.

```yaml
add_alternatives:
  - set: Orbit (USA)
    number: 1
    disc: Orbit (USA) (Disc 1) (Alt)
```

Use the projected release key, the existing slot number and the exact
unassigned disc key. The template can suggest a trailing `(Alt)` on Sega
CD or a mastering code like `(2M)` on Saturn. Check that the pressings
are interchangeable before confirming the entire card. Inspect sibling
sets separately, including complete rereleases. An uncertain card can
stay pending. Automatic assembly alone never approves these additions.

When an individual track cannot distinguish both pressings, review can
compare complete track inventories on the card. The comparison counts
each SHA-1 and positive byte size including repeated tracks, ignoring
CUE files and track order. Both compared inventories need at least two
tracks. Missing or unsupported evidence on any local owner, including a
variant, prevents this fallback. Exact serial, version and slot checks
still apply. Look for `evidence: full-track-sha1-size` on a plan member.

The plan lists `added_alternatives` by existing set with each preferred
disc and its proposed additions. The new keys follow existing alternatives.
The slot order, boot choice and preferred media stay intact. The original
metadata and separate fingerprints still belong to each physical disc.

### Standalone numbered releases

A printed disc number can identify an independently usable volume.
Check that the volume runs on its own and belongs on its existing card.
For example, the following item under `disc_sets` proposes a single
ordinary release. Keep the generated digest when editing the draft.

```yaml
- game: Orbit (Lesson Two)
  source_sha256: <generated digest>
  confirmed: false
  standalone:
    - Orbit (Europe) (Disc 2) (Lesson Two)
```

The list takes exact local fragment keys on any platform. A card can
also have `sets` for its other discs. Cover each fragment and keep
standalone keys out of slots and alternatives. Explicit totals, owner
holds and conflicting disc numbers still require investigation.
The migration plan lists `standalone_releases` separately. After
confirmation the release keeps its legacy key, authority and files,
with `standalone_review: reviewed-standalone-disc-v1`. Its default,
fingerprint, provider and variant references follow edition placement.

For Philips CD-i the template can prefill separate cards in a numbered
series. Look for `Possible standalone volume`. The count describes
observed cards only. Check title-stem matches and documentation discs
especially carefully. Leave uncertain rows pending. No folder is
merged and no standalone release is approved by automatic assembly.

### Disc subtitles in the draft

For `Sony - PlayStation` and `Sega - Saturn`, look for a reason beginning
with `Disc subtitles`. A draft may now propose one set for separately
labelled campaigns or episodes. For example, it can suggest these slots
inside a pending card while preserving the edition.

```yaml
- name: Orbit (Europe) (Premium Package)
  expected_discs: 2
  discs:
    - number: 1
      disc: Orbit (Europe) (Disc 1) (East) (Premium Package)
    - number: 2
      disc: Orbit (Europe) (Disc 2) (West) (Premium Package)
```

Check whether both discs belong to that release before setting
`confirmed: true`. The subtitle rule never selects a boot disc. It
requires numbered local Redump members with matching metadata, a
consistent serial pattern and distinct payload checksums. A PlayStation
revision tag is allowed when every member names the same explicit
`Rev N` and its authority version agrees. Keep each revision separate.
Different lengths or uncertain membership keep the original draft.

### A separately titled second disc

For a Japanese PlayStation pair, a reason starting with `Possible
companion disc` identifies a recognized second-disc caption such as
`Photo Album` or `Memory Bank Disc`. Check the exact edition and
decide whether the two discs should be matched as a complete set.
Both positions are required by default. Mark a verified
[bundled extra](#bundled-extras-and-separate-add-ons) explicitly.
Leave uncertain membership or requirements pending.

The draft preserves full physical names and leaves `boot` unset.
A distinct single-disc release can retain its original key while
the pair uses `(set 2)`. Neither this rule nor subtitle grouping changes
automatic assembly. Review the YAML before confirming individual cards.

## Migrate an isolated platform

Use a separate trial data root. Stop other writers and pause readers
that access the files directly. Run compatible RomMeta clients against
the same catalog root. Keep the platform and `.rommeta/` on the same
filesystem with support for file replacement and access locks.

Migration, undo and redo stage only the platform's metadata. Media files
and separate artwork and video packs stay in place. The transaction
requires neither hard links nor filesystem clones. Each changed file is
replaced separately. During this interval an external reader could see
both schema versions. RomMeta guards normal catalog access during
publication and checks for an interrupted migration before allowing
access again.

On Linux, two existing sibling card folders that differ only by case
can migrate in place if the filesystem resolves each exact spelling
to a distinct directory. Case-insensitive aliases, nested collisions
and case-only changes of name remain blocked. Keep these cards on
case-sensitive storage for migration, undo and redo.

```shell
rom-meta catalog migrate --data-root ./trial --platform Console --review split.yaml --json
rom-meta catalog migrate --data-root ./trial --platform Console --review split.yaml --apply --revision <preview-revision>
```

1. Select one exact platform folder. Omit `--review` from both commands
   to keep the default edition placement. The optional file follows the
   same rules as [reference preview](#preview-v1-reference-migration).
   Use `catalog inspect --preview-v2 --profile` separately to check export
   settings. Migration never edits an export profile or a provider binding.
2. Run the first command and inspect `holds`, `converted`, `native` and
   `cost`. A successful preview may still report holds. Empty platforms,
   mixed schemas and unresolved holds outside the
   [deferred review](#defer-disc-review) policy block the operation. An
   already native platform needs no change. Neither case supplies a
   revision. Allow space for a metadata copy and new journal objects,
   including whole changed `metadata.zip` archives. On Windows and Linux,
   apply checks available space against `cost.peak_bytes` before staging.
   Keep a margin for temporary files, filesystem overhead and index refresh.
3. Only for a clear preview, replace `<preview-revision>` with its
   `revision`. Apply rechecks the platform and the exact review file bytes
   under the writer lock. If the inputs changed, start with a fresh preview.
   RomMeta validates the complete metadata graph and saves the original
   documents in local history before replacing any file. It updates
   existing headers, preserves loose or packed storage and refreshes the
   platform index after commit. Absent headers stay absent. The command
   performs no MAME or ScummVM specific conversion.
4. Save the published transaction `id` for
   [undo and redo](catalog-backups.md#inspect-and-reverse-a-transaction).
   If a run stops unexpectedly, [inspect its journal and preview recovery](catalog-backups.md#recover-an-interrupted-migration)
   before starting another write.

## Import and refresh an isolated v2 platform

Use a separate data root. An ordinary XML DAT or ZIP supplies the complete
snapshot for one authority and system. No ROMs, frontend, provider database or
previous catalog are required. CLI and browser imports create v2 platforms
by default. They keep the existing version on refresh, including on portable
cards without platform headers. The CLI accepts `--schema 1` for a new v1
platform or `--schema 2` to require v2. Import never migrates a platform.

[Classified MAME](arcade-import.md) and [ScummVM](scummvm.md) use the
same version policy in their CLI workflows. [Gamelist enrichment](gamelist-import.md)
targets existing cards and preserves their schema.

```shell
rom-meta dat import Console.dat --schema 2 --data-root ./trial --review decisions.yaml --history
rom-meta dat import Console.dat --schema 2 --data-root ./trial --review decisions.yaml --history --apply
rom-meta catalog inspect --data-root ./trial --platform Console --json
rom-meta dat import Console.dat --schema 2 --data-root ./trial --history
```

Omit `--review` for the default grouping. Each fresh game starts with a
`base` edition when there are playable releases. A card containing only
held discs can have an empty edition map. The following optional review file
places two DAT bundles under one game and adds a translation by filename.

```yaml
platform: Console
editions:
  - from: Orbit Plus
    game: Orbit
    edition: plus
    title: Orbit Plus
variants:
  - game: Orbit
    kind: translation
    languages: [en]
    file: {name: 'Plus English.bin'}
    based_on: {edition: plus, release: 'Orbit Plus (USA)'}
```

- Supply exact fresh folder names in `from` and `game`. Use a new local
  `edition` key. The entire base edition moves with its technical discs.
  To split a proper subset of direct releases, supply `releases` with their
  exact DAT names. Use the same folder for both fields for an internal split
  or to rename the base edition. Apply rows in order. A repeated assignment
  must agree with existing ownership. The file is an input to creation and
  refresh, never a command to reorganize an existing collection.
- Use one row per variant. For a game outside the DAT, supply `new_game_title`
  and its new folder in `game`. Both the output file and the base are optional.
  Prefer an explicit `key`, then `name`, then the filename stem. Known language,
  version and author information can distinguish names. A short digest suffix
  requires distinct known outputs. Ambiguity blocks publication. Keep the
  original key when enriching a filename with size and checksums.
- Disc, Disk and CD labels are interpreted across a group. Keep zeros, letters,
  Roman numerals, explicit totals and roles. The first disc does not imply a
  boot choice. Ambiguous groups, gaps and conflicting versions remain visible
  as held technical records. Inspect the source candidates separately from
  existing reviewed sets. Without a declared total, contiguous numbering
  cannot establish whether a final disc is missing. Review mastering-specific
  labels and separately named subtitles before relying on inferred sets.
- A refresh retains existing placement, custom keys, defaults, provider data
  and variants even without the review file. If a fold shared the standalone
  release's disc with a boxed edition, refresh uses the shared fingerprints
  and keeps the DAT identity on the original release.
  Missing rows, reassigned IDs without corroboration, incompatible file
  inventories or ambiguous destinations require review. A changed dump blocks the transaction, including any assumed
  patch compatibility. A successful rename updates references and moves existing
  media together. Unsupported machine and disk dependencies stop the import.
- In both storage layouts, allow space for staged documents and media
  affected by the import. Unrelated media stays in place. Add `--history`
  for a cost preview and keep it on apply for local undo and redo.
  A no-op leaves bytes and history alone.
  Share the platform without the review file, runtime directory or journal.

## When only a filename is known

A readable key can name a release or variant without a checksum. The source
ID is optional and stays scoped to its system and authority. These two files
form a complete card. The variants declare no exact base.

`game.yaml`

```yaml
schema_version: 2
title: Orbit
editions:
  original:
    releases:
      Orbit (USA):
        regions: [USA]
        authority: {source: example, entry_id: "0008"}
variants:
  English v1.0:
    kind: translation
    languages: [en]
  Hard Mode:
    kind: hack
```

`fingerprints.yaml`

```yaml
schema_version: 2
items:
  - edition: original
    release: Orbit (USA)
    file: {name: Orbit (USA).sfc}
  - variant: English v1.0
    file: {name: 'Orbit [English v1.0].sfc'}
  - variant: Hard Mode
    file: {name: Orbit Hard Mode.sfc, size: 4194304}
```

Here `catalog inspect --json` reports three fingerprints and three
`filename_hints`. The latter is a subset of the total. The same form works
on a disc using `disc` as the owner. An absent fingerprint register is fine
when no files are known.

- Use a nonempty filename with its extension if known. Omit directories,
  drive prefixes and path separators. Quote names that YAML could interpret
  as a number or another type. An optional size is a positive byte count.
- A name can suggest candidates. Equal names and sizes can refer to different
  bytes. They cannot prove a particular release, translation, patch input or
  disc set. Inspection does not match files or change export behavior.
- Add the actual size and a strong digest to the same row when available.
  Keep the mapping key and references unchanged. A supplied checksum or
  typed representation keeps its own rules. Omit missing checksums instead
  of supplying empty strings, placeholder hashes or null values.
- A variant needs only a readable key and a kind. Keep the key separate
  from the observed filename and the optional `based_on` declaration.
  Existing v1 [variant preparation](prepare-variants.md) and
  [export recognition](catalog-variants.md) still require output evidence.

## Use native cards in a trial catalog

Use matching builds of the CLI, browser server, export client and importer.
The API transport stays at `/v1`. Its version is independent of the schema
inside each supplied document. The disposable SQLite indexes rebuild on
demand. A catalog, its fingerprints and its media remain portable without
the indexes, application settings or undo history.

1. Run `rom-meta validate ./trial` and inspect the platform. Keep each
   platform homogeneous. A writer must understand the card and its
   companion document. DAT refresh detects the schema automatically.
2. Open the catalog in `serve --edit`. Select an edition before editing a
   release whose key occurs twice. Open [Releases & fingerprints](catalog-editing.md#edit-releases-and-fingerprints)
   to manage edition membership and disc sets. The paired YAML editor is
   also available. Validation checks companion references and rejects a
   change of schema in the editor.
3. For provider acquisition, select one platform. An optional `--edition`
   filters by the exact key. Providers see one edition at a time. Review
   their proposed matches and artwork before applying the changes. See
   [external plans](fetch.md#external-download-plans) and
   [reviewed IGDB links](igdb-links.md) for edition selection and input hashes.
4. Review the export or use the catalog preview. A record carries
   `edition`, `release` or `variant` and its separate `metadata_release`.
   Game-only variants can have an empty edition. Explicit ancestry is the
   only way to establish a base. Matching a translated file says nothing
   about which file was used to patch it.
5. For reviewed [folds and splits](reviewed-fold-plans.md), preserve local
   keys wherever possible. Resolve ownership conflicts before publication.
   Test undo on the trial catalog. Catalog undo never changes a frontend.

### Separately distributed add-ons

Keep a separate card for a supplement issued independently. Here three
volumes share one family. Each issue has its own files. The parent game
can be complete with any subset of these volumes, including none.

`platforms/Console/Voices/game.yaml`

```yaml
schema_version: 3
title: Orbit Voice Packs
addon_for: {card: Orbit}
default_edition: base
editions:
  base:
    default_release: vol-1
    releases:
      vol-1: {title: First voice pack}
      vol-2: {title: Second voice pack}
      vol-3: {title: Third voice pack}
```

`platforms/Console/Voices/fingerprints.yaml`

```yaml
schema_version: 2
items:
  - {edition: base, release: vol-1, file: {name: Voices I.iso}}
  - {edition: base, release: vol-2, file: {name: Voices II.iso}}
  - {edition: base, release: vol-3, file: {name: Voices III.iso}}
```

These filenames are hints. Preserve available strong fingerprints and
authority information on the corresponding releases. The default chooses
metadata. It never makes volumes interchangeable or selects a launch.

Use the exact sibling folder `Orbit` as the parent. `catalog inspect`
reports `addon_for` on Voices and `addons` on Orbit. If you share Voices
alone, inspection shows `addon_unresolved: true`. The add-on remains
inventory only. Resolve the parent before migration. Paths, links to
another add-on and self-links are invalid. Keep companion media within
the same ownership class and parent.

Use a compatible build before sharing a platform with add-ons. Older
clients reject the game document version and may stop indexing the
platform. Never lower the version to bypass this check.

A native edit that only renames one base folder can update its inbound
links together. Folds and splits affecting the relationship may require
review. Refresh preserves separately numbered Redump volumes with unchanged
authority names and uniquely matching full inventories. Fresh import and
migration drafts still require a separate ownership decision.

### One disc shared by two editions

A native release can declare one required local slot. Use this form when
a larger issue contains the same physical image. Keep unrelated direct
releases as they are. Store the game image once in `fingerprints.yaml`
using `disc: game` and the installer separately using `disc: installer`.

```yaml
schema_version: 2
title: Orbit
default_edition: base
editions:
  base:
    releases:
      original:
        disc_set:
          discs: [{number: 1, disc: game}]
  boxed:
    releases:
      goty:
        disc_set:
          discs:
            - {number: 1, disc: game}
            - {number: 2, disc: installer}
discs:
  game: {}
  installer: {}
```

A strong match for the game alone selects `base/original`. A playlist
containing both images selects `boxed/goty`. The installer alone leaves
a required position missing. This also works when the installer is
optional. Other equally strong single-image owners remain ambiguous.

For an explicit local native review use `expected_discs: 1` for the
single-slot set and choose a logical default if needed. Import and v1
migration do not infer a complete set from an isolated first disc.
To reuse a disc from another card during a fold, the direct release and
disc must have the same key, positive sizes, strong hashes and identical
fingerprints after normalizing the owner. Two disc declarations also need
identical disc metadata and an explicit single-slot owner.

### Optional disc slots

Use an explicit boolean on a position in a native schema 2 release or
variant when that extra shipped with the issue. For example, the following
release includes a preview video. Its two physical keys must both exist in
the card's `discs` register.

```yaml
disc_set:
  discs:
    - {number: 1, disc: main}
    - {number: 2, disc: trailer, role: video, optional: true}
```

Omission means required. At least one position must remain required.
The flag applies to every alternative in that position. Optional members
retain their files and owner checks. Only required slots contribute
disc-specific artwork and region hints to the main selection. Use the
existing `{disc: main}` fingerprint scope. Members of these sets can
carry a typed `chd-combined-sha1` separate from whole-file hashes.

With a unique strong match, the main image alone can select the release.
A bonus alone leaves the game unbound. The [export report](offline-export.md#optional-disc-coverage)
distinguishes missing extras from missing required images. A supplied
playlist retains its order. Its first member must be required.

[Migration review](#bundled-extras-and-separate-add-ons) accepts an
explicit flag. Automatic DAT assembly keeps every position required.
Do not place separately distributed add-ons into a set. Use matching
client and server builds when testing native cards.

### Selection rules

- An exact payload needs the correct representation and byte count, a strong
  digest and agreement with the other supplied checksums. Two distinct
  qualified owners remain ambiguous. Filename evidence can appear in
  `suggestions` or in lookup `coverage.skipped`. Manual review binds
  metadata for that export only. A changed input or card invalidates review.
- Source priority applies within the selected edition. Local release values
  can override edition and game values. A variant can override inherited
  languages, fields and artwork. Use `media/<edition>/` for edition-wide
  files and the existing owner folders for release and variant art.
  Shared files remain in `media/`. A colliding directory name is ineligible
  except when a release and its sole required local disc have the same
  exact key and no alternative pressings. The media folder then belongs
  to that release. Other editions referencing the disc do not inherit it.
  Aliases and additional matching owners cannot select this exception.
  References outside media still require an explicit release or disc target.
  An unambiguous `legacy_keys` alias can retain an old media path.
  Give native profile media overrides and description fallbacks an explicit
  `edition` alongside the game and release.
- The release owns its complete set. Disc keys, alternative pressings and
  companion references are technical members. Each required slot must be
  satisfied exactly once. See [optional media](#optional-disc-slots).
  A matching set of declared member names permits metadata
  association only. A filename hint alone cannot establish a slot.
  Playlists retain member order and individual observations. CHD combined
  hashes remain header evidence. A translated set needs verified members
  in a playlist. Unsupported or incomplete observations require review.
- LaunchBox uses a separate group per edition. RomM controls its own gallery
  groups through native provider IDs. Review the [adapter warnings](../examples/romm-importer/README.md#native-v2-editions-and-romm-gallery-grouping)
  before importing. A shared ID can combine distinct editions. No provider
  ID is invented to force a layout.
- ScummVM import and folder renaming support both schemas. An existing MAME
  snapshot binding must agree with the selected edition, release and snapshot.

## Document pair

Place this synthetic `game.yaml` in `platforms/Console/Orbit/`. The original
edition has two slots, one of which accepts an alternative. The other edition
has a cartridge and a translation declares that cartridge as its base.

```yaml
schema_version: 2
title: Orbit
description: Shared
publisher: Team
default_edition: plus
x-card: {private_note: keep, labels: [one, two]}
editions:
  original:
    releases:
      europe:
        disc_set:
          boot: 1
          discs:
            - {number: 0, label: "00", role: opening, disc: opening}
            - {number: 1, label: "I", disc: game, alternatives: [alt]}
          inferred: {source: reviewed}
  plus:
    title: Orbit Plus
    description: Plus only
    default_release: usa
    sources:
      manual:
        matches: [{targets: [{edition: plus, release: usa}], title: Owner}]
    releases:
      usa:
        publisher: Studio
        regions: [USA]
        legacy_keys: [Orbit Plus (USA)]
        authority: {source: example, entry_name: Orbit Plus (USA), serial: '0001'}
discs:
  opening: {}
  game: {}
  alt: {}
variants:
  fan:
    kind: translation
    author: Community
    based_on: {edition: plus, release: usa}
    patch: {sha1: "1234567890123456789012345678901234567890"}
```

The following `fingerprints.yaml` illustrates all three owner forms. Only
a subset of the possible files is shown. The values are synthetic.

```yaml
schema_version: 2
items:
  - id: source
    edition: plus
    release: usa
    file: {size: 120, sha1: '1111111111111111111111111111111111111111'}
    evidence: {scope: file}
  - variant: fan
    file: {size: 122, sha1: '2222222222222222222222222222222222222222'}
  - disc: opening
    file: {name: opening.cue, size: 64, sha1: '3333333333333333333333333333333333333333'}
  - disc: opening
    file: {name: opening.bin, size: 456, sha1: '4444444444444444444444444444444444444444'}
```

Both names also work inside `metadata.zip` on a
[packed platform](catalog-storage.md). Copy the storage marker, media and
required companions. Keep only one copy of each document per card.

## Interpretation

- Omitted game version or integer `1` selects v1. Integer `2` selects v2.
  Only [add-on cards](#separately-distributed-add-ons) use integer `3` in
  `game.yaml`. They use the v2 model and fingerprint register. Fingerprints
  can omit their version or declare the matching reader family. Quote
  numeric keys and labels. Duplicate keys, YAML merges, aliases, multiple
  documents and future versions are rejected.
- The platform folder and card folder locate a game. Use exact mapping
  keys within it. No generated entity IDs are needed. A game requires a
  title and `editions`. Use `editions: {}` for a disc-only or variant-only
  card. Each named edition has at least one release. A direct release can
  be an empty mapping. Its authority, aliases and metadata live on it.
- The game selects a default edition and the edition a default release.
  An omitted choice resolves only for a singleton. Fields fall back from
  release to edition to game. Other editions supply no exclusive metadata.
  A default cannot prove a dump match or select a boot slot.
- `discs` is optional. A native release accepts 1–32 positions in `disc_set`.
  Variants require 2–32. Slots are consecutive from 0 or 1. Each has a number, a
  preferred `disc`, optional label and role, and optional alternatives on
  that same owner. Keep original labels such as `"00"`, `"I"` or `"B"`.
  An optional integer `boot` must name a required slot. The first slot is local
  except for an optional external slot 0 before a required local slot 1 on
  an ordinary release. Variants always start locally.
  Later slots can use `{number: 2, card: Bonus, disc: extra}`. The card
  is an exact folder in this platform. Arbitrary paths are prohibited.
  A disc may be shared between sets and used only once per set. A disc with
  a `hold` reason remains in inventory and cannot fill a playable slot.
- For specialist releases use one of `mame: {snapshot: example}`,
  `scummvm: {engine: example}` or `other: {kind: custom}`. These preserve
  evidence without promising launch support.
- A variant requires a kind. Omit `based_on` for a game-only association.
  Allowed local bases include `{edition: plus}`,
  `{edition: plus, release: usa}`, `{disc: game}` or `{variant: fan}`.
  Keep patch evidence separate. A declared base supplies no binary proof.
  Unknown targets, cycles and conflicting output ownership are errors.
- A provider match in `sources.<provider>.matches` inherits its enclosing
  game, edition or release. A nonempty `targets` list can narrow that scope
  using the same reference forms as bases. A nested match cannot claim an
  unrelated edition or a disc outside its enclosing release.
- Each fingerprint item names one direct release by edition and release,
  one local disc, or one direct variant. Never attach a file to a whole
  set or edition. A shared disc stores its files once on its owner card.
  Optional row IDs are unique within the register. A filename hint is
  sufficient for recording a derivative. For hash-based evidence use a
  positive size and SHA-1 or SHA-256, or the distinct CHD combined SHA-1
  described in the [variant guide](catalog-variants.md).
- A rename requires updating dependent references. Use `legacy_keys` for
  old folder or media names when unambiguous. Ambiguous bare names and
  unsafe paths cannot select media. File aliases and external IDs are
  separate evidence. Unknown extension fields retain their YAML values.
  Original bytes remain available. In-memory re-encoding may normalize
  comments and formatting.

## Reading legacy cards

Inspection projects a single provisional `base` edition. It keeps original
release keys, groups each declared set once and retains unresolved records
for review. It infers no new edition or set. An ambiguous default remains
unselected until [explicit review](#choose-a-logical-default-for-a-shared-disc).
A companion reference can establish that a v1 record is a disc
even if its name lacks a disc label. Its files, declared bases and provider
scopes follow that disc. Empty or unresolved provider scopes remain visible
as holds. Specialist MAME and ScummVM evidence is preserved. Reading a v1
card never upgrades it.

## Migrated display metadata

A technical companion can have `editions: {}` and a single local disc.
When that disc was the exact v1 default, migration preserves the original
key in `legacy_default_release`. This requires a validated external slot
and no other release, inventory entry or unresolved issue. The browser
can show the disc's metadata without offering an independent launch.

For a set without regions, frontend selection uses a region list only if
every local member and alternative has the same nonempty list in the same
order and no slot refers to another card. The release folder wins a scope
tie over disc folders. Only local members of the selected set qualify.
An explicit disc base contributes its own display metadata. Disc fields,
artwork and regions do not grant provider identity.

A migrated variant without a declared base can reuse the display default
to fill gaps after its own, inherited and shared values. Both game and
variant must have legacy keys, with one edition and a resolved default.
The region hint also ranks shared artwork. Borrowed fields and files
identify their donor through `from_release` with `selection=game`.
The variant keeps its title and unqualified identity. The API inventory
and RomM example importer limit additional visibility to selected files
with matching local ownership.
