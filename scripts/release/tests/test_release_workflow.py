import importlib.util
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
SPEC = importlib.util.spec_from_file_location(
    "make_manifest", ROOT / "scripts" / "release" / "make-manifest.py")
make_manifest = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(make_manifest)


def jobs(text):
    _, _, body = text.partition("\njobs:\n")
    parts = re.split(r"(?m)^  ([a-z0-9-]+):\n", body)
    return dict(zip(parts[1::2], parts[2::2]))


class ReleaseWorkflowTest(unittest.TestCase):
    def setUp(self):
        self.text = (ROOT / ".github" / "workflows" / "release.yml").read_text()
        self.jobs = jobs(self.text)

    def test_publishes_every_asset_the_manifest_names_and_the_sbom(self):
        published = re.findall(r"dist/(\S+?)(?: \\)?$", self.text.split("gh release create")[1], re.M)
        self.assertEqual(
            sorted(make_manifest.ASSET_NAMES + make_manifest.LITE_ASSET_NAMES
                   + ("tokevo-sbom.spdx.json", "manifest.json", "SHA256SUMS")),
            sorted(published))

    def test_attests_the_files_before_the_release_exists(self):
        job = self.jobs["release"]
        self.assertIn("subject-path: dist/*\n", job)
        self.assertLess(job.index("SHA256SUMS"), job.index("actions/attest-build-provenance@"))
        self.assertLess(job.index("actions/attest-build-provenance@"), job.index("gh release create"))

    def test_only_the_release_job_may_write(self):
        writers = {name for name, job in self.jobs.items() if ": write" in job}
        self.assertEqual({"release"}, writers)
        self.assertIn("\npermissions:\n  contents: read\n\n", self.text)


if __name__ == "__main__":
    unittest.main()
