# Design: ModelDeployment

| | |
|---|---|
| Status | Draft, targeting v0.1 |
| API | `serving.keelwork.co/v1alpha1`, kind `ModelDeployment` (short name `mdep`, category `keelwork`) |
| Last updated | 2026-12-17 |

## Summary

A `ModelDeployment` declares "serve this model on these GPUs." The operator turns it into a Deployment running vLLM and a Service in front of it, and reports what is happening through status conditions. Version 0.1 is deliberately thin: it creates the right objects and reports status honestly. Scaling, caching and webhooks come later.

## Goals

- One resource to serve a Hugging Face model with vLLM on GKE GPU nodes.
- Correct GPU defaults, so users don't rediscover node selectors, tolerations, `/dev/shm` and probe timing.
- Status that explains failures, especially "no GPU capacity."
- Idempotent, well-tested reconciliation that follows Kubernetes API conventions.

## Non-goals (v0.1)

- Autoscaling (v0.3), model caching and GCS sources (v0.4).
- Multiple inference engines. vLLM only; the API leaves room for more.
- Multi-node tensor or pipeline parallelism. One pod uses the GPUs of one node.
- Request routing, LoRA adapters, KV-cache-aware load balancing. Projects such as KubeAI and llm-d do this well.
- Admission webhooks. Validation and defaults use CRD markers ([ADR 0004](decisions/0004-cel-validation-over-webhooks.md)).

## API

The source of truth is [`api/v1alpha1/modeldeployment_types.go`](../api/v1alpha1/modeldeployment_types.go); `kubectl explain modeldeployment.spec` shows the same field docs from a live cluster.

| Field | Type | Default | Validation | Notes |
|---|---|---|---|---|
| `spec.model.huggingFace.id` | string | | Required; 1–256 chars; `name` or `org/name` | Hugging Face repository |
| `spec.model.huggingFace.revision` | string | Default branch | ≤ 256 chars | Pin a commit for reproducibility |
| `spec.model.huggingFace.tokenSecretRef` | `SecretKeySelector` | | | Same-namespace Secret key; needed for gated models |
| `spec.replicas` | `*int32` | 1 | ≥ 0 | 0 scales down without deleting |
| `spec.accelerator.type` | enum | | Required; `nvidia-l4`, `nvidia-tesla-t4`, `nvidia-a100-80gb` | GKE accelerator label value |
| `spec.accelerator.count` | `int32` | 1 | 1–8 | GPUs per pod; sets tensor parallel size |
| `spec.engine.image` | string | Pinned vLLM image | ≤ 512 chars | |
| `spec.engine.maxModelLen` | `*int32` | Model maximum | ≥ 1 | Bounds KV-cache memory |
| `spec.engine.extraArgs` | `[]string` (atomic) | | ≤ 64 items, each ≤ 1024 chars | Appended after operator flags |
| `status.observedGeneration` | int64 | | | Generation this status describes |
| `status.readyReplicas` | int32 | | | Pods ready to serve |
| `status.endpoint` | string | | | `http://<name>.<namespace>.svc:8000` |
| `status.conditions` | `[]metav1.Condition` (map by `type`) | | | `Available`, `Progressing`, `Degraded` |

Printer columns: Model, Accelerator, Desired, Ready, Available, Age; `-o wide` adds GPUs and Endpoint.

### Design notes

- **Pointers only where zero is meaningful.** `replicas` is `*int32` because 0 is valid: with a plain `int32` and `omitempty`, a Go client would drop an explicit 0 and the API server would default it back to 1. `count` can't be 0, so a plain `int32` is fine, and a Go client sending 0 gets the default of 1. (Raw YAML with `count: 0` is rejected by the minimum.)
- **Typed enum for accelerators.** `AcceleratorType` carries the enum marker and Go constants, so builders and tests don't use string literals.
- **One-of sources as a struct of pointers.** Adding `gcs` later is a non-breaking change, and CEL can enforce "exactly one" without a webhook.
- **`count` drives tensor parallelism.** Users think in GPUs; the operator derives `--tensor-parallel-size`. `extraArgs` can still override it.
- **Operator flags first, `extraArgs` last.** vLLM takes the last value of a repeated flag, so users can override defaults without the API growing a field for every vLLM option.
- **Accelerator as an enum of GKE labels.** It keeps v0.1 honest about being GKE-first. Other clouds would need a node-selector override, which is a v0.2+ question.

## Managed objects

All children carry a controller owner reference, so deleting the `ModelDeployment` garbage-collects them. Selector labels:

```yaml
app.kubernetes.io/name: vllm
app.kubernetes.io/instance: <modeldeployment-name>
app.kubernetes.io/managed-by: model-operator
serving.keelwork.co/model-deployment: <modeldeployment-name>
```

### Deployment

