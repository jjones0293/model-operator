/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Condition types reported in status.conditions. See docs/design.md for the
// reasons each one can carry.
const (
	// ConditionTypeAvailable is True when enough replicas are ready to serve.
	ConditionTypeAvailable = "Available"
	// ConditionTypeProgressing is True while a rollout or model load is underway.
	ConditionTypeProgressing = "Progressing"
	// ConditionTypeDegraded is True when something needs a human, such as no
	// GPU capacity or a crash-looping engine.
	ConditionTypeDegraded = "Degraded"
)

// Reasons for the Available condition.
const (
	ReasonMinimumReplicasAvailable = "MinimumReplicasAvailable"
	ReasonScaledToZero             = "ScaledToZero"
	ReasonReplicasNotReady         = "ReplicasNotReady"
)

// Reasons for the Progressing condition.
const (
	ReasonRollingOut               = "RollingOut"
	ReasonLoadingModel             = "LoadingModel"
	ReasonRolloutComplete          = "RolloutComplete"
	ReasonProgressDeadlineExceeded = "ProgressDeadlineExceeded"
)

// Reasons for the Degraded condition. ReasonProgressDeadlineExceeded is
// also used here, alongside Progressing=False.
const (
	ReasonInsufficientGPUCapacity = "InsufficientGPUCapacity"
	ReasonUnschedulable           = "Unschedulable"
	ReasonEngineCrashLooping      = "EngineCrashLooping"
	ReasonImagePullFailed         = "ImagePullFailed"
	ReasonAsExpected              = "AsExpected"
)

// AcceleratorType is a GKE GPU type, as it appears in the
// cloud.google.com/gke-accelerator node label.
// +kubebuilder:validation:Enum=nvidia-l4;nvidia-tesla-t4;nvidia-a100-80gb
type AcceleratorType string

// Supported accelerator types.
const (
	AcceleratorNvidiaL4       AcceleratorType = "nvidia-l4"
	AcceleratorNvidiaT4       AcceleratorType = "nvidia-tesla-t4"
	AcceleratorNvidiaA10080GB AcceleratorType = "nvidia-a100-80gb"
)

// ModelDeploymentSpec defines the desired state of ModelDeployment.
type ModelDeploymentSpec struct {
	// model identifies the weights to serve.
	// +required
	Model ModelSource `json:"model"`

	// replicas is the number of serving pods. Set it to 0 to scale the model
	// down without deleting it. Defaults to 1.
	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=0
	// +optional
	Replicas *int32 `json:"replicas,omitempty"` // pointer: an explicit 0 must survive omitempty, or it defaults back to 1

	// accelerator selects the GPU type and how many GPUs each pod gets.
	// +required
	Accelerator AcceleratorSpec `json:"accelerator"`

	// engine tunes the vLLM server.
	// +optional
	Engine EngineSpec `json:"engine,omitzero"`
}

// ModelSource identifies where model weights come from. Exactly one source
// is set. v1alpha1 supports Hugging Face only; more sources are planned, which
// is why this is a struct of pointers.
type ModelSource struct {
	// huggingFace downloads the model from the Hugging Face Hub.
	// +required
	HuggingFace *HuggingFaceSource `json:"huggingFace,omitempty"`
}

