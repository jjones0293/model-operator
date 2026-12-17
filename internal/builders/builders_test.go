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

package builders

import (
	"maps"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	servingv1alpha1 "github.com/jjones0293/model-operator/api/v1alpha1"
)

const (
	testModelID    = "Qwen/Qwen2.5-0.5B-Instruct"
	testName       = "qwen"
	testNamespace  = "models"
	testSecretName = "hf"
	testSecretKey  = "token"
)

// newModelDeployment returns a minimal valid ModelDeployment, as it looks
// after admission (defaults applied), with optional changes.
func newModelDeployment(mutate ...func(*servingv1alpha1.ModelDeployment)) *servingv1alpha1.ModelDeployment {
	md := &servingv1alpha1.ModelDeployment{
		ObjectMeta: metav1.ObjectMeta{Name: testName, Namespace: testNamespace},
		Spec: servingv1alpha1.ModelDeploymentSpec{
			Model: servingv1alpha1.ModelSource{
				HuggingFace: &servingv1alpha1.HuggingFaceSource{ID: testModelID},
			},
			Replicas: ptr.To[int32](1),
			Accelerator: servingv1alpha1.AcceleratorSpec{
				Type:  servingv1alpha1.AcceleratorNvidiaL4,
				Count: 1,
			},
		},
	}
	for _, m := range mutate {
		m(md)
	}
	return md
}

func vllmContainer(t *testing.T, d *appsv1.Deployment) corev1.Container {
	t.Helper()
	containers := d.Spec.Template.Spec.Containers
	if len(containers) != 1 || containers[0].Name != ContainerName {
		t.Fatalf("want exactly one %q container, got %+v", ContainerName, containers)
	}
	return containers[0]
}

func findEnv(c corev1.Container, name string) *corev1.EnvVar {
	for i := range c.Env {
		if c.Env[i].Name == name {
			return &c.Env[i]
		}
	}
	return nil
}

func gpuLimit(c corev1.Container) int64 {
	q := c.Resources.Limits[GPUResource]
	return q.Value()
}

func TestDeploymentMetadataAndSelector(t *testing.T) {
	md := newModelDeployment()
	d := Deployment(md)

	if d.Name != testName || d.Namespace != testNamespace {
		t.Errorf("name/namespace = %s/%s, want models/qwen", d.Namespace, d.Name)
	}
	if got := ptr.Deref(d.Spec.Replicas, -1); got != 1 {
		t.Errorf("replicas = %d, want 1", got)
	}
	// The selector must match the pod template, or the API server rejects the Deployment.
	selector := d.Spec.Selector.MatchLabels
	if !maps.Equal(selector, SelectorLabels(md)) {
		t.Errorf("selector = %v, want %v", selector, SelectorLabels(md))
	}
	for k, v := range selector {
		if d.Spec.Template.Labels[k] != v {
			t.Errorf("template label %s = %q, want %q to match the selector", k, d.Spec.Template.Labels[k], v)
		}
	}
}

func TestDeploymentGPUScheduling(t *testing.T) {
	d := Deployment(newModelDeployment())
	pod := d.Spec.Template.Spec

	if got := pod.NodeSelector[AcceleratorNodeLabel]; got != "nvidia-l4" {
		t.Errorf("node selector %s = %q, want nvidia-l4", AcceleratorNodeLabel, got)
	}
	hasGPUToleration := slices.ContainsFunc(pod.Tolerations, func(tol corev1.Toleration) bool {
		return tol.Key == "nvidia.com/gpu" && tol.Operator == corev1.TolerationOpExists && tol.Effect == corev1.TaintEffectNoSchedule
	})
	if !hasGPUToleration {
		t.Errorf("tolerations = %+v, want one for %s", pod.Tolerations, GPUResource)
	}
	if got := gpuLimit(vllmContainer(t, d)); got != 1 {
		t.Errorf("GPU limit = %d, want 1", got)
	}
	// Never surge: a surge pod needs a spare GPU.
	ru := d.Spec.Strategy.RollingUpdate
	if ru == nil || ru.MaxSurge == nil || ru.MaxUnavailable == nil {
		t.Fatalf("rolling update = %+v, want maxSurge and maxUnavailable set", ru)
	}
	if ru.MaxSurge.IntValue() != 0 || ru.MaxUnavailable.IntValue() != 1 {
		t.Errorf("rolling update = %s/%s, want maxSurge 0 and maxUnavailable 1", ru.MaxSurge.String(), ru.MaxUnavailable.String())
	}
	if got := ptr.Deref(d.Spec.ProgressDeadlineSeconds, 0); got != ProgressDeadlineSeconds {
		t.Errorf("progressDeadlineSeconds = %d, want %d", got, ProgressDeadlineSeconds)
	}
}

