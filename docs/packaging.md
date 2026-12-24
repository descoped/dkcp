# Packaging

One [GoReleaser](https://goreleaser.com) run builds every archive and package of `dkcp` from
[`.goreleaser.yaml`](../.goreleaser.yaml). `dkcp` is pure Go, so one machine builds for every platform, and the
program needs no system library.

**Nothing is released yet.** The configuration builds files and cannot upload any: the release is disabled, the
Homebrew cask is only written to `dist/`, and no other channel is configured. A test holds it to that.

## What is built

| Level | Platforms | Promise |
|---|---|---|
| 1 | macOS arm64 and amd64, Linux amd64 and arm64, Windows amd64 and arm64 | built for each pull request; will be installed and run in CI for each release |
| 2 | Linux armv7, 386, riscv64, ppc64le, s390x and loong64; FreeBSD amd64 and arm64 | built, not tested |

OpenBSD, NetBSD and 32-bit Windows compile too, but no files are made for them.

| File | For |
|---|---|
| `.tar.gz` | macOS, FreeBSD, and every Linux distribution |
| `.zip` | Windows |
| `.deb` | Debian, Ubuntu and distributions based on them |
| `.rpm` | Fedora, RHEL, Rocky, Alma, Amazon Linux, openSUSE |
| `.apk` | Alpine |
| `.pkg.tar.zst` | Arch Linux, for amd64, arm64, armv7 and 386 |
| `homebrew/Casks/dkcp.rb` | the Homebrew cask for macOS and Linux, meant for `descoped/homebrew-tap` |
| `SHA256SUMS` | the SHA-256 checksum of every archive and package |

Every archive and package holds the program and `THIRD_PARTY_NOTICES.txt`; an archive also holds `CHANGELOG.md`. A
Linux package installs `/usr/bin/dkcp` and `/usr/share/doc/dkcp/THIRD_PARTY_NOTICES.txt`.

## Building and checking

```sh
just package        # every archive and package of the current commit, in dist/
just package-check  # install them and run the program; needs Docker
just smoke          # the same run of the program, on a build of the working tree
```

`just package` makes a snapshot. Its version is the next patch version with the commit, such as
`0.0.1-dev.ga46fe2ca41`. The version of GoReleaser is pinned in the `justfile`, as for the other tools.

`just package-check` installs the packages in containers without a network (Ubuntu 24.04, Debian 11, Fedora 45, Alpine
3.25 and Arch Linux) and unpacks the archive for the system it runs on. Each file is first compared with `SHA256SUMS`.
Then [`packaging/smoke.sh`](../packaging/smoke.sh) runs `version`, `init --write`, `validate`, `query` and one request
to the MCP server over standard input and output. `just package-check-part <part>` runs one of them.

CI does the same for each pull request, in the jobs `package-build` and `package-install`: the Linux packages for
amd64, and the archives on Windows amd64 and macOS arm64. The other three files of level 1 (macOS amd64, Linux arm64
and Windows arm64) are built but not run there. On a Mac with Apple silicon, `just package-check` runs the Linux
packages for arm64, except on Arch Linux, whose image exists for amd64 only.

### Reproducible files

Two builds of one commit give the same `SHA256SUMS`, when the version of Go is the same and both run on macOS or both
on Linux. Every date in the files is the date of the commit, and no path, user name or host name of the machine is in
them. The macOS files differ between a build on macOS and one on Linux, because only macOS can sign them.

`dkcp version` names the commit, whether the working tree had other changes, and the version of Go. With `--json` a
program can read them.

## The macOS signature

[`packaging/sign-macos.sh`](../packaging/sign-macos.sh) signs each macOS program before the archives are made, with
the hardened runtime and the identifier `io.descoped.dkcp`.

| `DKCP_SIGN_IDENTITY` | On macOS | On a system without `codesign` |
|---|---|---|
| not set | an ad hoc signature, which names nobody | a message, and the file stays as the Go linker made it |
| the name of a certificate | a signature with that certificate and a timestamp from Apple | an error |

The Go linker gives an arm64 program an ad hoc signature itself, because macOS runs no arm64 program without one. CI
builds on Linux; the macOS job then signs the unpacked program ad hoc and runs it again, which tests the script and
the hardened runtime.

## Third-party notices

`packaging/THIRD_PARTY_NOTICES.txt` holds the licence texts of everything in the program that is the work of others:
the Go standard library and every module that is linked in. `just generate` writes it, and a test in `just check`
fails when it is out of date. A pull request that updates a dependency, also one from Renovate, needs that command run
on its branch.

The generator, `cmd/dkcp/internal/notices`, asks `go list -deps` for each platform in `.goreleaser.yaml`, because the
modules differ between platforms, and takes every licence file from the directories of the linked packages up to the
root of their module. A module without a licence file is an error.

## Not there yet

- **Licence field.** The packages and the cask have none, because no licence is chosen for `dkcp`.
- **Signing.** No package has a signature. RPM 6 (Fedora) refuses an unsigned package with plain `rpm`; `dnf` installs
  a local one with a warning, and that is what the check uses. `apk` needs `--allow-untrusted`. The next step signs
  the macOS files with a Developer ID and has Apple notarise them; the `.rpm` gets a GPG signature before the first
  public release.
- **Releases.** There is no release workflow, no tag and no download. The release workflow has to turn on the release
  in `.goreleaser.yaml` and change the test `TestNothingCanBeUploaded` with it.
- **Channels.** The cask is not in the tap. Scoop, winget, the AUR, apt and dnf repositories and a container image are
  not configured.
