# 0007: Coding agents may write all code

- **Status:** Accepted
- **Date:** 2026-12-17
- **Supersedes:** [0006](0006-ai-assisted-development.md)

## Context

ADR 0006 reserved the API types, the reconcile loop and condition logic for hand-written code, to show controller skills directly. In practice the priority is to reach a small, shippable v0.1 quickly and move on to other portfolio projects. The v1alpha1 API types were already written by an agent from the design doc.

## Decision

Coding agents may write any code in the repository, including the core areas. Quality is held by the same gates as before, applied to all code:

- One small, PR-sized task per branch.
- `make lint test` must pass; agents run it and report the result.
- Every diff gets human review before merge; nothing merges automatically.
- Core areas (API types, reconciler, conditions) get the closest review, and agents explain non-obvious choices in the change description and in comments.
- The README discloses that the project is AI-assisted.

Agent instructions are in [AGENTS.md](../../AGENTS.md).

## Consequences

- v0.1 ships much sooner.
- The repository demonstrates design, review and engineering judgment (the design doc, decision records, tests, CI gates) more than hand-written code. The author remains responsible for every merged line and should be able to explain any of it in review or an interview.
- Code review is now the main quality control, so review effort goes up even as writing effort goes down.

## Alternatives considered

- **Keep ADR 0006:** better evidence of hand-written controller code, but slower to ship.
- **Write the core by hand after v0.1:** possible later, for example by reimplementing the reconciler as a learning exercise, without blocking the release.
