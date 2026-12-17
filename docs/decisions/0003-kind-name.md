# 0003: Kind `ModelDeployment`

- **Status:** Accepted
- **Date:** 2026-12-14

## Context

The kind name is what users type and read most. Several obvious names are already taken by well-known projects, and an existing product (Microsoft's Foundry Local inference operator) also ships a `ModelDeployment` kind.

## Decision

Use `ModelDeployment`, with short name `mdep` and category `keelwork`.

Kinds are scoped to their API group, so `modeldeployments.serving.keelwork.co` cannot conflict with another group's `ModelDeployment`. The only effect of a same-named kind is that, in a cluster running both operators, the bare `kubectl get modeldeployments` becomes ambiguous and the fully qualified name is needed. That combination is unlikely, and the name describes the resource exactly: it deploys a model, with Deployment-like semantics.

## Consequences

- `kubectl get mdep` lists ModelDeployments; `kubectl get keelwork` lists resources from all Keelwork operators.
- If the API later serves non-LLM models (embeddings, speech), the name still fits.

## Alternatives considered

| Name | Why not |
|---|---|
| `InferenceService` | KServe's main kind; implies KServe semantics |
| `LLMInferenceService` | KServe's newer LLM-specific kind |
| `Model` | KubeAI's kind; too generic, since a model isn't a running server |
| `ModelServer` | Usually means the runtime (vLLM, Triton), not a deployed instance |
| `LLMDeployment` | Unused, but too narrow if non-LLM models are added |
