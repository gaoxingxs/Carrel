"""Stage native packages and combine verified artifacts from every release target."""

import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import tarfile

PLATFORMS = ("windows-amd64", "linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64")


def asset_names(platform, version):
    if not re.fullmatch(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.[1-9][0-9]*)?", version):
        raise ValueError("Invalid release version")
    if platform not in PLATFORMS:
        raise ValueError("Unknown release platform")
    arch = platform.split("-")[1]
    if platform == "windows-amd64":
        return [
            f"carrel-setup-{version}-amd64.exe",
            f"Carrel-{version}-windows-amd64.zip",
            f"carrel-relay-{version}-windows-amd64.exe",
        ]
    if platform.startswith("darwin-"):
        return [
            f"carrel-{version}-{arch}.dmg",
            f"carrel-relay-{version}-{platform}.tar.gz",
        ]
    package_version = version.replace("-", "~", 1)
    rpm_arch = "x86_64" if arch == "amd64" else "aarch64"
    return [
        f"carrel-{version}-linux-{arch}.tar.gz",
        f"carrel_{package_version}_{arch}.deb",
        f"carrel-{package_version}-1.{rpm_arch}.rpm",
        f"carrel-relay-{version}-{platform}.tar.gz",
    ]


def digest(stream):
    result = hashlib.sha256()
    for block in iter(lambda: stream.read(1024 * 1024), b""):
        result.update(block)
    return result.hexdigest()


def file_digest(path):
    with path.open("rb") as stream:
        return digest(stream)


def write_checksums(directory, names):
    text = "".join(f"{file_digest(directory / name)}  {name}\n" for name in sorted(names))
    (directory / "SHA256SUMS.txt").write_bytes(text.encode("utf-8"))


def verify_linux_archive(path, build, arch):
    required = {"carrel", "libghostty-vt.so", "carrel.desktop", "third-party/ghostty-LICENSE"}
    seen = set()
    with tarfile.open(path, "r:gz") as archive:
        for entry in archive:
            relative = PurePosixPath(entry.name)
            if relative.is_absolute() or ".." in relative.parts or "\\" in entry.name:
                raise ValueError(f"Unsafe archive path: {entry.name}")
            if entry.name in seen:
                raise ValueError(f"Duplicate archive path: {entry.name}")
            seen.add(entry.name)
            if entry.isdir():
                continue
            # The current release resources are regular files, with no links.
            if not entry.isfile():
                raise ValueError(f"Unsupported archive entry: {entry.name}")
            if entry.name == "carrel" and not entry.mode & 0o111:
                raise ValueError("Linux archive lost executable permission; build on Linux")
            with archive.extractfile(entry) as stream:
                actual = digest(stream)
            if actual != file_digest(build / entry.name):
                raise ValueError(f"Archive content mismatch: {entry.name}")
    if not required <= seen:
        raise ValueError(f"Linux archive missing runtime files: {required - seen}")
    for name in ("carrel", "libghostty-vt.so"):
        with (build / name).open("rb") as stream:
            header = stream.read(20)
        machine = 62 if arch == "amd64" else 183
        if header[:6] != b"\x7fELF\x02\x01" or int.from_bytes(header[18:20], "little") != machine:
            raise ValueError(f"Wrong ELF architecture: {name}")


def stage(platform, version, build, output):
    names = asset_names(platform, version)
    if platform == "windows-amd64":
        raise ValueError("Use package-release.ps1 for Windows")
    for name in names:
        path = build / name
        if not path.is_file() or path.is_symlink() or path.stat().st_size == 0:
            raise ValueError(f"Missing or empty release asset: {path}")
    if platform.startswith("linux-"):
        verify_linux_archive(build / names[0], build, platform.split("-")[1])
    output.mkdir(parents=True, exist_ok=False)
    for name in names:
        shutil.copyfile(build / name, output / name)
    write_checksums(output, names)
    metrics = [{"name": name, "bytes": (output / name).stat().st_size} for name in names]
    report = Path("artifacts/release")
    report.mkdir(parents=True, exist_ok=True)
    (report / "sizes.json").write_text(json.dumps(metrics, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(metrics, indent=2))
    if os.environ.get("GITHUB_STEP_SUMMARY"):
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as summary:
            summary.write(f"### Release sizes: {platform}\n\n| File | Bytes |\n| --- | ---: |\n")
            for metric in metrics:
                summary.write(f"| {metric['name']} | {metric['bytes']} |\n")


def collect(version, incoming, output):
    # Download without merge-multiple: each platform keeps its own manifest.
    sources = []
    for platform in PLATFORMS:
        names = set(asset_names(platform, version))
        directory = incoming / f"release-assets-{platform}"
        if not directory.is_dir() or directory.is_symlink():
            raise ValueError(f"Missing platform artifact: {platform}")
        if {path.name for path in directory.iterdir()} != names | {"SHA256SUMS.txt"}:
            raise ValueError(f"Unexpected or missing assets for {platform}")
        checksums = {}
        for line in (directory / "SHA256SUMS.txt").read_text(encoding="utf-8").splitlines():
            match = re.fullmatch(r"([0-9a-f]{64})  ([^/\\]+)", line)
            if not match or match[2] not in names or match[2] in checksums:
                raise ValueError(f"Invalid checksum manifest for {platform}")
            checksums[match[2]] = match[1]
        if checksums.keys() != names:
            raise ValueError(f"Incomplete checksum manifest for {platform}")
        for name in sorted(names):
            path = directory / name
            if not path.is_file() or path.is_symlink() or path.stat().st_size == 0 or file_digest(path) != checksums[name]:
                raise ValueError(f"Asset checksum mismatch: {path}")
            sources.append(path)
    if len({path.name for path in sources}) != len(sources):
        raise ValueError("Release asset names collide across platforms")
    output.mkdir(parents=True, exist_ok=False)
    for path in sources:
        shutil.copyfile(path, output / path.name)
    write_checksums(output, [path.name for path in sources])
    print(f"Verified {len(sources)} packages from {len(PLATFORMS)} targets")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("stage", "collect"))
    parser.add_argument("--version", required=True)
    parser.add_argument("--platform", choices=PLATFORMS)
    parser.add_argument("--build-dir", type=Path)
    parser.add_argument("--incoming", type=Path, default=Path("incoming"))
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    if args.command == "stage":
        if not args.platform:
            parser.error("stage requires --platform")
        stage(args.platform, args.version, args.build_dir or Path("dist") / args.platform,
              args.output or Path("dist/release"))
    else:
        collect(args.version, args.incoming, args.output or Path("release"))


if __name__ == "__main__":
    main()
