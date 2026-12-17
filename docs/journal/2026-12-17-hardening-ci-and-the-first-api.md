# Hardening CI and defining the API

*Build log #2, December 16–17, 2026*

The first entry ended with a scaffold and a plan. This stretch turned it into a repository that holds up to review: a working toolchain, CI that checks what matters, and the v1alpha1 API. Most of the time went into failures, and each one taught something worth keeping.

## Does this project follow good engineering practice?

I asked for an audit against Google-style practice. The foundations were there: a design doc and decision records before code, linters enforcing style, CI on every push with actions pinned to commit SHAs, pinned tool versions, and a distroless image. The gaps were in process and maintenance:

- no `LICENSE` file, despite the README claiming Apache 2.0;
- no review flow: one commit straight to `main`;
- no automated dependency updates or vulnerability scanning;
- no visible test coverage;
- no `SECURITY.md` or `CONTRIBUTING.md`.

I added the boilerplate in one pass: the license, Dependabot for Go modules, actions and Docker images, a govulncheck workflow that also runs weekly, a coverage summary on every test run, and the two policy files. Branch protection is a GitHub setting rather than a file, so it's on me.

## Why did lint fail on code I hadn't written?

`make lint` failed with `could not import fmt` and `export data version 5 is greater than maximum supported version 4`. The code was fine. golangci-lint v2.13.1, pinned in the Makefile, couldn't read the compiled packages of my Homebrew Go 1.27.5. Raising it to v2.16.0 in both the Makefile and `.custom-gcl.yml` fixed it. One extra step: the Makefile won't rebuild while the old binary exists, so it has to be deleted first.

## Why did the e2e suite fail before running a test?

Building the manager image timed out fetching `golang:1.26` metadata from Docker Hub, while the distroless image from `gcr.io` loaded in a second. It was a network problem, not a code problem. The Makefile already lets the base image be overridden, and Google's Docker Hub mirror (`mirror.gcr.io`) is the fallback. A side effect: the suite only deletes its kind cluster when the tests pass, so a failure leaves the cluster behind and kubectl pointed at it.

## What did the first vulnerability scan find?

Nine reachable vulnerabilities, all in dependencies pulled in through controller-runtime and the Kubernetes client libraries: `golang.org/x/net`, gRPC, and OpenTelemetry. Fixing them meant bumping each module to its `Fixed in` version by name. `go get -u ./...` would also have moved `k8s.io/*` past what controller-runtime supports. A second scan found newer advisories for the same modules, and OpenTelemetry had to move as a set because it releases in lockstep.

## Should I merge the Dependabot PRs?

Two of three, yes. The third had been "updated" through GitHub's **Update branch** button, and the `go.mod` conflict was resolved the wrong way. Merging it would have downgraded controller-runtime and the Kubernetes libraries that the first Dependabot PR had just upgraded, leaving a mismatched set. Commenting `@dependabot recreate` rebuilt it cleanly from `main`. The lesson: let Dependabot rebase its own PRs.

## Why did the vulnerability scan keep failing after that?

Because CI wasn't scanning the Go I was running. CI installs the exact version in `go.mod`, which was 1.26.7. My Mac runs 1.27.5. The CI log showed 18 vulnerabilities, every one in the standard library, every one fixed in a later 1.26 patch release. It turned out every scan since the workflow was added had failed for this reason; I'd only been checking locally. Raising the `go` line to 1.26.12 fixed it. I wrote that down as a policy, since Dependabot doesn't update Go itself ([ADR 0008](../decisions/0008-go-version-policy.md)).

## The API types

The v1alpha1 API landed with validation and defaults in the CRD: an enum of GKE accelerator types, GPU counts from 1 to 8, a pattern for Hugging Face IDs, and length limits on everything users type. Two details stand out:

- **`replicas` is a pointer and `count` isn't.** Zero replicas is valid (scaled down). With a plain `int32` and `omitempty`, a Go client would drop the 0 and the API server would default it back to 1, silently breaking scale-to-zero. A GPU count of 0 is never valid, so a plain `int32` is fine there.
- **Doc comments are user documentation.** controller-gen copies field comments into the CRD, so they show up in `kubectl explain`. An implementation note about the pointer leaked there in the first draft and moved to a trailing comment in review. Review also caught that a Secret reference with an empty name passed validation; a CEL rule now rejects it at admission.

## Changing the rules

To get to a shippable v0.1 sooner, I changed the agent policy: coding agents may now write any code, including the API and reconciler, behind the same gates of small branches, `make lint test`, and my review of every diff ([ADR 0007](../decisions/0007-agents-write-all-code.md)). The API types were the first core code written that way.

## Next

The Deployment and Service builders, the reconcile loop, the status conditions, and envtest coverage for all of it, including the schema rules above.
