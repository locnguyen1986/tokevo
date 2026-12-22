import hashlib
import importlib.util
import tarfile
import tempfile
import unittest
from pathlib import Path


def load(name):
    path = Path(__file__).resolve().parents[1] / f"{name}.py"
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


lite_bundle = load("lite-bundle")
make_manifest = load("make-manifest")


class LiteBundleTest(unittest.TestCase):
    def test_every_target_is_published(self):
        self.assertEqual({f"tokevo-lite-{target}.tar.gz" for target in lite_bundle.TARGETS},
                         set(make_manifest.LITE_ASSET_NAMES))

    def test_the_archive_is_reproducible_and_stores_a_file_once(self):
        with tempfile.TemporaryDirectory() as tmp:
            tree = Path(tmp) / "tree"
            (tree / "lib").mkdir(parents=True)
            (tree / "lib/a.so.1").write_bytes(b"library" * 100)
            (tree / "lib/a.so").write_bytes(b"library" * 100)
            (tree / "run").write_text("#!/bin/sh\n")
            (tree / "run").chmod(0o755)
            first, second = Path(tmp) / "1.tar.gz", Path(tmp) / "2.tar.gz"
            lite_bundle.write_archive(tree, first)
            lite_bundle.write_archive(tree, second)
            self.assertEqual(first.read_bytes(), second.read_bytes())
            with tarfile.open(first) as tar:
                self.assertTrue(tar.getmember("lib/a.so.1").islnk())
                self.assertEqual(0o755, tar.getmember("run").mode)
                tar.extractall(Path(tmp) / "out", filter="data")
            self.assertEqual(b"library" * 100, (Path(tmp) / "out/lib/a.so.1").read_bytes())

    def test_a_changed_download_is_refused_and_dropped(self):
        with tempfile.TemporaryDirectory() as tmp:
            cache = Path(tmp)
            jar = cache / f"embedded-postgres-binaries-x-{lite_bundle.POSTGRES_VERSION}.jar"
            jar.write_bytes(b"good")
            good = hashlib.sha256(b"good").hexdigest()
            self.assertEqual(b"good", lite_bundle.fetch_postgres("x", good, cache))
            jar.write_bytes(b"evil")
            with self.assertRaisesRegex(ValueError, "expected sha256"):
                lite_bundle.fetch_postgres("x", good, cache)
            self.assertFalse(jar.exists())

    def test_development_files_are_left_out(self):
        for name in ("include/postgres.h", "lib/libpq.a", "lib/pgxs/src/x.mk", "lib/pkgconfig/libpq.pc"):
            self.assertFalse(lite_bundle.wanted_postgres_file(name), name)
        self.assertTrue(lite_bundle.wanted_postgres_file("lib/libpq.so.5"))


if __name__ == "__main__":
    unittest.main()