| Setting | Value | Why |
|---|---|---|
| `nodeSelector` | `cloud.google.com/gke-accelerator: <type>` | Lands on the requested GPU type |
| Toleration | `nvidia.com/gpu` `Exists` `NoSchedule` | GKE taints GPU node pools |
| `resources.limits` | `nvidia.com/gpu: <count>` | Device-plugin allocation |
| Image | `spec.engine.image`, else `vllm/vllm-openai:v0.28.0` | Pinned, so upgrades are deliberate |
| Command | `vllm serve` | Set explicitly so a change to the image's entrypoint can't break pods |
| Args | Model ID, `--host=0.0.0.0`, `--port=8000`, `--tensor-parallel-size`, `--revision`, `--max-model-len`, then `extraArgs` | See design notes |
| `HF_HOME` env | `/root/.cache/huggingface` | Points downloads at the cache volume |
| `HF_TOKEN` env | From `tokenSecretRef` | Gated model downloads |
| `/dev/shm` | `emptyDir` with `medium: Memory` | vLLM needs more shared memory than the container default |
| Model cache | `emptyDir` at `/root/.cache/huggingface` | Replaced by a persistent cache in v0.4 |
| Startup probe | `GET /health`, every 10s, failure threshold 180 (30 min) | Model loads take minutes; without this, liveness kills the pod mid-load |
| Readiness and liveness probes | `GET /health` | Active once startup succeeds |
| Strategy | `RollingUpdate`, `maxSurge: 0`, `maxUnavailable: 1` | A surge pod needs a spare GPU, which usually doesn't exist |
| `progressDeadlineSeconds` | 1800 | The default 600s is shorter than a cold start on a fresh node |

### Service

`ClusterIP`, port 8000 to the container's `http` port. `status.endpoint` is `http://<name>.<namespace>.svc:8000`; the short form works in clusters with a custom DNS domain.

The Deployment and Service take the ModelDeployment's name, so a CEL rule limits `metadata.name` to 63 characters, the Service name limit.

## Reconcile flow

1. Get the `ModelDeployment`. If it's gone, return; owner references clean up children.
2. Build the desired Deployment with a pure function, `builders.Deployment(md)` in `internal/builders`, then apply it with `controllerutil.CreateOrUpdate` and `SetControllerReference`.
3. Do the same for the Service.
4. Read the Deployment's status. If not all replicas are ready, list the pods by selector and inspect scheduling and container state.
5. Compute conditions (below), set `observedGeneration`, `readyReplicas` and `endpoint`, and patch the status subresource.
6. Return without a fixed requeue. Watches drive reconciliation:

```go
ctrl.NewControllerManagedBy(mgr).
	For(&servingv1alpha1.ModelDeployment{}).
	Owns(&appsv1.Deployment{}).
	Owns(&corev1.Service{}).
	Watches(&corev1.Pod{}, handler.EnqueueRequestsFromMapFunc(podToModelDeployment)).
	Complete(r)
```

Builders take no client and do no I/O, so their output is unit-testable and the reconcile loop stays short.

RBAC (via markers): full access to `modeldeployments` and its `status`; create, update, watch on `deployments` and `services`; get, list, watch on `pods`; create and patch on `events`.

## Status and conditions

| Condition | `True` when | Reasons |
|---|---|---|
| `Available` | Ready replicas ≥ desired replicas | `MinimumReplicasAvailable`, `ScaledToZero` / `ReplicasNotReady` |
| `Progressing` | The Deployment is rolling out or pods are loading the model | `RollingOut`, `LoadingModel` / `RolloutComplete` |
| `Degraded` | Something needs a human | `InsufficientGPUCapacity`, `Unschedulable`, `EngineCrashLooping`, `ImagePullFailed`, `ProgressDeadlineExceeded` / `AsExpected` |

Distinguishing capacity problems is the main operational value:

- A pod with `PodScheduled=False`, reason `Unschedulable`, and a message containing `Insufficient nvidia.com/gpu` sets `Degraded=True, reason=InsufficientGPUCapacity`. Other unschedulable messages set `Unschedulable`.
- On GKE, the cluster autoscaler may be adding a node. The condition message says so when a `TriggeredScaleUp` event exists, and `Progressing` stays `True`, so the state reads as "waiting for capacity," not "broken."

Each condition's `observedGeneration` is set, so clients can tell a stale status from a current one.

## Testing strategy

| Layer | Tooling | Covers |
|---|---|---|
| Builders | Table-driven Go unit tests | Every spec field's effect on the Deployment and Service, including defaults and `extraArgs` ordering |
| Reconciler | envtest (Ginkgo/Gomega) | Children created with owner references; spec changes propagate; conditions change when Deployment and Pod status are patched by hand (envtest runs no pods) |
| Garbage collection | kind | Deleting the `ModelDeployment` removes children (envtest has no garbage collector) |
| Deployment of the operator | `make test-e2e` on kind | Image builds, manager starts, metrics endpoint serves |
| GPU path | GKE, L4 spot pool scaled to zero | Real model load, inference request, cold-start time (v0.5) |

## Open questions

- **Pinned vLLM version policy.** Bump manually per release, or track a tested range?
- **Non-GKE clusters.** Add `nodeSelector` and `tolerations` overrides, or an accelerator-profile CRD?
- **Cache design (v0.4).** Shared ReadWriteMany volume, GCS FUSE, or node-local pre-pull via DaemonSet. Measure cold start for each before choosing.
- **Autoscaling owner (v0.3).** Manage an HPA with the Prometheus adapter, or a KEDA `ScaledObject`? The operator must own whichever it creates and stop fighting it over `replicas`.
