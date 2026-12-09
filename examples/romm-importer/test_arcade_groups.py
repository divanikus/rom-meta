import copy
import tempfile
import unittest
from pathlib import Path

import arcade_groups as ag


def row(i, name, **ids):
    return dict(id=i, platform_id=1, fs_name=name, fs_path='roms/arcade',
                missing_from_fs=False, slug=None, locked_fields=[],
                **{f: ids.get(f) for f in ag.FIELDS})


def source(name, game, **ids):
    return dict(rom=name, game='platforms/Arcade/' + game, snapshot='0.100-abc',
                slots={p: {'id': v, 'source': p, 'source_slug': 'sample-game'} for p, v in ids.items()})


class Groups(unittest.TestCase):
    def test_hardware_variant_shared_real_id(self):
        rows = [row(1, 'game'), row(2, 'gamej')]
        dat = {'game': {'title': 'Example (World)', 'parent': None},
               'gamej': {'title': 'Example (single board)', 'parent': 'game'}}
        src = [source('game', 'Example', igdb=5), source('gamej', 'Example board', igdb=5)]
        own = {'collisions': {'Arcade': [{'field': 'igdb_id', 'id': 5,
                'direct': [s['game'] for s in src], 'derived': []}]}}
        result = ag.reconcile(rows, src, dat, own)
        self.assertEqual(result['summary']['cards_after'], 1)
        self.assertEqual([c['patch']['igdb_id'] for c in result['changes']], [5, 5])
        fixed = [r | next(c['patch'] for c in result['changes'] if c['id'] == r['id']) for r in rows]
        self.assertEqual(ag.reconcile(fixed, src, dat, own)['changes'], [])

    def test_shared_provider_does_not_merge_sequel_or_conversion(self):
        rows = [row(1, 'a'), row(2, 'aj'), row(3, 'b'), row(4, 'bj')]
        dat = {n: {'title': title, 'parent': parent} for n, title, parent in (
            ('a', 'Example', None), ('aj', 'Example (Japan)', 'a'),
            ('b', 'Example II', 'a'), ('bj', 'Example II (USA)', 'b'))}
        src = [source(n, 'First' if n in ('a', 'aj') else 'Sequel', screenscraper=5) for n in dat]
        result = ag.reconcile(rows, src, dat, {})
        self.assertEqual(result['changes'], [])
        self.assertEqual(len(result['held']), 2)

    def test_missing_source_owner_blocks_restoration(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': {'title': 'Example', 'parent': None}, 'b': {'title': 'Example (USA)', 'parent': 'a'}}
        src = [source(n, 'Example', igdb=5) for n in dat]
        own = {'collisions': {'Arcade': [{'field': 'igdb_id', 'id': 5,
                'direct': ['platforms/Arcade/Example', 'platforms/Arcade/Other'], 'derived': []}]}}
        self.assertEqual(ag.reconcile(rows, src, dat, own)['changes'], [])

    def test_common_provider_replaces_conflicting_priority_only_with_source_evidence(self):
        rows = [row(1, 'a', igdb_id=5), row(2, 'b', igdb_id=6)]
        dat = {'a': {'title': 'Example', 'parent': None}, 'b': {'title': 'Example (USA)', 'parent': 'a'}}
        src = [source('a', 'Example', igdb=5, screenscraper=7), source('b', 'Example', igdb=6, screenscraper=7)]
        result = ag.reconcile(rows, src, dat, {})
        self.assertEqual(result['summary']['cards_after'], 1)
        self.assertTrue(all(c['patch'] == {'igdb_id': None, 'ss_id': 7} for c in result['changes']))
        rows[0]['locked_fields'] = ['igdb_id']
        self.assertEqual(ag.reconcile(rows, src, dat, {})['changes'], [])
        rows[0]['locked_fields'] = []
        rows[0]['igdb_id'] = 100
        self.assertEqual(ag.reconcile(rows, src, dat, {})['changes'], [])

    def test_bios_dependency_is_not_a_clone_relation(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': {'title': 'Example', 'parent': None}, 'b': {'title': 'Example', 'parent': None}}
        src = [source('a', 'One', igdb=5), source('b', 'Two', igdb=6)]
        self.assertEqual(ag.reconcile(rows, src, dat, {})['changes'], [])

    def test_unknowns_stay_visible(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': {'title': 'Example', 'parent': None}, 'b': {'title': 'Example (Japan)', 'parent': 'a'}}
        result = ag.reconcile(rows, [], dat, {})
        self.assertEqual(result['summary']['cards_after'], 2)
        self.assertEqual(result['summary']['releases'], 2)
        self.assertEqual(len(result['held']), 1)

    def test_same_catalog_card_groups_alternate_title(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': {'title': 'Original', 'parent': None}, 'b': {'title': 'Regional name', 'parent': 'a'}}
        src = [source('a', 'Same', igdb=5), source('b', 'Same')]
        self.assertEqual(ag.reconcile(rows, src, dat, {})['summary']['cards_after'], 1)

    def test_official_dat_reader_preserves_clone_only(self):
        with tempfile.TemporaryDirectory() as folder:
            p = Path(folder) / 'mame.xml'
            p.write_text('<mame build="0.100"><machine name="a" romof="bios"><description>Example</description></machine><machine name="b" cloneof="a"><description>Example (Japan)</description></machine></mame>')
            build, dat = ag.machines(p)
        self.assertEqual(build, '0.100')
        self.assertIsNone(dat['a']['parent'])
        self.assertEqual(ag.family('b', dat), 'a')

    def test_explicit_identity_exclusion_is_preserved(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': {'title': 'Example', 'parent': None}, 'b': {'title': 'Example (Japan)', 'parent': 'a'}}
        src = [source(n, 'Same', hasheous=5) for n in dat]
        self.assertEqual(ag.reconcile(rows, src, dat, {}, {('hasheous_id', 5)})['changes'], [])
        src[0]['reviewed'] = True
        self.assertEqual(ag.reconcile(rows, src, dat, {})['changes'], [])

    def test_renamed_clone_needs_two_independent_sources(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': {'title': 'Original', 'parent': None},
               'b': {'title': 'Regional alias', 'parent': 'a'}}
        src = [source('a', 'Original', igdb=5, screenscraper=7),
               source('b', 'Alias', igdb=5, screenscraper=7)]
        result = ag.reconcile(rows, src, dat, {})
        self.assertEqual(result['summary']['cards_after'], 1)
        fixed = [r | next(c['patch'] for c in result['changes'] if c['id'] == r['id']) for r in rows]
        self.assertEqual(ag.reconcile(fixed, src, dat, {})['changes'], [])
        for e in src:
            e['slots'] = {'igdb': {'id': 5, 'source': 'hasheous-reference'},
                          'hasheous': {'id': 9, 'source': 'hasheous'}}
        self.assertEqual(ag.reconcile(rows, src, dat, {})['changes'], [])

    def test_independent_roots_require_matching_product_attributes(self):
        rows = [row(1, 'a'), row(2, 'b')]
        common = dict(parent=None, title='Example', sourcefile='maker/board.cpp',
                      year='1994', manufacturer='Maker')
        dat = {'a': dict(common), 'b': dict(common, title='Example (revised board)')}
        src = [source('a', 'First card', screenscraper=7), source('b', 'Second card', screenscraper=7)]
        self.assertEqual(ag.reconcile(rows, src, dat, {})['summary']['cards_after'], 1)
        for field, value in (('sourcefile', 'other/board.cpp'), ('year', '1995'),
                             ('year', '199?'), ('manufacturer', 'Other'), ('title', 'Example II')):
            with self.subTest(field=field, value=value):
                changed = copy.deepcopy(dat)
                changed['b'][field] = value
                self.assertEqual(ag.reconcile(rows, src, changed, {})['changes'], [])
        self.assertEqual(ag.reconcile(rows, src, dat, {}, {('ss_id', 7)})['changes'], [])
        dat['a']['manufacturer'] = 'bootleg'
        dat['b']['manufacturer'] = 'bootleg / Maker'
        self.assertEqual(ag.reconcile(rows, src, dat, {})['summary']['cards_after'], 1)

    def test_same_title_and_provider_pair_do_not_cross_different_drivers(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': dict(parent=None, title='Shared title', sourcefile='a.cpp', year='1985', manufacturer='A'),
               'b': dict(parent=None, title='Shared title', sourcefile='b.cpp', year='1985', manufacturer='B')}
        src = [source('a', 'First', igdb=5, screenscraper=7), source('b', 'Other', igdb=5, screenscraper=7)]
        self.assertEqual(ag.reconcile(rows, src, dat, {})['changes'], [])

    def test_unknown_companion_product_is_not_inferred_as_a_version(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': {'title': 'Example', 'parent': None},
               'b': {'title': 'Example / unknown game', 'parent': 'a'}}
        src = [source('a', 'Original', igdb=5, screenscraper=7), source('b', 'Uncertain', igdb=5, screenscraper=7)]
        self.assertEqual(ag.reconcile(rows, src, dat, {})['changes'], [])

    def test_expanded_groups_still_respect_ownership_and_locks(self):
        rows = [row(1, 'a'), row(2, 'b')]
        dat = {'a': {'title': 'Example', 'parent': None}, 'b': {'title': 'Alias', 'parent': 'a'}}
        src = [source('a', 'Original', igdb=5, screenscraper=7), source('b', 'Alias', igdb=5, screenscraper=7)]
        own = {'collisions': {'Arcade': [{'field': f, 'id': v,
                'direct': [s['game'] for s in src] + ['platforms/Arcade/Foreign'], 'derived': []}
                for f, v in (('igdb_id', 5), ('ss_id', 7))]}}
        self.assertEqual(ag.reconcile(rows, src, dat, own)['changes'], [])
        rows[1]['locked_fields'] = ['igdb_id']
        self.assertEqual(ag.reconcile(rows, src, dat, {})['changes'], [])

    def test_dat_reader_retains_cross_family_product_evidence(self):
        with tempfile.TemporaryDirectory() as folder:
            p = Path(folder) / 'mame.xml'
            p.write_text('<mame build="0.100"><machine name="a" sourcefile="maker/board.cpp"><description>Example</description><year>1994</year><manufacturer>Maker</manufacturer></machine></mame>')
            _, dat = ag.machines(p)
        self.assertEqual((dat['a']['sourcefile'], dat['a']['year'], dat['a']['manufacturer']),
                         ('maker/board.cpp', '1994', 'Maker'))


if __name__ == '__main__':
    unittest.main()
