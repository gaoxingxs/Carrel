# Icon rendering references

Windows amd64 uses the icons embedded in `carrel_windows_amd64.syso` as its exact rendering reference. Both Windows resource files are reconstructed and checked byte for byte on every platform, including version, manifest, icon sizes, image bytes and relocations.

macOS ARM64 has its own exact PNG references in `darwin-arm64/`. MyGo 0.10.0 vector edge coverage differs from amd64: the observed mean channel difference is 0.04–0.71/255, with individual antialiased edge pixels differing much more. Separate references preserve exact checks without allowing a broad pixel tolerance. These were captured from GitHub Actions run 45790004117 using Go 1.27.3 / MyGo 0.10.0 and visually reviewed against the Windows images.

After an intentional icon change:

Windows resources render the same vectors at a larger size and crop the outer transparent inset, filling the shell's icon slot. `-windows` previews that footprint. The ARM64 references remain the padded artwork; its exact rendering is checked separately from Windows resource structure and full-slot coverage.

- On Windows amd64, run `go run ./tools/icon -syso`.
- On macOS ARM64, run this from the repository root, and review the resulting images:

```sh
for size in 16 20 24 32 40 48 64 96 128 256; do
  go run ./tools/icon -variant fold -size "$size" -out "tools/icon/testdata/darwin-arm64/fold-$size.png"
done
```

A version-only change requires regenerating the Windows resources; it does not change PNG references. Failed rendering checks upload the actual PNGs through the CI diagnostics artifact.

Linux amd64 and arm64 use exact full-footprint PNG references in `linux-amd64/`
and `linux-arm64/`. They were captured from Release run 46576173719 on Ubuntu
22.04 with Go 1.27.3 / MyGo 0.10.0 and visually reviewed. Linux rasterization
differs from Windows even on amd64. After an intentional icon change, generate
each size on its native Linux architecture with `go run ./tools/icon -windows
-variant fold -size SIZE -out tools/icon/testdata/linux-ARCH/fold-SIZE.png`.
The committed Windows resource bytes are still reconstructed and checked on
every platform; these references only select the platform's renderer baseline.

macOS Intel uses `darwin-amd64/` full-footprint references from the same run,
also visually reviewed. Regenerate them with the Linux command above using
`darwin-amd64` as the destination while running on an Intel Mac.
