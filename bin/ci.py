"""Verify the Go artifact-store client on the organization runner."""

import argparse
import os
from pathlib import Path
import subprocess
import tempfile


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("workflow", choices=["pr"])
    parser.add_argument("suite", choices=["unit"])
    parser.parse_args()
    subprocess.run(["go", "test", "-race", "./..."], check=True)
    with tempfile.TemporaryDirectory() as temp:
        for system, arch in (("linux", "amd64"), ("linux", "arm64"), ("darwin", "arm64"), ("windows", "amd64")):
            subprocess.run(
                ["go", "build", "-trimpath", "-o", str(Path(temp) / "client"), "./cmd/artifact-store"],
                env=dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0"),
                check=True,
            )


if __name__ == "__main__":
    main()