func TestDeploymentContainer(t *testing.T) {
	c := vllmContainer(t, Deployment(newModelDeployment()))

	if c.Image != DefaultImage {
		t.Errorf("image = %q, want %q", c.Image, DefaultImage)
	}
	if !slices.Equal(c.Command, []string{"vllm", "serve"}) {
		t.Errorf("command = %v, want [vllm serve]", c.Command)
	}
	wantArgs := []string{testModelID, "--host=0.0.0.0", "--port=8000", "--tensor-parallel-size=1"}
	if !slices.Equal(c.Args, wantArgs) {
		t.Errorf("args = %v, want %v", c.Args, wantArgs)
	}
	if len(c.Ports) != 1 || c.Ports[0].Name != PortName || c.Ports[0].ContainerPort != Port || c.Ports[0].Protocol != corev1.ProtocolTCP {
		t.Errorf("ports = %+v, want one TCP port %s on %d", c.Ports, PortName, Port)
	}
	if e := findEnv(c, "HF_HOME"); e == nil || e.Value != modelCachePath {
		t.Errorf("HF_HOME = %+v, want %s", e, modelCachePath)
	}
	if e := findEnv(c, "HF_TOKEN"); e != nil {
		t.Errorf("HF_TOKEN set without tokenSecretRef: %+v", e)
	}
}

func TestDeploymentProbes(t *testing.T) {
	c := vllmContainer(t, Deployment(newModelDeployment()))
	probes := map[string]*corev1.Probe{"startup": c.StartupProbe, "readiness": c.ReadinessProbe, "liveness": c.LivenessProbe}

	for name, p := range probes {
		if p == nil || p.HTTPGet == nil {
			t.Fatalf("%s probe = %+v, want an HTTP GET probe", name, p)
		}
		if p.HTTPGet.Path != HealthPath || p.HTTPGet.Port != intstr.FromString(PortName) {
			t.Errorf("%s probe = GET %s on %s, want GET %s on %s", name, p.HTTPGet.Path, p.HTTPGet.Port.String(), HealthPath, PortName)
		}
	}
	// Model loads take minutes; the startup probe must allow for that.
	if got := c.StartupProbe.FailureThreshold * c.StartupProbe.PeriodSeconds; got < 1800 {
		t.Errorf("startup probe allows %ds, want at least 1800s for model load", got)
	}
}

func TestDeploymentSharedMemory(t *testing.T) {
	d := Deployment(newModelDeployment())

	var shm *corev1.Volume
	for i := range d.Spec.Template.Spec.Volumes {
		if v := &d.Spec.Template.Spec.Volumes[i]; v.Name == shmVolume {
			shm = v
		}
	}
	if shm == nil || shm.EmptyDir == nil || shm.EmptyDir.Medium != corev1.StorageMediumMemory {
		t.Errorf("shm volume = %+v, want a memory-backed emptyDir", shm)
	}
	hasShmMount := slices.ContainsFunc(vllmContainer(t, d).VolumeMounts, func(m corev1.VolumeMount) bool {
		return m.Name == shmVolume && m.MountPath == "/dev/shm"
	})
	if !hasShmMount {
		t.Errorf("want volume %s mounted at /dev/shm", shmVolume)
	}
}

