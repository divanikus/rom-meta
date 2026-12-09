"""Reconcile MAME versions using real provider IDs, without moving files or media."""
import argparse
from collections import defaultdict, Counter
import copy
import gzip
import hashlib
from itertools import combinations
import json
import os
from pathlib import Path
import re
import unicodedata
import xml.etree.ElementTree as ET
import zipfile

FIELDS = ('igdb_id', 'ss_id', 'moby_id', 'ra_id', 'hasheous_id',
          'launchbox_id', 'tgdb_id', 'flashpoint_id', 'steam_id')
SOURCES = {'igdb': 'igdb_id', 'screenscraper': 'ss_id',
           'hasheous': 'hasheous_id', 'launchbox': 'launchbox_id'}
ROW_FIELDS = ('id', 'platform_id', 'fs_name', 'fs_path', 'missing_from_fs',
              'slug', 'locked_fields', *FIELDS)


def read_json(path):
    with (gzip.open(path, 'rt', encoding='utf-8') if str(path).endswith('.gz')
          else open(path, encoding='utf-8')) as f:
        return json.load(f)


def save(path, data):
    with open(path, 'x', encoding='utf-8') as f:
        json.dump(data, f, ensure_ascii=False, separators=(',', ':'))
        f.flush()
        os.fsync(f.fileno())


def source_evidence(path):
    """Keep the small identity evidence from an ordinary generated import plan."""
    data = read_json(path)
    if data.get('kind') in ('arcade-group-evidence', 'arcade-groups'):
        return data['source']
    parts = data.get('parts', []) if data.get('kind') == 'batch' else []
    def plans():
        if not parts:
            yield data
            return
        root = Path(path).resolve().parent
        for part in parts:
            p = (root / part['path']).resolve()
            if not p.is_relative_to(root):
                raise ValueError('Source plan part escapes its directory')
            raw = p.read_bytes()
            if hashlib.sha256(raw).hexdigest() != part['sha256']:
                raise ValueError('Source plan part changed')
            yield json.loads(raw)
    records = {}
    for plan in plans():
        for e in plan.get('entries', []):
            r = e['record']
            if r.get('matched_by') != 'catalog-name' or not r.get('catalog_snapshot'):
                continue
            slots = (e.get('providers') or {}).get('excluded_identity_slots', {}) | (e.get('providers') or {}).get('slots', {})
            row = {'rom': r['rom'], 'game': r['game'], 'snapshot': r['catalog_snapshot'],
                   'reviewed': bool((e.get('providers') or {}).get('reference_reviews') or e.get('identity_reference_only')),
                   'slots': {k: {f: v[f] for f in ('id', 'source', 'source_slug') if f in v}
                             for k, v in slots.items() if k in SOURCES}}
            if r['rom'] in records and records[r['rom']] != row:
                raise ValueError('Source plans disagree about a release')
            records[r['rom']] = row
    if not records:
        raise ValueError('Source plan has no catalog-bound MAME records')
    return sorted(records.values(), key=lambda r: r['rom'])


def machines(path):
    archive = zipfile.ZipFile(path) if zipfile.is_zipfile(path) else None
    if archive:
        names = [n for n in archive.namelist() if n.lower().endswith('.xml')]
        if len(names) != 1:
            raise ValueError('Expected one official listxml document')
        stream = archive.open(names[0])
    else:
        stream = open(path, 'rb')
    result = {}
    with stream:
        parser = ET.iterparse(stream, events=('start', 'end'))
        _, root = next(parser)
        if root.tag != 'mame':
            raise ValueError('Use the official MAME listxml DAT')
        build = root.get('build', '')
        for event, node in parser:
            if event == 'end' and node.tag == 'machine':
                name = node.get('name')
                result[name] = {'parent': node.get('cloneof'), 'title': node.findtext('description', ''),
                                'sourcefile': node.get('sourcefile', ''),
                                'year': node.findtext('year', ''),
                                'manufacturer': node.findtext('manufacturer', '')}
                node.clear()
                root.clear()
    if archive:
        archive.close()
    return build, result


