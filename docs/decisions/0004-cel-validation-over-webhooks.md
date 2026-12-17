# 0004: CRD markers and CEL for validation and defaults

- **Status:** Accepted
- **Date:** 2026-12-14

## Context

The API needs defaults (one replica, one GPU) and validation (known accelerator types, positive counts, later "exactly one model source"). Admission webhooks can do this but need TLS certificates (usually cert-manager), a running endpoint on the request path, and their own failure handling.

## Decision

Use OpenAPI markers (`+kubebuilder:default`, `Enum`, `Minimum`) and CEL rules (`+kubebuilder:validation:XValidation`) in the CRD schema. Add webhooks only when a rule needs cluster state that CEL can't see.

## Consequences

- Validation runs in the API server, with no extra moving parts and no cert-manager dependency.
- Rules are visible in the generated CRD and testable with envtest.
- Cross-object checks (for example, "the referenced Secret exists") move to the reconciler and surface as conditions rather than rejections.

## Alternatives considered

- **Validating and mutating webhooks now:** more power than v0.1 needs, at real operational cost. Still a good learning milestone later.