// HuggingFaceSource is a model repository on the Hugging Face Hub.
type HuggingFaceSource struct {
	// id is the repository, for example "Qwen/Qwen2.5-0.5B-Instruct".
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)?$`
	// +required
	ID string `json:"id"`

	// revision pins a branch, tag or commit hash. Pinning a commit makes
	// deployments reproducible; when empty, the repository's default branch
	// is used.
	// +kubebuilder:validation:MaxLength=256
	// +optional
	Revision string `json:"revision,omitempty"`

	// tokenSecretRef selects a key in a Secret in the same namespace that
	// holds a Hugging Face access token. Required for gated models.
	// +kubebuilder:validation:XValidation:rule="has(self.name) && size(self.name) > 0",message="tokenSecretRef.name must be set"
	// +optional
	TokenSecretRef *corev1.SecretKeySelector `json:"tokenSecretRef,omitempty"`
}

// AcceleratorSpec selects the GPUs each serving pod runs on.
type AcceleratorSpec struct {
	// type is the GKE accelerator type.
	// +required
	Type AcceleratorType `json:"type"`

	// count is the number of GPUs per pod, all on one node. It also sets
	// vLLM's tensor parallel size. Defaults to 1.
	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=8
	// +optional
	Count int32 `json:"count,omitempty"`
}

// EngineSpec tunes the vLLM server.
type EngineSpec struct {
	// image overrides the vLLM container image. When empty, the operator uses
	// its pinned default.
	// +kubebuilder:validation:MaxLength=512
	// +optional
	Image string `json:"image,omitempty"`

	// maxModelLen caps the context length in tokens, which bounds KV-cache
	// memory. When unset, vLLM uses the model's maximum.
	// +kubebuilder:validation:Minimum=1
	// +optional
	MaxModelLen *int32 `json:"maxModelLen,omitempty"`

	// extraArgs are appended to the vLLM command line after the flags the
	// operator sets. vLLM uses the last value of a repeated flag, so these
	// can override operator defaults.
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	// +listType=atomic
	// +optional
	ExtraArgs []string `json:"extraArgs,omitempty"`
}

// ModelDeploymentStatus defines the observed state of ModelDeployment.
type ModelDeploymentStatus struct {
	// observedGeneration is the metadata.generation this status describes.
	// When it is lower than metadata.generation, the controller has not yet
	// acted on the latest spec.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// readyReplicas is the number of pods ready to serve requests.
	// +optional
	ReadyReplicas int32 `json:"readyReplicas,omitempty"`

	// endpoint is the in-cluster base URL of the OpenAI-compatible API, for
	// example http://qwen-small.default.svc:8000.
	// +optional
	Endpoint string `json:"endpoint,omitempty"`

	// conditions represent the current state of the ModelDeployment:
	// - "Available": enough replicas are ready to serve requests
	// - "Progressing": a rollout or model load is underway
	// - "Degraded": something needs attention, such as no GPU capacity
	//
	// The status of each condition is one of True, False, or Unknown.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=mdep,categories=keelwork
// +kubebuilder:validation:XValidation:rule="size(self.metadata.name) <= 63",message="metadata.name must be at most 63 characters, because it is also the Service name"
// +kubebuilder:printcolumn:name="Model",type=string,JSONPath=`.spec.model.huggingFace.id`
// +kubebuilder:printcolumn:name="Accelerator",type=string,JSONPath=`.spec.accelerator.type`
// +kubebuilder:printcolumn:name="GPUs",type=integer,JSONPath=`.spec.accelerator.count`,priority=1
// +kubebuilder:printcolumn:name="Desired",type=integer,JSONPath=`.spec.replicas`
// +kubebuilder:printcolumn:name="Ready",type=integer,JSONPath=`.status.readyReplicas`
// +kubebuilder:printcolumn:name="Available",type=string,JSONPath=`.status.conditions[?(@.type=="Available")].status`
// +kubebuilder:printcolumn:name="Endpoint",type=string,JSONPath=`.status.endpoint`,priority=1
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ModelDeployment serves a model with vLLM on GPU nodes. The operator creates
// a Deployment and a Service for it and reports progress in status.conditions.
type ModelDeployment struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of ModelDeployment
	// +required
	Spec ModelDeploymentSpec `json:"spec"`

	// status defines the observed state of ModelDeployment
	// +optional
	Status ModelDeploymentStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// ModelDeploymentList contains a list of ModelDeployment
type ModelDeploymentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []ModelDeployment `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &ModelDeployment{}, &ModelDeploymentList{})
		return nil
	})
}