def title(value):
    # DAT parenthesized hardware/region/revision labels are release details.
    value = re.sub(r'\([^()]*\)', '', value)
    value = unicodedata.normalize('NFKC', value).casefold()
    return ' '.join(re.findall(r'\w+', value))


def family(name, dat):
    seen = set()
    while dat[name]['parent']:
        if name in seen:
            raise ValueError('Cyclic DAT clone ancestry')
        seen.add(name)
        name = dat[name]['parent']
        if name not in dat:
            raise ValueError('Missing DAT clone parent')
    return name


def components(rows, evidence, dat, blocked_ids=()):
    parent = {r['fs_name']: r['fs_name'] for r in rows}
    def find(n):
        while parent[n] != n:
            parent[n] = parent[parent[n]]
            n = parent[n]
        return n
    def join(a, b):
        a, b = find(a), find(b)
        if a != b:
            parent[max(a, b)] = min(a, b)
    seen = {}
    for n in sorted(parent):
        if n not in dat:
            raise ValueError('Native release absent from the pinned DAT: ' + n)
        keys = [('dat-title', family(n, dat), title(dat[n]['title']))]
        if n in evidence:
            keys.append(('catalog-card', evidence[n]['game']))
        for key in keys:
            if key[-1] and key in seen:
                join(n, seen[key])
            seen[key] = n

    # Confirm renamed clones with two independent sources. Across DAT families,
    # require the same title, driver, exact year and manufacturer as well as a
    # shared real identity. A title or a hardware dependency alone is not enough.
    buckets = defaultdict(lambda: defaultdict(set))
    for n in sorted(parent):
        entry = evidence.get(n, {})
        d = dat[n]
        base_title = title(d['title'])
        if entry.get('reviewed') or not base_title or 'unknown' in base_title.split():
            continue
        keys = [('clone-family', family(n, dat))]
        maker = title(d.get('manufacturer', ''))
        if maker.startswith('bootleg '):
            maker = 'bootleg'
        if (d.get('sourcefile') and d.get('manufacturer')
                and re.fullmatch(r'[0-9]{4}', d.get('year', ''))):
            keys.append(('same-product', (base_title, d['sourcefile'],
                                          d['year'], maker)))
        for provider, slot in entry.get('slots', {}).items():
            field, value = SOURCES.get(provider), slot.get('id')
            if (not field or isinstance(value, bool) or not str(value).isdecimal()
                    or int(value) <= 0 or (field, int(value)) in blocked_ids):
                continue
            # A Hasheous reference to IGDB is not a second independent source.
            origin = slot.get('source', provider).removesuffix('-reference')
            if origin not in SOURCES:
                continue
            for kind, key in keys:
                buckets[kind, key, field, int(value)][find(n)].add(origin)
    support = defaultdict(lambda: (set(), set(), set()))
    for (kind, _, field, _), groups in buckets.items():
        for a, b in combinations(sorted(groups), 2):
            fields, origins_a, origins_b = support[kind, a, b]
            fields.add(field)
            origins_a.update(groups[a])
            origins_b.update(groups[b])
    for (kind, a, b), (fields, origins_a, origins_b) in sorted(support.items()):
        if kind == 'same-product' or min(len(fields), len(origins_a), len(origins_b)) >= 2:
            join(a, b)
    return {n: find(n) for n in parent}


def grouping_key(row):
    return next(((f, str(row[f])) for f in FIELDS if row.get(f) is not None), ('rom', row['id']))


