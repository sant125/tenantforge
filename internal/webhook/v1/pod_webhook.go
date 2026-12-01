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
	"context"
	"fmt"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"

	"github.com/go-logr/logr"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

// TenantKey e a chave usada tanto no rotulo do no quanto na marcacao de
// repulsa que o controller poe no NodePool do inquilino. As duas metades
// precisam casar com o que o tenant_controller.go escreve.
const TenantKey = "tenantforge.io/tenant"

var podlog = logf.Log.WithName("pod-webhook")

// SetupPodWebhookWithManager registers the webhook for Pod in the manager.
func SetupPodWebhookWithManager(mgr ctrl.Manager, enableNodePool bool) error {
	return ctrl.NewWebhookManagedBy(mgr, &corev1.Pod{}).
		WithDefaulter(&PodCustomDefaulter{
			// Leitura direta na API, e nao pelo cache do Manager. O servidor de
			// webhook do controller-runtime sobe antes dos caches sincronizarem,
			// entao uma leitura cacheada bloquearia ate a sincronizacao e as
			// primeiras admissoes estourariam o tempo limite.
			Reader:         mgr.GetAPIReader(),
			EnableNodePool: enableNodePool,
		}).
		Complete()
}

// O caminho precisa ser o mesmo que o controller-runtime registra, e para um
// tipo do grupo core (grupo vazio) ele monta /mutate--v1-pod, com dois hifens.
// O grupo no marcador tambem e vazio: "core.k8s.io" nao existe e produziria um
// MutatingWebhookConfiguration que nunca casa com Pod nenhum.
//
// Apenas em create. Os campos que o webhook escreve, nodeSelector e tolerations,
// sao imutaveis no Pod depois de criado, de modo que registrar update so geraria
// chamada inutil.
//
// failurePolicy=fail por decisao de projeto, discutida no capitol 6 do TCC: com
// ignore, a indisponibilidade do operator faria a carga do inquilino ser
// agendada em qualquer no sem aviso, que e pior do que falhar de forma visivel.
// O namespaceSelector aplicado em config/webhook/ limita o alcance dessa escolha
// aos Namespaces de inquilino.
//
// +kubebuilder:webhook:path=/mutate--v1-pod,mutating=true,failurePolicy=fail,sideEffects=None,groups="",resources=pods,verbs=create,versions=v1,name=mpod-v1.kb.io,admissionReviewVersions=v1

// PodCustomDefaulter injeta nas cargas do inquilino as duas definicoes que as
// direcionam aos nos dedicados a ele.
type PodCustomDefaulter struct {
	Reader         client.Reader
	EnableNodePool bool
}

// Default implementa webhook.CustomDefaulter para o tipo Pod.
//
// Vale repetir o que a secao 2.7.3 do TCC desenvolve: isto e valor padrao, nao
// imposicao. Um Pod que ja declare o seletor do inquilino passa como esta,
// inclusive quando aponta para outro inquilino. Transformar o direcionamento em
// fronteira exigiria um webhook de validacao, que segue fora do escopo.
func (d *PodCustomDefaulter) Default(ctx context.Context, pod *corev1.Pod) error {
	if !d.EnableNodePool {
		return nil
	}

	// O Namespace do inquilino tem o mesmo nome do recurso Tenant (RN06), entao
	// a identidade sai do proprio pedido, sem precisar ler o Namespace.
	var tenant multitenancyv1alpha1.Tenant
	if err := d.Reader.Get(ctx, types.NamespacedName{Name: pod.Namespace}, &tenant); err != nil {
		if apierrors.IsNotFound(err) {
			// Namespace que nao pertence a inquilino nenhum. O namespaceSelector
			// do registro ja deveria ter filtrado, e chegar aqui nao e erro.
			return nil
		}
		return fmt.Errorf("nao foi possivel ler o Tenant %q: %w", pod.Namespace, err)
	}

	if !tenant.Spec.NodePool {
		return nil
	}

	// O direcionamento e tratado como unidade. Se a carga ja declarou o seletor
	// do inquilino, ela abriu mao do valor padrao, e nada e injetado: acrescentar
	// so a tolerancia produziria um par incoerente, com a carga atraida para os
	// nos de um inquilino e tolerando a marcacao de outro.
	if declarado, existe := pod.Spec.NodeSelector[TenantKey]; existe {
		if declarado != tenant.Name {
			podlog.Info("Carga declara direcionamento para outro inquilino e foi mantida como esta",
				"Tenant", tenant.Name, "Namespace", pod.Namespace, "Declarado", declarado)
		}
		return nil
	}

	// Primeira metade: atrair. Sem o seletor, a carga pode ser agendada em
	// qualquer no que tolere a marcacao.
	if pod.Spec.NodeSelector == nil {
		pod.Spec.NodeSelector = map[string]string{}
	}
	pod.Spec.NodeSelector[TenantKey] = tenant.Name

	// Segunda metade: tolerar. Sem a tolerancia, a marcacao do no repele a
	// propria carga do inquilino.
	tolerancia := corev1.Toleration{
		Key:      TenantKey,
		Operator: corev1.TolerationOpEqual,
		Value:    tenant.Name,
		Effect:   corev1.TaintEffectNoSchedule,
	}
	// A tolerancia pode ja estar coberta por uma declaracao mais ampla da
	// carga, por exemplo com o operador Exists, e nesse caso acrescentar outra
	// nao mudaria o agendamento.
	if !tolera(logf.FromContext(ctx), pod.Spec.Tolerations, tolerancia) {
		pod.Spec.Tolerations = append(pod.Spec.Tolerations, tolerancia)
	}

	podlog.Info("Direcionamento injetado na carga do inquilino",
		"Tenant", tenant.Name, "Namespace", pod.Namespace, "Nome", pod.Name, "GerarNome", pod.GenerateName)
	return nil
}

// tolera diz se a lista declarada no Pod ja cobre a marcacao que seria
// injetada. Usa o proprio comparador de k8s.io/api em vez de comparar campo a
// campo, porque uma tolerancia com Operator Exists, ou sem Effect, cobre a
// marcacao sem ser igual a ela.
//
// O terceiro argumento desliga os operadores de comparacao numerica Lt e Gt,
// que sao alfa na plataforma: sem a funcionalidade habilitada no servidor de
// API, uma tolerancia que os use nao vale, e considera-la aqui faria o webhook
// deixar de injetar a tolerancia que a carga de fato precisa.
func tolera(log logr.Logger, declaradas []corev1.Toleration, alvo corev1.Toleration) bool {
	for _, t := range declaradas {
		if t.ToleratesTaint(log, &corev1.Taint{
			Key:    alvo.Key,
			Value:  alvo.Value,
			Effect: alvo.Effect,
		}, false) {
			return true
		}
	}
	return false
}
