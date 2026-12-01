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

package v1

import (
	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Caminho de ponta a ponta: o Pod e submetido a um servidor de API de verdade,
// que chama o webhook pela admissao antes de persistir. Diferente dos testes de
// unidade do pod_webhook_test.go, aqui se verifica tambem o registro do
// MutatingWebhookConfiguration e o caminho que o Pod percorre.
var _ = Describe("Webhook de mutacao de Pod", func() {
	criaInquilino := func(nome string, nodePool bool) {
		Expect(k8sClient.Create(ctx, &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name:   nome,
				Labels: map[string]string{TenantKey: nome},
			},
		})).To(Succeed())

		Expect(k8sClient.Create(ctx, &multitenancyv1alpha1.Tenant{
			ObjectMeta: metav1.ObjectMeta{Name: nome},
			Spec: multitenancyv1alpha1.TenantSpec{
				ClientName:       nome,
				NodePool:         nodePool,
				TenantTier:       multitenancyv1alpha1.TenantTierSmall,
				NetworkIsolation: multitenancyv1alpha1.NetworkIsolationLevelOpen,
			},
		})).To(Succeed())
	}

	// O proprio servidor de API acrescenta a todo Pod as tolerancias de
	// not-ready e unreachable, pelo controlador de admissao
	// DefaultTolerationSeconds. Por isso as verificacoes olham a chave do
	// inquilino, e nunca o tamanho da lista.
	toleranciasDoInquilino := func(pod *corev1.Pod) []corev1.Toleration {
		var achadas []corev1.Toleration
		for _, t := range pod.Spec.Tolerations {
			if t.Key == TenantKey {
				achadas = append(achadas, t)
			}
		}
		return achadas
	}

	novoPod := func(namespace, nome string) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: nome, Namespace: namespace},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Name: "app", Image: "nginx"}},
			},
		}
	}

	Context("em Namespace de inquilino com capacidade dedicada", func() {
		It("injeta seletor e tolerancia na criacao", func() {
			criaInquilino("integra-dedicado", true)
			pod := novoPod("integra-dedicado", "carga")
			Expect(k8sClient.Create(ctx, pod)).To(Succeed())

			Expect(pod.Spec.NodeSelector).To(HaveKeyWithValue(TenantKey, "integra-dedicado"))
			Expect(toleranciasDoInquilino(pod)).To(ConsistOf(corev1.Toleration{
				Key:      TenantKey,
				Operator: corev1.TolerationOpEqual,
				Value:    "integra-dedicado",
				Effect:   corev1.TaintEffectNoSchedule,
			}))
		})
	})

	Context("em Namespace de inquilino sem capacidade dedicada", func() {
		It("deixa a carga como foi submetida", func() {
			criaInquilino("integra-comum", false)
			pod := novoPod("integra-comum", "carga")
			Expect(k8sClient.Create(ctx, pod)).To(Succeed())

			Expect(pod.Spec.NodeSelector).To(BeEmpty())
			Expect(toleranciasDoInquilino(pod)).To(BeEmpty())
		})
	})

	Context("em Namespace que nao pertence a inquilino nenhum", func() {
		It("deixa a carga como foi submetida e nao recusa a criacao", func() {
			Expect(k8sClient.Create(ctx, &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{Name: "integra-sem-dono"},
			})).To(Succeed())

			pod := novoPod("integra-sem-dono", "carga")
			Expect(k8sClient.Create(ctx, pod)).To(Succeed())

			Expect(pod.Spec.NodeSelector).To(BeEmpty())
			Expect(toleranciasDoInquilino(pod)).To(BeEmpty())
		})
	})

	Context("quando a carga ja declara o direcionamento", func() {
		It("preserva a declaracao da carga, inclusive para outro inquilino", func() {
			const outroInquilino = "vizinho"
			criaInquilino("integra-forjado", true)
			pod := novoPod("integra-forjado", "carga")
			pod.Spec.NodeSelector = map[string]string{TenantKey: outroInquilino}
			pod.Spec.Tolerations = []corev1.Toleration{{
				Key:      TenantKey,
				Operator: corev1.TolerationOpEqual,
				Value:    outroInquilino,
				Effect:   corev1.TaintEffectNoSchedule,
			}}
			Expect(k8sClient.Create(ctx, pod)).To(Succeed())

			// E este o comportamento que sustenta a afirmacao da secao 2.7.3: a
			// mutacao poe um valor padrao e nao impede a carga de declarar a
			// marcacao de outro inquilino. Impedir exigiria validacao.
			Expect(pod.Spec.NodeSelector).To(HaveKeyWithValue(TenantKey, outroInquilino))
			Expect(toleranciasDoInquilino(pod)).To(ConsistOf(corev1.Toleration{
				Key:      TenantKey,
				Operator: corev1.TolerationOpEqual,
				Value:    outroInquilino,
				Effect:   corev1.TaintEffectNoSchedule,
			}), "o webhook nao deve acrescentar a tolerancia do proprio inquilino sobre um direcionamento ja declarado")
		})
	})
})
