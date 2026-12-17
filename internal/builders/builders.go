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

// Package builders turns a ModelDeployment into the Kubernetes objects that
// serve it. Every function here is pure: no client, no I/O. The reconciler
// applies what these return, so their behavior is fully covered by unit tests.
package builders

import (
	"fmt"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	servingv1alpha1 "github.com/jjones0293/model-operator/api/v1alpha1"
)

const (
	// DefaultImage is the vLLM image used when spec.engine.image is empty.
	DefaultImage = "vllm/vllm-openai:v0.28.0"

	// ContainerName is the name of the vLLM container in serving pods.
	ContainerName = "vllm"
	// PortName names the vLLM HTTP port on the container and the Service.
	PortName = "http"
	// Port is where vLLM serves the OpenAI-compatible API.
	Port int32 = 8000

	// ModelDeploymentLabel is set on every object a ModelDeployment owns, with
	// the ModelDeployment's name as the value.
	ModelDeploymentLabel = "serving.keelwork.co/model-deployment"

	// GPUResource is the extended resource exposed by the NVIDIA device plugin.
	GPUResource corev1.ResourceName = "nvidia.com/gpu"
	// AcceleratorNodeLabel is the GKE node label that carries the GPU type.
	AcceleratorNodeLabel = "cloud.google.com/gke-accelerator"

	// HealthPath is vLLM's health endpoint.
	HealthPath = "/health"

	// StartupFailureThreshold times the probe period bounds how long a pod
	// may spend downloading and loading the model before the kubelet
	// restarts it: 180 x 10s = 30 minutes.
	StartupFailureThreshold int32 = 180

	// ProgressDeadlineSeconds replaces the Deployment default of 600s, which
	// is shorter than a cold start on a freshly provisioned GPU node.
	ProgressDeadlineSeconds int32 = 1800

	appName                 = "vllm"
	managerName             = "model-operator"
	probePeriodSeconds      = 10
	runtimeFailureThreshold = 3
	modelCacheVolume        = "model-cache"
	modelCachePath          = "/root/.cache/huggingface"
	shmVolume               = "dshm"
	shmPath                 = "/dev/shm"
)

// SelectorLabels are the labels that select a ModelDeployment's pods. They
// must never change for an existing object, because a Deployment's selector
// is immutable.
func SelectorLabels(md *servingv1alpha1.ModelDeployment) map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":     appName,
		"app.kubernetes.io/instance": md.Name,
		ModelDeploymentLabel:         md.Name,
	}
}

// Labels are set on every object a ModelDeployment owns: the selector labels
// plus app.kubernetes.io/managed-by.
func Labels(md *servingv1alpha1.ModelDeployment) map[string]string {
	labels := SelectorLabels(md)
	labels["app.kubernetes.io/managed-by"] = managerName
	return labels
}

// Endpoint is the in-cluster base URL of the model's OpenAI-compatible API.
// It uses the namespace-qualified service name rather than the full
// cluster.local form, so it works in clusters with a custom DNS domain.
func Endpoint(md *servingv1alpha1.ModelDeployment) string {
	return fmt.Sprintf("http://%s.%s.svc:%d", md.Name, md.Namespace, Port)
}

// Deployment returns the desired Deployment running vLLM for md. It has no
// owner reference; the reconciler sets that.
func Deployment(md *servingv1alpha1.ModelDeployment) *appsv1.Deployment {
	labels := Labels(md)
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      md.Name,
			Namespace: md.Namespace,
			Labels:    labels,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: new(replicas(md)),
			Selector: &metav1.LabelSelector{MatchLabels: SelectorLabels(md)},
			// A surge pod would need a spare GPU, which usually doesn't
			// exist, so roll by replacing one pod at a time instead.
			Strategy: appsv1.DeploymentStrategy{
				Type: appsv1.RollingUpdateDeploymentStrategyType,
				RollingUpdate: &appsv1.RollingUpdateDeployment{
					MaxSurge:       new(intstr.FromInt32(0)),
					MaxUnavailable: new(intstr.FromInt32(1)),
				},
			},
			ProgressDeadlineSeconds: new(ProgressDeadlineSeconds),
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       podSpec(md),
			},
		},
	}
}

// Service returns the desired ClusterIP Service in front of md's pods.
func Service(md *servingv1alpha1.ModelDeployment) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      md.Name,
			Namespace: md.Namespace,
			Labels:    Labels(md),
		},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Selector: SelectorLabels(md),
			Ports: []corev1.ServicePort{{
				Name:       PortName,
				Protocol:   corev1.ProtocolTCP,
				Port:       Port,
				TargetPort: intstr.FromString(PortName),
			}},
		},
	}
}

