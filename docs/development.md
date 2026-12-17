# Development

## Toolchain (macOS)

| Tool | Version | Install |
|---|---|---|
| Go | 1.26.12+ (the `go` line in `go.mod`); a newer release such as 1.27 also works | `brew install go` |
| kubectl | recent | `brew install kubectl` |
| kind | recent | `brew install kind` |
| kubebuilder | 4.16+ (scaffolded with 4.16.0) | `brew install kubebuilder` |
| Container runtime | Docker-compatible | `brew install orbstack` (or Colima, or Docker Desktop) |

The Makefile downloads `controller-gen`, `kustomize`, `setup-envtest` and `golangci-lint` into `./bin` on first use. Don't install them globally.

Shell completion for zsh:

```bash
kubebuilder completion zsh > "$(brew --prefix)/share/zsh/site-functions/_kubebuilder"
```

## Local cluster

```bash
open -a OrbStack                   # or start your runtime of choice
kind create cluster --name kb-dev
kubectl config current-context     # expect kind-kb-dev
```

kind is preferred over minikube because kubebuilder's e2e target and documentation assume it.

## Inner loop

```bash
# after editing api/v1alpha1/*_types.go or any +kubebuilder marker
make manifests generate

# install or refresh the CRD in the current cluster
make install

# run the controller on your machine against the current context
make run
```

In a second terminal, create the sample and watch the controller react:

```bash
kubectl apply -k config/samples/
kubectl get keelwork
kubectl get mdep -o wide          # adds the GPUs and Endpoint columns
kubectl patch mdep qwen-small --type=merge -p '{"spec":{"replicas":0}}'
kubectl delete -k config/samples/
```

The controller creates a Deployment and a Service. kind has no GPU nodes, so the pod stays `Pending`, which is a quick way to see status reporting work without a GPU:

```bash
kubectl get deploy,svc,pods -l serving.keelwork.co/model-deployment=qwen-small
kubectl get mdep qwen-small -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}: {.message}{"\n"}{end}'
# Available=False ReplicasNotReady: 0 of 1 replicas available
# Progressing=True RollingOut: Waiting for the Deployment to roll out
# Degraded=True Unschedulable: Pod qwen-small-... can't be scheduled: ... didn't match Pod's node affinity/selector ...
```

Scaling to zero (`replicas: 0` above) should turn `Available` back to `True` with reason `ScaledToZero`, and deleting the ModelDeployment removes the Deployment and Service.

To see validation at work, try an invalid spec. The API server rejects it before the controller ever sees it:

```bash
kubectl apply -f - <<'EOF'
apiVersion: serving.keelwork.co/v1alpha1
kind: ModelDeployment
metadata:
  name: bad
spec:
  model:
    huggingFace:
      id: Qwen/Qwen2.5-0.5B-Instruct
  accelerator:
    type: nvidia-h100
    count: 0
EOF
```

Each create, update and delete should produce a reconcile log line in the `make run` terminal.

## Tests

```bash
make test       # unit + envtest; no cluster needed
make lint       # golangci-lint with the repo's config
make test-e2e   # creates kind cluster "model-operator-test-e2e", deploys, tears down
make coverage   # make test, then a total and an HTML report in cover.html
make vuln       # govulncheck against dependencies and reachable code
```

- **envtest** runs a real `kube-apiserver` and `etcd`, but no controllers, scheduler or kubelet. Pods never start and garbage collection never runs. To test status handling, patch Deployment and Pod status by hand in the test. To test cascading deletion, use kind.
- **e2e** builds the manager image, loads it into its own kind cluster, and checks that the manager runs and serves metrics. It does not touch your `kb-dev` cluster.
- Run `make lint test` before every commit. CI (`.github/workflows/`) runs lint, test (with a coverage summary on the run page), e2e and govulncheck on pushes and pull requests; govulncheck also runs weekly.
- Dependabot (`.github/dependabot.yml`) opens weekly update PRs for Go modules, GitHub Actions and Docker base images. Tools pinned in the Makefile are bumped by hand.

## Keeping Go and dependencies current

| What | Kept current by | When |
|---|---|---|
| Go modules, GitHub Actions, Docker base images | Dependabot PRs | Weekly |
| Go itself (the `go` line in `go.mod`) | By hand | When govulncheck reports a standard-library vulnerability, or a new patch release ships |
| Tools pinned in the Makefile (`GOLANGCI_LINT_VERSION`, `CONTROLLER_TOOLS_VERSION`, `KUSTOMIZE_VERSION`) | By hand | When they stop supporting your local Go, or a few times a year |
| envtest and its Kubernetes binaries | Automatically, from the controller-runtime and `k8s.io/api` versions in `go.mod` | With Dependabot's Kubernetes PRs |

