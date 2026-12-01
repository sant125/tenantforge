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

package ui

import (
	"embed"
	"fmt"
	iofs "io/fs"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// montaCarga traduz o pedido da tela no recurso TenantWorkload.
//
// A quantidade de processador e memoria e exigida porque a ResourceQuota do
// inquilino recusa carga que nao a declare, conforme a RT01 do Capitulo 4.
// Pedir isso no formulario, com mensagem propria, e melhor do que deixar o
// servidor de API recusar depois com uma mensagem sobre cota.
func montaCarga(namespace string, p pedidoCarga) (*multitenancyv1alpha1.TenantWorkload, error) {
	if p.CPU == "" || p.Memoria == "" {
		return nil, fmt.Errorf("processador e memoria sao obrigatorios: a cota do inquilino recusa carga sem essa declaracao")
	}
	cpu, err := resource.ParseQuantity(p.CPU)
	if err != nil {
		return nil, fmt.Errorf("processador com valor invalido %q: %w", p.CPU, err)
	}
	mem, err := resource.ParseQuantity(p.Memoria)
	if err != nil {
		return nil, fmt.Errorf("memoria com valor invalido %q: %w", p.Memoria, err)
	}

	replicas := p.Replicas
	return &multitenancyv1alpha1.TenantWorkload{
		ObjectMeta: metav1.ObjectMeta{Name: p.Nome, Namespace: namespace},
		Spec: multitenancyv1alpha1.TenantWorkloadSpec{
			Image:    p.Imagem,
			Replicas: &replicas,
			Resources: multitenancyv1alpha1.WorkloadResources{
				Requests: corev1.ResourceList{
					corev1.ResourceCPU:    cpu,
					corev1.ResourceMemory: mem,
				},
			},
		},
	}, nil
}

// fs devolve a subarvore dos arquivos estaticos, para que a raiz do servidor
// seja a pagina e nao o diretorio que a contem.
func fs(conteudo embed.FS) (iofs.FS, error) {
	return iofs.Sub(conteudo, "estatico")
}
