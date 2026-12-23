"""Downloads what a files lock names, checks each sha256 and unpacks it: fetch.py LOCK OUT.

A line is "<sha256> <url> <dest>". A .deb goes into OUT/root, an archive into OUT/unpack/<dest> (the debs inside one
into OUT/root), and any other file into OUT/files. A tool without a lock gets empty folders.
"""

import hashlib
import os
import pathlib
import shutil
import stat
import subprocess
import sys
import tarfile
import time
import urllib.request
import zipfile


def download(url, sha256, path):
    for attempt in range(6):
        try:
            request = urllib.request.Request(url, headers={"User-Agent": "software-build"})
            with urllib.request.urlopen(request, timeout=300) as response, open(path, "wb") as out:
                shutil.copyfileobj(response, out, 1 << 20)
            break
        except OSError as error:
            if attempt == 5:
                raise
            print(f"{url}: {error}, retrying", flush=True)
            time.sleep(10 * (attempt + 1))
    with open(path, "rb") as f:
        got = hashlib.file_digest(f, "sha256").hexdigest()
    if got != sha256:
        raise SystemExit(f"{url}: sha256 is {got}, the lock says {sha256}")


def unzip(path, dest):
    """Extracts a zip and keeps its permissions and links, which zipfile alone drops."""
    links = []
    with zipfile.ZipFile(path) as archive:
        for info in archive.infolist():
            mode = info.external_attr >> 16
            if stat.S_ISLNK(mode):
                links.append((info.filename, archive.read(info).decode()))
                continue
            target = archive.extract(info, dest)
            if mode & 0o111 and not info.is_dir():
                os.chmod(target, 0o755)
    # Links are made last, so that no file is written through one, and must stay inside dest.
    root = dest.resolve()
    for name, to in links:
        link = dest / name
        link.parent.mkdir(parents=True, exist_ok=True)
        if not (link.parent.resolve() / to).resolve().is_relative_to(root) or not link.parent.resolve().is_relative_to(root):
            raise SystemExit(f"{path.name}: the link {name} -> {to} leads out of the archive")
        os.symlink(to, link)


def deb(path, root):
    subprocess.run(["dpkg-deb", "-x", str(path), str(root)], check=True)


def main(lock, out):
    out = pathlib.Path(out)
    for name in ("root", "unpack", "files", "tmp"):
        (out / name).mkdir(parents=True, exist_ok=True)
    if os.path.exists(lock):
        for line in pathlib.Path(lock).read_text().splitlines():
            sha256, url, dest = line.split()
            name = url.rsplit("/", 1)[1]
            path = out / "tmp" / name
            download(url, sha256, path)
            if name.endswith(".deb") and dest == "-":
                deb(path, out / "root")
            elif name.endswith(".zip"):
                unzip(path, out / "unpack" / dest)
            elif name.endswith((".tar.gz", ".tgz", ".tar.bz2", ".tar.xz")):
                with tarfile.open(path) as archive:
                    archive.extractall(out / "unpack" / dest, filter="tar")
                for inner in sorted((out / "unpack" / dest).rglob("*.deb")):
                    deb(inner, out / "root")
                    inner.unlink()
            else:
                shutil.copy(path, out / "files" / name)
            path.unlink()
    (out / "tmp").rmdir()


if __name__ == "__main__":
    main(*sys.argv[1:])