func podSpec(md *servingv1alpha1.ModelDeployment) corev1.PodSpec {
	return corev1.PodSpec{
		NodeSelector: map[string]string{
			AcceleratorNodeLabel: string(md.Spec.Accelerator.Type),
		},
		// GKE taints GPU node pools so that only pods requesting GPUs land there.
		Tolerations: []corev1.Toleration{{
			Key:      string(GPUResource),
			Operator: corev1.TolerationOpExists,
			Effect:   corev1.TaintEffectNoSchedule,
		}},
		Containers: []corev1.Container{container(md)},
		Volumes: []corev1.Volume{
			{
				// vLLM uses shared memory between processes; the container
				// default of 64Mi is far too small.
				Name: shmVolume,
				VolumeSource: corev1.VolumeSource{
					EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory},
				},
			},
			{
				// Per-pod download cache, replaced by a shared cache in v0.4.
				Name:         modelCacheVolume,
				VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
			},
		},
	}
}

func container(md *servingv1alpha1.ModelDeployment) corev1.Container {
	return corev1.Container{
		Name:  ContainerName,
		Image: image(md),
		// Set explicitly so a change to the image's entrypoint can't break pods.
		Command: []string{"vllm", "serve"},
		Args:    args(md),
		Ports: []corev1.ContainerPort{{
			Name:          PortName,
			ContainerPort: Port,
			Protocol:      corev1.ProtocolTCP,
		}},
		Env: env(md),
		Resources: corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				GPUResource: *resource.NewQuantity(int64(gpuCount(md)), resource.DecimalSI),
			},
		},
		VolumeMounts: []corev1.VolumeMount{
			{Name: shmVolume, MountPath: shmPath},
			{Name: modelCacheVolume, MountPath: modelCachePath},
		},
		// The startup probe holds off liveness while the model downloads and
		// loads; without it, liveness would kill the pod mid-load.
		StartupProbe:   healthProbe(StartupFailureThreshold),
		ReadinessProbe: healthProbe(runtimeFailureThreshold),
		LivenessProbe:  healthProbe(runtimeFailureThreshold),
	}
}

// args builds the vLLM command line. Operator-managed flags come first and
// spec.engine.extraArgs last: vLLM takes the last value of a repeated flag,
// so users can override any default.
func args(md *servingv1alpha1.ModelDeployment) []string {
	hf := huggingFace(md)
	a := []string{
		hf.ID,
		"--host=0.0.0.0",
		"--port=" + strconv.Itoa(int(Port)),
		"--tensor-parallel-size=" + strconv.Itoa(int(gpuCount(md))),
	}
	if hf.Revision != "" {
		a = append(a, "--revision="+hf.Revision)
	}
	if n := md.Spec.Engine.MaxModelLen; n != nil {
		a = append(a, "--max-model-len="+strconv.Itoa(int(*n)))
	}
	return append(a, md.Spec.Engine.ExtraArgs...)
}

func env(md *servingv1alpha1.ModelDeployment) []corev1.EnvVar {
	vars := []corev1.EnvVar{{Name: "HF_HOME", Value: modelCachePath}}
	if ref := huggingFace(md).TokenSecretRef; ref != nil {
		vars = append(vars, corev1.EnvVar{
			Name:      "HF_TOKEN",
			ValueFrom: &corev1.EnvVarSource{SecretKeyRef: ref.DeepCopy()},
		})
	}
	return vars
}

func healthProbe(failureThreshold int32) *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			HTTPGet: &corev1.HTTPGetAction{
				Path: HealthPath,
				Port: intstr.FromString(PortName),
			},
		},
		PeriodSeconds:    probePeriodSeconds,
		FailureThreshold: failureThreshold,
	}
}

func image(md *servingv1alpha1.ModelDeployment) string {
	if md.Spec.Engine.Image != "" {
		return md.Spec.Engine.Image
	}
	return DefaultImage
}

// replicas applies the API default. The API server sets it on admission, but
// builders also run on objects that never went through admission (tests).
func replicas(md *servingv1alpha1.ModelDeployment) int32 {
	if md.Spec.Replicas == nil {
		return 1
	}
	return *md.Spec.Replicas
}

func gpuCount(md *servingv1alpha1.ModelDeployment) int32 {
	if md.Spec.Accelerator.Count < 1 {
		return 1
	}
	return md.Spec.Accelerator.Count
}

// huggingFace returns the Hugging Face source, or an empty one if it's
// missing. Admission rejects that case; this keeps a malformed object from
// panicking the controller.
func huggingFace(md *servingv1alpha1.ModelDeployment) servingv1alpha1.HuggingFaceSource {
	if md.Spec.Model.HuggingFace == nil {
		return servingv1alpha1.HuggingFaceSource{}
	}
	return *md.Spec.Model.HuggingFace
}
