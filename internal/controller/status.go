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
	"fmt"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	servingv1alpha1 "github.com/jjones0293/model-operator/api/v1alpha1"
	"github.com/jjones0293/model-operator/internal/builders"
)

// Reasons set by other Kubernetes controllers that status reporting reacts to.
const (
	// deploymentProgressDeadlineExceeded is set on a Deployment's
	// Progressing condition when a rollout stalls.
	deploymentProgressDeadlineExceeded = "ProgressDeadlineExceeded"

	// Container waiting reasons set by the kubelet.
	waitingCrashLoopBackOff = "CrashLoopBackOff"
	waitingImagePullBackOff = "ImagePullBackOff"
	waitingErrImagePull     = "ErrImagePull"
	waitingInvalidImageName = "InvalidImageName"
)

// updateStatus sets md.Status from the Deployment and the pods it manages.
// It does no I/O, so every branch is unit-tested without a cluster.
func updateStatus(md *servingv1alpha1.ModelDeployment, deploy *appsv1.Deployment, pods []corev1.Pod) {
	desired := desiredReplicas(md)

	md.Status.ObservedGeneration = md.Generation
	md.Status.ReadyReplicas = deploy.Status.ReadyReplicas
	md.Status.Endpoint = builders.Endpoint(md)

	setCondition(md, availableCondition(desired, deploy))
	setCondition(md, progressingCondition(desired, deploy, pods))
	setCondition(md, degradedCondition(deploy, pods))
}

// setCondition stamps the generation and keeps lastTransitionTime unless the
// condition's status changed.
func setCondition(md *servingv1alpha1.ModelDeployment, c metav1.Condition) {
	c.ObservedGeneration = md.Generation
	meta.SetStatusCondition(&md.Status.Conditions, c)
}

func availableCondition(desired int32, deploy *appsv1.Deployment) metav1.Condition {
	available := deploy.Status.AvailableReplicas
	c := metav1.Condition{Type: servingv1alpha1.ConditionTypeAvailable}
	switch {
	case desired == 0:
		c.Status, c.Reason, c.Message = metav1.ConditionTrue, servingv1alpha1.ReasonScaledToZero, "Scaled to zero replicas"
	case available >= desired:
		c.Status, c.Reason = metav1.ConditionTrue, servingv1alpha1.ReasonMinimumReplicasAvailable
		c.Message = fmt.Sprintf("%d of %d replicas available", available, desired)
	default:
		c.Status, c.Reason = metav1.ConditionFalse, servingv1alpha1.ReasonReplicasNotReady
		c.Message = fmt.Sprintf("%d of %d replicas available", available, desired)
	}
	return c
}

func progressingCondition(desired int32, deploy *appsv1.Deployment, pods []corev1.Pod) metav1.Condition {
	c := metav1.Condition{Type: servingv1alpha1.ConditionTypeProgressing}
	switch {
	case progressDeadlineExceeded(deploy):
		c.Status, c.Reason = metav1.ConditionFalse, servingv1alpha1.ReasonProgressDeadlineExceeded
		c.Message = "The rollout did not finish within the progress deadline"
	case rolloutComplete(desired, deploy):
		c.Status, c.Reason, c.Message = metav1.ConditionFalse, servingv1alpha1.ReasonRolloutComplete, "Rollout complete"
	default:
		c.Status, c.Reason, c.Message = metav1.ConditionTrue, servingv1alpha1.ReasonRollingOut, "Waiting for the Deployment to roll out"
		if n := loadingPods(pods); n > 0 {
			c.Reason = servingv1alpha1.ReasonLoadingModel
			c.Message = fmt.Sprintf("%d pod(s) started and loading the model", n)
		}
	}
	return c
}

