"""Writes the lock files of software/ and the service digests. scripts/software-update.sh runs it."""

import hashlib
import json
import os
import pathlib
import re
import subprocess
import sys
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
SOFTWARE = ROOT / "software"
SERVICES = ROOT / "backend/internal/platform/software/services.yaml"
CACHE = pathlib.Path(os.environ.get("XDG_CACHE_HOME", pathlib.Path.home() / ".cache")) / "keelgate-software"

MICROMAMBA = "mambaorg/micromamba:2.10.0-ubuntu24.04@sha256:c3897a06f87c1c13f038188b3665a8c4162da62eac5109ae6a939d1e290dcefa"
DEBIAN = "debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0"
UV = "ghcr.io/astral-sh/uv:0.11.0-python3.13-trixie-slim@sha256:5b216b72b3bc10f983f82b39b5386455bfa08d2139afb4cb3f6c9f060484ea5d"

# Per lock platform: the conda subdir, Debian's architecture, uv's platform and the index in sources.txt.
PLATFORMS = {
    "linux-64": ("amd64", "x86_64-manylinux_2_39", 0),
    "linux-aarch64": ("arm64", "aarch64-manylinux_2_39", 1),
}

# What the sandbox base image already has (backend/Dockerfile.sandbox-exec), so no tool carries it again.
BASE_PACKAGES = "curl wget ca-certificates build-essential git jq ripgrep fd-find python3 python3-pip python3-venv python3-yaml"
# The C library and compiler runtime are the base image's own. A second copy would break its programs.
NEVER = re.compile(r"^(libc6|libc-bin|libc-l10n|locales|libgcc-s1|libstdc\+\+6|gcc-.*-base)$")


def docker(*args, stdin=None):
    cmd = ["docker", "run", "--rm", "--label", "kgenvtool=1", "-i", *args]
    return subprocess.run(cmd, input=stdin, check=True, capture_output=True, text=True).stdout


def write(path, lines):
    path.write_text("".join(line + "\n" for line in lines), newline="\n")
    print(f"{path.relative_to(ROOT)}: {len(lines)} lines")


def conda_lock(folder, platform):
    specs = folder.joinpath("conda.txt").read_text().split()
    out = docker(
        "-e", f"CONDA_SUBDIR={platform}", "-e", "CONDA_OVERRIDE_GLIBC=2.41", "-e", "CONDA_OVERRIDE_LINUX=6.6",
        "-e", "CONDA_OVERRIDE_UNIX=1", MICROMAMBA,
        "micromamba", "create", "-n", "lock", "--platform", platform, "-c", "conda-forge", "--override-channels",
        "--channel-priority", "strict", "--dry-run", "--json", *specs,
    )
    links = json.loads(out[out.index("{"):])["actions"]["LINK"]
    for p in links:
        if not p["url"].startswith("https://conda.anaconda.org/conda-forge/"):
            raise SystemExit(f"{folder}: {p['url']} is not from conda-forge")
    lines = sorted(f"{p['url']}#sha256:{p['sha256']}" for p in links)
    write(folder / f"{platform}.lock", ["@EXPLICIT", *lines])


