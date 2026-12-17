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
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	servingv1alpha1 "github.com/jjones0293/model-operator/api/v1alpha1"
	"github.com/jjones0293/model-operator/internal/builders"
)

// envtest runs an API server and etcd but no controllers, scheduler or
// kubelet: no pods start and nothing is garbage-collected. These tests call
// Reconcile directly and simulate cluster behavior by writing status.
var _ = Describe("ModelDeployment controller", func() {
	var (
		namespace  string
		reconciler *ModelDeploymentReconciler
		md         *servingv1alpha1.ModelDeployment
		key        client.ObjectKey
	)

	reconcileOnce := func() {
		GinkgoHelper()
		_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: key})
		Expect(err).NotTo(HaveOccurred())
	}

	condition := func(condType string) *metav1.Condition {
		GinkgoHelper()
		fresh := &servingv1alpha1.ModelDeployment{}
		Expect(k8sClient.Get(ctx, key, fresh)).To(Succeed())
		c := meta.FindStatusCondition(fresh.Status.Conditions, condType)
		Expect(c).NotTo(BeNil(), "condition %s missing", condType)
		return c
	}

	BeforeEach(func() {
		// A namespace per test keeps names from colliding, since envtest
		// never deletes anything.
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "mdep-"}}
		Expect(k8sClient.Create(ctx, ns)).To(Succeed())
		namespace = ns.Name

		reconciler = &ModelDeploymentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		md = &servingv1alpha1.ModelDeployment{
			ObjectMeta: metav1.ObjectMeta{Name: testName, Namespace: namespace},
			Spec: servingv1alpha1.ModelDeploymentSpec{
				Model: servingv1alpha1.ModelSource{
					HuggingFace: &servingv1alpha1.HuggingFaceSource{ID: testModelID},
				},
				Accelerator: servingv1alpha1.AcceleratorSpec{Type: servingv1alpha1.AcceleratorNvidiaL4},
			},
		}
		Expect(k8sClient.Create(ctx, md)).To(Succeed())
		key = client.ObjectKeyFromObject(md)
	})

	It("creates a Deployment and Service owned by the ModelDeployment", func() {
		reconcileOnce()

		deploy := &appsv1.Deployment{}
		Expect(k8sClient.Get(ctx, key, deploy)).To(Succeed())
		Expect(metav1.IsControlledBy(deploy, md)).To(BeTrue(), "Deployment should be controlled by the ModelDeployment")
		Expect(deploy.Spec.Replicas).To(HaveValue(Equal(int32(1))))
		Expect(deploy.Spec.Template.Spec.Containers).To(HaveLen(1))
		Expect(deploy.Spec.Template.Spec.Containers[0].Image).To(Equal(builders.DefaultImage))

		svc := &corev1.Service{}
		Expect(k8sClient.Get(ctx, key, svc)).To(Succeed())
		Expect(metav1.IsControlledBy(svc, md)).To(BeTrue(), "Service should be controlled by the ModelDeployment")
		Expect(svc.Spec.Selector).To(Equal(builders.SelectorLabels(md)))
		Expect(svc.Spec.ClusterIP).NotTo(BeEmpty())
	})

	It("reports status for a new rollout", func() {
		reconcileOnce()

		fresh := &servingv1alpha1.ModelDeployment{}
		Expect(k8sClient.Get(ctx, key, fresh)).To(Succeed())
		Expect(fresh.Status.ObservedGeneration).To(Equal(fresh.Generation))
		Expect(fresh.Status.Endpoint).To(Equal(builders.Endpoint(fresh)))
		Expect(condition(servingv1alpha1.ConditionTypeAvailable).Reason).To(Equal(servingv1alpha1.ReasonReplicasNotReady))
		Expect(condition(servingv1alpha1.ConditionTypeProgressing).Reason).To(Equal(servingv1alpha1.ReasonRollingOut))
		Expect(condition(servingv1alpha1.ConditionTypeDegraded).Status).To(Equal(metav1.ConditionFalse))
	})

	It("updates the Deployment when the spec changes", func() {
		reconcileOnce()

		Expect(k8sClient.Get(ctx, key, md)).To(Succeed())
		md.Spec.Replicas = new(int32(3))
		md.Spec.Engine.ExtraArgs = []string{"--enable-prefix-caching"}
		Expect(k8sClient.Update(ctx, md)).To(Succeed())
		reconcileOnce()

		deploy := &appsv1.Deployment{}
		Expect(k8sClient.Get(ctx, key, deploy)).To(Succeed())
		Expect(deploy.Spec.Replicas).To(HaveValue(Equal(int32(3))))
		Expect(deploy.Spec.Template.Spec.Containers[0].Args).To(ContainElement("--enable-prefix-caching"))
	})

	It("doesn't update the Deployment when nothing changed", func() {
		reconcileOnce()
		deploy := &appsv1.Deployment{}
		Expect(k8sClient.Get(ctx, key, deploy)).To(Succeed())
		before := deploy.ResourceVersion

		reconcileOnce()
		Expect(k8sClient.Get(ctx, key, deploy)).To(Succeed())
		Expect(deploy.ResourceVersion).To(Equal(before))
	})

	It("reports Available once the Deployment's replicas are available", func() {
		reconcileOnce()

		deploy := &appsv1.Deployment{}
		Expect(k8sClient.Get(ctx, key, deploy)).To(Succeed())
		deploy.Status = appsv1.DeploymentStatus{
			ObservedGeneration: deploy.Generation,
			Replicas:           1,
			UpdatedReplicas:    1,
			ReadyReplicas:      1,
			AvailableReplicas:  1,
		}
		Expect(k8sClient.Status().Update(ctx, deploy)).To(Succeed())
		reconcileOnce()

		Expect(condition(servingv1alpha1.ConditionTypeAvailable).Status).To(Equal(metav1.ConditionTrue))
		Expect(condition(servingv1alpha1.ConditionTypeProgressing).Reason).To(Equal(servingv1alpha1.ReasonRolloutComplete))

		fresh := &servingv1alpha1.ModelDeployment{}
		Expect(k8sClient.Get(ctx, key, fresh)).To(Succeed())
		Expect(fresh.Status.ReadyReplicas).To(Equal(int32(1)))
	})

	It("reports InsufficientGPUCapacity when a pod can't get a GPU", func() {
		reconcileOnce()

		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: testPodName, Namespace: namespace, Labels: builders.SelectorLabels(md)},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: builders.ContainerName, Image: builders.DefaultImage}}},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		pod.Status = corev1.PodStatus{
			Phase: corev1.PodPending,
			Conditions: []corev1.PodCondition{{
				Type:    corev1.PodScheduled,
				Status:  corev1.ConditionFalse,
				Reason:  corev1.PodReasonUnschedulable,
				Message: gpuShortageMessage,
			}},
		}
		Expect(k8sClient.Status().Update(ctx, pod)).To(Succeed())
		reconcileOnce()

		degraded := condition(servingv1alpha1.ConditionTypeDegraded)
		Expect(degraded.Status).To(Equal(metav1.ConditionTrue))
		Expect(degraded.Reason).To(Equal(servingv1alpha1.ReasonInsufficientGPUCapacity))
		Expect(degraded.Message).To(ContainSubstring(testPodName))
	})

	It("does nothing for a ModelDeployment that no longer exists", func() {
		Expect(k8sClient.Delete(ctx, md)).To(Succeed())
		reconcileOnce()

		Expect(k8sClient.Get(ctx, key, &appsv1.Deployment{})).NotTo(Succeed())
	})
})
