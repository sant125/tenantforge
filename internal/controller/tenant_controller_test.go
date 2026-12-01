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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/zapr"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"
)

// O esqueleto gerado pelo Kubebuilder criava o Tenant com Namespace e com a
// especificacao vazia, o que o servidor de API recusa: o recurso tem escopo de
// cluster (RT01) e tres campos obrigatorios. Este arquivo o substitui por casos
// que correspondem aos cenarios do procedimento de avaliacao.
var _ = Describe("Tenant Controller", func() {
	const (
		nomeInquilino   = "teste-inquilino"
		nomeCliente     = "cliente-teste"
		nomeConfigMap   = "tenantforge-config"
		namespaceConfig = metav1.NamespaceDefault
	)

	chave := types.NamespacedName{Name: nomeInquilino}
	chaveCota := types.NamespacedName{Name: nomeInquilino + "-resource-quota", Namespace: nomeInquilino}

	reconciliador := func() *TenantReconciler {
		return &TenantReconciler{
			Client:                  k8sClient,
			Scheme:                  k8sClient.Scheme(),
			IngressSourceLabelKey:   rotuloIngressTeste,
			IngressSourceLabelValue: origemIngressTeste,
			ConfigMapName:           nomeConfigMap,
			ConfigMapNamespace:      namespaceConfig,
			// O NodePool depende das CRDs do Karpenter, ausentes neste
			// ambiente. O cenario C7 cobre esse caminho.
			EnableNodePool: false,
		}
	}

	criaOuIgnora := func(obj client.Object) {
		err := k8sClient.Create(ctx, obj)
		if err != nil && !errors.IsAlreadyExists(err) {
			Expect(err).NotTo(HaveOccurred())
		}
	}

	BeforeEach(func() {
		By("garantindo o ConfigMap de parameters, sem o qual o laco falha e reenfileira")
		criaOuIgnora(&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: nomeConfigMap, Namespace: namespaceConfig},
			Data: map[string]string{chaveConfigTeste: "" +
				"namespaceLabels:\n  istio-injection: enabled\n" +
				"tiers:\n  Small:\n    cpu: \"1\"\n    memory: 2Gi\n  Medium:\n    cpu: \"2\"\n    memory: 4Gi\n  Large:\n    cpu: \"4\"\n    memory: 8Gi\n" +
				"instanceTypes: []\nminSize: 0\nmaxSize: 0\n"},
		})

		By("criando o Tenant")
		criaOuIgnora(&multitenancyv1alpha1.Tenant{
			ObjectMeta: metav1.ObjectMeta{Name: nomeInquilino},
			Spec: multitenancyv1alpha1.TenantSpec{
				ClientName:       nomeCliente,
				TenantTier:       multitenancyv1alpha1.TenantTierMedium,
				NetworkIsolation: multitenancyv1alpha1.NetworkIsolationLevelIsolated,
			},
		})
	})

	AfterEach(func() {
		inquilino := &multitenancyv1alpha1.Tenant{}
		if err := k8sClient.Get(ctx, chave, inquilino); err == nil {
			Expect(k8sClient.Delete(ctx, inquilino)).To(Succeed())
		}
	})

	It("cria os recursos derivados com a referencia de propriedade", func() {
		_, err := reconciliador().Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).NotTo(HaveOccurred())

		By("conferindo o Namespace, os rotulos de identidade e os vindos do ConfigMap")
		ns := &corev1.Namespace{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: nomeInquilino}, ns)).To(Succeed())
		Expect(ns.Labels).To(HaveKeyWithValue(RotuloInquilino, nomeInquilino))
		Expect(ns.Labels).To(HaveKeyWithValue(RotuloCliente, nomeCliente))
		Expect(ns.Labels).To(HaveKeyWithValue("istio-injection", "enabled"))
		Expect(ns.OwnerReferences).To(HaveLen(1))
		Expect(ns.OwnerReferences[0].Kind).To(Equal("Tenant"))
		Expect(ns.OwnerReferences[0].Name).To(Equal(nomeInquilino))

		By("conferindo a cota do porte declarado")
		cota := &corev1.ResourceQuota{}
		Expect(k8sClient.Get(ctx, chaveCota, cota)).To(Succeed())
		Expect(cota.Spec.Hard.Cpu().String()).To(Equal("2"))
		Expect(cota.Spec.Hard.Memory().String()).To(Equal("4Gi"))
		Expect(cota.Labels).To(HaveKeyWithValue(RotuloCliente, nomeCliente))

		By("conferindo a politica de rede do nivel Isolated")
		netpol := &networkingv1.NetworkPolicy{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{
			Name: nomeInquilino + "-network-policy", Namespace: nomeInquilino,
		}, netpol)).To(Succeed())
		Expect(netpol.Labels).To(HaveKeyWithValue(RotuloInquilino, nomeInquilino))

		By("conferindo que a saida libera DNS e o proprio Namespace")
		// Liberar apenas DNS na saida impede duas cargas do mesmo inquilino de
		// conversarem, porque a regra de entrada nunca chega a ser avaliada. O
		// cenario C5 mediu esse comportamento em cluster real.
		var liberaDNS, liberaProprioNamespace bool
		for _, regra := range netpol.Spec.Egress {
			for _, porta := range regra.Ports {
				if porta.Port != nil && porta.Port.IntValue() == 53 {
					liberaDNS = true
				}
			}
			for _, destino := range regra.To {
				if destino.PodSelector != nil && destino.NamespaceSelector == nil {
					liberaProprioNamespace = true
				}
			}
		}
		Expect(liberaDNS).To(BeTrue(), "a politica nao libera a resolucao de nomes")
		Expect(liberaProprioNamespace).To(BeTrue(), "a politica nao libera a saida para o proprio Namespace")
	})

	It("publica o estado em status.conditions", func() {
		// RF12, do qual o UC04 depende para devolver estado sem exigir consulta
		// aos recursos derivados.
		_, err := reconciliador().Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).NotTo(HaveOccurred())

		inquilino := &multitenancyv1alpha1.Tenant{}
		Expect(k8sClient.Get(ctx, chave, inquilino)).To(Succeed())
		condicao := meta.FindStatusCondition(inquilino.Status.Conditions, CondicaoDisponivel)
		Expect(condicao).NotTo(BeNil(), "nenhuma condicao publicada")
		Expect(condicao.Status).To(Equal(metav1.ConditionTrue))
		Expect(condicao.Reason).To(Equal("Reconciliado"))
		Expect(condicao.ObservedGeneration).To(Equal(inquilino.Generation))
	})

	It("nao escreve de novo quando nada mudou", func() {
		// RNF01, com os dois instruments que o requisito exige. O primeiro e
		// metadata.resourceVersion. O segundo e o resultado devolvido pela
		// funcao de criacao ou atualizacao, que o laco registra: sem ele, uma
		// escrita desnecessaria passa despercebida, porque o servidor de API
		// nao incrementa a versao quando o objeto resultante nao muda.
		_, err := reconciliador().Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).NotTo(HaveOccurred())

		nsAntes := &corev1.Namespace{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: nomeInquilino}, nsAntes)).To(Succeed())
		cotaAntes := &corev1.ResourceQuota{}
		Expect(k8sClient.Get(ctx, chaveCota, cotaAntes)).To(Succeed())

		registros, ctxComRegistro := capturaRegistro()
		_, err = reconciliador().Reconcile(ctxComRegistro, reconcile.Request{NamespacedName: chave})
		Expect(err).NotTo(HaveOccurred())

		nsDepois := &corev1.Namespace{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: nomeInquilino}, nsDepois)).To(Succeed())
		cotaDepois := &corev1.ResourceQuota{}
		Expect(k8sClient.Get(ctx, chaveCota, cotaDepois)).To(Succeed())

		Expect(nsDepois.ResourceVersion).To(Equal(nsAntes.ResourceVersion))
		Expect(cotaDepois.ResourceVersion).To(Equal(cotaAntes.ResourceVersion))

		resultados := map[string]string{}
		for _, entrada := range registros.All() {
			for _, campo := range entrada.Context {
				if campo.Key != "Result" {
					continue
				}
				// OperationResult e um tipo nomeado sobre string, que o zap
				// guarda no campo refletido e nao no campo de texto.
				valor := campo.String
				if valor == "" && campo.Interface != nil {
					valor = fmt.Sprint(campo.Interface)
				}
				resultados[entrada.Message] = valor
			}
		}
		Expect(resultados).NotTo(BeEmpty(), "o laco nao registrou nenhum resultado de escrita")
		for mensagem, valor := range resultados {
			Expect(valor).To(Equal("unchanged"),
				"a reconciliacao repetida escreveu em %q", mensagem)
		}
	})

	It("restaura a cota alterada fora do processo", func() {
		// RF13. Alterar e diferente de remover: aqui o objeto existe e o laco
		// precisa sobrescrever a especificacao divergente.
		_, err := reconciliador().Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).NotTo(HaveOccurred())

		cota := &corev1.ResourceQuota{}
		Expect(k8sClient.Get(ctx, chaveCota, cota)).To(Succeed())

		By("desviando a cota na mao")
		desviada := cota.DeepCopy()
		desviada.Spec.Hard[corev1.ResourceCPU] = resource.MustParse("99")
		Expect(k8sClient.Update(ctx, desviada)).To(Succeed())

		_, err = reconciliador().Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, chaveCota, cota)).To(Succeed())
		Expect(cota.Spec.Hard.Cpu().String()).To(Equal("2"))
	})

	It("falha e reenfileira quando o ConfigMap de parameters nao existe", func() {
		// Sem o ConfigMap nao ha parameters, e devolver sucesso deixaria o
		// inquilino parado sem nada indicando o motivo. O laco devolve erro,
		// que o arcabouco reenfileira, e registra a causa no estado.
		r := reconciliador()
		r.ConfigMapName = "configmap-que-nao-existe"

		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("configmap-que-nao-existe"))

		inquilino := &multitenancyv1alpha1.Tenant{}
		Expect(k8sClient.Get(ctx, chave, inquilino)).To(Succeed())
		condicao := meta.FindStatusCondition(inquilino.Status.Conditions, CondicaoDisponivel)
		Expect(condicao).NotTo(BeNil())
		Expect(condicao.Status).To(Equal(metav1.ConditionFalse))
		Expect(condicao.Reason).To(Equal("ConfigMapIndisponivel"))
	})

	It("falha quando o porte declarado nao tem limites no ConfigMap", func() {
		// O conjunto de portes aceitos e validado pelo esquema da CRD, mas
		// quanto cada porte vale vem do ConfigMap. Um porte sem limites
		// definidos e erro, e nao motivo para aplicar um padrao embutido: um
		// teto silencioso diferente do pretendido so apareceria quando a carga
		// batesse nele.
		const semPortes = "tenantforge-config-sem-portes"
		criaOuIgnora(&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: semPortes, Namespace: namespaceConfig},
			Data:       map[string]string{chaveConfigTeste: "namespaceLabels: {}\n"},
		})

		r := reconciliador()
		r.ConfigMapName = semPortes

		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("Medium"))
		Expect(err.Error()).To(ContainSubstring("tiers"))

		inquilino := &multitenancyv1alpha1.Tenant{}
		Expect(k8sClient.Get(ctx, chave, inquilino)).To(Succeed())
		condicao := meta.FindStatusCondition(inquilino.Status.Conditions, CondicaoDisponivel)
		Expect(condicao).NotTo(BeNil())
		Expect(condicao.Reason).To(Equal("PorteNaoConfigurado"))
	})

	It("usa os limites que o ConfigMap define para o porte", func() {
		// Prova que o valor vem mesmo do ConfigMap e nao do codigo: com outro
		// ConfigMap, o mesmo porte produz outra cota.
		const outrosPortes = "tenantforge-config-outros-portes"
		criaOuIgnora(&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: outrosPortes, Namespace: namespaceConfig},
			Data: map[string]string{chaveConfigTeste: "" +
				"tiers:\n  Medium:\n    cpu: \"7\"\n    memory: 13Gi\n    pods: \"42\"\n"},
		})

		r := reconciliador()
		r.ConfigMapName = outrosPortes

		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(err).NotTo(HaveOccurred())

		cota := &corev1.ResourceQuota{}
		Expect(k8sClient.Get(ctx, chaveCota, cota)).To(Succeed())
		Expect(cota.Spec.Hard.Cpu().String()).To(Equal("7"))
		Expect(cota.Spec.Hard.Memory().String()).To(Equal("13Gi"))
		Expect(cota.Spec.Hard.Pods().String()).To(Equal("42"))
	})

	It("recusa adotar um Namespace preexistente de outro dono", func() {
		// Sem esta recusa, criar um Tenant com o nome de um Namespace em uso
		// transferiria a propriedade dele ao inquilino, e excluir o Tenant
		// levaria junto tudo que ele contem.
		const nomeAlheio = "namespace-alheio"
		criaOuIgnora(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: nomeAlheio}})
		criaOuIgnora(&multitenancyv1alpha1.Tenant{
			ObjectMeta: metav1.ObjectMeta{Name: nomeAlheio},
			Spec: multitenancyv1alpha1.TenantSpec{
				ClientName:       "invasor",
				TenantTier:       multitenancyv1alpha1.TenantTierSmall,
				NetworkIsolation: multitenancyv1alpha1.NetworkIsolationLevelOpen,
			},
		})
		defer func() {
			alheio := &multitenancyv1alpha1.Tenant{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: nomeAlheio}, alheio); err == nil {
				Expect(k8sClient.Delete(ctx, alheio)).To(Succeed())
			}
		}()

		_, err := reconciliador().Reconcile(ctx, reconcile.Request{
			NamespacedName: types.NamespacedName{Name: nomeAlheio},
		})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("nao pertence ao inquilino"))

		By("conferindo que o Namespace alheio nao recebeu referencia de propriedade")
		ns := &corev1.Namespace{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: nomeAlheio}, ns)).To(Succeed())
		Expect(ns.OwnerReferences).To(BeEmpty())
	})
})

// capturaRegistro devolve um observador do registro estruturado e um contexto
// que o carrega, de modo que o teste possa inspecionar o que o laco registrou.
// E assim que o segundo instrumento do RNF01 fica verificavel: o resultado da
// operacao de escrita so existe no registro.
func capturaRegistro() (*observer.ObservedLogs, context.Context) {
	nucleo, registros := observer.New(zapcore.InfoLevel)
	return registros, logf.IntoContext(ctx, zapr.NewLogger(zap.New(nucleo)))
}
