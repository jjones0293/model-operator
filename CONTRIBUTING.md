# Contributing

Thanks for your interest. model-operator is a small, pre-release project; issues and pull requests are welcome.

## Before you start

- Read [docs/design.md](docs/design.md) for how the operator is meant to work.
- For anything larger than a bug fix, open an issue first so we can agree on the approach.
- Set up your environment with [docs/development.md](docs/development.md).

## Making a change

1. Branch from `main`. Keep each pull request to one logical change; small PRs get reviewed faster.
2. After editing API types or `+kubebuilder` markers, run `make manifests generate` and commit the generated files.
3. Before pushing, run:

   ```bash
   make lint test
   ```

   CI also runs the end-to-end suite (`make test-e2e`) and `govulncheck`. Run them locally if you touched deployment config or dependencies.
4. Add or update tests with the code. Builders get table-driven unit tests; reconciler behavior gets envtest cases.
5. Update the docs in the same PR:
   - `docs/design.md` when behavior or the API changes;
   - a new record in `docs/decisions/` for decisions that would be expensive to reverse (copy `template.md`).

## Commit messages

Use the imperative mood and explain why, not only what:

```
Report InsufficientGPUCapacity when pods can't be scheduled

A stuck rollout looked identical whether vLLM was crashing or the
cluster had no free GPUs. Inspect pod scheduling conditions so the
two cases get different reasons.
```

## Code style

- `make lint` enforces formatting and the linters in `.golangci.yml`.
- Follow the [Kubernetes API conventions](https://github.com/kubernetes/community/blob/master/contributors/devel/sig-architecture/api-conventions.md) for API changes and the [logging conventions](https://github.com/kubernetes/community/blob/master/contributors/devel/sig-instrumentation/logging.md) for log messages.
- Don't edit generated files (`zz_generated.*`, `config/crd/bases/`, `config/rbac/role.yaml`); change the markers and regenerate.

## AI-assisted contributions

AI tools are fine to use. You're responsible for every line you submit: understand it, test it, and be ready to explain it in review. See [ADR 0006](docs/decisions/0006-ai-assisted-development.md) for how this project uses them.

## Reporting security issues

Not in public issues. See [SECURITY.md](SECURITY.md).

## License

By contributing, you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
