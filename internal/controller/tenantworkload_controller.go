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

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"
)

const workloadLabel = "tenantforge.io/workload"

type TenantWorkloadReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=multitenancy.tenantforge.io,resources=tenantworkloads,verbs=get;list;watch
// +kubebuilder:rbac:groups=multitenancy.tenantforge.io,resources=tenantworkloads/status,verbs=update
// +kubebuilder:rbac:groups=multitenancy.tenantforge.io,resources=tenantworkloads/finalizers,verbs=update
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update

func (r *TenantWorkloadReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var workload multitenancyv1alpha1.TenantWorkload
	if err := r.Get(ctx, req.NamespacedName, &workload); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !workload.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	var namespace corev1.Namespace
	if err := r.Get(ctx, client.ObjectKey{Name: req.Namespace}, &namespace); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !namespace.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}
	var tenant multitenancyv1alpha1.Tenant
	err := r.Get(ctx, client.ObjectKey{Name: namespace.Name}, &tenant)
	if err != nil && !apierrors.IsNotFound(err) {
		return ctrl.Result{}, err
	}
	if err != nil || !tenant.DeletionTimestamp.IsZero() || namespace.Labels[RotuloInquilino] != namespace.Name ||
		!metav1.IsControlledBy(&namespace, &tenant) {
		return ctrl.Result{}, r.setApplied(ctx, &workload, metav1.ConditionFalse, "NamespaceNaoGerenciado",
			"O Namespace precisa pertencer ao Tenant de mesmo nome")
	}

	deploy := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: req.Name, Namespace: req.Namespace}}
	_, err = controllerutil.CreateOrUpdate(ctx, r.Client, deploy, func() error {
		if deploy.UID != "" && !metav1.IsControlledBy(deploy, &workload) {
			return fmt.Errorf("o Deployment %s ja existe e nao pertence ao TenantWorkload", req.NamespacedName)
		}
		if err := controllerutil.SetControllerReference(&workload, deploy, r.Scheme); err != nil {
			return err
		}
		applyWorkload(deploy, &workload)
		return nil
	})
	if err != nil {
		if statusErr := r.setApplied(ctx, &workload, metav1.ConditionFalse, "DeploymentIndisponivel", err.Error()); statusErr != nil {
			return ctrl.Result{}, statusErr
		}
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, r.setApplied(ctx, &workload, metav1.ConditionTrue, "DeploymentAplicado",
		"Deployment atualizado conforme a especificacao")
}

func applyWorkload(deploy *appsv1.Deployment, workload *multitenancyv1alpha1.TenantWorkload) {
	labels := map[string]string{workloadLabel: string(workload.UID)}
	deploy.Spec.Selector = &metav1.LabelSelector{MatchLabels: labels}
	deploy.Spec.Replicas = ptr.To(ptr.Deref(workload.Spec.Replicas, 1))
	template := &deploy.Spec.Template
	template.Labels = mescla(template.Labels, labels)
	template.Spec.AutomountServiceAccountToken = ptr.To(false)
	container := corev1.Container{Name: "app"}
	for _, existing := range template.Spec.Containers {
		if existing.Name == container.Name {
			container = existing
			break
		}
	}
	container.Image = workload.Spec.Image
	container.Resources = corev1.ResourceRequirements{
		Requests: workload.Spec.Resources.Requests.DeepCopy(),
		Limits:   workload.Spec.Resources.Limits.DeepCopy(),
	}
	template.Spec.Containers = []corev1.Container{container}
}

func (r *TenantWorkloadReconciler) setApplied(ctx context.Context, workload *multitenancyv1alpha1.TenantWorkload,
	status metav1.ConditionStatus, reason, message string) error {
	if meta.SetStatusCondition(&workload.Status.Conditions, metav1.Condition{
		Type: "Applied", Status: status, Reason: reason, Message: message, ObservedGeneration: workload.Generation,
	}) {
		return r.Status().Update(ctx, workload)
	}
	return nil
}

func (r *TenantWorkloadReconciler) workloadsInNamespace(ctx context.Context, obj client.Object) []ctrl.Request {
	if obj.GetLabels()[RotuloInquilino] != obj.GetName() {
		return nil
	}
	var workloads multitenancyv1alpha1.TenantWorkloadList
	if err := r.List(ctx, &workloads, client.InNamespace(obj.GetName())); err != nil {
		log.FromContext(ctx).Error(err, "Failed to list TenantWorkloads", "namespace", obj.GetName())
		return nil
	}
	requests := make([]ctrl.Request, 0, len(workloads.Items))
	for index := range workloads.Items {
		requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&workloads.Items[index])})
	}
	return requests
}

func (r *TenantWorkloadReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&multitenancyv1alpha1.TenantWorkload{}).
		Owns(&appsv1.Deployment{}).
		Watches(&corev1.Namespace{}, handler.EnqueueRequestsFromMapFunc(r.workloadsInNamespace)).
		Named("tenantworkload").
		Complete(r)
}