def sha256_of(url):
    CACHE.mkdir(parents=True, exist_ok=True)
    path = CACHE / hashlib.sha256(url.encode()).hexdigest()
    if not path.exists():
        print(f"download {url}")
        request = urllib.request.Request(url, headers={"User-Agent": "software-update"})
        with urllib.request.urlopen(request, timeout=600) as response, open(f"{path}.part", "wb") as out:
            while chunk := response.read(1 << 20):
                out.write(chunk)
        os.replace(f"{path}.part", path)
    with open(path, "rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def deb_lines(folder, platform):
    """The Debian packages that debs.txt needs beyond the sandbox base image, at the pinned snapshot."""
    arch = PLATFORMS[platform][0]
    snapshot = SOFTWARE.joinpath("debian-snapshot").read_text().strip()
    wanted = " ".join(folder.joinpath("debs.txt").read_text().split())
    archive = "http://snapshot.debian.org/archive"
    script = f"""
set -eu
rm -rf /etc/apt/sources.list.d/*
printf 'deb [check-valid-until=no] %s\\n' '{archive}/debian/{snapshot} trixie main' \\
  '{archive}/debian/{snapshot} trixie-updates main' '{archive}/debian-security/{snapshot} trixie-security main' \\
  > /etc/apt/sources.list
dpkg --add-architecture {arch}
native=$(dpkg --print-architecture)
apt-get -o APT::Architecture={arch} -o APT::Architectures::={arch} update -qq >&2
uris() {{ apt-get -o APT::Architecture={arch} -o Dir::State::status=/tmp/status install --no-install-recommends \\
  --print-uris -qq -y "$@" | awk -F"'" '{{print $2}}'; }}
: > /tmp/status
uris {BASE_PACKAGES} | sort > /tmp/base
uris {BASE_PACKAGES} {wanted} | sort > /tmp/all
comm -13 /tmp/base /tmp/all
echo ---
apt-cache -o APT::Architecture={arch} dumpavail |
  awk '/^Filename:/{{f=$2}} /^SHA256:/{{s=$2}} /^$/{{if (f != "") print f, s; f=""}}' > /tmp/sums
for u in $(comm -13 /tmp/base /tmp/all); do
  f=${{u##*/}}; pkg=${{f%%_*}}
  want=pool/$(printf %s "${{u#*/pool/}}" | sed 's/%3a/:/g; s/%7e/~/g; s/%2b/+/g')
  sum=$(awk -v want="$want" '$1 == want {{print $2; exit}}' /tmp/sums)
  echo "$pkg $sum $u"
done
"""
    out = docker(DEBIAN, "bash", "-c", script)
    lines = []
    for line in out.split("---\n", 1)[1].splitlines():
        pkg, sha, url = line.split()
        if not NEVER.match(pkg):
            lines.append(f"{sha} {url.replace('http://', 'https://', 1)} -")
    return sorted(lines, key=lambda s: s.split()[1])


def files_lock(folder, platform):
    lines = []
    if folder.joinpath("sources.txt").exists():
        for row in folder.joinpath("sources.txt").read_text().splitlines():
            *urls, dest = row.split()
            url = urls[PLATFORMS[platform][2]]
            lines.append(f"{sha256_of(url)} {url} {dest}")
    if folder.joinpath("debs.txt").exists():
        lines += deb_lines(folder, platform)
    if lines:
        write(folder / f"files-{platform}.lock", lines)


def python_lock(folder, platform):
    version = re.search(r"^python=(\S+)", folder.joinpath("conda.txt").read_text(), re.M)[1]
    out = docker(
        "-v", f"{folder}:/w:ro", "-w", "/w", UV, "uv", "pip", "compile", "requirements.txt",
        "--generate-hashes", "--no-header", "--no-annotate", "--python-version", version,
        "--python-platform", PLATFORMS[platform][1], "--only-binary", ":all:",
    )
    write(folder / f"requirements-{platform}.lock", out.rstrip("\n").split("\n"))


def lock(folder):
    for platform in PLATFORMS:
        if folder.joinpath("conda.txt").exists():
            conda_lock(folder, platform)
        if folder.joinpath("requirements.txt").exists():
            python_lock(folder, platform)
        files_lock(folder, platform)


def service_digests():
    text = SERVICES.read_text()

    def current(match):
        out = subprocess.run(
            ["docker", "buildx", "imagetools", "inspect", match[1], "--format", "{{println .Manifest.Digest}}"],
            check=True, capture_output=True, text=True,
        ).stdout.split()[0]
        print(f"{match[1]}: {out}")
        return f'tag: "{match[1]}", digest: "{out}"'

    new = re.sub(r'tag: "([^"]+)", digest: "sha256:[0-9a-f]{64}"', current, text)
    SERVICES.write_text(new, newline="\n")


def main(args):
    if args != ["--services"]:
        folders = sorted(p for p in SOFTWARE.glob("*/*") if p.is_dir())
        if args:
            folders = [f for f in folders if f.parent.name in args or f"{f.parent.name}/{f.name}" in args]
            if not folders:
                raise SystemExit(f"no tool named {' '.join(args)}")
        for folder in folders:
            lock(folder)
    if not args or args == ["--services"]:
        service_digests()


if __name__ == "__main__":
    main(sys.argv[1:])
