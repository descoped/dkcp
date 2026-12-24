---
title: "Packaging"
description: "Build, test and signing of the dkcp archives and packages."
order: 70
---

# Packaging

[GoReleaser](https://goreleaser.com) builds all archives and packages of `dkcp` from
[`.goreleaser.yaml`](../.goreleaser.yaml) in one run. `dkcp` is pure Go: one machine cross-compiles for every platform,
and the binary has no system library dependencies.

GoReleaser cannot upload files: its release is disabled and the Homebrew cask is only
written to `dist/`. `TestNothingCanBeUploaded` enforces this. The [release workflow](#release-workflow) creates the
GitHub release.

## Artifacts

| File | Platform |
|---|---|
| `dkcp_<version>_darwin_arm64.tar.gz` | macOS on Apple silicon |
| `dkcp_<version>_linux_<arch>.tar.gz` | all Linux distributions, amd64 and arm64 |
| `dkcp_<version>_linux_<arch>.deb` | Debian, Ubuntu and derivatives, amd64 and arm64 |
| `dkcp_<version>_linux_<arch>.apk` | Alpine, amd64 and arm64 |
| `homebrew/Casks/dkcp.rb` | Homebrew cask for macOS and Linux; not uploaded, the tap updates its own copy |
| `SHA256SUMS` | SHA-256 checksums of all archives and packages |

Every archive and package contains the binary, `LICENSE` and `THIRD_PARTY_NOTICES.txt`. Archives also contain
`CHANGELOG.md`. Linux packages install `/usr/bin/dkcp`, and the two text files in `/usr/share/doc/dkcp/`.

`dkcp` also compiles for Windows, macOS on Intel, FreeBSD and other processors. No artifacts are built for them. The
test suite runs on Linux and Windows for each pull request.

## Build and test

```sh
just package        # build all archives and packages of the current commit in dist/
just package-check  # install the packages and run the smoke test; requires Docker
just smoke          # run the smoke test on a build of the working tree
```

`just package` builds a snapshot. The version is the next patch version with the commit hash, for example
`0.0.1-dev.ga46fe2ca41`. The GoReleaser version is pinned in the `justfile`.

`just package-check` verifies each file against `SHA256SUMS`, then:

- installs the Linux packages in containers without network access: Ubuntu 24.04, Debian 11 and Alpine 3.25
- unpacks the archive for the host system
- runs [`packaging/smoke.sh`](../packaging/smoke.sh) on each: `version`, `init --write`, `validate`, `query` and one
  request to the MCP server over stdio

`just package-check-part <part>` runs one part: `ubuntu`, `debian`, `alpine` or `archive`. The packages are tested on
the processor architecture of the host.

For each pull request, the CI jobs `package-build` and `package-install` run the same steps. They test the Linux
packages on amd64 and the archive on macOS 26. The release workflow also tests Linux on arm64.

## Release workflow

Before the tag, a pull request changes the heading `## [Unreleased]` in `CHANGELOG.md` to `## [<version>] - <date>`.

[`release.yml`](../.github/workflows/release.yml) runs when a tag `v<version>` is pushed:

1. `check`: the tag is a semantic version on `main`, CI succeeded for the commit, and `CHANGELOG.md` has a section for
   the version.
2. `build`: builds all files on macOS 26, signs the macOS binary with the Developer ID certificate and submits it to
   Apple for notarisation.
3. `install`: installs and runs every file on macOS 26 and on Linux amd64 and arm64. On macOS, it verifies the Developer
   ID signature and the notarisation.
4. `draft`: creates a build provenance attestation for each file and a **draft** GitHub release, with the changelog
   section as release notes.

The files are not public until a person publishes the draft. Publishing starts the workflow again:

5. `cask`: waits until the cask in [`descoped/homebrew-tap`](https://github.com/descoped/homebrew-tap) has the version
   and the checksums of the release. The workflow `update-dkcp` in the tap looks for a new release every 15 minutes,
   verifies the attestations and updates the cask. The two repositories share no credential.
6. `homebrew`: installs the cask and runs the smoke test on macOS 26 and on Linux amd64 and arm64.

The tap is a required part of every release: `check` rejects a tag while the cask is not at the latest release. A
prerelease is not added to the tap. If the cask is behind, start the workflow `update-dkcp` in the tap or fix it there
first, then run the failed jobs of the release again.

After a release, update the version, and in `ci.md` the checksum, in the documentation.

Started manually, the workflow is a dry run: it builds a snapshot, tests it and creates no release. It signs ad hoc by
default. With the option `notarise`, available on `main` only, it uses the Developer ID certificate and Apple's notary
service. With the option `homebrew`, it only runs `cask` and `homebrew` for the latest release.

## Reproducible builds

Two builds of the same commit with the same Go version produce the same `SHA256SUMS`. All timestamps in the files are
the commit date. The files contain no path, user name or host name of the build machine.

Builds on macOS and Linux differ only in the macOS archive and its checksum, because signing requires macOS. A Developer
ID signature contains a timestamp, so the macOS archive of a release cannot be reproduced byte for byte.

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

### Notarisation

[`packaging/notarize-macos.sh`](../packaging/notarize-macos.sh) submits the signed binary to Apple with `notarytool`,
waits for the result and verifies it. The archive does not change: Apple stores the ticket for the code signature. A
ticket cannot be stapled to a plain executable, so Gatekeeper requests it from Apple when the program first runs.

## Third-party notices

`packaging/THIRD_PARTY_NOTICES.txt` contains the licence texts of all third-party software in the binary: the Go
standard library and every linked module. `just generate` writes the file, and a test in `just check` fails if it is out
of date. Run `just generate` on the branch of every pull request that updates a dependency, including those from
Renovate.

The generator, `cmd/dkcp/internal/notices`, runs `go list -deps` for each platform in `.goreleaser.yaml`, because the
linked modules differ between platforms. It collects every licence file from the directories of the linked packages up
to the module root. A module without a licence file is an error.

## Not yet available

- **Signatures of the Linux packages.** `apk` requires `--allow-untrusted`.
- **Package repositories.** There is no apt or apk repository.
