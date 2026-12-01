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
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/yaml"

	karpenterv1 "sigs.k8s.io/karpenter/pkg/apis/v1"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"
)

// Verificacao pratica do RNF06, e nao apenas inspecao das regras geradas.
//
// A inspecao estatica diz o que o ClusterRole declara, mas nao diz se isso
// basta: durante o desenvolvimento o controller roda fora do cluster, com as
// credenciais de quem o iniciou, e uma regra ausente fica invisivel. Aqui o
// laco e executado por um cliente que se faz passar pela conta de servico
// prevista, contra um servidor de API com autorizacao RBAC ligada. Uma regra
// que falte aparece como recusa por autorizacao, que e exatamente a falha que
// so apareceria na primeira implantacao dentro do cluster.
var _ = Describe("Permissoes da conta de servico", func() {
	const (
		nomeInquilino  = "teste-rbac"
		contaDeServico = "tenantforge-teste"
		namespaceConta = metav1.NamespaceDefault
		nomeConfigMap  = "tenantforge-config-rbac"
	)

	usuarioDaConta := "system:serviceaccount:" + namespaceConta + ":" + contaDeServico
	chave := types.NamespacedName{Name: nomeInquilino}
	var clienteDaConta client.Client

	criaOuIgnora := func(obj client.Object) {
		err := k8sClient.Create(ctx, obj)
		if err != nil && !errors.IsAlreadyExists(err) {
			Expect(err).NotTo(HaveOccurred())
		}
	}

	BeforeEach(func() {
		By("aplicando o ClusterRole gerado por controller-gen, lido do arquivo versionado")
		bruto, err := os.ReadFile(filepath.Join("..", "..", "config", "rbac", "role.yaml"))
		Expect(err).NotTo(HaveOccurred())

		papel := &rbacv1.ClusterRole{}
		Expect(yaml.Unmarshal(bruto, papel)).To(Succeed())
		Expect(papel.Rules).NotTo(BeEmpty(), "o papel lido do disco nao pode estar vazio")
		criaOuIgnora(papel)

		criaOuIgnora(&corev1.ServiceAccount{
			ObjectMeta: metav1.ObjectMeta{Name: contaDeServico, Namespace: namespaceConta},
		})
		criaOuIgnora(&rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "tenantforge-teste-binding"},
			RoleRef: rbacv1.RoleRef{
				APIGroup: rbacv1.GroupName,
				Kind:     "ClusterRole",
				Name:     papel.Name,
			},
			Subjects: []rbacv1.Subject{{
				Kind:      rbacv1.ServiceAccountKind,
				Name:      contaDeServico,
				Namespace: namespaceConta,
			}},
		})

		By("construindo um cliente que se faz passar pela conta de servico")
		configDaConta := rest.CopyConfig(cfg)
		configDaConta.Impersonate = rest.ImpersonationConfig{UserName: usuarioDaConta}
		clienteDaConta, err = client.New(configDaConta, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())

		criaOuIgnora(&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: nomeConfigMap, Namespace: namespaceConta},
			Data: map[string]string{chaveConfigTeste: "" +
				"tiers:\n  Small:\n    cpu: \"1\"\n    memory: 2Gi\n  Medium:\n    cpu: \"2\"\n    memory: 4Gi\n  Large:\n    cpu: \"4\"\n    memory: 8Gi\n" +
				"instanceTypes: []\nminSize: 0\nmaxSize: 0\n"},
		})
		criaOuIgnora(&multitenancyv1alpha1.Tenant{
			ObjectMeta: metav1.ObjectMeta{Name: nomeInquilino},
			Spec: multitenancyv1alpha1.TenantSpec{
				ClientName:       nomeInquilino,
				TenantTier:       multitenancyv1alpha1.TenantTierLarge,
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

	It("executa o laco inteiro sem recusa por autorizacao", func() {
		r := &TenantReconciler{
			Client:                  clienteDaConta,
			Scheme:                  k8sClient.Scheme(),
			IngressSourceLabelKey:   rotuloIngressTeste,
			IngressSourceLabelValue: origemIngressTeste,
			ConfigMapName:           nomeConfigMap,
			ConfigMapNamespace:      namespaceConta,
			EnableNodePool:          false,
		}

		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: chave})
		Expect(errors.IsForbidden(err)).To(BeFalse(), "o laco recebeu recusa por autorizacao: %v", err)
		Expect(err).NotTo(HaveOccurred())

		By("conferindo, com o cliente administration, que os recursos foram mesmo escritos")
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: nomeInquilino}, &corev1.Namespace{})).To(Succeed())
		Expect(k8sClient.Get(ctx, types.NamespacedName{
			Name: nomeInquilino + "-resource-quota", Namespace: nomeInquilino,
		}, &corev1.ResourceQuota{})).To(Succeed())
		Expect(k8sClient.Get(ctx, types.NamespacedName{
			Name: nomeInquilino + "-network-policy", Namespace: nomeInquilino,
		}, &networkingv1.NetworkPolicy{})).To(Succeed())
	})

	It("consegue listar todo tipo que o laco le", func() {
		// Sem list e watch o informer do tipo nao sincroniza, e a leitura pelo
		// cache fica bloqueada em vez de falhar: o laco trava sem erro. A lista
		// abaixo precisa conter todo tipo que o laco le, e nao apenas os
		// observados por Owns e Watches. O NodePool entrou aqui depois de um
		// defeito real: ele e lido pelo CreateOrUpdate sem nenhum Owns, e a
		// omissao travava a reconciliacao de inquilinos com capacidade dedicada
		// quando o artefato rodava dentro do cluster.
		Expect(clienteDaConta.List(ctx, &multitenancyv1alpha1.TenantList{})).To(Succeed())
		Expect(clienteDaConta.List(ctx, &corev1.NamespaceList{})).To(Succeed())
		Expect(clienteDaConta.List(ctx, &corev1.ResourceQuotaList{})).To(Succeed())
		Expect(clienteDaConta.List(ctx, &networkingv1.NetworkPolicyList{})).To(Succeed())
		Expect(clienteDaConta.List(ctx, &corev1.ConfigMapList{})).To(Succeed())
		if len(crdsDoKarpenter()) > 0 {
			Expect(clienteDaConta.List(ctx, &karpenterv1.NodePoolList{})).To(Succeed())
		}
	})

	It("nao recebe permissao alem da necessaria", func() {
		// O outro lado do privilegio minimo. O laco nunca apaga recurso derivado,
		// porque a cascata e do coletor de lixo, e nunca le Secret.
		erro := clienteDaConta.Delete(ctx, &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: nomeInquilino},
		})
		Expect(errors.IsForbidden(erro)).To(BeTrue(), "a conta nao deveria poder apagar Namespace: %v", erro)

		erro = clienteDaConta.List(ctx, &corev1.SecretList{})
		Expect(errors.IsForbidden(erro)).To(BeTrue(), "a conta nao deveria poder listar Secret: %v", erro)
	})
})
