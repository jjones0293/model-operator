# Design: ModelDeployment

| | |
|---|---|
| Status | Draft, targeting v0.1 |
| API | `serving.keelwork.co/v1alpha1`, kind `ModelDeployment` (short name `mdep`, category `keelwork`) |
| Last updated | 2026-12-16 |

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

```go
// ModelDeploymentSpec defines the desired state of a ModelDeployment.
type ModelDeploymentSpec struct {
	// model identifies the weights to serve.
	// +required
	Model ModelSource `json:"model"`

	// replicas is the number of serving pods. Zero scales the model down
	// without deleting it.
	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=0
	// +optional
	Replicas *int32 `json:"replicas,omitempty"`

	// accelerator selects the GPU type and how many GPUs each pod gets.
	// +required
	Accelerator AcceleratorSpec `json:"accelerator"`

	// engine tunes the vLLM server.
	// +optional
	Engine EngineSpec `json:"engine,omitempty"`
}

// ModelSource is a one-of. v0.1 supports Hugging Face only; a gcs field is
// added in v0.4 together with a CEL rule requiring exactly one source.
type ModelSource struct {
	// +required
	HuggingFace *HuggingFaceSource `json:"huggingFace"`
}

type HuggingFaceSource struct {
	// id is the repository, e.g. "Qwen/Qwen2.5-0.5B-Instruct".
	// +kubebuilder:validation:MinLength=1
	// +required
	ID string `json:"id"`

	// revision pins a branch, tag or commit. Recommended for reproducibility.
	// +optional
	Revision string `json:"revision,omitempty"`

	// tokenSecretRef points to a Secret key holding a Hugging Face token,
	// required for gated models.
	// +optional
	TokenSecretRef *corev1.SecretKeySelector `json:"tokenSecretRef,omitempty"`
}

type AcceleratorSpec struct {
	// type is the GKE accelerator label value.
	// +kubebuilder:validation:Enum=nvidia-l4;nvidia-tesla-t4;nvidia-a100-80gb
	// +required
	Type string `json:"type"`

	// count is the number of GPUs per pod. It also sets vLLM's tensor
	// parallel size.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=1
	// +optional
	Count int32 `json:"count,omitempty"`
}

type EngineSpec struct {
	// image overrides the vLLM image. Defaults to a pinned vllm/vllm-openai tag.
	// +optional
	Image string `json:"image,omitempty"`

	// maxModelLen caps the context length, which bounds KV-cache memory.
	// +kubebuilder:validation:Minimum=1
	// +optional
	MaxModelLen *int32 `json:"maxModelLen,omitempty"`

	// extraArgs are appended to the vLLM command line, after operator-managed
	// flags.
	// +optional
	ExtraArgs []string `json:"extraArgs,omitempty"`
}

// ModelDeploymentStatus defines the observed state of a ModelDeployment.
type ModelDeploymentStatus struct {
	// observedGeneration is the spec generation this status describes.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// readyReplicas is the number of pods serving requests.
	// +optional
	ReadyReplicas int32 `json:"readyReplicas,omitempty"`

	// endpoint is the in-cluster base URL of the OpenAI-compatible API.
	// +optional
	Endpoint string `json:"endpoint,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
```

### Design notes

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
| Args | `--model`, `--revision`, `--max-model-len`, `--tensor-parallel-size`, `--port=8000`, then `extraArgs` | See design notes |
| `HF_TOKEN` env | From `tokenSecretRef` | Gated model downloads |
| `/dev/shm` | `emptyDir` with `medium: Memory` | vLLM needs more shared memory than the container default |
| Model cache | `emptyDir` at `/root/.cache/huggingface` | Replaced by a persistent cache in v0.4 |
| Startup probe | `GET /health`, every 10s, failure threshold 180 (30 min) | Model loads take minutes; without this, liveness kills the pod mid-load |
| Readiness and liveness probes | `GET /health` | Active once startup succeeds |
| Strategy | `RollingUpdate`, `maxSurge: 0`, `maxUnavailable: 1` | A surge pod needs a spare GPU, which usually doesn't exist |
| `progressDeadlineSeconds` | 1800 | The default 600s is shorter than a cold start on a fresh node |

### Service

`ClusterIP`, port 8000 to the container's `http` port. `status.endpoint` is `http://<name>.<namespace>.svc.cluster.local:8000`.

## Reconcile flow

1. Get the `ModelDeployment`. If it's gone, return; owner references clean up children.
2. Build the desired Deployment with a pure function, `buildDeployment(md)`, then apply it with `controllerutil.CreateOrUpdate` and `SetControllerReference`.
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
