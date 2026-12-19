# Regional content identity

[DAT import](cli-workflow.md) and [fold](reviewed-fold-plans.md) both
check content and game identity. A shared title alone is insufficient.

## Two requirements for a merge

**Compatible content.** Keep regional titles, revisions and confirmed
development builds as releases. Preserve qualifiers, tags and hashes.
A known pressing label (`RE`, `Alt`, `Reprint`) does not imply a new product.
Keep independent expansions, updates, compilations and commercial editions
distinct. Required installation and play discs belong together. Investigate
unknown qualifiers and bonus labels.

Each pair in an automatic fold needs at least one of the following.

- A shared eligible direct ID and the same normalized title
- agreement from two independent providers through direct IDs or anchored aliases
- an anchored alias with an explicit matching release region
- complete coverage by the existing independently reviewed PS3 serial family.

**Independent evidence.** Every pair must qualify, including the endpoints
of a chain. A broad provider ID, unscoped IGDB record, Hasheous bridge or
Xbox serial alone can suggest review. Conflicting IDs, ambiguous aliases
and saved rejections hold the group.

`edition_of`, `expanded_edition_of`, remakes and expansions mark boundaries.
`port_of` and common ancestry cannot prove sameness. Use `--editions-only`
to inspect related records.

## Import and refresh

Fresh imports partition title and clone families by content. Refresh
checks saved authority names, IDs and fingerprint signatures. Several
bundles may share a destination only when each has an exact anchor and
compatible content. Existing omitted releases and custom fields survive.

## Repeat import of reviewed ownership

A DAT family crossing reviewed keys keeps existing assignments when each
incoming name has one owner and no ID contradicts it. Unknown additions,
ambiguous names or conflicting IDs require review before writing.

## Preservation and limits

Literal release names, source observations and fingerprints survive a
merge. V2 keeps the latest valid `checked_at` timestamp. Conflicting
status or diagnostics require review. Metadata cannot establish
undocumented binary differences. Check the actual release when in doubt.
