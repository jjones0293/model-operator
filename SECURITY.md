# Security policy

## Supported versions

model-operator is pre-release. Only the latest commit on `main` receives fixes.

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub: open the repository's **Security** tab and choose **Report a vulnerability**. Don't open a public issue for a security problem.

Include what you found, how to reproduce it, and the impact you expect. You'll get an acknowledgement within a few days. Once a fix is available, the advisory will be published with credit to you unless you'd rather stay anonymous.

## What's in scope

- The operator's code and container image.
- The RBAC, CRDs and manifests generated in `config/`.

Vulnerabilities in vLLM, Kubernetes, or the models the operator deploys belong with those projects.

## How dependencies are kept current

- Dependabot opens weekly update PRs for Go modules, GitHub Actions and Docker base images.
- `govulncheck` runs in CI on every push and pull request, and weekly on a schedule. Run it locally with `make vuln`.
- Go itself is pinned to a patch release in `go.mod` and raised by hand when govulncheck reports a standard-library vulnerability ([ADR 0008](docs/decisions/0008-go-version-policy.md)).
