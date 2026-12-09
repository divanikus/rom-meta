import copy
import unittest

import test_importer as fixtures

imp = fixtures.imp


class EditionImporterTest(unittest.TestCase):
    def setUp(self):
        fixture = fixtures.ImporterTest()
        fixture.setUp()
        self.addCleanup(fixture.doCleanups)
        self.fixture = fixture
        self.card = fixture.api.value["cards"][fixture.card_id]
        self.game = {
            "schema_version": 2,
            "editions": {
                "base": {"releases": {"USA": {"regions": ["USA"]}}},
                "ultimate": {"releases": {"USA": {"regions": ["Japan"]},
                                         "Gold": {"legacy_keys": ["Old", "Conflict"]}}},
            },
            "variants": {"English": {"kind": "translation", "legacy_keys": ["Translation"]}},
            "discs": {"disc": {"legacy_keys": ["Conflict"]}},
        }
        self.card["game"]["data"] = self.game
        self.records = [item["record"] for item in fixture.api.value["inputs"]]
        for record, edition in zip(self.records, ("base", "ultimate")):
            record.update(edition=edition, release="USA")
        fixture.api.value["digest"] = imp.digest(fixture.api.value)

    def test_assets_and_regions_use_qualified_base_and_unique_legacy_keys(self):
        record = self.records[1]
        media = self.fixture.card_id + "/media/"
        paths = ["Translation", "English", "Gold", "Old", "ultimate", "base", "USA", "Conflict", "disc"]
        assets = [{"path": media + owner + "/logo.png"} for owner in paths] + [{"path": media + "shared.png"}]
        selected = imp.scoped_media_assets(assets, record, self.card)
        self.assertEqual(selected, [assets[4], assets[-1]])
        source = {"source": "igdb", "path": media + "ultimate/logo.png"}
        self.assertLess(imp.asset_rank(dict(source, region="japan"), record, self.card, {}),
                        imp.asset_rank(dict(source, region="usa"), record, self.card, {}))
        record.pop("release")
        record.update(metadata_release="Gold", variant="English", variant_info={"chain": ["English"]})
        selected = imp.scoped_media_assets(assets, record, self.card)
        self.assertEqual(selected, assets[:5] + [assets[-1]])
        record.update(edition="base")
        with self.assertRaisesRegex(ValueError, "edition or release"):
            imp.scoped_media_assets(assets, record, self.card)

    def test_plan_rejects_donor_media_and_retains_unverified_disc_binding(self):
        record = self.records[0]
        record.pop("release")
        record.update(metadata_release="USA", matched_by="game-name")
        for a in self.card["assets"]:
            a["path"] = a["path"].replace("/media/", "/media/ultimate/")
        self.card["assets"][0]["kind"] = "box-front"
        record["media"] = {"cover": {"source_path": self.card["assets"][0]["path"]}}
        plan = self.fixture.make_plan()
        self.assertFalse(plan["entries"][0]["files"])
        self.assertTrue(plan["entries"][1]["files"])
        self.assertEqual(plan["entries"][0]["record"]["edition"], "base")
        self.assertEqual(imp.reconcile_identities(plan["entries"])["unverified_game_bindings"], [1])

    def disc_selection(self):
        releases = self.game["editions"]["base"]["releases"]
        releases["pair"] = {"disc_set": {"discs": [
            {"number": 0, "disc": "first"},
            {"number": 1, "disc": "disc", "alternatives": ["alt"]},
            {"number": 2, "card": "Other", "disc": "external"},
        ]}, "legacy_keys": ["old-set"]}
        self.game["discs"].update({
            "first": {"legacy_keys": ["old-first", "OLD", "base", "../outside"]},
            "alt": {}, "external": {}, "unrelated": {}, "patched": {}, "patch2": {},
        })
        return {"game": self.fixture.card_id, "edition": "base", "metadata_release": "pair"}

    def chosen(self, record, folders, **fields):
        root = self.fixture.card_id + "/media/"
        chosen = []
        for folder in folders:
            path = root + folder + "/box-front.png"
            record["media"] = {"cover": dict(source_path=path, **fields)}
            assets = [{"path": path}, {"path": root + folder + "/not-selected.png"}]
            chosen.extend(asset["path"][len(root):] for asset in imp.scoped_media_assets(assets, record, self.card))
        return chosen

    def test_only_exact_selected_set_files_are_allowed(self):
        record = self.disc_selection()
        folders = ["first", "old-first", "disc", "alt", "external", "unrelated", "unknown",
                   "Conflict", "OLD", "../outside", "first/nested", "first/.", "first//", "ultimate"]
        expected = [folder + "/box-front.png" for folder in folders[:4]]
        self.assertEqual(self.chosen(record, folders, selection="game", from_release="pair"), expected)
        self.assertEqual(self.chosen(record, folders, selection="override"), [])
        record["release"] = "pair"
        self.assertEqual(self.chosen(record, folders, selection="override"), expected)
        for fields in ({"from_variant": "English"}, {"from_release": "Gold"}, {"selection": "variant"}):
            self.assertEqual(self.chosen(record, folders, **fields), [])
        record["release"] = "USA"
        self.assertEqual(self.chosen(record, folders), [])

    def test_variant_disc_base_and_own_set_are_separate(self):
        self.disc_selection()
        variants = self.game["variants"]
        variants["English"]["based_on"] = {"disc": "first"}
        variants["Fix"] = {"kind": "hack", "based_on": {"variant": "English"}}
        record = {"game": self.fixture.card_id, "variant": "Fix",
                  "variant_info": {"chain": ["Fix", "English"]}}
        folders = ["first", "old-first", "disc", "alt", "external", "unrelated", "patched", "patch2"]
        self.assertEqual(self.chosen(record, folders, selection="game"), ["first/box-front.png", "old-first/box-front.png"])
        self.assertEqual(self.chosen(record, folders, selection="game", from_release="pair"), [])
        variants["Fix"]["disc_set"] = {"discs": [{"disc": "patched"}, {"disc": "patch2"}]}
        self.assertEqual(self.chosen(record, folders, selection="game"), ["patched/box-front.png", "patch2/box-front.png"])
        del variants["Fix"]["disc_set"]
        variants["English"]["based_on"] = {"edition": "base", "release": "pair"}
        record.update(edition="base", metadata_release="pair")
        self.assertEqual(self.chosen(record, folders, selection="base", from_release="pair"),
                         [folder + "/box-front.png" for folder in folders[:4]])
        variants["English"]["based_on"] = {"variant": "Fix"}
        self.assertEqual(self.chosen(record, folders), [])

    def test_migrated_unbased_variant_requires_a_proven_display_donor(self):
        self.disc_selection()
        self.game["legacy_keys"] = ["Old game"]
        self.game["editions"]["base"]["default_release"] = "pair"
        record = {"game": self.fixture.card_id, "variant": "English", "variant_info": {"chain": ["English"]}}
        folders = ["base", "pair", "old-set", "old-first", "disc", "alt", "USA", "external", "unrelated", "unknown"]
        fields = {"selection": "game", "from_release": "pair"}
        self.assertEqual(self.chosen(record, folders, **fields), [])
        del self.game["editions"]["ultimate"]
        # "base" is also a disc alias, so neither owner can claim that folder.
        self.assertEqual(self.chosen(record, folders, **fields), [folder + "/box-front.png" for folder in folders[1:6]])
        self.game["discs"]["first"]["legacy_keys"].remove("base")
        self.assertEqual(self.chosen(record, ["base"], **fields), ["base/box-front.png"])
        self.assertEqual(self.chosen(record, folders, selection="game", from_release="USA"), ["USA/box-front.png"])
        self.assertEqual(self.chosen(record, folders, selection="override", from_release="pair"), [])
        self.assertEqual(self.chosen(record, folders, selection="game"), [])
        del self.game["editions"]["base"]["default_release"]
        self.assertEqual(self.chosen(record, folders, **fields), [])
        del self.game["editions"]["base"]["releases"]["USA"]
        self.assertEqual(self.chosen(record, ["old-first"], **fields), ["old-first/box-front.png"])
        del self.game["variants"]["English"]["legacy_keys"]
        self.assertEqual(self.chosen(record, folders, **fields), [])

    def test_selected_disc_cover_survives_native_cover_filter(self):
        record = self.disc_selection()
        path = self.fixture.card_id + "/media/old-first/box-front.png"
        record["media"] = {"cover": {"source_path": path, "selection": "game"}}
        cover = {"path": path, "kind": "box-front"}
        self.card["assets"] = [cover]
        self.assertEqual(imp.selected_cover(self.fixture.api.value, {"record": record}), cover)
        record["media"]["cover"]["source_path"] = cover["path"] = path + ".exe"
        self.assertIsNone(imp.selected_cover(self.fixture.api.value, {"record": record}))
        record["media"]["cover"]["source_path"] = cover["path"] = path
        record["metadata_release"] = "USA"
        self.assertIsNone(imp.selected_cover(self.fixture.api.value, {"record": record}))

    def test_specific_sibling_cover_requires_unique_owner_and_exact_source(self):
        record = self.records[1]
        fields = dict(selection="game", from_release="Gold")
        self.assertEqual(self.chosen(record, ["Gold", "Old", "Conflict", "base"], **fields),
                         ["Gold/box-front.png", "Old/box-front.png"])
        self.assertEqual(self.chosen(self.records[0], ["Gold"], **fields), [])
        self.assertEqual(self.chosen(record, ["Gold"], selection="game", from_release="USA"), [])
        self.assertEqual(self.chosen(record, ["Gold"], selection="override", from_release="Gold"), [])

    def test_edition_title_requires_review_and_unchanged_unlocked_previous_name(self):
        self.game["title"] = "Example"
        self.game["editions"]["ultimate"]["title"] = "Example Plus"
        row = dict(name="Example")
        review = dict(imported_name="Example")
        record = dict(self.records[1], matched_by="hash", fields={"title": {"value": "Example Plus"}})
        self.assertEqual(imp.reviewed_edition_title(row, self.game, record, review), "Example Plus")
        for before, source, prior in [(dict(row, locked_fields=["name"]), record, review),
                                      (dict(name="Personal"), record, review), (row, record, {}),
                                      (row, dict(record, variant="English"), review),
                                      (row, dict(record, matched_by="catalog-name"), review),
                                      (row, dict(record, fields={}), review)]:
            self.assertIsNone(imp.reviewed_edition_title(before, self.game, source, prior))

    def test_identity_completion_is_edition_local_and_reports_gallery_bridges(self):
        def row(i, edition, ids):
            slots = {name: {"id": value} for name, value in ids.items()}
            return {"id": i, "before": {"columns": {"platform_id": 1}}, "patch": {
                imp.IDENTITY_FIELDS[source]: value for source, value in ids.items()},
                "record": {"game": "Game", "edition": edition}, "providers": {"slots": slots}}

        entries = [row(1, "base", {"igdb": 1, "screenscraper": 20}),
                   row(2, "base", {"screenscraper": 20}),
                   row(3, "ultimate", {"screenscraper": 20, "launchbox": 30}),
                   row(4, "later", {"launchbox": 30})]
        before = copy.deepcopy(entries)
        risks = imp.edition_grouping_risks(entries)
        self.assertEqual(entries, before)
        self.assertEqual([r["runtime"] for r in risks], ["5.4.1", "5.5.1", "5.5.2"])
        self.assertEqual([o["ids"] for o in risks[0]["owners"]], [[2], [3]])
        self.assertEqual([o["ids"] for o in risks[1]["owners"]], [[1, 2], [4], [3]])
        imp.reconcile_identities(entries)
        self.assertEqual(entries[1]["patch"]["igdb_id"], 1)
        self.assertNotIn("igdb_id", entries[2]["patch"])
        self.assertNotIn("launchbox_id", entries[1]["patch"])
        self.assertNotIn("ss_id", entries[3]["patch"])
        self.assertEqual([r["runtime"] for r in imp.edition_grouping_risks(entries)], ["5.5.1", "5.5.2"])


if __name__ == "__main__":
    unittest.main()
