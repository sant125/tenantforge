package controller

import (
	"path/filepath"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tenantapi "github.com/sant125/tenantforge/api/v1alpha1"
)

func TestCompatibilidadeTenantRNF07(t *testing.T) {
	g := NewWithT(t)
	ctx := t.Context()
	esquema := runtime.NewScheme()
	g.Expect(clientgoscheme.AddToScheme(esquema)).To(Succeed())
	g.Expect(tenantapi.AddToScheme(esquema)).To(Succeed())

	// Este teste substitui uma CRD. Usa um servidor próprio e um único etcd
	// durante toda a atualização, inclusive se USE_EXISTING_CLUSTER estiver definido.
	ambiente := &envtest.Environment{
		UseExistingCluster:    ptr.To(false),
		BinaryAssetsDirectory: getFirstFoundEnvTestBinaryDir(),
		CRDDirectoryPaths: append([]string{filepath.Join("testdata", "rnf07", "tenant-5adbf6f.yaml")},
			crdsDoKarpenter()...),
		ErrorIfCRDPathMissing: true,
	}
	config, err := ambiente.Start()
	g.Expect(err).NotTo(HaveOccurred())
	t.Cleanup(func() { g.Expect(ambiente.Stop()).To(Succeed()) })
	api, err := client.New(config, client.Options{Scheme: esquema})
	g.Expect(err).NotTo(HaveOccurred())

	const nome = "legado-rnf07"
	chave := client.ObjectKey{Name: nome}
	inquilino := &tenantapi.Tenant{
		ObjectMeta: metav1.ObjectMeta{Name: nome},
		Spec: tenantapi.TenantSpec{
			ClientName: "cliente-legado", TenantTier: tenantapi.TenantTierMedium,
			NetworkIsolation: tenantapi.NetworkIsolationLevelIsolated,
		},
	}
	// O dry-run estrito distingue o esquema que o servidor já está usando
	// daquele cuja atualização acabou de ser gravada.
	sondaNodePool := func() error {
		sonda := &tenantapi.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "sonda-rnf07"}, Spec: inquilino.Spec}
		sonda.Spec.NodePool = true
		return api.Create(ctx, sonda, client.DryRunAll, client.FieldValidation(metav1.FieldValidationStrict))
	}
	g.Expect(sondaNodePool()).To(MatchError(ContainSubstring(`unknown field "spec.nodePool"`)))
	g.Expect(api.Create(ctx, inquilino)).To(Succeed())
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "cfg-rnf07", Namespace: metav1.NamespaceDefault},
		Data:       map[string]string{chaveConfigTeste: "tiers:\n  Medium:\n    cpu: '2'\n    memory: 4Gi\n"},
	}
	g.Expect(api.Create(ctx, cm)).To(Succeed())
	laco := &TenantReconciler{
		Client: api, Scheme: esquema, ConfigMapName: cm.Name, ConfigMapNamespace: cm.Namespace,
		IngressSourceLabelKey: rotuloIngressTeste, IngressSourceLabelValue: origemIngressTeste, EnableNodePool: true,
	}
	reconciliar := func() {
		_, err := laco.Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		g.Expect(err).NotTo(HaveOccurred())
	}
	derivados := func() []client.Object {
		objetos := []client.Object{
			&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: nome}},
			&corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: nome + "-resource-quota", Namespace: nome}},
			&networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: nome + "-network-policy", Namespace: nome}},
		}
		for _, obj := range objetos {
			g.Expect(api.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
			g.Expect(metav1.IsControlledBy(obj, inquilino)).To(BeTrue())
		}
		return objetos
	}
	reconciliar()
	antes := derivados()
	t.Logf("Esquema inicial: nodePool recusado no dry-run estrito. Tenant criado: UID=%s", inquilino.UID)

	_, err = envtest.InstallCRDs(config, envtest.CRDInstallOptions{
		Paths:              []string{filepath.Join("..", "..", "config", "crd", "bases", "multitenancy.tenantforge.io_tenants.yaml")},
		ErrorIfPathMissing: true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Eventually(sondaNodePool, 15*time.Second, 100*time.Millisecond).Should(Succeed())

	bruto := &unstructured.Unstructured{}
	bruto.SetGroupVersionKind(tenantapi.SchemeGroupVersion.WithKind("Tenant"))
	g.Expect(api.Get(ctx, chave, bruto)).To(Succeed())
	_, presente, err := unstructured.NestedBool(bruto.Object, "spec", "nodePool")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(presente).To(BeFalse())

	var legado tenantapi.Tenant
	g.Expect(api.Get(ctx, chave, &legado)).To(Succeed())
	g.Expect(legado.UID).To(Equal(inquilino.UID))
	g.Expect(legado.Spec).To(Equal(inquilino.Spec))
	g.Expect(legado.Spec.NodePool).To(BeFalse())
	g.Expect(api.Update(ctx, &legado, client.DryRunAll)).To(Succeed())
	reconciliar()
	g.Expect(api.Get(ctx, chave, &legado)).To(Succeed())
	g.Expect(meta.IsStatusConditionTrue(legado.Status.Conditions, CondicaoDisponivel)).To(BeTrue())
	depois := derivados()
	g.Expect(depois).To(Equal(antes))
	for _, obj := range depois {
		t.Logf("%s: UID=%s resourceVersion=%s preservados", obj.GetName(), obj.GetUID(), obj.GetResourceVersion())
	}
	pool := &unstructured.Unstructured{}
	pool.SetAPIVersion("karpenter.sh/v1")
	pool.SetKind("NodePool")
	g.Expect(apierrors.IsNotFound(api.Get(ctx, chave, pool))).To(BeTrue())
	t.Log("Esquema atualizado: nodePool=true aceito em dry-run; campo ausente no objeto legado, false em Go. Available=True, sem NodePool.")
}
