# Third-party notices

## Playwright seccomp profile

`seccomp.json` in this directory and `internal/browser/seccomp.json` are based
on the Playwright Docker seccomp profile:

- Project: Playwright
- Source: https://github.com/microsoft/playwright/blob/main/utils/docker/seccomp_profile.json
- Revision used: `ae935a43d9e376e4759548f6b3c6905c7b282333`
- License: Apache License 2.0

The profile is used to run the browser engines under the browser container.
Skixx keeps `SYS_CHROOT` in its container capabilities and allows `clone3`
next to `clone` so glibc, Rust, and V8 thread creation work on current Linux
kernels.

## Moli

The Moli container image downloads the Moli release binary:

- Project: Moli
- Source: https://github.com/lexmount/moli
- Release pinned: `v1.1.35`
- Archive: `moli-x86_64-unknown-linux-gnu.tar.gz`
- Archive SHA-256: `e159031746519639418e8f608d7fd5eb87000832e8298bdd3ba1896f106b7df0`
- License: MIT OR Apache License 2.0

The image keeps the Moli license files under `/usr/share/doc/moli/`.

## Obscura

The Obscura container image downloads the Obscura stealth release binary with
render support:

- Project: Obscura
- Source: https://github.com/h4ckf0r0day/obscura
- Release pinned: `v0.2.9`
- Archive: `obscura-x86_64-linux-stealth.tar.gz`
- Archive SHA-256: `4404ed0ca6f96152a1f57aae2dc3dd41e138da16ac5182d03cdec97a2de28d2f`
- License: Apache License 2.0

## Chromium

The Chrome compatibility image installs the Debian Chromium package and its
runtime libraries. Chromium is distributed under the BSD 3-Clause License and
includes third-party components documented by the Debian package.
