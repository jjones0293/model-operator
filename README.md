# model-operator

A Kubernetes operator that serves open-weight LLMs on GPUs with [vLLM](https://github.com/vllm-project/vllm), declared as a single `ModelDeployment` resource.

> **Status: pre-alpha.** The project is scaffolded with kubebuilder and the `ModelDeployment` CRD installs, but the reconciler does not create workloads yet. The API below is the **v0.1 target**, not the current schema. See the [roadmap](#roadmap).

## Why

Serving a model on Kubernetes takes more than a Deployment. You need GPU node selectors and tolerations, shared memory for the inference engine, startup probes that survive multi-minute model loads, Hugging Face credentials, and a rollout strategy that doesn't assume spare GPUs. When something goes wrong, the most common answer to "why isn't my model serving?" is "there's no GPU capacity," and a stuck Deployment rollout hides that.

`model-operator` captures those details in one resource and reports problems through standard status conditions, with reasons specific enough to act on.

It is deliberately small. This is a learning and portfolio project focused on getting controller fundamentals right, with a GKE- and cost-aware angle that the general-purpose projects don't emphasize. If you need production inference today, see [Related projects](#related-projects).

## What it will look like (v0.1 target)

```yaml
apiVersion: serving.keelwork.co/v1alpha1
kind: ModelDeployment
metadata:
  name: qwen-small
spec:
  model:
    huggingFace:
      id: Qwen/Qwen2.5-0.5B-Instruct
  replicas: 1
  accelerator:
    type: nvidia-l4
    count: 1
  engine:
    maxModelLen: 4096
```

From that, the operator will:

- create a **Deployment** running vLLM's OpenAI-compatible server, with GPU scheduling, `/dev/shm`, credentials, and load-tolerant probes filled in;
- create a **Service** exposing the API on port 8000;
- report **`Available`**, **`Progressing`** and **`Degraded`** conditions, including a distinct `InsufficientGPUCapacity` reason when pods can't be scheduled onto a GPU.

`kubectl get mdep` (short name) and `kubectl get keelwork` (category) list resources today; printer columns for model, accelerator, readiness and availability are planned for v0.2.

The full design is in [docs/design.md](docs/design.md).

## Quick start (development)

Requirements: Go 1.26+ (see `go.mod`), a Docker-compatible runtime, kind, kubectl and kubebuilder. Step-by-step macOS setup is in [docs/development.md](docs/development.md).

```bash
kind create cluster --name kb-dev   # also switches your kubeconfig context
make install                        # generate and install the CRD
make run                            # run the controller against the current context
kubectl get keelwork                # in another terminal
```

## Testing

| Level | Command | What it exercises | Needs |
|---|---|---|---|
| Unit + integration | `make test` | Builders and reconcile logic against a real API server and etcd (envtest) | Nothing running |
| Local smoke test | `make run` + `kubectl apply` | The controller against a live cluster | kind |
| End to end | `make test-e2e` | Image build, in-cluster deploy, manager health and metrics | Docker (creates its own kind cluster) |
| Vulnerability scan | `make vuln` | Known vulnerabilities in dependencies and reachable code (govulncheck) | Network access |
| GPU end to end | planned for v0.5 | Real model load and inference | GKE with an L4 spot node pool |

Details and troubleshooting: [docs/development.md](docs/development.md).

## Roadmap

| Version | Scope | Status |
|---|---|---|
| v0.0 | Scaffold, API group, CRD installs, docs | Done |
| v0.1 | API types; Deployment and Service builders; reconcile loop; conditions; envtest coverage | Next |
| v0.2 | Printer columns, Kubernetes Events, controller metrics | Planned |
| v0.3 | Autoscaling on vLLM queue depth (`vllm:num_requests_waiting`) | Planned |
| v0.4 | Model cache (shared volume or GCS FUSE); GCS model source; cold-start time in status | Planned |
| v0.5 | Helm chart, end-to-end CI, GPU load test with latency, throughput and cost per 1K tokens | Planned |

## Related projects

Several mature projects already serve models on Kubernetes. They are the right choice for production, and reference points for this one:

- [KubeAI](https://github.com/kubeai-project/kubeai): an inference operator with a `Model` CRD, prefix-aware routing and built-in autoscaling. The closest in shape to this project.
- [KServe](https://github.com/kserve/kserve): the long-standing general model-serving platform.
- [KAITO](https://github.com/kaito-project/kaito): a `Workspace` CRD for inference, fine-tuning and RAG, built on vLLM.
- [vLLM production-stack](https://github.com/vllm-project/production-stack): vLLM's own operator and Helm charts, with runtime, router and cache CRDs.
- [NVIDIA Dynamo](https://docs.nvidia.com/dynamo/): an operator for multi-component inference graphs.
- [llm-d](https://github.com/llm-d/llm-d): distributed inference with KV-cache-aware routing and prefill/decode disaggregation; a layer above single-model operators.

What's different here: a small, readable codebase; status that explains GPU scheduling failures; and a focus on GKE and serving cost. Why build it anyway is recorded in [ADR 0001](docs/decisions/0001-build-a-minimal-operator.md).

## Documentation

- [Design](docs/design.md): API, managed objects, reconcile flow, conditions, testing strategy
- [Development](docs/development.md): setup, inner loop, tests, troubleshooting
- [Decision records](docs/decisions/): why the project is shaped the way it is
- [Build log](docs/journal/): the questions and answers behind each stage
- [Contributing](CONTRIBUTING.md) and [Security policy](SECURITY.md)

## How this project is built

This project is AI-assisted. Boilerplate, CI, packaging and documentation drafts are delegated to coding agents. The API types, reconcile logic and status handling are written by hand and reviewed with AI. Every change passes `make lint test` and human review. The policy and its reasoning are in [ADR 0006](docs/decisions/0006-ai-assisted-development.md); agent instructions are in [AGENTS.md](AGENTS.md).

## License

[Apache License 2.0](LICENSE).