CI installs the exact Go version in `go.mod`, so that line decides which standard library gets scanned ([ADR 0008](decisions/0008-go-version-policy.md)). To bump it:

```bash
go mod edit -go=1.26.<patch>
GOTOOLCHAIN=go1.26.<patch> make vuln test
```

Merging Dependabot PRs:

- Merge once checks pass. Major-version bumps of GitHub Actions are usually safe here, but skim the release notes.
- If a PR conflicts with `main`, comment `@dependabot rebase` (or `@dependabot recreate` after a bad manual merge). Don't use GitHub's **Update branch** button on Dependabot PRs: resolving a `go.mod` conflict by hand can silently downgrade modules that another PR just upgraded.

## GPU testing on GKE (benchmark planned after v0.1.0)

vLLM can't run in kind on a Mac: there's no GPU, and the image is amd64. Real end-to-end runs use a GKE cluster with an L4 spot node pool that scales to zero between sessions, so idle time costs nothing:

```bash
gcloud container node-pools create l4-spot \
  --cluster=<cluster> --location=<region> --node-locations=<zone-with-L4> \
  --machine-type=g2-standard-8 \
  --accelerator=type=nvidia-l4,count=1,gpu-driver-version=latest \
  --spot --enable-autoscaling --min-nodes=0 --max-nodes=1 --num-nodes=0
```

Use a small, ungated model such as `Qwen/Qwen2.5-0.5B-Instruct` so loads take seconds, not minutes.

### Building images on Apple Silicon

Local builds produce `linux/arm64` images, which run on kind but not on GKE's amd64 GPU nodes. Build multi-arch for real clusters:

```bash
make docker-buildx IMG=<registry>/model-operator:<tag> PLATFORMS=linux/amd64,linux/arm64
```

## Troubleshooting

**`dial tcp <ip>:6443: connect: connection refused`**
Your kubeconfig's current context points at a cluster that isn't running. Check with `kubectl config current-context`, switch with `kubectl config use-context kind-kb-dev`, and remove dead contexts with `kubectl config delete-context <name>`.

**`the server doesn't have a resource type "keelwork"` right after `make install`**
kubectl's discovery cache predates the CRD. Refresh it with `kubectl api-resources --cached=false` or `rm -rf ~/.kube/cache/discovery`. If it persists, confirm the category is on the server:
`kubectl get crd modeldeployments.serving.keelwork.co -o jsonpath='{.spec.names.categories}'`.

**CRD changes don't show up**
Run `make manifests` before `make install`. Never edit `config/crd/bases/` by hand; it is regenerated from markers.

**`make test-e2e` fails with `load metadata for docker.io/library/golang:1.26 ... DeadlineExceeded`**
The manager image build couldn't reach Docker Hub, so no tests ran. Check with `docker pull golang:1.26`. If Docker Hub stays slow or unreachable, build from Google's Docker Hub mirror instead:
`BASE_IMAGE=mirror.gcr.io/library/golang:1.26 make test-e2e`.

**A failed `make test-e2e` leaves its kind cluster behind**
Cleanup only runs when the tests pass, and kind switched your kubeconfig context to the test cluster. Remove it and switch back:
`make cleanup-test-e2e && kubectl config use-context kind-kb-dev`.

**`make lint` fails with `could not load export data ... export data version 5 is greater than maximum supported version 4`**
golangci-lint is older than the Go you have installed and can't read its compiled packages. Raise `GOLANGCI_LINT_VERSION` in the Makefile and `version` in `.custom-gcl.yml` to a release that supports your Go, delete `bin/golangci-lint*`, and rerun. Make won't rebuild while the old binary exists.

**`make vuln` passes locally but fails in CI with `Standard library` / `Found in: ...@go1.26.x`**
Your machine has a newer Go than `go.mod`, and its standard library already has the fix; CI runs exactly the `go.mod` version. Reproduce CI with `GOTOOLCHAIN=go<version in go.mod> make vuln`, then bump the `go` line to the `Fixed in` version (see [Keeping Go and dependencies current](#keeping-go-and-dependencies-current)).

**`make vuln` reports a vulnerable module**
Bump each module to its `Fixed in` version by name, then tidy:
`go get <module>@<fixed version> && go mod tidy`. Avoid `go get -u ./...`: it can move `k8s.io/*` past what controller-runtime supports. Bump OpenTelemetry modules together; they release in lockstep.