def reconcile(rows, source, dat, ownership, blocked_ids=()):
    evidence = {e['rom']: e for e in source}
    groups = components(rows, evidence, dat, blocked_ids)
    members = defaultdict(list)
    cards = defaultdict(set)
    for row in rows:
        name = row['fs_name']
        group = groups[name]
        members[group].append(row)
        if name in evidence:
            cards[evidence[name]['game']].add(group)
    claims = {}
    for values in ownership.get('collisions', {}).values():
        for c in values:
            claims[c['field'], str(c['id'])] = c
    donors = defaultdict(lambda: defaultdict(dict))
    key_groups = defaultdict(set)
    for n, e in evidence.items():
        if n not in groups:
            continue
        for provider, slot in e['slots'].items():
            value = slot.get('id')
            if provider not in SOURCES or isinstance(value, bool) or not str(value).isdecimal() or int(value) <= 0:
                continue
            field = SOURCES[provider]
            donors[groups[n]][field][int(value)] = slot
            key_groups[field, str(value)].add(groups[n])
    # Existing IDs belonging to another logical group also prevent inheritance.
    for row in rows:
        for field in FIELDS:
            if row.get(field) is not None:
                key_groups[field, str(row[field])].add(groups[row['fs_name']])
    patches, held, accepted = [], [], []
    after = {row['id']: dict(row) for row in rows}
    for group, entries in sorted(members.items()):
        if len(entries) < 2:
            continue
        if any(evidence.get(r['fs_name'], {}).get('reviewed') for r in entries):
            held.append({'group': group, 'members': [r['fs_name'] for r in entries],
                         'reasons': ['existing explicit identity review']})
            continue
        eligible = {}
        reasons = set()
        for field, values in donors[group].items():
            if len(values) != 1:
                reasons.add('conflicting source IDs')
                continue
            value, slot = next(iter(values.items()))
            key = field, str(value)
            if (field, value) in blocked_ids:
                reasons.add('explicit identity exclusion')
                continue
            if key_groups[key] != {group}:
                reasons.add('provider ID crosses game groups')
                continue
            claim = claims.get(key)
            if claim:
                owners = claim['direct'] or claim['derived']
                if not owners or any(cards.get(owner) != {group} for owner in owners):
                    reasons.add('source ownership outside confirmed group')
                    continue
            eligible[field] = (value, slot)
        anchor = next((f for f in FIELDS if f in eligible), None)
        if not anchor:
            held.append({'group': group, 'members': [r['fs_name'] for r in entries],
                         'reasons': sorted(reasons or {'no shared real provider ID'})})
            continue
        value, slot = eligible[anchor]
        proposed = []
        for row in entries:
            patch = {}
            locks = set(row.get('locked_fields') or [])
            for field in FIELDS[:FIELDS.index(anchor)]:
                if row.get(field) is None:
                    continue
                own = evidence.get(row['fs_name'], {}).get('slots', {})
                own_values = [s['id'] for p, s in own.items() if SOURCES.get(p) == field]
                if field in locks or row[field] not in own_values:
                    reasons.add('locked or owner-specific higher-priority identity')
                    break
                patch[field] = None
            else:
                if row.get(anchor) not in (None, value):
                    reasons.add('existing identity differs from group')
                    break
                if row.get(anchor) != value:
                    if anchor in locks:
                        reasons.add('locked group identity')
                        break
                    patch[anchor] = value
                if anchor == 'igdb_id' and slot.get('source_slug') and not row.get('slug') and 'slug' not in locks:
                    patch['slug'] = slot['source_slug']
                proposed.append({'id': row['id'], 'name': row['fs_name'], 'before': row,
                                 'patch': patch, 'group': group, 'anchor': anchor})
                continue
            break
        if len(proposed) != len(entries):
            held.append({'group': group, 'members': [r['fs_name'] for r in entries], 'reasons': sorted(reasons)})
            continue
        accepted.append({'group': group, 'anchor': anchor, 'value': value, 'versions': len(entries)})
        for p in proposed:
            after[p['id']].update(p['patch'])
            if p['patch']:
                patches.append(p)
    return {'changes': patches, 'accepted': accepted, 'held': held,
            'summary': {'releases': len(rows), 'cards_before': len({grouping_key(r) for r in rows}),
                        'cards_after': len({grouping_key(r) for r in after.values()}),
                        'changed': len(patches), 'confirmed_groups': len(accepted), 'held_groups': len(held)}}


def native_rows(runtime, platform_id):
    with runtime.sessions() as session:
        fields = [getattr(runtime.Rom, f) for f in ROW_FIELDS]
        return [dict(zip(ROW_FIELDS, r)) for r in session.execute(
            runtime.select(*fields).where(runtime.Rom.platform_id == platform_id,
                                         runtime.Rom.missing_from_fs.is_(False))).all()]


