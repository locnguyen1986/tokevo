#!/usr/bin/env python3
"""Build a Tokevo Lite bundle: everything `tokevo up` runs, in one archive.

  python3 scripts/release/lite-bundle.py linux-x64 --version v2.6.0 --out dist

writes dist/tokevo-lite-linux-x64.tar.gz:

  app/        gateway, core, auth, auth-local-user, tokevo-lite, usagestub,
              core's migrations and API description, web/, admin/, public-docs/
  postgres/   PostgreSQL (bin, lib, share)
  VERSION, LICENSE, NOTICE, THIRD_PARTY.txt

The three web builds must exist first (tokevo-web/dist, tokevo-admin/dist and
tokevo-docs/out, all built for the same origin; see release.yml). Go
cross-compiles, so one Linux machine builds every target. PostgreSQL comes
from the zonky.io embedded binaries on Maven Central, pinned by SHA-256.

Standard library only.
"""

import argparse
import gzip
import hashlib
import importlib.util
import io
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
import zipfile
from pathlib import Path

sys.dont_write_bytecode = True  # it imports its neighbour
ROOT = Path(__file__).resolve().parents[2]
SERVICES = ROOT / "tokevo-services/services"

POSTGRES_VERSION = "18.7.0"
MAVEN = "https://repo1.maven.org/maven2/io/zonky/test/postgres"

# target: (GOOS, GOARCH, zonky platform, SHA-256 of its jar)
TARGETS = {
    "linux-x64": ("linux", "amd64", "linux-amd64", "10a1954a80519c634b59a9c452c3a4c5ea24c409fa0a65ba28b76f36157edecc"),
    "linux-arm64": ("linux", "arm64", "linux-arm64v8", "762b7e43792918748e1e19c027f3ea2b294e8574c58a110faeef0e239affac0f"),
    "darwin-arm64": ("darwin", "arm64", "darwin-arm64v8", "42b3812af4fd991ba3b06378590069b082a5912c77ee35b54b25800fcfc52af1"),
    "darwin-x64": ("darwin", "amd64", "darwin-amd64", "b30057b89dcf6d9c45b22d1f9acddd1a0c8999193d00e7fad8058b6863c6620b"),
}

# (module directory, package, output name)
BINARIES = (
    (SERVICES / "gateway", "./cmd/gateway", "gateway"),
    (SERVICES / "core", "./cmd/core", "core"),
    (SERVICES / "auth", "./cmd/auth", "auth"),
    (SERVICES / "auth", "./cmd/auth-local-user", "auth-local-user"),
    (SERVICES / "lite", "./cmd/tokevo-lite", "tokevo-lite"),
    (ROOT / "tokevo-services/tests", "./cmd/usagestub", "usagestub"),
)

THIRD_PARTY = f"""postgres/ is PostgreSQL {POSTGRES_VERSION}, unmodified except that development files
were removed. The binaries are those published by the zonky.io embedded-postgres
project (https://github.com/zonkyio/embedded-postgres-binaries, Apache License
2.0) on Maven Central. They include the libraries PostgreSQL links against,
among them OpenSSL, ICU, libxml2, zlib and liblzma, each under its own licence.

PostgreSQL Database Management System
(also known as Postgres, formerly known as Postgres95)

Portions Copyright (c) 1996-2025, PostgreSQL Global Development Group

Portions Copyright (c) 1994, The Regents of the University of California

Permission to use, copy, modify, and distribute this software and its
documentation for any purpose, without fee, and without a written agreement
is hereby granted, provided that the above copyright notice and this
paragraph and the following two paragraphs appear in all copies.

IN NO EVENT SHALL THE UNIVERSITY OF CALIFORNIA BE LIABLE TO ANY PARTY FOR
DIRECT, INDIRECT, SPECIAL, INCIDENTAL, OR CONSEQUENTIAL DAMAGES, INCLUDING
LOST PROFITS, ARISING OUT OF THE USE OF THIS SOFTWARE AND ITS DOCUMENTATION,
EVEN IF THE UNIVERSITY OF CALIFORNIA HAS BEEN ADVISED OF THE POSSIBILITY OF
SUCH DAMAGE.

THE UNIVERSITY OF CALIFORNIA SPECIFICALLY DISCLAIMS ANY WARRANTIES,
INCLUDING, BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND
FITNESS FOR A PARTICULAR PURPOSE. THE SOFTWARE PROVIDED HEREUNDER IS ON AN
"AS IS" BASIS, AND THE UNIVERSITY OF CALIFORNIA HAS NO OBLIGATIONS TO PROVIDE
MAINTENANCE, SUPPORT, UPDATES, ENHANCEMENTS, OR MODIFICATIONS.
"""


