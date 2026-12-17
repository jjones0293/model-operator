# 0005: Test environments

- **Status:** Accepted
- **Date:** 2026-12-14

## Context

Development happens on an Apple Silicon Mac. The operator's real workload needs NVIDIA GPUs and amd64 images. Most of the controller's logic doesn't need either.

## Decision

- **envtest** for reconcile logic, with Deployment and Pod status patched by hand to simulate outcomes.
- **kind** (on OrbStack) for running the controller against a live API server, garbage-collection checks, and `make test-e2e`.
- **GKE with an L4 spot node pool scaled to zero** for real model loads and load tests, brought up only for those runs.

## Consequences

- Most tests run in seconds with no cloud cost.
- GPU-dependent behavior (startup timing, real scheduling failures) is verified less often and must be covered by the v0.5 end-to-end suite.
- Images for GKE must be built multi-arch (`make docker-buildx`).

## Alternatives considered

- **minikube:** works, but kubebuilder's tooling and documentation assume kind.
- **A homelab cluster:** no GPU suitable for vLLM, and an extra machine to keep running.
- **Always-on GPU nodes:** simplest, but cost scales with idle time rather than use.