def apply(runtime, plan, receipt_path):
    if plan.get('kind') != 'arcade-groups' or plan['runtime'] != '5.4.1':
        raise ValueError('Unsupported group plan')
    allowed = set(FIELDS) | {'slug'}
    receipt = {'kind': 'arcade-group-receipt', 'updated': [], 'error': None}
    save(receipt_path, receipt)
    import importer as imp
    try:
        with runtime.sessions.begin() as session:
            for change in plan['changes']:
                if not set(change['patch']) <= allowed:
                    raise ValueError('Unexpected non-identity patch')
                row = session.execute(runtime.select(*(getattr(runtime.Rom, f) for f in ROW_FIELDS))
                                      .where(runtime.Rom.id == change['id']).with_for_update()).one()
                current = dict(zip(ROW_FIELDS, row))
                if current != change['before']:
                    raise ValueError('Native identity changed; create a fresh plan')
                runtime.roms.update_rom(change['id'], copy.deepcopy(change['patch']), session=session)
                receipt['updated'].append(change['id'])
        receipt['refresh'] = runtime.refresh(receipt['updated'])
    except Exception as exc:
        receipt.update(updated=[], error=type(exc).__name__ + ': ' + str(exc))
        imp.save_receipt(receipt_path, receipt)
        raise
    imp.save_receipt(receipt_path, receipt)
    return receipt


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest='command', required=True)
    extract = sub.add_parser('evidence', help='Retain compact provider evidence from a completed/generated import plan')
    extract.add_argument('--source-plan', required=True)
    extract.add_argument('--out', required=True)
    plan = sub.add_parser('plan')
    for name in ('source-plan', 'dat', 'api', 'platform', 'out'):
        plan.add_argument('--' + name, required=True)
    plan.add_argument('--names', help='Optional JSON list of selected DAT shortnames')
    write = sub.add_parser('apply')
    write.add_argument('--plan', required=True)
    write.add_argument('--apply', action='store_true')
    write.add_argument('--out', required=True)
    args = parser.parse_args(argv)
    if args.command == 'evidence':
        source = source_evidence(args.source_plan)
        save(args.out, {'kind': 'arcade-group-evidence', 'source': source})
        print(json.dumps({'source_records': len(source)}))
        return
    import importer as imp
    runtime = imp.NativeRuntime()
    if runtime.version != "5.4.1":
        raise ValueError("arcade-groups requires RomM 5.4.1")
    runtime.metadata_only = True
    if args.command == 'plan':
        platform, = imp.select_platform(runtime.platforms(), args.platform)
        source = source_evidence(args.source_plan)
        build, dat = machines(args.dat)
        version = re.match(r'[0-9]+\.[0-9]+', build)
        if not version or any(not e['snapshot'].startswith(version[0] + '-') for e in source):
            raise ValueError('DAT and source catalog versions differ')
        rows = native_rows(runtime, platform['id'])
        if args.names:
            names = set(read_json(args.names))
            rows = [r for r in rows if r['fs_name'] in names]
            if {r['fs_name'] for r in rows} != names:
                raise ValueError('Selected view names differ from native inventory')
        api = imp.API(args.api, os.environ.get('ROMMETA_API_TOKEN', ''))
        source_platforms = {Path(e['game']).parts[1] for e in source}
        if len(source_platforms) != 1:
            raise ValueError('Use one source platform')
        with api.open('/v1/provider-ownership', {'platform': next(iter(source_platforms))}) as response:
            ownership = json.load(response)
        blocked = {('hasheous_id', v) for v in runtime.hasheous_exclusions.get(platform['fs_slug'], ())}
        result = reconcile(rows, source, dat, ownership, blocked)
        result.update(kind='arcade-groups', runtime=imp.VERSION, platform_id=platform['id'],
                      source=source, dat_build=build, ownership_revision=ownership['revision'])
        save(args.out, result)
        print(json.dumps(result['summary']))
    elif not args.apply:
        value = read_json(args.plan)
        print(json.dumps(value['summary']))
        print('Read-only. Use --apply to write identity fields, without media or file changes.')
    else:
        receipt = apply(runtime, read_json(args.plan), args.out)
        print(json.dumps({'updated': len(receipt['updated']), 'refresh': receipt['refresh']}))


if __name__ == '__main__':
    main()
