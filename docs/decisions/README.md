# Architecture decision records

Short records of decisions that shaped this project: the context, what was decided, and what it costs. Add one whenever a choice would be expensive to reverse or would puzzle a new reader. Copy [template.md](template.md) and take the next number.

| # | Decision | Status |
|---|---|---|
| [0001](0001-build-a-minimal-operator.md) | Build a minimal operator despite mature prior art | Accepted |
| [0002](0002-api-group.md) | API group `serving.keelwork.co` | Accepted |
| [0003](0003-kind-name.md) | Kind `ModelDeployment`, short name `mdep`, category `keelwork` | Accepted |
| [0004](0004-cel-validation-over-webhooks.md) | CRD markers and CEL for validation and defaults, not webhooks | Accepted |
| [0005](0005-test-environments.md) | envtest and kind locally; GKE spot GPUs for real end-to-end runs | Accepted |
| [0006](0006-ai-assisted-development.md) | AI-assisted development with human-written core logic | Superseded by 0007 |
| [0007](0007-agents-write-all-code.md) | Coding agents may write all code, behind tests and human review | Accepted |
| [0008](0008-go-version-policy.md) | Pin a current Go 1.26 patch release in `go.mod`; bump it on standard-library vulnerabilities | Accepted |
| [0009](0009-ship-v0.1-then-contribute-upstream.md) | Ship v0.1 and a GPU benchmark, then contribute upstream | Accepted |
