import importlib.util
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("release_assets", Path(__file__).with_name("release-assets.py"))
assets = importlib.util.module_from_spec(spec)
spec.loader.exec_module(assets)


class ReleaseAssetsTest(unittest.TestCase):
    def incoming(self, root, version="0.3.0"):
        for platform in assets.PLATFORMS:
            directory = root / f"release-assets-{platform}"
            directory.mkdir(parents=True)
            names = assets.asset_names(platform, version)
            for name in names:
                (directory / name).write_bytes(f"{platform} {name}".encode())
            assets.write_checksums(directory, names)

    def test_collects_all_platforms_and_prereleases(self):
        for version in ("0.3.0", "0.3.0-rc.1"):
            with self.subTest(version=version), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                self.incoming(root / "in", version)
                assets.collect(version, root / "in", root / "out")
                sums = (root / "out/SHA256SUMS.txt").read_bytes()
                self.assertNotIn(b"\r", sums)
                self.assertEqual(len(sums.splitlines()), 15)
                self.assertEqual(len(list((root / "out").iterdir())), 16)
                for line in sums.decode().splitlines():
                    digest, name = line.split("  ")
                    self.assertEqual(digest, assets.file_digest(root / "out" / name))
                if "rc" in version:
                    self.assertTrue((root / "out/carrel_0.3.0~rc.1_arm64.deb").exists())
                    self.assertTrue((root / "out/carrel-0.3.0~rc.1-1.aarch64.rpm").exists())
                    self.assertTrue((root / "out/carrel-relay-0.3.0-rc.1-linux-amd64.tar.gz").exists())
                    self.assertTrue((root / "out/carrel-relay-0.3.0-rc.1-windows-amd64.exe").exists())

    def test_refuses_missing_corrupt_extra_and_unsafe_assets(self):
        for mutation in ("missing_platform", "missing_asset", "corrupt", "extra", "duplicate", "traversal"):
            with self.subTest(mutation=mutation), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                self.incoming(root / "in")
                directory = root / "in/release-assets-linux-arm64"
                manifest = directory / "SHA256SUMS.txt"
                package = directory / assets.asset_names("linux-arm64", "0.3.0")[0]
                if mutation == "missing_platform": directory.rename(root / "missing")
                elif mutation == "missing_asset": package.unlink()
                elif mutation == "corrupt": package.write_bytes(b"bad")
                elif mutation == "extra": (directory / "unrelated.txt").write_text("extra")
                elif mutation == "duplicate": manifest.write_bytes(manifest.read_bytes() * 2)
                elif mutation == "traversal": manifest.write_text("0" * 64 + "  ../escape\n")
                with self.assertRaises(ValueError):
                    assets.collect("0.3.0", root / "in", root / "out")
                self.assertFalse((root / "out").exists())

    def test_stages_macos_package_without_recompressing_or_overwriting(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            build = root / "build"
            build.mkdir()
            names = assets.asset_names("darwin-arm64", "0.3.0")
            for name in names:
                (build / name).write_bytes(f"fixture {name}".encode())
            with patch.object(assets, "Path", side_effect=lambda value: root / value), patch.dict(assets.os.environ, {"GITHUB_STEP_SUMMARY": ""}):
                assets.stage("darwin-arm64", "0.3.0", build, root / "out")
                for name in names:
                    self.assertEqual((build / name).read_bytes(), (root / "out" / name).read_bytes())
                with self.assertRaises(FileExistsError):
                    assets.stage("darwin-arm64", "0.3.0", build, root / "out")

    def test_linux_archive_requires_runtime_and_executable_mode(self):
        for arch in ("amd64", "arm64"):
            for defect in ("none", "mode", "arch", "missing"):
                with self.subTest(arch=arch, defect=defect), tempfile.TemporaryDirectory() as temp:
                    root = Path(temp)
                    machine = 62 if arch == "amd64" else 183
                    if defect == "arch": machine = 0
                    header = b"\x7fELF\x02\x01" + b"\0" * 12 + machine.to_bytes(2, "little")
                    for name in ("carrel", "libghostty-vt.so", "carrel.desktop", "third-party/ghostty-LICENSE"):
                        path = root / name
                        path.parent.mkdir(exist_ok=True)
                        path.write_bytes(header)
                    archive = root / "app.tar.gz"
                    with tarfile.open(archive, "w:gz") as output:
                        for name in ("carrel", "libghostty-vt.so", "carrel.desktop", "third-party/ghostty-LICENSE"):
                            if defect == "missing" and name == "libghostty-vt.so": continue
                            entry = output.gettarinfo(str(root / name), arcname=name)
                            entry.mode = 0o755 if name == "carrel" and defect != "mode" else 0o644
                            with (root / name).open("rb") as stream:
                                output.addfile(entry, stream)
                    if defect == "none":
                        assets.verify_linux_archive(archive, root, arch)
                    else:
                        with self.assertRaises(ValueError):
                            assets.verify_linux_archive(archive, root, arch)


if __name__ == "__main__":
    unittest.main()
