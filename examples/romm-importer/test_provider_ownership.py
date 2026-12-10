import tempfile
import unittest
import zipfile
from pathlib import Path

import provider_ownership


class ProviderOwnershipTest(unittest.TestCase):
    def test_loose_and_packed_underscore_owners(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            platform = root / "platforms" / "Example"
            card = "title: Example\nsources: {igdb: {matches: [{igdb_id: 7}]}}\n"
            for name in ("_Loose", "_Packed", ".hidden", "_service/nested"):
                folder = platform / name
                folder.mkdir(parents=True)
                if name == "_Packed":
                    with zipfile.ZipFile(folder / "metadata.zip", "w") as archive:
                        archive.writestr("game.yaml", card)
                else:
                    (folder / "game.yaml").write_text(card, encoding="utf-8")
            report = provider_ownership.scan(root)
            self.assertEqual(report["errors"], [])
            self.assertEqual(report["cards"], 2)
            collision, = report["collisions"]["Example"]
            self.assertEqual(collision["direct"],
                             ["platforms/Example/_Loose", "platforms/Example/_Packed"])
