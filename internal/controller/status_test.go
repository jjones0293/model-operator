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
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	servingv1alpha1 "github.com/jjones0293/model-operator/api/v1alpha1"
	"github.com/jjones0293/model-operator/internal/builders"
)

// Shared by the tests in this package.
const (
	testModelID        = "Qwen/Qwen2.5-0.5B-Instruct"
	testName           = "qwen"
	testNamespace      = "models"
	testPodName        = "qwen-abc"
	gpuShortageMessage = "0/3 nodes are available: 3 Insufficient nvidia.com/gpu."
)

func statusTestModelDeployment(replicas int32) *servingv1alpha1.ModelDeployment {
	return &servingv1alpha1.ModelDeployment{
		ObjectMeta: metav1.ObjectMeta{Name: testName, Namespace: testNamespace, Generation: 2},
		Spec:       servingv1alpha1.ModelDeploymentSpec{Replicas: &replicas},
	}
}

// deploymentWith returns a Deployment whose status reports the given counts,
// as observed for its current generation.
func deploymentWith(replicas, updated, ready, available int32, conditions ...appsv1.DeploymentCondition) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Generation: 1},
		Status: appsv1.DeploymentStatus{
			ObservedGeneration: 1,
			Replicas:           replicas,
			UpdatedReplicas:    updated,
			ReadyReplicas:      ready,
			AvailableReplicas:  available,
			Conditions:         conditions,
		},
	}
}

func unschedulablePod(message string) corev1.Pod {
	return corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: testPodName},
		Status: corev1.PodStatus{
			Phase: corev1.PodPending,
			Conditions: []corev1.PodCondition{{
				Type:    corev1.PodScheduled,
				Status:  corev1.ConditionFalse,
				Reason:  corev1.PodReasonUnschedulable,
				Message: message,
			}},
		},
	}
}

func podWithContainer(state corev1.ContainerState, ready bool) corev1.Pod {
	return corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: testPodName},
		Status: corev1.PodStatus{
			ContainerStatuses: []corev1.ContainerStatus{{Name: builders.ContainerName, State: state, Ready: ready}},
		},
	}
}

func waitingPod(reason string) corev1.Pod {
	return podWithContainer(corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason}}, false)
}

type wantCondition struct {
	status metav1.ConditionStatus
	reason string
}

func TestUpdateStatusConditions(t *testing.T) {
	deadlineExceeded := appsv1.DeploymentCondition{
		Type:   appsv1.DeploymentProgressing,
		Status: corev1.ConditionFalse,
		Reason: deploymentProgressDeadlineExceeded,
	}
	loading := podWithContainer(corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}, false)

	tests := []struct {
		name     string
		replicas int32
		deploy   *appsv1.Deployment
		pods     []corev1.Pod
		want     map[string]wantCondition
	}{
		{
			name:     "new deployment with no pods yet",
			replicas: 1,
			deploy:   &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Generation: 1}},
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeAvailable:   {metav1.ConditionFalse, servingv1alpha1.ReasonReplicasNotReady},
				servingv1alpha1.ConditionTypeProgressing: {metav1.ConditionTrue, servingv1alpha1.ReasonRollingOut},
				servingv1alpha1.ConditionTypeDegraded:    {metav1.ConditionFalse, servingv1alpha1.ReasonAsExpected},
			},
		},
		{
			name:     "all replicas available",
			replicas: 2,
			deploy:   deploymentWith(2, 2, 2, 2),
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeAvailable:   {metav1.ConditionTrue, servingv1alpha1.ReasonMinimumReplicasAvailable},
				servingv1alpha1.ConditionTypeProgressing: {metav1.ConditionFalse, servingv1alpha1.ReasonRolloutComplete},
				servingv1alpha1.ConditionTypeDegraded:    {metav1.ConditionFalse, servingv1alpha1.ReasonAsExpected},
			},
		},
		{
			name:     "scaled to zero",
			replicas: 0,
			deploy:   deploymentWith(0, 0, 0, 0),
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeAvailable:   {metav1.ConditionTrue, servingv1alpha1.ReasonScaledToZero},
				servingv1alpha1.ConditionTypeProgressing: {metav1.ConditionFalse, servingv1alpha1.ReasonRolloutComplete},
			},
		},
		{
			name:     "no GPU capacity",
			replicas: 1,
			deploy:   deploymentWith(1, 1, 0, 0),
			pods:     []corev1.Pod{unschedulablePod(gpuShortageMessage)},
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeAvailable:   {metav1.ConditionFalse, servingv1alpha1.ReasonReplicasNotReady},
				servingv1alpha1.ConditionTypeProgressing: {metav1.ConditionTrue, servingv1alpha1.ReasonRollingOut},
				servingv1alpha1.ConditionTypeDegraded:    {metav1.ConditionTrue, servingv1alpha1.ReasonInsufficientGPUCapacity},
			},
		},
		{
			name:     "unschedulable for another reason",
			replicas: 1,
			deploy:   deploymentWith(1, 1, 0, 0),
			pods:     []corev1.Pod{unschedulablePod("0/3 nodes are available: 3 node(s) didn't match Pod's node affinity/selector.")},
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeDegraded: {metav1.ConditionTrue, servingv1alpha1.ReasonUnschedulable},
			},
		},
		{
			name:     "image can't be pulled",
			replicas: 1,
			deploy:   deploymentWith(1, 1, 0, 0),
			pods:     []corev1.Pod{waitingPod(waitingImagePullBackOff)},
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeDegraded: {metav1.ConditionTrue, servingv1alpha1.ReasonImagePullFailed},
			},
		},
		{
			name:     "engine crash-looping",
			replicas: 1,
			deploy:   deploymentWith(1, 1, 0, 0),
			pods:     []corev1.Pod{waitingPod(waitingCrashLoopBackOff)},
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeDegraded: {metav1.ConditionTrue, servingv1alpha1.ReasonEngineCrashLooping},
			},
		},
		{
			name:     "GPU shortage outranks a crash loop",
			replicas: 2,
			deploy:   deploymentWith(2, 2, 0, 0),
			pods:     []corev1.Pod{waitingPod(waitingCrashLoopBackOff), unschedulablePod(gpuShortageMessage)},
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeDegraded: {metav1.ConditionTrue, servingv1alpha1.ReasonInsufficientGPUCapacity},
			},
		},
		{
			name:     "model loading",
			replicas: 1,
			deploy:   deploymentWith(1, 1, 0, 0),
			pods:     []corev1.Pod{loading},
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeProgressing: {metav1.ConditionTrue, servingv1alpha1.ReasonLoadingModel},
				servingv1alpha1.ConditionTypeDegraded:    {metav1.ConditionFalse, servingv1alpha1.ReasonAsExpected},
			},
		},
		{
			name:     "rollout stalled past its deadline",
			replicas: 1,
			deploy:   deploymentWith(1, 1, 0, 0, deadlineExceeded),
			want: map[string]wantCondition{
				servingv1alpha1.ConditionTypeProgressing: {metav1.ConditionFalse, servingv1alpha1.ReasonProgressDeadlineExceeded},
				servingv1alpha1.ConditionTypeDegraded:    {metav1.ConditionTrue, servingv1alpha1.ReasonProgressDeadlineExceeded},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			md := statusTestModelDeployment(tt.replicas)
			updateStatus(md, tt.deploy, tt.pods)
			for condType, want := range tt.want {
				got := meta.FindStatusCondition(md.Status.Conditions, condType)
				if got == nil {
					t.Fatalf("condition %s missing; conditions = %+v", condType, md.Status.Conditions)
				}
				if got.Status != want.status || got.Reason != want.reason {
					t.Errorf("%s = %s/%s, want %s/%s (message %q)", condType, got.Status, got.Reason, want.status, want.reason, got.Message)
				}
				if got.ObservedGeneration != md.Generation {
					t.Errorf("%s observedGeneration = %d, want %d", condType, got.ObservedGeneration, md.Generation)
				}
			}
		})
	}
}

