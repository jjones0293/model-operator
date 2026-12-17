# 0008: Go version policy

- **Status:** Accepted
- **Date:** 2026-12-17

## Context

CI installs Go from `go.mod` (`actions/setup-go` with `go-version-file: go.mod`), so the `go` line decides which standard library CI builds and scans. Local machines often run a newer Go: development happens on Go 1.27 from Homebrew.

That gap caused two failures in one week:

- golangci-lint, pinned in the Makefile, couldn't read Go 1.27's compiled packages, so `make lint` failed locally but passed in CI.
- govulncheck passed locally on Go 1.27.5 but failed in CI on Go 1.26.7, with 18 standard-library vulnerabilities fixed in later 1.26 patch releases. Every scan since the workflow was added had failed for this reason.

Dependabot updates modules and actions, but not Go itself.

## Decision

- `go.mod`'s `go` line names a specific, current **patch release of Go 1.26** (currently `1.26.12`). It is the version CI builds, tests and scans with.
- When govulncheck reports a standard-library vulnerability, raise the `go` line to the `Fixed in` version in the same change that fixes CI.
- Local development may use a newer Go. Before concluding that something passes, reproduce CI with `GOTOOLCHAIN=go<version in go.mod>`.
- Moving to the next minor release (Go 1.27) is a separate, deliberate change, made once the pinned tools support it.

## Consequences

- CI is reproducible and always scans a patched standard library.
- Each Go security release needs a one-line manual change; the weekly govulncheck run is the reminder.
- Raising the `go` line raises the minimum Go for anyone building the module, which is acceptable for an application.

## Alternatives considered

- **`toolchain` directive instead of raising `go`:** keeps the minimum version lower, but this is an application, not a library, so a lower minimum buys nothing, and raising `go` is unambiguous for every tool that reads `go.mod`.
- **Track the latest Go in CI (`go-version: stable`):** always patched, but CI and `go.mod` drift apart, and a new minor release can break the build without any change in the repository.
- **Move to Go 1.27 now:** matches the development machine, but should be its own change after confirming the Makefile-pinned tools support it.
