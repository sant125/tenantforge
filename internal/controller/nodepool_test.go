package controller

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	karpenterv1 "sigs.k8s.io/karpenter/pkg/apis/v1"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"
)

// Capacidade dedicada. Este caminho do laco nao tinha cobertura automatizada:
// os demais testes rodam com a funcionalidade desligada, porque ela depende das
// CRDs do Karpenter. O cenario C7 cobre o efeito, que e o no provisionado, e so
// pode ser executado em provedor com substrato de nuvem; o que se verifica aqui
// e o objeto emitido, que e o que o artefato controla.
var _ = Describe("Capacidade dedicada", func() {
	const nome = "inquilino-dedicado"
	chave := types.NamespacedName{Name: nome}

	criaOuIgnora := func(obj client.Object) {
		err := k8sClient.Create(ctx, obj)
		if err != nil && !errors.IsAlreadyExists(err) {
			Expect(err).NotTo(HaveOccurred())
		}
	}

	reconciliador := func(nomeCM string) *TenantReconciler {
		return &TenantReconciler{
			Client: k8sClient, Scheme: k8sClient.Scheme(),
			IngressSourceLabelKey: rotuloIngressTeste, IngressSourceLabelValue: origemIngressTeste,
			ConfigMapName: nomeCM, ConfigMapNamespace: metav1.NamespaceDefault,
			EnableNodePool: true,
		}
	}

	BeforeEach(func() {
		if len(crdsDoKarpenter()) == 0 {
			Skip("CRDs do Karpenter indisponiveis no cache de modulos")
		}
		criaOuIgnora(&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "cfg-nodepool", Namespace: metav1.NamespaceDefault},
			Data: map[string]string{chaveConfigTeste: "" +
				"tiers:\n  Small:\n    cpu: \"1\"\n    memory: 2Gi\n" +
				"instanceTypes: [\"m5.large\",\"m5.xlarge\"]\nmaxSize: 3\n" +
				"nodeClassGroup: karpenter.k8s.aws\nnodeClassKind: EC2NodeClass\nnodeClassName: padrao\n"},
		})
		criaOuIgnora(&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "cfg-sem-nodeclass", Namespace: metav1.NamespaceDefault},
			Data:       map[string]string{chaveConfigTeste: "tiers:\n  Small:\n    cpu: \"1\"\n    memory: 2Gi\n"},
		})
		criaOuIgnora(&multitenancyv1alpha1.Tenant{
			ObjectMeta: metav1.ObjectMeta{Name: nome},
			Spec: multitenancyv1alpha1.TenantSpec{
				ClientName: nome, NodePool: true,
				TenantTier:       multitenancyv1alpha1.TenantTierSmall,
				NetworkIsolation: multitenancyv1alpha1.NetworkIsolationLevelOpen,
			},
		})
	})

	AfterEach(func() {
		inq := &multitenancyv1alpha1.Tenant{}
		if err := k8sClient.Get(ctx, chave, inq); err == nil {
			Expect(k8sClient.Delete(ctx, inq)).To(Succeed())
		}
		np := &karpenterv1.NodePool{ObjectMeta: metav1.ObjectMeta{Name: nome}}
		_ = k8sClient.Delete(ctx, np)
	})

	It("emite um NodePool com as duas metades do direcionamento", func() {
		_, err := reconciliador("cfg-nodepool").Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).NotTo(HaveOccurred())

		np := &karpenterv1.NodePool{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: nome}, np)).To(Succeed())

		By("a marcacao que repele quem nao a tolera")
		Expect(np.Spec.Template.Spec.Taints).To(ConsistOf(corev1.Taint{
			Key: RotuloInquilino, Value: nome, Effect: corev1.TaintEffectNoSchedule,
		}))
		By("o rotulo que permite atrair a carga, mesmo par que o webhook injeta")
		Expect(np.Spec.Template.ObjectMeta.Labels).To(HaveKeyWithValue(RotuloInquilino, nome))

		By("os parameters vindos do ConfigMap")
		Expect(np.Spec.Template.Spec.NodeClassRef.Group).To(Equal("karpenter.k8s.aws"))
		Expect(np.Spec.Template.Spec.NodeClassRef.Kind).To(Equal("EC2NodeClass"))
		Expect(np.Spec.Template.Spec.NodeClassRef.Name).To(Equal("padrao"))
		limite := np.Spec.Limits[corev1.ResourceName("nodes")]
		Expect(limite.String()).To(Equal("3"))

		var tipos, capacidade []string
		for _, r := range np.Spec.Template.Spec.Requirements {
			if r.Key == corev1.LabelInstanceTypeStable {
				tipos = r.Values
			}
			if r.Key == karpenterv1.CapacityTypeLabelKey {
				capacidade = r.Values
			}
		}
		Expect(tipos).To(ConsistOf("m5.large", "m5.xlarge"))
		Expect(capacidade).To(ConsistOf(karpenterv1.CapacityTypeOnDemand),
			"capacidade dedicada perde o sentido se o provedor puder retomar o no")

		By("a propriedade, que so e possivel porque ambos sao de escopo de cluster")
		Expect(np.OwnerReferences).To(HaveLen(1))
		Expect(np.OwnerReferences[0].Name).To(Equal(nome))
	})

	It("falha quando o NodeClass nao esta configurado", func() {
		// Emitir um NodePool sem NodeClass produziria objeto que o servidor de
		// API recusa; o laco recusa antes, com motivo legivel no inquilino.
		_, err := reconciliador("cfg-sem-nodeclass").Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("nodeClass"))

		inq := &multitenancyv1alpha1.Tenant{}
		Expect(k8sClient.Get(ctx, chave, inq)).To(Succeed())
		cond := meta.FindStatusCondition(inq.Status.Conditions, CondicaoDisponivel)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Reason).To(Equal("NodeClassIncompleto"))

		np := &karpenterv1.NodePool{}
		Expect(errors.IsNotFound(k8sClient.Get(ctx, types.NamespacedName{Name: nome}, np))).To(BeTrue(),
			"nenhum NodePool deve ter sido criado")
	})
})
