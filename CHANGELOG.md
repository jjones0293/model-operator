# Changelog

All notable changes to this project are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/). Until 1.0, the `v1alpha1` API may change between minor versions.

## [Unreleased]

## [0.1.0] - unreleased

First release: a `ModelDeployment` resource that serves a Hugging Face model with vLLM on GKE GPU nodes.

### Added

- `ModelDeployment` API (`serving.keelwork.co/v1alpha1`) with validation and defaults in the CRD schema: Hugging Face source with optional revision and token Secret, replicas (including 0), GKE accelerator type and GPU count, vLLM image override, maximum context length and extra arguments.
- Short name `mdep`, category `keelwork`, and printer columns for model, accelerator, desired and ready replicas, and availability.
- Reconciler that creates and updates an owned Deployment and Service: GPU node selector and toleration, `/dev/shm`, a 30-minute startup probe for model loading, no-surge rollouts, and `HF_TOKEN` from a Secret.
- Status with `Available`, `Progressing` and `Degraded` conditions, including `InsufficientGPUCapacity` when pods can't be scheduled onto a GPU, plus `readyReplicas` and the in-cluster `endpoint`.
- Pod cache limited to pods the operator manages.
- Unit tests, envtest tests for the reconciler and the API schema, and a kind-based end-to-end suite.
- CI for lint, tests with coverage, end-to-end tests and govulncheck; Dependabot for Go modules, GitHub Actions and Docker images.
- Documentation: design doc, development guide, decision records and build log.