def normalize_version(value: str) -> str:
    spec = importlib.util.spec_from_file_location("make_manifest", Path(__file__).with_name("make-manifest.py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module.normalize_version(value)


def fetch_postgres(platform: str, sha256: str, cache: Path) -> bytes:
    name = f"embedded-postgres-binaries-{platform}-{POSTGRES_VERSION}.jar"
    path = cache / name
    if not path.is_file():
        url = f"{MAVEN}/embedded-postgres-binaries-{platform}/{POSTGRES_VERSION}/{name}"
        with urllib.request.urlopen(url, timeout=300) as response:
            data = response.read()
        cache.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)
    data = path.read_bytes()
    actual = hashlib.sha256(data).hexdigest()
    if actual != sha256:
        path.unlink()
        raise ValueError(f"{name}: expected sha256 {sha256}, got {actual}")
    return data


def wanted_postgres_file(name: str) -> bool:
    """Keep what a server needs; drop headers, static libraries and build files."""
    return not (name.endswith(".a") or name.startswith("include/") or "/pgxs/" in name or "/pkgconfig/" in name)


def unpack_postgres(jar: bytes, dest: Path) -> None:
    with zipfile.ZipFile(io.BytesIO(jar)) as archive:
        inner = [n for n in archive.namelist() if n.endswith(".txz")]
        if len(inner) != 1:
            raise ValueError(f"expected one .txz in the PostgreSQL jar, found {inner}")
        payload = archive.read(inner[0])
    with tarfile.open(fileobj=io.BytesIO(payload), mode="r:xz") as tar:
        members = []
        for member in tar.getmembers():
            member.name = member.name.removeprefix("./")
            if member.name and wanted_postgres_file(member.name):
                members.append(member)
        tar.extractall(dest, members=members, filter="data")


def build_go(target: str, version: str, app: Path) -> None:
    goos, goarch, _, _ = TARGETS[target]
    env = {**os.environ, "GOOS": goos, "GOARCH": goarch, "CGO_ENABLED": "0", "GOWORK": "off"}
    for module, package, name in BINARIES:
        ldflags = "-s -w"
        if name == "core":
            ldflags += f" -X tokevo/core/internal/config.Version={version}"
        subprocess.run(["go", "build", "-trimpath", "-ldflags", ldflags, "-o", str(app / name), package],
                       cwd=module, env=env, check=True)


def write_archive(tree: Path, out: Path) -> None:
    """A reproducible archive: sorted, owned by root, one timestamp, and each
    distinct content stored once (some PostgreSQL builds repeat a library
    under three names)."""
    seen: dict[tuple[str, int], str] = {}
    with out.open("wb") as raw, gzip.GzipFile(filename="", fileobj=raw, mode="wb", mtime=0, compresslevel=9) as packed, \
            tarfile.open(fileobj=packed, mode="w", format=tarfile.PAX_FORMAT) as tar:
        for path in sorted(tree.rglob("*")):
            name = path.relative_to(tree).as_posix()
            info = tar.gettarinfo(str(path), arcname=name)
            info.uid = info.gid = 0
            info.uname = info.gname = ""
            info.mtime = 0
            if path.is_symlink() or path.is_dir():
                info.mode = 0o755
                tar.addfile(info)
                continue
            executable = bool(path.stat().st_mode & 0o100)
            info.type, info.linkname = tarfile.REGTYPE, ""
            info.size = path.stat().st_size
            info.mode = 0o755 if executable else 0o644
            data = path.read_bytes()
            key = (hashlib.sha256(data).hexdigest(), info.mode)
            if data and key in seen:
                info.type, info.linkname, info.size = tarfile.LNKTYPE, seen[key], 0
                tar.addfile(info)
                continue
            seen[key] = name
            tar.addfile(info, io.BytesIO(data))


def build(target: str, version: str, out: Path, cache: Path) -> Path:
    version = normalize_version(version)
    apps = {"web": ROOT / "tokevo-web/dist", "admin": ROOT / "tokevo-admin/dist", "public-docs": ROOT / "tokevo-docs/out"}
    for name, source in apps.items():
        if not source.is_dir():
            raise ValueError(f"{source.relative_to(ROOT)} is missing: build it first")
        if name != "public-docs" and not (source / "index.html").is_file():
            raise ValueError(f"{source.relative_to(ROOT)} has no index.html")
    _, _, platform, sha256 = TARGETS[target]
    jar = fetch_postgres(platform, sha256, cache)
    out.mkdir(parents=True, exist_ok=True)
    archive = out / f"tokevo-lite-{target}.tar.gz"
    with tempfile.TemporaryDirectory() as tmp:
        tree = Path(tmp)
        app = tree / "app"
        app.mkdir()
        build_go(target, version, app)
        shutil.copytree(SERVICES / "core/migrations", app / "migrations")
        shutil.copytree(SERVICES / "core/swagger", app / "docs/swagger")
        for name, source in apps.items():
            shutil.copytree(source, app / name)
        unpack_postgres(jar, tree / "postgres")
        (tree / "VERSION").write_text(version + "\n", encoding="utf-8")
        (tree / "THIRD_PARTY.txt").write_text(THIRD_PARTY, encoding="utf-8")
        for name in ("LICENSE", "NOTICE"):
            shutil.copy(ROOT / name, tree / name)
        write_archive(tree, archive)
    return archive


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("target", choices=sorted(TARGETS), nargs="+")
    parser.add_argument("--version", required=True, help="release version or tag, e.g. v2.6.0")
    parser.add_argument("--out", type=Path, default=ROOT / "dist")
    parser.add_argument("--cache", type=Path, default=Path(tempfile.gettempdir()) / "tokevo-postgres",
                        help="where the PostgreSQL downloads are kept")
    args = parser.parse_args(argv)
    for target in args.target:
        try:
            archive = build(target, args.version, args.out, args.cache)
        except (ValueError, OSError, subprocess.CalledProcessError) as error:
            print(f"lite-bundle: {error}", file=sys.stderr)
            return 1
        print(f"{archive} ({archive.stat().st_size / 1e6:.0f} MB)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
