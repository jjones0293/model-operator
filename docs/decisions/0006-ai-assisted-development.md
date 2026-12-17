# 0006: AI-assisted development

- **Status:** Superseded by [0007](0007-agents-write-all-code.md)
- **Date:** 2026-12-16

## Context

The goal is to ship this and other portfolio projects quickly. Coding agents can write most of an operator. But the project also has to show that its author can write controller code: reviewers read the API types first, and interviews probe the reconcile loop, status handling and tests. Code you didn't write and can't reproduce undermines that.

## Decision

Split work by what it proves.

**Written by hand, reviewed with AI:**
- API types: spec and status shape, validation and defaults.
- The reconcile loop: `CreateOrUpdate`, owner references, requeueing, error handling.
- Mapping Deployment and Pod state to `Available`, `Progressing` and `Degraded`.
- The first test of each kind (one builder table test, one envtest case).

**Delegated to agents freely:**
- Further cases in an established test pattern.
- Helm chart, CI workflows, Makefile changes, lint fixes, dependency bumps.
- Documentation drafts, samples, printer columns.
- Mechanical refactors.

**Guardrails:**
- One small, PR-sized task per branch.
- `make lint test` must pass; agents run it themselves.
- Every diff gets human review before merge. Nothing merges automatically.
- A second model reviews pull requests in an advisory role; the author decides.
- Agent instructions live in [AGENTS.md](../../AGENTS.md), including which areas agents may only review.

The test for any piece of code: could the author rewrite it from a blank file in an interview? If not, it gets rewritten or studied until the answer is yes.

## Consequences

- Faster delivery of everything around the core, with the core still demonstrably the author's.
- Agent-written code is disclosed in the README.
- The workflow itself (scoped tasks, test gates, human review) is a demonstrable practice for applied-AI roles.

## Alternatives considered

- **Agents write everything:** fastest, but produces a repo the author can't defend.
- **No AI:** slower for no benefit on boilerplate, and ignores how the work is done now.
