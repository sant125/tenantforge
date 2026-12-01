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
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"
)

var _ = Describe("TenantWorkload", func() {
	var tenant *multitenancyv1alpha1.Tenant
	var namespace *corev1.Namespace
	var workload *multitenancyv1alpha1.TenantWorkload
	var reconciler TenantWorkloadReconciler

	reconcile := func() error {
		_, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(workload)})
		return err
	}
	getDeployment := func() *appsv1.Deployment {
		var deploy appsv1.Deployment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(workload), &deploy)).To(Succeed())
		return &deploy
	}
	BeforeEach(func() {
		tenant = &multitenancyv1alpha1.Tenant{
			ObjectMeta: metav1.ObjectMeta{GenerateName: "workload-"},
			Spec:       multitenancyv1alpha1.TenantSpec{ClientName: "cliente", TenantTier: "Small", NetworkIsolation: "Open"},
		}
		Expect(k8sClient.Create(ctx, tenant)).To(Succeed())
		namespace = &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: tenant.Name, Labels: map[string]string{RotuloInquilino: tenant.Name},
		}}
		Expect(controllerutil.SetControllerReference(tenant, namespace, k8sClient.Scheme())).To(Succeed())
		Expect(k8sClient.Create(ctx, namespace)).To(Succeed())
		workload = &multitenancyv1alpha1.TenantWorkload{
			ObjectMeta: metav1.ObjectMeta{Name: "site", Namespace: namespace.Name},
			Spec: multitenancyv1alpha1.TenantWorkloadSpec{Image: "nginx:alpine",
				Resources: multitenancyv1alpha1.WorkloadResources{Requests: corev1.ResourceList{
					corev1.ResourceCPU: resource.MustParse("50m"), corev1.ResourceMemory: resource.MustParse("32Mi"),
				}}},
		}
		reconciler = TenantWorkloadReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
	})

	It("aplica os campos, estabiliza e corrige desvios", func() {
		Expect(k8sClient.Create(ctx, workload)).To(Succeed())
		Expect(reconcile()).To(Succeed())
		deploy := getDeployment()
		Expect(metav1.IsControlledBy(deploy, workload)).To(BeTrue())
		Expect(*deploy.Spec.Replicas).To(Equal(int32(1)))
		Expect(deploy.Spec.Template.Spec.Containers[0].Resources.Requests).To(Equal(workload.Spec.Resources.Requests))
		Expect(reconcile()).To(Succeed())
		Expect(getDeployment().ResourceVersion).To(Equal(deploy.ResourceVersion))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(workload), workload)).To(Succeed())
		workload.Spec.Replicas = ptr.To[int32](0)
		workload.Spec.Image = "nginx:stable"
		Expect(k8sClient.Update(ctx, workload)).To(Succeed())
		Expect(reconcile()).To(Succeed())
		deploy = getDeployment()
		Expect(*deploy.Spec.Replicas).To(Equal(int32(0)))
		Expect(deploy.Spec.Template.Spec.Containers[0].Image).To(Equal("nginx:stable"))
		deploy.Spec.Replicas = ptr.To[int32](5)
		Expect(k8sClient.Update(ctx, deploy)).To(Succeed())
		Expect(reconcile()).To(Succeed())
		Expect(*getDeployment().Spec.Replicas).To(Equal(int32(0)))
	})

	It("exige um Namespace controlado pelo inquilino, mesmo quando o rotulo coincide", func() {
		namespace.OwnerReferences = nil
		Expect(k8sClient.Update(ctx, namespace)).To(Succeed())
		Expect(k8sClient.Create(ctx, workload)).To(Succeed())
		Expect(reconcile()).To(Succeed())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(workload), &appsv1.Deployment{}))).To(BeTrue())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(workload), workload)).To(Succeed())
		Expect(meta.IsStatusConditionFalse(workload.Status.Conditions, "Applied")).To(BeTrue())
	})

	It("reage aos eventos de criacao da carga e de desvio no Deployment", func() {
		manager, err := ctrl.NewManager(cfg, ctrl.Options{
			Scheme: k8sClient.Scheme(), Metrics: metricsserver.Options{BindAddress: "0"}, HealthProbeBindAddress: "0",
		})
		Expect(err).NotTo(HaveOccurred())
		watcher := TenantWorkloadReconciler{Client: manager.GetClient(), Scheme: manager.GetScheme()}
		Expect(watcher.SetupWithManager(manager)).To(Succeed())
		managerCtx, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- manager.Start(managerCtx) }()
		DeferCleanup(func() {
			stop()
			Eventually(done, 10*time.Second).Should(Receive(BeNil()))
		})
		Expect(k8sClient.Create(ctx, workload)).To(Succeed())
		key := client.ObjectKeyFromObject(workload)
		deploy := &appsv1.Deployment{}
		Eventually(func() error { return k8sClient.Get(ctx, key, deploy) }, 15*time.Second).Should(Succeed())
		original := deploy.DeepCopy()
		deploy.Spec.Replicas = ptr.To[int32](4)
		Expect(k8sClient.Patch(ctx, deploy, client.MergeFrom(original))).To(Succeed())
		Expect(*deploy.Spec.Replicas).To(Equal(int32(4)))
		Eventually(func(check Gomega) {
			check.Expect(k8sClient.Get(ctx, key, deploy)).To(Succeed())
			check.Expect(deploy.UID).To(Equal(original.UID))
			check.Expect(deploy.Spec.Replicas).To(HaveValue(Equal(int32(1))))
			check.Expect(k8sClient.Get(ctx, key, workload)).To(Succeed())
			check.Expect(meta.IsStatusConditionTrue(workload.Status.Conditions, "Applied")).To(BeTrue())
		}, 15*time.Second).Should(Succeed())
	})

	It("preserva um Deployment homonimo de outro dono", func() {
		Expect(k8sClient.Create(ctx, workload)).To(Succeed())
		deploy := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: workload.Name, Namespace: workload.Namespace}}
		applyWorkload(deploy, workload)
		deploy.Spec.Replicas = ptr.To[int32](3)
		Expect(k8sClient.Create(ctx, deploy)).To(Succeed())
		Expect(reconcile()).To(HaveOccurred())
		Expect(getDeployment().ResourceVersion).To(Equal(deploy.ResourceVersion))
		Expect(getDeployment().OwnerReferences).To(BeEmpty())
	})

	It("recusa replicas negativas e recursos sem memoria", func() {
		workload.Spec.Replicas = ptr.To[int32](-1)
		Expect(apierrors.IsInvalid(k8sClient.Create(ctx, workload))).To(BeTrue())
		workload.Spec.Replicas = nil
		delete(workload.Spec.Resources.Requests, corev1.ResourceMemory)
		Expect(apierrors.IsInvalid(k8sClient.Create(ctx, workload))).To(BeTrue())
	})
})
