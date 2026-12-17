# 0002: API group `serving.keelwork.co`

- **Status:** Accepted
- **Date:** 2026-12-14

## Context

kubebuilder's `--domain` becomes the suffix of every API group in the project. Groups must be globally unique in practice, and renaming one later means migrating every stored object.

## Decision

Use the domain `keelwork.co`, which the author owns, giving the group `serving.keelwork.co` and CRDs named `<plural>.serving.keelwork.co`.

## Consequences

- No collision risk, since nobody else can claim groups under an owned domain.
- The domain never needs to resolve. Kubernetes treats it as a namespace string.
- Moving the project to a neutral organization later would require a group rename. At `v1alpha1` with no users, that is cheap; it gets expensive after adoption.

## Alternatives considered

- **`*.k8s.io` or `*.x-k8s.io`:** reserved for Kubernetes community projects and require approval.
- **`example.com` or other placeholders:** read as unfinished.
- **`<user>.github.io`:** works, but is tied to a hosting account rather than a deliberate identity.
