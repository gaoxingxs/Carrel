# Icon rendering references

Windows amd64 uses the icons embedded in `carrel_windows_amd64.syso` as its exact rendering reference. Both Windows resource files are reconstructed and checked byte for byte on every platform, including version, manifest, icon sizes, image bytes and relocations.

macOS ARM64 has its own exact PNG references in `darwin-arm64/`. MyGo 0.10.0 vector edge coverage differs from amd64: the observed mean channel difference is 0.04–0.71/255, with individual antialiased edge pixels differing much more. Separate references preserve exact checks without allowing a broad pixel tolerance. These were captured from GitHub Actions run 45790004117 using Go 1.27.3 / MyGo 0.10.0 and visually reviewed against the Windows images.

After an intentional icon change:

- On Windows amd64, run `go run ./tools/icon -syso`.
- On macOS ARM64, run this from the repository root, and review the resulting images:

```sh
for size in 16 20 24 32 40 48 64 96 128 256; do
  go run ./tools/icon -variant fold -size "$size" -out "tools/icon/testdata/darwin-arm64/fold-$size.png"
done
```

A version-only change requires regenerating the Windows resources; it does not change PNG references. Failed rendering checks upload the actual PNGs through the CI diagnostics artifact.