func TestDeploymentSpecFields(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*servingv1alpha1.ModelDeployment)
		check  func(t *testing.T, d *appsv1.Deployment)
	}{
		{
			name: "replicas 0 is kept, not defaulted",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Replicas = ptr.To[int32](0)
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				if got := ptr.Deref(d.Spec.Replicas, -1); got != 0 {
					t.Errorf("replicas = %d, want 0", got)
				}
			},
		},
		{
			name: "unset replicas defaults to 1",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Replicas = nil
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				if got := ptr.Deref(d.Spec.Replicas, -1); got != 1 {
					t.Errorf("replicas = %d, want 1", got)
				}
			},
		},
		{
			name: "GPU count sets the limit and tensor parallel size",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Accelerator.Count = 4
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				c := vllmContainer(t, d)
				if got := gpuLimit(c); got != 4 {
					t.Errorf("GPU limit = %d, want 4", got)
				}
				if !slices.Contains(c.Args, "--tensor-parallel-size=4") {
					t.Errorf("args = %v, want --tensor-parallel-size=4", c.Args)
				}
			},
		},
		{
			name: "accelerator type sets the node selector",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Accelerator.Type = servingv1alpha1.AcceleratorNvidiaA10080GB
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				if got := d.Spec.Template.Spec.NodeSelector[AcceleratorNodeLabel]; got != "nvidia-a100-80gb" {
					t.Errorf("node selector = %q, want nvidia-a100-80gb", got)
				}
			},
		},
		{
			name: "revision and maxModelLen become flags",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Model.HuggingFace.Revision = "abc123"
				md.Spec.Engine.MaxModelLen = ptr.To[int32](4096)
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				c := vllmContainer(t, d)
				for _, want := range []string{"--revision=abc123", "--max-model-len=4096"} {
					if !slices.Contains(c.Args, want) {
						t.Errorf("args = %v, want %s", c.Args, want)
					}
				}
			},
		},
		{
			name: "extraArgs come last so they can override defaults",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Engine.MaxModelLen = ptr.To[int32](4096)
				md.Spec.Engine.ExtraArgs = []string{"--max-model-len=8192", "--enable-prefix-caching"}
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				c := vllmContainer(t, d)
				tail := c.Args[len(c.Args)-2:]
				if !slices.Equal(tail, []string{"--max-model-len=8192", "--enable-prefix-caching"}) {
					t.Errorf("args = %v, want extraArgs at the end", c.Args)
				}
			},
		},
		{
			name: "custom image overrides the default",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Engine.Image = "example.com/vllm:custom"
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				if got := vllmContainer(t, d).Image; got != "example.com/vllm:custom" {
					t.Errorf("image = %q, want example.com/vllm:custom", got)
				}
			},
		},
		{
			name: "tokenSecretRef becomes HF_TOKEN from the Secret",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Model.HuggingFace.TokenSecretRef = &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: testSecretName},
					Key:                  testSecretKey,
				}
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				e := findEnv(vllmContainer(t, d), "HF_TOKEN")
				if e == nil || e.ValueFrom == nil || e.ValueFrom.SecretKeyRef == nil {
					t.Fatalf("HF_TOKEN = %+v, want a Secret reference", e)
				}
				if ref := e.ValueFrom.SecretKeyRef; ref.Name != testSecretName || ref.Key != testSecretKey {
					t.Errorf("HF_TOKEN secret = %s/%s, want hf/token", ref.Name, ref.Key)
				}
			},
		},
		{
			name: "missing Hugging Face source doesn't panic",
			mutate: func(md *servingv1alpha1.ModelDeployment) {
				md.Spec.Model.HuggingFace = nil
			},
			check: func(t *testing.T, d *appsv1.Deployment) {
				_ = vllmContainer(t, d)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, Deployment(newModelDeployment(tt.mutate)))
		})
	}
}

func TestDeploymentDoesNotShareStateWithInput(t *testing.T) {
	md := newModelDeployment(func(md *servingv1alpha1.ModelDeployment) {
		md.Spec.Model.HuggingFace.TokenSecretRef = &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: testSecretName},
			Key:                  testSecretKey,
		}
	})
	d := Deployment(md)
	findEnv(vllmContainer(t, d), "HF_TOKEN").ValueFrom.SecretKeyRef.Name = "changed"
	if md.Spec.Model.HuggingFace.TokenSecretRef.Name != testSecretName {
		t.Error("modifying the built Deployment changed the ModelDeployment")
	}
}

func TestService(t *testing.T) {
	md := newModelDeployment()
	s := Service(md)

	if s.Name != testName || s.Namespace != testNamespace {
		t.Errorf("name/namespace = %s/%s, want models/qwen", s.Namespace, s.Name)
	}
	if s.Spec.Type != corev1.ServiceTypeClusterIP {
		t.Errorf("type = %s, want ClusterIP", s.Spec.Type)
	}
	if !maps.Equal(s.Spec.Selector, SelectorLabels(md)) {
		t.Errorf("selector = %v, want %v", s.Spec.Selector, SelectorLabels(md))
	}
	if len(s.Spec.Ports) != 1 {
		t.Fatalf("ports = %+v, want one", s.Spec.Ports)
	}
	if p := s.Spec.Ports[0]; p.Port != Port || p.TargetPort != intstr.FromString(PortName) {
		t.Errorf("port = %+v, want %d -> %s", p, Port, PortName)
	}
}

func TestLabels(t *testing.T) {
	md := newModelDeployment()
	labels := Labels(md)
	for k, v := range SelectorLabels(md) {
		if labels[k] != v {
			t.Errorf("Labels()[%s] = %q, want selector label %q", k, labels[k], v)
		}
	}
	if labels["app.kubernetes.io/managed-by"] != "model-operator" {
		t.Errorf("managed-by = %q, want model-operator", labels["app.kubernetes.io/managed-by"])
	}
	if labels[ModelDeploymentLabel] != testName {
		t.Errorf("%s = %q, want qwen", ModelDeploymentLabel, labels[ModelDeploymentLabel])
	}
}

func TestEndpoint(t *testing.T) {
	if got, want := Endpoint(newModelDeployment()), "http://qwen.models.svc:8000"; got != want {
		t.Errorf("Endpoint() = %q, want %q", got, want)
	}
}
