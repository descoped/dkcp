---
title: "Packaging"
description: "Build, test and signing of the dkcp archives and packages."
order: 70
---

# Packaging

[GoReleaser](https://goreleaser.com) builds all archives and packages of `dkcp` from
[`.goreleaser.yaml`](../.goreleaser.yaml) in one run. `dkcp` is pure Go: one machine cross-compiles for every platform,
and the binary has no system library dependencies.

**There is no release yet.** The configuration cannot upload files: the release is disabled, the Homebrew cask is only
written to `dist/`, and no other publisher is configured. `TestNothingCanBeUploaded` enforces this.

## Artifacts

| Level | Platforms | Tests |
|---|---|---|
| 1 | macOS arm64 and amd64, Linux amd64 and arm64, Windows amd64 and arm64 | built for each pull request; to be installed and run in CI for each release |
| 2 | Linux armv7, 386, riscv64, ppc64le, s390x and loong64; FreeBSD amd64 and arm64 | built, not tested |

OpenBSD, NetBSD and 32-bit Windows compile, but no artifacts are built for them.

| File | Target |
|---|---|
| `.tar.gz` | macOS, FreeBSD and all Linux distributions |
| `.zip` | Windows |
| `.deb` | Debian, Ubuntu and derivatives |
| `.rpm` | Fedora, RHEL, Rocky, Alma, Amazon Linux, openSUSE |
| `.apk` | Alpine |
| `.pkg.tar.zst` | Arch Linux on amd64, arm64, armv7 and 386 |
| `homebrew/Casks/dkcp.rb` | Homebrew cask for macOS and Linux, intended for `descoped/homebrew-tap` |
| `SHA256SUMS` | SHA-256 checksums of all archives and packages |

Every archive and package contains the binary, `LICENSE` and `THIRD_PARTY_NOTICES.txt`. Archives also contain
`CHANGELOG.md`. Linux packages install `/usr/bin/dkcp`, and the two text files in `/usr/share/doc/dkcp/`.

## Build and test

```sh
just package        # build all archives and packages of the current commit in dist/
just package-check  # install the packages and run the smoke test; requires Docker
just smoke          # run the smoke test on a build of the working tree
```

`just package` builds a snapshot. The version is the next patch version with the commit hash, for example
`0.0.1-dev.ga46fe2ca41`. The GoReleaser version is pinned in the `justfile`.

`just package-check` verifies each file against `SHA256SUMS`, then:

- installs the Linux packages in containers without network access: Ubuntu 24.04, Debian 11, Fedora 45, Alpine 3.25 and
  Arch Linux
- unpacks the archive for the host system
- runs [`packaging/smoke.sh`](../packaging/smoke.sh) on each: `version`, `init --write`, `validate`, `query` and one
  request to the MCP server over stdio

`just package-check-part <part>` runs one part: `ubuntu`, `debian`, `fedora`, `alpine`, `arch` or `archive`.

On Apple silicon, `just package-check` tests the arm64 Linux packages, except for Arch Linux, whose image is available
for amd64 only.

For each pull request, the CI jobs `package-build` and `package-install` run the same steps. They test the Linux
packages on amd64 and the archives on Windows amd64 and macOS arm64. The other level 1 platforms (macOS amd64,
Linux arm64 and Windows arm64) are built but not tested.

## Reproducible builds

Two builds of the same commit with the same Go version produce the same `SHA256SUMS`. All timestamps in the files are
the commit date. The files contain no path, user name or host name of the build machine.

Builds on macOS and Linux differ only in the two macOS archives, because signing requires macOS.

`dkcp version` prints the version, the commit, whether the working tree was modified, and the Go version.
`dkcp version --json` prints JSON.

## macOS code signing

[`packaging/sign-macos.sh`](../packaging/sign-macos.sh) signs each macOS binary before the archives are created, with
the hardened runtime and the identifier `io.descoped.dkcp`. `DKCP_SIGN_IDENTITY` selects the certificate.

| `DKCP_SIGN_IDENTITY` | On macOS | On a system without `codesign` |
|---|---|---|
| not set | ad hoc signature, without a signer identity | prints a message and leaves the binary unchanged |
| certificate name | signature with the certificate and an Apple timestamp | fails |

The Go linker adds an ad hoc signature to arm64 binaries, because macOS does not run unsigned arm64 binaries. CI builds
on Linux. The macOS job then signs the unpacked binary ad hoc and runs the smoke test again, which tests the script and
the hardened runtime.

## Third-party notices

`packaging/THIRD_PARTY_NOTICES.txt` contains the licence texts of all third-party software in the binary: the Go
standard library and every linked module. `just generate` writes the file, and a test in `just check` fails if it is out
of date. Run `just generate` on the branch of every pull request that updates a dependency, including those from
Renovate.

The generator, `cmd/dkcp/internal/notices`, runs `go list -deps` for each platform in `.goreleaser.yaml`, because the
linked modules differ between platforms. It collects every licence file from the directories of the linked packages up
to the module root. A module without a licence file is an error.

## Not yet available

- **Package signatures.** No package is signed.
  - RPM 6 (Fedora) rejects unsigned packages with `rpm`. `dnf` installs a local unsigned package with a warning; the
    package check uses `dnf`.
  - `apk` requires `--allow-untrusted`.
  - Planned next: Developer ID signatures and Apple notarisation for the macOS files. Planned before the first public
    release: a GPG signature for the `.rpm`.
- **Releases.** There is no release workflow, tag or download. The release workflow must enable the release in
  `.goreleaser.yaml` and update `TestNothingCanBeUploaded`.
- **Distribution channels.** The cask is not in the tap. Scoop, winget, the AUR, apt and dnf repositories and a
  container image are not configured.
