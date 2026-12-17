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
	"context"
	"fmt"
	"maps"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	servingv1alpha1 "github.com/jjones0293/model-operator/api/v1alpha1"
	"github.com/jjones0293/model-operator/internal/builders"
)

// ModelDeploymentReconciler reconciles a ModelDeployment object
type ModelDeploymentReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=serving.keelwork.co,resources=modeldeployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=serving.keelwork.co,resources=modeldeployments/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=serving.keelwork.co,resources=modeldeployments/finalizers,verbs=update
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=services,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch

// Reconcile makes a ModelDeployment's Deployment and Service match its spec,
// then reports what it observes in status. Deletion needs no handling: the
// children carry owner references, so the garbage collector removes them.
func (r *ModelDeploymentReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	md := &servingv1alpha1.ModelDeployment{}
	if err := r.Get(ctx, req.NamespacedName, md); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !md.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	deploy, err := r.reconcileDeployment(ctx, md)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("reconciling Deployment: %w", err)
	}
	if err := r.reconcileService(ctx, md); err != nil {
		return ctrl.Result{}, fmt.Errorf("reconciling Service: %w", err)
	}

	pods := &corev1.PodList{}
	if err := r.List(ctx, pods,
		client.InNamespace(md.Namespace),
		client.MatchingLabels(builders.SelectorLabels(md)),
	); err != nil {
		return ctrl.Result{}, fmt.Errorf("listing Pods: %w", err)
	}

	base := md.DeepCopy()
	updateStatus(md, deploy, pods.Items)
	if equality.Semantic.DeepEqual(base.Status, md.Status) {
		return ctrl.Result{}, nil
	}
	if err := r.Status().Patch(ctx, md, client.MergeFrom(base)); err != nil {
		return ctrl.Result{}, fmt.Errorf("updating status: %w", err)
	}
	return ctrl.Result{}, nil
}

// reconcileDeployment creates or updates md's Deployment and returns it as
// stored, including its status.
func (r *ModelDeploymentReconciler) reconcileDeployment(
	ctx context.Context, md *servingv1alpha1.ModelDeployment,
) (*appsv1.Deployment, error) {
	desired := builders.Deployment(md)
	deploy := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: desired.Name, Namespace: desired.Namespace}}

	op, err := controllerutil.CreateOrUpdate(ctx, r.Client, deploy, func() error {
		if deploy.Labels == nil {
			deploy.Labels = map[string]string{}
		}
		maps.Copy(deploy.Labels, desired.Labels)
		// The selector is immutable, so it is set only on creation.
		if deploy.CreationTimestamp.IsZero() {
			deploy.Spec.Selector = desired.Spec.Selector
		}
		deploy.Spec.Replicas = desired.Spec.Replicas
		deploy.Spec.Strategy = desired.Spec.Strategy
		deploy.Spec.ProgressDeadlineSeconds = desired.Spec.ProgressDeadlineSeconds
		// The API server fills in defaults the builder leaves unset (pull
		// policy, probe timeouts, ...). Replacing the template only when a
		// field we set differs keeps every reconcile from sending an update.
		if !equality.Semantic.DeepDerivative(desired.Spec.Template, deploy.Spec.Template) {
			deploy.Spec.Template = desired.Spec.Template
		}
		return controllerutil.SetControllerReference(md, deploy, r.Scheme)
	})
	if err != nil {
		return nil, err
	}
	if op != controllerutil.OperationResultNone {
		logf.FromContext(ctx).Info("Applied Deployment", "deployment", deploy.Name, "operation", op)
	}
	return deploy, nil
}

// reconcileService creates or updates md's Service. Only the fields the
// operator owns are set; clusterIP and the rest belong to the API server.
func (r *ModelDeploymentReconciler) reconcileService(ctx context.Context, md *servingv1alpha1.ModelDeployment) error {
	desired := builders.Service(md)
	svc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: desired.Name, Namespace: desired.Namespace}}

	op, err := controllerutil.CreateOrUpdate(ctx, r.Client, svc, func() error {
		if svc.Labels == nil {
			svc.Labels = map[string]string{}
		}
		maps.Copy(svc.Labels, desired.Labels)
		svc.Spec.Type = desired.Spec.Type
		svc.Spec.Selector = desired.Spec.Selector
		if !equality.Semantic.DeepDerivative(desired.Spec.Ports, svc.Spec.Ports) {
			svc.Spec.Ports = desired.Spec.Ports
		}
		return controllerutil.SetControllerReference(md, svc, r.Scheme)
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		logf.FromContext(ctx).Info("Applied Service", "service", svc.Name, "operation", op)
	}
	return nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *ModelDeploymentReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		// Ignore status-only updates to the ModelDeployment, including the
		// controller's own status patches.
		For(&servingv1alpha1.ModelDeployment{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		// Pods are owned by ReplicaSets, not by the ModelDeployment, so they
		// are mapped back through the label the builders set on them.
		Watches(&corev1.Pod{}, handler.EnqueueRequestsFromMapFunc(podToModelDeployment)).
		Named("modeldeployment").
		Complete(r)
}

func podToModelDeployment(_ context.Context, obj client.Object) []reconcile.Request {
	name := obj.GetLabels()[builders.ModelDeploymentLabel]
	if name == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: obj.GetNamespace(), Name: name}}}
}

// PodCacheSelector limits the manager's Pod cache to pods created for a
// ModelDeployment, so the operator doesn't cache every pod in the cluster.
func PodCacheSelector() labels.Selector {
	req, err := labels.NewRequirement(builders.ModelDeploymentLabel, selection.Exists, nil)
	if err != nil {
		// The key is a constant valid label key; this can't happen.
		panic(err)
	}
	return labels.NewSelector().Add(*req)
}
