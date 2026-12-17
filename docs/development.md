# Development

## Toolchain (macOS)

| Tool | Version | Install |
|---|---|---|
| Go | 1.26+ (from `go.mod`) | `brew install go` |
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

In a second terminal, create a resource and watch the controller react. Until v0.1 the spec only has the scaffold's placeholder field:

```bash
kubectl apply -f - <<'EOF'
apiVersion: serving.keelwork.co/v1alpha1
kind: ModelDeployment
metadata:
  name: smoke
spec:
  foo: bar
EOF

kubectl get keelwork
kubectl patch mdep smoke --type=merge -p '{"spec":{"foo":"baz"}}'
kubectl delete mdep smoke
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

## GPU testing on GKE (planned for v0.5)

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

**The generated sample is rejected**
`config/samples/serving_v1alpha1_modeldeployment.yaml` has an empty `spec:`, and `spec` is required. Give it at least one field, as in the smoke test above.

**CRD changes don't show up**
Run `make manifests` before `make install`. Never edit `config/crd/bases/` by hand; it is regenerated from markers.

**`make test-e2e` fails with `load metadata for docker.io/library/golang:1.26 ... DeadlineExceeded`**
The manager image build couldn't reach Docker Hub, so no tests ran. Check with `docker pull golang:1.26`. If Docker Hub stays slow or unreachable, build from Google's Docker Hub mirror instead:
`BASE_IMAGE=mirror.gcr.io/library/golang:1.26 make test-e2e`.

**A failed `make test-e2e` leaves its kind cluster behind**
Cleanup only runs when the tests pass, and kind switched your kubeconfig context to the test cluster. Remove it and switch back:
`make cleanup-test-e2e && kubectl config use-context kind-kb-dev`.
