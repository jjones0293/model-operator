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

package controller

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	servingv1alpha1 "github.com/jjones0293/model-operator/api/v1alpha1"
)

// These tests exercise the CRD schema itself (defaults, validation markers
// and CEL rules) against a real API server.
var _ = Describe("ModelDeployment API validation", func() {
	var namespace string

	BeforeEach(func() {
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "mdep-api-"}}
		Expect(k8sClient.Create(ctx, ns)).To(Succeed())
		namespace = ns.Name
	})

	valid := func() *servingv1alpha1.ModelDeployment {
		return &servingv1alpha1.ModelDeployment{
			ObjectMeta: metav1.ObjectMeta{Name: testName, Namespace: namespace},
			Spec: servingv1alpha1.ModelDeploymentSpec{
				Model: servingv1alpha1.ModelSource{
					HuggingFace: &servingv1alpha1.HuggingFaceSource{ID: testModelID},
				},
				Accelerator: servingv1alpha1.AcceleratorSpec{Type: servingv1alpha1.AcceleratorNvidiaL4},
			},
		}
	}

	It("applies defaults", func() {
		md := valid()
		Expect(k8sClient.Create(ctx, md)).To(Succeed())
		Expect(md.Spec.Replicas).To(HaveValue(Equal(int32(1))))
		Expect(md.Spec.Accelerator.Count).To(Equal(int32(1)))
	})

	It("keeps an explicit replicas: 0", func() {
		md := valid()
		md.Spec.Replicas = new(int32(0))
		Expect(k8sClient.Create(ctx, md)).To(Succeed())
		Expect(md.Spec.Replicas).To(HaveValue(Equal(int32(0))))
	})

	DescribeTable("rejects invalid specs",
		func(mutate func(*servingv1alpha1.ModelDeployment)) {
			md := valid()
			mutate(md)
			err := k8sClient.Create(ctx, md)
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "want an Invalid error, got %v", err)
		},
		Entry("an unknown accelerator", func(md *servingv1alpha1.ModelDeployment) {
			md.Spec.Accelerator.Type = "nvidia-h100"
		}),
		Entry("more than 8 GPUs", func(md *servingv1alpha1.ModelDeployment) {
			md.Spec.Accelerator.Count = 9
		}),
		Entry("negative replicas", func(md *servingv1alpha1.ModelDeployment) {
			md.Spec.Replicas = new(int32(-1))
		}),
		Entry("a missing Hugging Face source", func(md *servingv1alpha1.ModelDeployment) {
			md.Spec.Model.HuggingFace = nil
		}),
		Entry("an empty Hugging Face ID", func(md *servingv1alpha1.ModelDeployment) {
			md.Spec.Model.HuggingFace.ID = ""
		}),
		Entry("a malformed Hugging Face ID", func(md *servingv1alpha1.ModelDeployment) {
			md.Spec.Model.HuggingFace.ID = "not a/valid/id"
		}),
		Entry("a tokenSecretRef without a Secret name", func(md *servingv1alpha1.ModelDeployment) {
			md.Spec.Model.HuggingFace.TokenSecretRef = &corev1.SecretKeySelector{Key: "token"}
		}),
		Entry("a name longer than a Service name allows", func(md *servingv1alpha1.ModelDeployment) {
			md.Name = strings.Repeat("a", 64)
		}),
	)

	// A Go client drops count: 0 (the field is a plain int32 with omitempty),
	// and the API server then defaults it to 1. Sent explicitly, as kubectl
	// would from YAML, it must be rejected.
	It("rejects an explicit count: 0", func() {
		obj := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": servingv1alpha1.GroupVersion.String(),
			"kind":       "ModelDeployment",
			"metadata":   map[string]any{"name": "zero-gpus", "namespace": namespace},
			"spec": map[string]any{
				"model":       map[string]any{"huggingFace": map[string]any{"id": testModelID}},
				"accelerator": map[string]any{"type": "nvidia-l4", "count": int64(0)},
			},
		}}
		err := k8sClient.Create(ctx, obj)
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "want an Invalid error, got %v", err)
	})
})