func TestUpdateStatusFields(t *testing.T) {
	md := statusTestModelDeployment(2)
	updateStatus(md, deploymentWith(2, 2, 1, 1), nil)

	if md.Status.ObservedGeneration != md.Generation {
		t.Errorf("observedGeneration = %d, want %d", md.Status.ObservedGeneration, md.Generation)
	}
	if md.Status.ReadyReplicas != 1 {
		t.Errorf("readyReplicas = %d, want 1", md.Status.ReadyReplicas)
	}
	if want := builders.Endpoint(md); md.Status.Endpoint != want {
		t.Errorf("endpoint = %q, want %q", md.Status.Endpoint, want)
	}
	if got := len(md.Status.Conditions); got != 3 {
		t.Errorf("got %d conditions, want 3", got)
	}
}

func TestUpdateStatusKeepsTransitionTimeWhenUnchanged(t *testing.T) {
	md := statusTestModelDeployment(1)
	updateStatus(md, deploymentWith(1, 1, 1, 1), nil)

	before := meta.FindStatusCondition(md.Status.Conditions, servingv1alpha1.ConditionTypeAvailable).LastTransitionTime
	updateStatus(md, deploymentWith(1, 1, 1, 1), nil)
	after := meta.FindStatusCondition(md.Status.Conditions, servingv1alpha1.ConditionTypeAvailable).LastTransitionTime

	if !after.Equal(&before) {
		t.Errorf("lastTransitionTime changed from %v to %v without a status change", before, after)
	}
}

func TestPodToModelDeployment(t *testing.T) {
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name:      testPodName,
		Namespace: testNamespace,
		Labels:    map[string]string{builders.ModelDeploymentLabel: testName},
	}}
	reqs := podToModelDeployment(t.Context(), pod)
	if len(reqs) != 1 || reqs[0].Name != testName || reqs[0].Namespace != testNamespace {
		t.Errorf("requests = %+v, want models/qwen", reqs)
	}

	unrelated := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: testNamespace}}
	if reqs := podToModelDeployment(t.Context(), unrelated); len(reqs) != 0 {
		t.Errorf("requests for an unlabeled pod = %+v, want none", reqs)
	}
}

func TestPodCacheSelector(t *testing.T) {
	sel := PodCacheSelector()
	if !sel.Matches(labels.Set{builders.ModelDeploymentLabel: testName}) {
		t.Error("selector doesn't match a ModelDeployment pod")
	}
	if sel.Matches(labels.Set{"app": "something-else"}) {
		t.Error("selector matches an unrelated pod")
	}
}
