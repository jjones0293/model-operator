# 0001: Build a minimal operator despite mature prior art

- **Status:** Accepted
- **Date:** 2026-12-14

## Context

The project's purpose is to build and demonstrate Kubernetes controller engineering (API design, reconciliation, status, testing) in the ML-serving domain. A survey before starting found that serving models on Kubernetes through a CRD is well covered:

- **KubeAI:** a `Model` CRD that manages vLLM pods directly, with an OpenAI-compatible proxy, prefix-aware load balancing and built-in autoscaling. Closest in shape to this project.
- **vLLM production-stack:** an operator with `VLLMRuntime`, `VLLMRouter`, `CacheServer` and `LoraAdapter` CRDs.
- **KAITO:** `Workspace` and `InferenceSet` CRDs for inference, tuning and RAG on vLLM.
- **NVIDIA Dynamo:** an operator for multi-component inference graphs, also built with kubebuilder.
- **KServe:** the general model-serving platform.
- **llm-d:** distributed inference above the engine (KV-cache-aware routing, prefill/decode disaggregation).

## Decision

Build a deliberately small operator anyway, framed as a learning and portfolio project rather than a replacement. Then:

1. Draft each piece independently first, then compare it with how KubeAI solved the same problem, and record notable differences in the build log.
2. Aim for upstream contributions to one of the projects above once the fundamentals are in place.
3. Differentiate on what the general projects don't emphasize: GKE specifics, clear reporting of GPU capacity failures, and serving cost as a first-class metric.

## Consequences

- The README must state plainly that this is not production-ready and point to the alternatives.
- Scope stays small: no routing, LoRA or multi-node parallelism.
- Value is judged by code quality, tests and documentation, not by feature count.

## Alternatives considered

- **Contribute upstream only.** Teaches working in an existing codebase, but not designing an API and controller from a blank page. Kept as the follow-on step.
- **A different operator idea** (backup verification, compliance evidence snapshots, game-server fleets). Each is viable; model serving best matches the move toward ML platform work.