// degradedCondition reports the most actionable problem it finds, in this
// order: no GPU capacity, other scheduling failures, image pulls, a
// crash-looping engine, then a stalled rollout.
func degradedCondition(deploy *appsv1.Deployment, pods []corev1.Pod) metav1.Condition {
	c := metav1.Condition{Type: servingv1alpha1.ConditionTypeDegraded}
	if p := findProblem(pods); p != nil {
		c.Status, c.Reason, c.Message = metav1.ConditionTrue, p.reason, p.message
		return c
	}
	if progressDeadlineExceeded(deploy) {
		c.Status, c.Reason = metav1.ConditionTrue, servingv1alpha1.ReasonProgressDeadlineExceeded
		c.Message = "The rollout did not finish within the progress deadline; check the pods' events"
		return c
	}
	c.Status, c.Reason, c.Message = metav1.ConditionFalse, servingv1alpha1.ReasonAsExpected, "No problems detected"
	return c
}

type podProblem struct {
	priority int
	reason   string
	message  string
}

// findProblem returns the highest-priority problem across pods, or nil.
func findProblem(pods []corev1.Pod) *podProblem {
	var worst *podProblem
	for i := range pods {
		if pods[i].DeletionTimestamp != nil {
			continue
		}
		for _, p := range podProblems(&pods[i]) {
			if worst == nil || p.priority < worst.priority {
				worst = &p
			}
		}
	}
	return worst
}

func podProblems(pod *corev1.Pod) []podProblem {
	var problems []podProblem
	if msg, ok := unschedulableMessage(pod); ok {
		if strings.Contains(msg, "Insufficient "+string(builders.GPUResource)) {
			problems = append(problems, podProblem{0, servingv1alpha1.ReasonInsufficientGPUCapacity,
				fmt.Sprintf("Pod %s is waiting for a free GPU; if the cluster autoscaler is adding a node, this clears on its own: %s", pod.Name, msg)})
		} else {
			problems = append(problems, podProblem{1, servingv1alpha1.ReasonUnschedulable,
				fmt.Sprintf("Pod %s can't be scheduled: %s", pod.Name, msg)})
		}
	}
	for _, cs := range pod.Status.ContainerStatuses {
		w := cs.State.Waiting
		if w == nil {
			continue
		}
		switch w.Reason {
		case waitingErrImagePull, waitingImagePullBackOff, waitingInvalidImageName:
			problems = append(problems, podProblem{2, servingv1alpha1.ReasonImagePullFailed,
				fmt.Sprintf("Pod %s can't pull its image: %s", pod.Name, w.Message)})
		case waitingCrashLoopBackOff:
			problems = append(problems, podProblem{3, servingv1alpha1.ReasonEngineCrashLooping,
				fmt.Sprintf("Container %s in pod %s keeps crashing; check its logs", cs.Name, pod.Name)})
		}
	}
	return problems
}

func unschedulableMessage(pod *corev1.Pod) (string, bool) {
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason == corev1.PodReasonUnschedulable {
			return c.Message, true
		}
	}
	return "", false
}

// loadingPods counts pods whose vLLM container is running but not yet ready,
// which for this workload means the model is still loading.
func loadingPods(pods []corev1.Pod) int {
	n := 0
	for i := range pods {
		if pods[i].DeletionTimestamp != nil {
			continue
		}
		for _, cs := range pods[i].Status.ContainerStatuses {
			if cs.Name == builders.ContainerName && cs.State.Running != nil && !cs.Ready {
				n++
			}
		}
	}
	return n
}

func rolloutComplete(desired int32, deploy *appsv1.Deployment) bool {
	s := deploy.Status
	return s.ObservedGeneration >= deploy.Generation &&
		s.UpdatedReplicas == desired &&
		s.Replicas == desired &&
		s.AvailableReplicas == desired
}

func progressDeadlineExceeded(deploy *appsv1.Deployment) bool {
	for _, c := range deploy.Status.Conditions {
		if c.Type == appsv1.DeploymentProgressing && c.Status == corev1.ConditionFalse && c.Reason == deploymentProgressDeadlineExceeded {
			return true
		}
	}
	return false
}

func desiredReplicas(md *servingv1alpha1.ModelDeployment) int32 {
	if md.Spec.Replicas == nil {
		return 1
	}
	return *md.Spec.Replicas
}
