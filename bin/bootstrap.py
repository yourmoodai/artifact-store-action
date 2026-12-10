"""Launch a checksum-verified artifact-store release without Node."""

import argparse
import hashlib
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tempfile
from urllib.request import urlopen

VERSION = "1.1.0"  # x-release-please-version
TARGETS = {("linux", "amd64"), ("linux", "arm64"), ("darwin", "arm64"), ("windows", "amd64")}


def asset_name(system: str, machine: str) -> str:
    system = system.lower()
    arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(machine.lower(), machine.lower())
    if (system, arch) not in TARGETS:
        raise ValueError(f"unsupported platform: {system}/{arch}")
    return f"artifact-store-{system}-{arch}" + (".exe" if system == "windows" else "")


def checksum(manifest: str, asset: str) -> str:
    matches = re.findall(r"^([0-9a-f]{64}) [ *]" + re.escape(asset) + r"$", manifest, re.MULTILINE)
    if len(matches) != 1:
        raise ValueError(f"expected one sha256 entry for {asset}")
    return matches[0]


def file_digest(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):  # 1 MiB
            digest.update(chunk)
    return digest.hexdigest()


def executable() -> Path:
    if override := os.environ.get("ARTIFACT_STORE_BIN"):
        return Path(override).resolve(strict=True)
    asset = asset_name(platform.system(), platform.machine())
    repo = os.environ.get("ARTIFACT_STORE_ACTION_REPO", "yourmoodai/artifact-store-action")
    if not re.fullmatch(r"[A-Za-z0-9_-]+/[A-Za-z0-9_-][A-Za-z0-9_.-]*", repo):
        raise ValueError("invalid release repository")
    version = VERSION.removeprefix("v")
    base = f"https://github.com/{repo}/releases/download/v{version}"
    cache = Path(os.environ.get("RUNNER_TOOL_CACHE") or os.environ.get("RUNNER_TEMP") or tempfile.gettempdir())
    directory = cache / "artifact-store" / repo / VERSION
    directory.mkdir(parents=True, exist_ok=True)
    binary = directory / asset
    with urlopen(base + "/checksums.txt", timeout=30) as response:
        expected = checksum(response.read().decode(), asset)
    if binary.is_file() and file_digest(binary) == expected:
        return binary
    with tempfile.TemporaryDirectory(dir=directory) as temp:
        candidate = Path(temp) / asset
        with urlopen(base + "/" + asset, timeout=90) as response, candidate.open("xb") as output:
            shutil.copyfileobj(response, output)
        if file_digest(candidate) != expected:
            raise ValueError(f"checksum mismatch for {asset}")
        candidate.chmod(0o755)
        os.replace(candidate, binary)
    return binary


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("version", "restore", "save", "chef-key", "export-oidc"))
    command = parser.parse_args().command
    if command == "version":
        print(VERSION.removeprefix("v"))
        sys.exit(0)
    try:
        sys.exit(subprocess.call([executable(), command]))
    except (OSError, ValueError) as error:
        sys.exit(str(error))
