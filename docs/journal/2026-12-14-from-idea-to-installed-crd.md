# From an idea to an installed CRD

*Build log #1, December 14–16, 2026*

I've spent years running Kubernetes platforms as an SRE: GKE, Terraform, Argo CD, Helm, observability. My deployment work was mostly Helm charts, alongside CRD-based tools like Argo CD and Argo Workflows; I'd never written a controller. This project is where I build that depth, in the domain I'm moving toward: infrastructure for ML.

This entry covers the first stretch, from choosing the project to a CRD installed in a local cluster. It's organized as the questions I actually asked, with the answers I landed on.

## What should an SRE build to show software-engineering depth?

My resume shows infrastructure as code and glue scripts. What it doesn't show is software with an API, tests and a design. The most credible bridge for someone with my background is a Kubernetes controller in Go: it's the language and the extension model of the platform I already know, and it has to meet the same standards as any other software (API conventions, idempotency, test coverage, versioning).

## Which operator?

I considered several ideas, grouped by what each would demonstrate:

- **Cost:** scale non-production workloads to zero on a schedule; namespace budgets fed by OpenCost.
- **ML infrastructure:** a `ModelDeployment` that runs vLLM on GPUs; a model-weight cache to cut cold starts.
- **Reliability:** scheduled backup restores that prove backups work; SLO resources that generate burn-rate alerts.
- **Security and compliance:** audit-evidence snapshots; digest pinning with an admission webhook; secret rotation at the source.
- **Games:** a minimal game-server fleet in the spirit of Agones.

I picked `ModelDeployment` because it lines up with ML platform work, and because GPU serving has real operational problems an SRE notices: slow model loads that trip liveness probes, rollouts that need GPUs that don't exist, and failures that show up only as a stuck Deployment.

## Doesn't this already exist?

Yes. KubeAI is close to what I sketched, and the vLLM production-stack, KAITO, NVIDIA Dynamo, KServe and llm-d cover the space at different levels. I decided to build it anyway as a learning project, and to be explicit about that in the README. The plan: write each piece myself, then compare with how KubeAI solved the same problem; later, contribute upstream; and differentiate on GKE specifics, GPU-capacity reporting and serving cost. ([ADR 0001](../decisions/0001-build-a-minimal-operator.md))

## What API group?

kubebuilder's `--domain` becomes the suffix of every API group, so it should be a domain nobody else will use. I own `keelwork.co`, so the group is `serving.keelwork.co`. It never has to resolve; it's only a namespace. ([ADR 0002](../decisions/0002-api-group.md))

## What kind name?

At first `ModelDeployment` looked taken, since Microsoft's Foundry Local operator uses it. It turns out kinds are scoped to their group, so there's no conflict; at worst, a cluster running both would need the fully qualified name. The names I avoided are the ones with strong existing meanings: `InferenceService` (KServe), `Model` (KubeAI), `ModelServer` (the runtime itself). I added the short name `mdep` and a `keelwork` category. ([ADR 0003](../decisions/0003-kind-name.md))

## Setting up

On macOS, Homebrew covers Go, kubectl, kind and kubebuilder, and OrbStack provides the container runtime. Scaffolding was two commands:

```bash
kubebuilder init --domain keelwork.co --repo github.com/jjones0293/model-operator
kubebuilder create api --group serving --version v1alpha1 --kind ModelDeployment
```

Two things to know on Apple Silicon: local images are arm64, so GKE needs a multi-arch build; and vLLM won't run in kind on a Mac at all. That split shaped the test plan: envtest and kind locally, GKE spot GPUs only for real end-to-end runs. ([ADR 0005](../decisions/0005-test-environments.md))

## The first two snags

**`connection refused` on port 6443.** My kubeconfig still pointed at an old cluster that wasn't running. `kind create cluster` switches the current context, which fixed it.

**`the server doesn't have a resource type "keelwork"`, while `kubectl get mdep` worked.** The CRD was correct: the generated YAML had both the category and the short name. The difference was kubectl's discovery cache. The category lookup ran against a cache from before the install; the short-name lookup triggered a refresh. Running it again worked. The fix, for next time, is `kubectl api-resources --cached=false`.

Both are now in the [troubleshooting guide](../development.md#troubleshooting).

## How do I test a controller that doesn't do anything yet?

Three levels, from fastest to slowest:

1. `make test`: envtest starts a real API server and etcd with no cluster, and the scaffolded test calls `Reconcile` once. This is where most real tests will go.
2. `make run` against kind, then create, patch and delete a resource while watching reconcile log lines.
3. `make test-e2e`: builds the image, deploys it to a throwaway kind cluster, and checks the manager and its metrics.

The catch with envtest is that it runs no controllers, scheduler or kubelet. Pods never start and garbage collection never runs, so status handling is tested by patching Deployment and Pod status by hand, and cascading deletion is tested on kind.

## Should AI write it?

I want to ship this and other projects quickly, so I'll use coding agents heavily, but not everywhere. The project has to show that I can write controller code, so I write the API types, the reconcile loop and the condition logic myself and use AI to review them. Agents take the rest: further test cases once a pattern exists, the Helm chart, CI, lint fixes and documentation drafts. Every change goes through a branch, `make lint test`, and my review. My rule for any piece of code: could I rewrite it from a blank file in an interview? ([ADR 0006](../decisions/0006-ai-assisted-development.md))

> **Update, December 17:** to ship v0.1 sooner, I relaxed this: agents may now write any code, including the core, behind the same test and review gates. See [ADR 0007](../decisions/0007-agents-write-all-code.md).

## Next

v0.1: the real API types, pure builders for the Deployment and Service, the reconcile loop, and conditions, starting with the types. The target design is in [design.md](../design.md).
