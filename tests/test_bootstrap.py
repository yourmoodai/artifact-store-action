import hashlib
import io
import os
from pathlib import Path
import sys
import tempfile
from unittest.mock import patch
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "bin"))
from bootstrap import asset_name, checksum, executable


class BootstrapTests(unittest.TestCase):
    def test_targets(self):
        for system, cpu, suffix in (("Linux", "x86_64", "linux-amd64"), ("Darwin", "arm64", "darwin-arm64"),
                                    ("Windows", "AMD64", "windows-amd64.exe"), ("Linux", "aarch64", "linux-arm64")):
            self.assertEqual(asset_name(system, cpu), "artifact-store-" + suffix)
        with self.assertRaises(ValueError):
            asset_name("FreeBSD", "amd64")

    def test_unique_checksum(self):
        digest = hashlib.sha256(b"synthetic").hexdigest()
        line = digest + "  client\n"
        self.assertEqual(checksum(line, "client"), digest)
        for manifest in (line * 2, line.replace("client", "other"), line[1:]):
            with self.assertRaises(ValueError):
                checksum(manifest, "client")

    def test_download_reuse_and_repair(self):
        asset = "artifact-store-linux-amd64"
        digest = hashlib.sha256(b"client").hexdigest()
        manifest = (digest + "  " + asset + "\n").encode()
        with tempfile.TemporaryDirectory() as temp, patch.dict(os.environ, {"RUNNER_TOOL_CACHE": temp}, clear=True), \
                patch("bootstrap.asset_name", return_value=asset), patch("bootstrap.urlopen") as fetch:
            fetch.side_effect = [io.BytesIO(manifest), io.BytesIO(b"client")]
            binary = executable()
            self.assertEqual(binary.read_bytes(), b"client")

            fetch.side_effect = [io.BytesIO(manifest)]
            self.assertEqual(executable(), binary)

            binary.write_bytes(b"stale")
            fetch.side_effect = [io.BytesIO(manifest), io.BytesIO(b"wrong")]
            with self.assertRaisesRegex(ValueError, "checksum mismatch"):
                executable()
            self.assertEqual(binary.read_bytes(), b"stale")

            fetch.side_effect = [io.BytesIO(manifest), io.BytesIO(b"client")]
            self.assertEqual(executable().read_bytes(), b"client")
