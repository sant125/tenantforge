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
	"testing"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Estes testes exercitam o defaulter direto, com um leitor falso no lugar da
// API. Nao dependem do envtest e por isso rodam em qualquer maquina. O caminho
// de ponta a ponta, em que o Pod passa pela admissao de um servidor de API de
// verdade, esta no webhook_suite_test.go.

func tenantDeTeste(nome string, nodePool bool) *multitenancyv1alpha1.Tenant {
	return &multitenancyv1alpha1.Tenant{
		ObjectMeta: metav1.ObjectMeta{Name: nome},
		Spec: multitenancyv1alpha1.TenantSpec{
			ClientName:       nome,
			NodePool:         nodePool,
			TenantTier:       multitenancyv1alpha1.TenantTierSmall,
			NetworkIsolation: multitenancyv1alpha1.NetworkIsolationLevelOpen,
		},
	}
}

func defaulterCom(habilitado bool, objs ...runtime.Object) *PodCustomDefaulter {
	esquema := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(esquema); err != nil {
		panic(err)
	}
	if err := multitenancyv1alpha1.AddToScheme(esquema); err != nil {
		panic(err)
	}
	return &PodCustomDefaulter{
		Reader:         fake.NewClientBuilder().WithScheme(esquema).WithRuntimeObjects(objs...).Build(),
		EnableNodePool: habilitado,
	}
}

func podEm(namespace string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{GenerateName: "carga-", Namespace: namespace},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx"}}},
	}
}

func temSeletorDoInquilino(pod *corev1.Pod, valor string) bool {
	v, ok := pod.Spec.NodeSelector[TenantKey]
	return ok && v == valor
}

func contaTolerancias(pod *corev1.Pod, valor string) int {
	n := 0
	for _, t := range pod.Spec.Tolerations {
		if t.Key == TenantKey && t.Value == valor && t.Effect == corev1.TaintEffectNoSchedule {
			n++
		}
	}
	return n
}

func TestInjetaDirecionamentoQuandoInquilinoPedeNosDedicados(t *testing.T) {
	d := defaulterCom(true, tenantDeTeste("inq-a", true))
	pod := podEm("inq-a")

	if err := d.Default(context.Background(), pod); err != nil {
		t.Fatalf("Default devolveu erro: %v", err)
	}
	if !temSeletorDoInquilino(pod, "inq-a") {
		t.Errorf("seletor nao injetado: %v", pod.Spec.NodeSelector)
	}
	if contaTolerancias(pod, "inq-a") != 1 {
		t.Errorf("esperava uma tolerancia, veio %v", pod.Spec.Tolerations)
	}
}

func TestNaoInjetaQuandoInquilinoNaoPedeNosDedicados(t *testing.T) {
	d := defaulterCom(true, tenantDeTeste("inq-b", false))
	pod := podEm("inq-b")

	if err := d.Default(context.Background(), pod); err != nil {
		t.Fatalf("Default devolveu erro: %v", err)
	}
	if len(pod.Spec.NodeSelector) != 0 || len(pod.Spec.Tolerations) != 0 {
		t.Errorf("carga alterada sem o inquilino pedir capacidade dedicada: %+v", pod.Spec)
	}
}

func TestNaoInjetaEmNamespaceQueNaoEDeInquilino(t *testing.T) {
	d := defaulterCom(true, tenantDeTeste("inq-a", true))
	pod := podEm("kube-system")

	if err := d.Default(context.Background(), pod); err != nil {
		t.Fatalf("Default devolveu erro em Namespace sem Tenant: %v", err)
	}
	if len(pod.Spec.NodeSelector) != 0 || len(pod.Spec.Tolerations) != 0 {
		t.Errorf("carga de fora do inquilino alterada: %+v", pod.Spec)
	}
}

func TestNaoInjetaComCapacidadeDedicadaDesabilitada(t *testing.T) {
	// Sem --enable-node-pool o controller nao emite NodePool, entao nao existe
	// no rotulado: injetar o seletor deixaria a carga sem no elegivel.
	d := defaulterCom(false, tenantDeTeste("inq-a", true))
	pod := podEm("inq-a")

	if err := d.Default(context.Background(), pod); err != nil {
		t.Fatalf("Default devolveu erro: %v", err)
	}
	if len(pod.Spec.NodeSelector) != 0 || len(pod.Spec.Tolerations) != 0 {
		t.Errorf("carga alterada com a funcionalidade desligada: %+v", pod.Spec)
	}
}

func TestPreservaSeletorJaDeclaradoPelaCarga(t *testing.T) {
	// Mutacao e valor padrao, nao imposicao: a secao 2.7.3 do TCC se apoia neste
	// comportamento para sustentar que dedicar nos nao e fronteira de seguranca.
	d := defaulterCom(true, tenantDeTeste("inq-a", true))
	pod := podEm("inq-a")
	pod.Spec.NodeSelector = map[string]string{TenantKey: "outro-inquilino"}

	if err := d.Default(context.Background(), pod); err != nil {
		t.Fatalf("Default devolveu erro: %v", err)
	}
	if !temSeletorDoInquilino(pod, "outro-inquilino") {
		t.Errorf("seletor declarado pela carga foi sobrescrito: %v", pod.Spec.NodeSelector)
	}
	if len(pod.Spec.Tolerations) != 0 {
		t.Errorf("tolerancia injetada sobre direcionamento declarado pela carga: %+v", pod.Spec.Tolerations)
	}
}

func TestPreservaOutrasChavesDoSeletor(t *testing.T) {
	d := defaulterCom(true, tenantDeTeste("inq-a", true))
	pod := podEm("inq-a")
	pod.Spec.NodeSelector = map[string]string{"kubernetes.io/os": "linux"}

	if err := d.Default(context.Background(), pod); err != nil {
		t.Fatalf("Default devolveu erro: %v", err)
	}
	if pod.Spec.NodeSelector["kubernetes.io/os"] != "linux" {
		t.Errorf("chave preexistente perdida: %v", pod.Spec.NodeSelector)
	}
	if !temSeletorDoInquilino(pod, "inq-a") {
		t.Errorf("seletor do inquilino nao acrescentado: %v", pod.Spec.NodeSelector)
	}
}

func TestNaoDuplicaToleranciaJaCoberta(t *testing.T) {
	d := defaulterCom(true, tenantDeTeste("inq-a", true))
	pod := podEm("inq-a")
	pod.Spec.Tolerations = []corev1.Toleration{{
		Key:      TenantKey,
		Operator: corev1.TolerationOpExists,
	}}

	if err := d.Default(context.Background(), pod); err != nil {
		t.Fatalf("Default devolveu erro: %v", err)
	}
	if len(pod.Spec.Tolerations) != 1 {
		t.Errorf("tolerancia duplicada: %+v", pod.Spec.Tolerations)
	}
}

func TestEIdempotente(t *testing.T) {
	// O webhook so corre na criacao, mas repetir precisa dar o mesmo resultado:
	// e a mesma propriedade que o laco de reconciliacao exige.
	d := defaulterCom(true, tenantDeTeste("inq-a", true))
	pod := podEm("inq-a")

	for i := range 3 {
		if err := d.Default(context.Background(), pod); err != nil {
			t.Fatalf("Default devolveu erro na passagem %d: %v", i, err)
		}
	}
	if len(pod.Spec.NodeSelector) != 1 || contaTolerancias(pod, "inq-a") != 1 {
		t.Errorf("resultado mudou entre passages: %+v", pod.Spec)
	}
}
