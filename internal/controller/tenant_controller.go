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
	"maps"

	// minha API customizada, pra poder criar e trabalhar com Tenants
	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"
	"go.yaml.in/yaml/v2"

	// corev1, pra poder criar e trabalhar com Namespaces/Pods/Services/ConfigMaps/Secrets, etc.
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"

	// trampar com o core do networkingv1, netpols, specificamente, pra poder criar NetworkPolicies
	networkingv1 "k8s.io/api/networking/v1"
	// metav1, pra poder criar e trabalhar com ObjectMeta, LabelSelectors, etc.
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	// runtime, pra poder criar e trabalhar com Schemes, OwnerReferences, etc.
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"

	// trampar com controller-runtime, pra poder criar e trabalhar com Controllers, Reconciles, Managers, etc. Usa o client-go por baixo dos panos.
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	// interface de log do controller-runtime, pra poder logar mensagens de debug/info/warn/error
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	// karpenter modules
	karpenterv1 "sigs.k8s.io/karpenter/pkg/apis/v1"
)

// TenantReconciler reconciles a Tenant object
type TenantReconciler struct {
	client.Client
	Scheme                  *runtime.Scheme
	IngressSourceLabelKey   string
	IngressSourceLabelValue string
	ConfigMapName           string
	ConfigMapNamespace      string
	EnableNodePool          bool
}

type TenantReconcilerConfig struct {
	// namespaceLabels sao rotulos extras aplicados ao Namespace do inquilino,
	// para integracoes que dependem de marcacao, como a injecao de sidecar de
	// uma malha de servicos. Ficam aqui, e nao no codigo, porque dependem do
	// que esta instalado no cluster e nao do artefato.
	NamespaceLabels map[string]string `yaml:"namespaceLabels"`

	// tiers associa cada porte declaravel no Tenant aos limites agregados que a
	// ResourceQuota correspondence vai impor. A chave e o valor do campo
	// spec.tier, e o conteudo e um conjunto de recursos do Kubernetes, de modo
	// que quem administra a plataforma pode limitar tambem contagem de objetos
	// ou armazenamento, e nao apenas processador e memoria.
	//
	// O conjunto de portes aceitos continua fixo no esquema da CRD, validado
	// pelo servidor de API no memento da escrita. O que saiu do codigo foi o
	// mapeamento de cada porte em numeros, que e decisao de capacidade do
	// cluster e muda sem que a API do inquilino mude.
	Tiers map[string]map[string]string `yaml:"tiers"`

	InstaceTypes []string `yaml:"instanceTypes"`
	MinSize      int      `yaml:"minSize"`
	MaxSize      int      `yaml:"maxSize"`
	// NodeClass e obrigatorio no NodePool do Karpenter e e especifico do
	// provedor: na AWS, group karpenter.k8s.aws e kind EC2NodeClass.
	NodeClassGroup string `yaml:"nodeClassGroup"`
	NodeClassKind  string `yaml:"nodeClassKind"`
	NodeClassName  string `yaml:"nodeClassName"`
}

// Regras de acesso do controller. Cada verbo abaixo corresponde a uma chamada
// que o laco de fato faz, e nenhum esta aqui por precaucao. O mapeamento:
//
//	Get + List + For()   -> get, list, watch
//	CreateOrUpdate       -> get, create, update, mais list e watch
//	Owns()               -> list, watch
//	Watches()            -> list, watch
//
// O list e o watch do CreateOrUpdate nao sao obvios e custaram uma depuracao: o
// cliente que o Manager entrega ao Reconciler le pelo cache, e a primeira
// leitura de um tipo sobe um informer para ele. Sem permissao de list e watch o
// informer nao sincroniza, e a leitura fica bloqueada em vez de falhar. O laco
// trava sem erro e sem concluir. Vale para todo tipo lido pelo laco, inclusive
// os que nenhum Owns observa, caso do NodePool.
//
// Dai decorrem duas ausencias deliberadas. Nao ha delete em recurso derivado
// nenhum, porque o laco nunca apaga: a remocao em cascata e executada pelo
// coletor de lixo do plano de controle, com as credenciais dele. E nao ha patch,
// porque CreateOrUpdate escreve com update.
//
// O subrecurso de finalizers e a unica regra que nao corresponde a uma chamada
// direta: ela existe porque SetControllerReference marca blockOwnerDeletion na
// referencia de propriedade, e o controlador de admissao que verifica essa
// marcacao exige permissao de update no subrecurso de finalizers do
// proprietario.
const (
	// RotuloInquilino identifica o inquilino dono do recurso. E a mesma chave
	// usada na marcacao de repulsa do NodePool e no seletor que o webhook de
	// admissao injeta nas cargas.
	RotuloInquilino = "tenantforge.io/tenant"
	// RotuloCliente registra nos recursos derivados a qual cliente o inquilino
	// pertence, de modo que spec.clientName tenha efeito observavel e permita
	// agrupar ambientes distintos do mesmo cliente.
	RotuloCliente = "tenantforge.io/client"

	// CondicaoDisponivel e o tipo de condicao publicado em status.conditions.
	CondicaoDisponivel = "Available"
)

// mescla acrescenta rotulos ao mapa existente em vez de substitui-lo.
//
// Substituir o mapa inteiro parece mais simples e esta errado por dois motivos.
// O primeiro e que o Namespace e terreno compartilhado: o proprio servidor de
// API mantem nele o rotulo kubernetes.io/metadata.name, e outros components
// podem manter os seus. O segundo decorre do primeiro: ao devolver um mapa sem
// esse rotulo, a funcao de criacao ou atualizacao conclui que o objeto mudou e
// emite um update a cada reconciliacao. O servidor repoe o rotulo e nao
// incrementa a versao do recurso, de modo que o desperdicio nao aparece em
// metadata.resourceVersion: ele so aparece no resultado devolvido pela propria
// funcao, que e o segundo instrumento exigido pelo RNF01.
func mescla(atuais, novos map[string]string) map[string]string {
	if atuais == nil {
		atuais = map[string]string{}
	}
	maps.Copy(atuais, novos)
	return atuais
}

// rotulosDeIdentidade sao os rotulos que o operator sempre impoe, e que a
// parametrizacao externa nao pode sobrescrever.
func rotulosDeIdentidade(tenant *multitenancyv1alpha1.Tenant) map[string]string {
	return map[string]string{
		RotuloInquilino: tenant.Name,
		RotuloCliente:   tenant.Spec.ClientName,
	}
}

// +kubebuilder:rbac:groups=multitenancy.tenantforge.io,resources=tenants,verbs=get;list;watch
// +kubebuilder:rbac:groups=multitenancy.tenantforge.io,resources=tenants/status,verbs=update
// +kubebuilder:rbac:groups=multitenancy.tenantforge.io,resources=tenants/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;watch;create;update
// +kubebuilder:rbac:groups="",resources=resourcequotas,verbs=get;list;watch;create;update
// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;list;watch
// +kubebuilder:rbac:groups=networking.k8s.io,resources=networkpolicies,verbs=get;list;watch;create;update
// +kubebuilder:rbac:groups=karpenter.sh,resources=nodepools,verbs=get;list;watch;create;update

// Reconcile leva um inquilino do estado declarado ao estado observado.
//
// E chamada a cada evento sobre o Tenant e sobre os recursos derivados dele, e
// tambem quando o ConfigMap de parametros muda. Nao recebe o que mudou: busca o
// estado atual e decide, de modo que executar uma vez ou cem vezes sobre o mesmo
// estado produz o mesmo resultado.
func (r *TenantReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	log.Info("Reconciling Tenant", "Name", req.NamespacedName)

	// O Tenant vem primeiro. Se ele nao existe, o evento se refere a um objeto
	// ja excluido e nao ha o que reconciliar: os recursos derivados sao
	// removidos pelo coletor de lixo do plano de controle.
	var tenant multitenancyv1alpha1.Tenant
	if err := r.Get(ctx, req.NamespacedName, &tenant); err != nil {
		if apierrors.IsNotFound(err) {
			log.Info("Tenant nao encontrado, nada a reconciliar", "Tenant", req.Name)
			return ctrl.Result{}, nil
		}
		log.Error(err, "Failed to get Tenant")
		return ctrl.Result{}, err
	}

	var cm corev1.ConfigMap
	if err := r.Get(ctx, types.NamespacedName{Name: r.ConfigMapName, Namespace: r.ConfigMapNamespace}, &cm); err != nil {
		if apierrors.IsNotFound(err) {
			// Devolver sucesso aqui deixaria o inquilino parado sem nada
			// indicando o motivo, ate que alguem alterasse o Tenant. Devolver
			// falha reenfileira o pedido com atraso progression e torna o estado
			// visivel nas metrics de erro e em status.conditions.
			err = fmt.Errorf("ConfigMap de parameters %s/%s nao encontrado",
				r.ConfigMapNamespace, r.ConfigMapName)
		}
		log.Error(err, "Failed to get ConfigMap", "ConfigMap", r.ConfigMapName)
		return r.falha(ctx, &tenant, "ConfigMapIndisponivel", err)
	}

	var configs TenantReconcilerConfig
	if err := yaml.Unmarshal([]byte(cm.Data["config.yaml"]), &configs); err != nil {
		log.Error(err, "Failed to unmarshal ConfigMap data", "ConfigMap", r.ConfigMapName)
		return r.falha(ctx, &tenant, "ConfigMapInvalido", err)
	}
	log.Info("Configs loaded from ConfigMap", "Configs", configs)

	tenantNamespace := tenant.Name

	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: tenantNamespace,
		},
	}

	result, err := controllerutil.CreateOrUpdate(ctx, r.Client, ns, func() error {
		// Um Namespace preexistente que nao seja deste inquilino nao e adotado.
		// Sem esta recusa, criar um Tenant com o nome de um Namespace em uso
		// transferiria a propriedade dele ao inquilino, e a exclusao posterior
		// do Tenant levaria junto tudo que ele contem. UID vazio significa que o
		// objeto ainda nao existe e sera criado agora.
		if ns.UID != "" && ns.Labels[RotuloInquilino] != tenant.Name {
			return fmt.Errorf("o Namespace %q ja existe e nao pertence ao inquilino %q: "+
				"rotule-o com %s=%s para adota-lo deliberadamente",
				tenantNamespace, tenant.Name, RotuloInquilino, tenant.Name)
		}
		// Os rotulos de parametrizacao primeiro, os de identidade depois, de
		// modo que o ConfigMap nao consiga sobrescrever a identidade.
		ns.Labels = mescla(ns.Labels, configs.NamespaceLabels)
		ns.Labels = mescla(ns.Labels, rotulosDeIdentidade(&tenant))
		return controllerutil.SetControllerReference(&tenant, ns, r.Scheme)
	})

	if err != nil {
		log.Error(err, "Failed to create or update Namespace", "Namespace", tenantNamespace)
		return r.falha(ctx, &tenant, "NamespaceIndisponivel", err)
	}
	log.Info("Successfully reconciled Namespace", "Namespace", tenantNamespace, "Result", result)

	if tenant.Spec.NetworkIsolation == multitenancyv1alpha1.NetworkIsolationLevelIsolated {
		log.Info("Tenant requires network isolation, creating NetworkPolicy", "Tenant", tenant.Name)
		netpol := &networkingv1.NetworkPolicy{
			ObjectMeta: metav1.ObjectMeta{
				Name:      tenant.Name + "-network-policy",
				Namespace: tenantNamespace,
			},
		}

		udpPort := intstr.FromInt(53)
		// Regras de saida. A primeira libera a resolucao de nomes, e a segunda
		// libera o trafego para o proprio Namespace.
		//
		// A segunda nao e redundante com a regra de entrada que permite o mesmo
		// Namespace: uma conexao so se estabelece quando a saida de quem chama e
		// a entrada de quem recebe estao ambas liberadas. Sem ela, a entrada
		// nunca chega a ser avaliada, porque o pacote e descartado na saida do
		// cliente, e duas cargas do mesmo inquilino ficam impedidas de conversar,
		// ao contrario do que a RN06 declara. O cenario C5 mede exatamente isso.
		egressRules := []networkingv1.NetworkPolicyEgressRule{
			{
				Ports: []networkingv1.NetworkPolicyPort{
					{
						Protocol: func() *corev1.Protocol {
							proto := corev1.ProtocolUDP
							return &proto
						}(),
						Port: &udpPort,
					},
				},
				To: []networkingv1.NetworkPolicyPeer{
					{
						IPBlock: &networkingv1.IPBlock{
							CIDR: "0.0.0.0/0",
						},
					},
				},
			},
			{
				To: []networkingv1.NetworkPolicyPeer{
					{
						PodSelector: &metav1.LabelSelector{},
					},
				},
			},
		}
		ingressRules := []networkingv1.NetworkPolicyIngressRule{
			{
				From: []networkingv1.NetworkPolicyPeer{
					{
						NamespaceSelector: &metav1.LabelSelector{
							MatchLabels: map[string]string{
								r.IngressSourceLabelKey: r.IngressSourceLabelValue,
							},
						},
					},
				},
			},
			{
				From: []networkingv1.NetworkPolicyPeer{
					{
						PodSelector: &metav1.LabelSelector{},
					},
				},
			},
		}

		result, err = controllerutil.CreateOrUpdate(ctx, r.Client, netpol, func() error {
			// So defino as specs pós get, pra não perder por sobrescrever oq ja tinha no netpol anteriormente
			netpol.Spec = networkingv1.NetworkPolicySpec{
				PodSelector: metav1.LabelSelector{},
			}
			netpol.Spec.Ingress = []networkingv1.NetworkPolicyIngressRule{ingressRules[0], ingressRules[1]} // Allow ingress from the same namespace and from the ingress source
			netpol.Spec.Egress = egressRules                                                                // DNS e o proprio Namespace
			netpol.Spec.PolicyTypes = []networkingv1.PolicyType{
				networkingv1.PolicyTypeIngress,
				networkingv1.PolicyTypeEgress,
			}
			netpol.Labels = mescla(netpol.Labels, rotulosDeIdentidade(&tenant))
			return controllerutil.SetControllerReference(&tenant, netpol, r.Scheme)
		})
		if err != nil {
			log.Error(err, "Failed to create or update NetworkPolicy", "NetworkPolicy", netpol.Name)
			return r.falha(ctx, &tenant, "NetworkPolicyIndisponivel", err)
		}
		log.Info("Successfully reconciled NetworkPolicy", "NetworkPolicy", netpol.Name, "Result", result)
	} else {
		log.Info("Tenant does not require network isolation, skipping NetworkPolicy creation", "Tenant", tenant.Name)
	}

	// Configure ResourceQuota based on TenantTier
	quota := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{
			Name:      tenant.Name + "-resource-quota",
			Namespace: tenantNamespace,
		},
	}

	limit, err := limitesDoPorte(configs, tenant.Spec.TenantTier)
	if err != nil {
		log.Error(err, "Cannot resolve tier limits", "Tenant", tenant.Name, "Tier", tenant.Spec.TenantTier)
		return r.falha(ctx, &tenant, "PorteNaoConfigurado", err)
	}
	result, err = controllerutil.CreateOrUpdate(ctx, r.Client, quota, func() error {
		quota.Spec.Hard = limit
		quota.Labels = mescla(quota.Labels, rotulosDeIdentidade(&tenant))
		return controllerutil.SetControllerReference(&tenant, quota, r.Scheme)
	})
	if err != nil {
		log.Error(err, "Failed to create or update ResourceQuota for Tenant", "ResourceQuota", quota.Name)
		return r.falha(ctx, &tenant, "ResourceQuotaIndisponivel", err)
	}
	log.Info("Successfully reconciled ResourceQuota", "ResourceQuota", quota.Name, "Result", result)

	// Capacidade dedicada. Fica por ultimo porque nao depende dos recursos
	// acima: o NodePool e cluster-scoped, igual ao proprio Tenant, e e por isso
	// que o Tenant pode ser dono dele.
	if r.EnableNodePool && tenant.Spec.NodePool {
		if configs.NodeClassName == "" || configs.NodeClassKind == "" || configs.NodeClassGroup == "" {
			err := fmt.Errorf("nodeClass incompleto no ConfigMap %s/%s: o NodePool do Karpenter exige group, kind e name",
				r.ConfigMapNamespace, r.ConfigMapName)
			log.Error(err, "Cannot build NodePool", "Tenant", tenant.Name)
			return r.falha(ctx, &tenant, "NodeClassIncompleto", err)
		}

		nodePool := &karpenterv1.NodePool{
			ObjectMeta: metav1.ObjectMeta{
				Name: tenant.Name,
			},
		}

		log.Info("Creating or updating NodePool for Tenant", "Tenant", tenant.Name)
		result, err = controllerutil.CreateOrUpdate(ctx, r.Client, nodePool, func() error {
			// So on-demand: capacidade dedicada perde o sentido se o no puder
			// ser recuperado pelo provedor no meio da execucao.
			requirements := []karpenterv1.NodeSelectorRequirementWithMinValues{
				{
					Key:      karpenterv1.CapacityTypeLabelKey,
					Operator: corev1.NodeSelectorOpIn,
					Values:   []string{karpenterv1.CapacityTypeOnDemand},
				},
			}
			if len(configs.InstaceTypes) > 0 {
				requirements = append(requirements, karpenterv1.NodeSelectorRequirementWithMinValues{
					Key:      corev1.LabelInstanceTypeStable,
					Operator: corev1.NodeSelectorOpIn,
					Values:   configs.InstaceTypes,
				})
			}

			nodePool.Labels = mescla(nodePool.Labels, rotulosDeIdentidade(&tenant))
			nodePool.Spec.Template = karpenterv1.NodeClaimTemplate{
				ObjectMeta: karpenterv1.ObjectMeta{
					// Rotulos gravados nos nos provisionados. E o par que o
					// webhook de admissao usa como seletor nas cargas.
					Labels: rotulosDeIdentidade(&tenant),
				},
				Spec: karpenterv1.NodeClaimTemplateSpec{
					// As duas metades do isolamento por no: a marcacao repele
					// quem nao a tolera, o rotulo acima permite atrair a carga
					// do inquilino.
					Taints: []corev1.Taint{{
						Key:    RotuloInquilino,
						Value:  tenant.Name,
						Effect: corev1.TaintEffectNoSchedule,
					}},
					Requirements: requirements,
					NodeClassRef: &karpenterv1.NodeClassReference{
						Group: configs.NodeClassGroup,
						Kind:  configs.NodeClassKind,
						Name:  configs.NodeClassName,
					},
				},
			}

			// O Karpenter provisiona sob demanda, entao nao existe minimo: o
			// minSize do ConfigMap nao tem equivalente e fica sem uso aqui.
			if configs.MaxSize > 0 {
				nodePool.Spec.Limits = karpenterv1.Limits{
					corev1.ResourceName("nodes"): *resource.NewQuantity(int64(configs.MaxSize), resource.DecimalSI),
				}
			}

			return controllerutil.SetControllerReference(&tenant, nodePool, r.Scheme)
		})
		if err != nil {
			log.Error(err, "Failed to create or update NodePool for Tenant", "NodePool", nodePool.Name)
			return r.falha(ctx, &tenant, "NodePoolIndisponivel", err)
		}
		log.Info("Successfully reconciled NodePool", "NodePool", nodePool.Name, "Result", result)
	}

	// RF12. Publicar o estado no proprio Tenant e o que permite ao solicitante
	// consultar o inquilino sem precisar conhecer os recursos derivados, que e
	// justamente o vocabulario que a abstracao pretende poupar (UC04).
	if err := r.marcaEstado(ctx, &tenant, metav1.ConditionTrue, "Reconciliado",
		"Todos os recursos derivados estao convergidos"); err != nil {
		log.Error(err, "Failed to update Tenant status", "Tenant", tenant.Name)
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

// marcaEstado publica a condicao em status.conditions, e so escreve quando algo
// muda. A guarda importa para o RNF01: escrever o estado dispara um novo evento
// sobre o Tenant, e gravar sempre produziria um laco de reconciliacoes que
// nunca estabiliza.
func (r *TenantReconciler) marcaEstado(ctx context.Context, tenant *multitenancyv1alpha1.Tenant,
	estado metav1.ConditionStatus, motivo, mensagem string) error {
	mudou := meta.SetStatusCondition(&tenant.Status.Conditions, metav1.Condition{
		Type:               CondicaoDisponivel,
		Status:             estado,
		Reason:             motivo,
		Message:            mensagem,
		ObservedGeneration: tenant.Generation,
	})
	if !mudou {
		return nil
	}
	return r.Status().Update(ctx, tenant)
}

// falha registra o motivo no estado do inquilino e devolve o erro original ao
// arcabouco, que reenfileira o pedido com atraso progression. O erro de escrita
// do estado nao substitui o erro de origem: ele seria menos information.
func (r *TenantReconciler) falha(ctx context.Context, tenant *multitenancyv1alpha1.Tenant,
	motivo string, origem error) (ctrl.Result, error) {
	if err := r.marcaEstado(ctx, tenant, metav1.ConditionFalse, motivo, origem.Error()); err != nil {
		logf.FromContext(ctx).Error(err, "Failed to update Tenant status", "Tenant", tenant.Name)
	}
	return ctrl.Result{}, origem
}

// limitesDoPorte traduz o porte declarado no Tenant nos limites agregados que a
// ResourceQuota vai impor, a partir do que o ConfigMap define.
//
// Um porte sem limites configurados e erro, e nao motivo para aplicar um padrao
// embutido. A razao e a mesma que justifica interromper a reconciliacao quando o
// ConfigMap inteiro esta ausente: um valor padrao silencioso produziria um
// inquilino com teto diferente do pretendido sem que nada o indicasse, e o
// desvio so apareceria quando a carga batesse no limite errado.
func limitesDoPorte(configs TenantReconcilerConfig, porte multitenancyv1alpha1.TenantTier) (corev1.ResourceList, error) {
	bruto, definido := configs.Tiers[string(porte)]
	if !definido || len(bruto) == 0 {
		return nil, fmt.Errorf("o porte %q nao tem limites definidos em tiers no ConfigMap de parameters", porte)
	}

	limites := corev1.ResourceList{}
	for nome, valor := range bruto {
		quantidade, err := resource.ParseQuantity(valor)
		if err != nil {
			return nil, fmt.Errorf("limite %q do porte %q com valor invalido %q: %w", nome, porte, valor, err)
		}
		limites[corev1.ResourceName(nome)] = quantidade
	}
	return limites, nil
}

// SetupWithManager registra o laco no Manager e declara o que o acorda: o
// proprio Tenant, os recursos derivados que ele possui e o ConfigMap de
// parametros, cuja alteracao reconcilia todos os inquilinos.
func (r *TenantReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&multitenancyv1alpha1.Tenant{}).
		Owns(&corev1.Namespace{}).
		Owns(&networkingv1.NetworkPolicy{}).
		Owns(&corev1.ResourceQuota{}).
		Watches(
			&corev1.ConfigMap{},
			handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, a client.Object) []reconcile.Request {
				if a.GetName() != r.ConfigMapName || a.GetNamespace() != r.ConfigMapNamespace {
					return []reconcile.Request{}
				}
				logf.Log.Info("ConfigMap '" + r.ConfigMapName + "' changed, reconciling all Tenants")
				// When the ConfigMap changes, we want to reconcile all Tenants
				var tenantList multitenancyv1alpha1.TenantList
				if err := r.List(ctx, &tenantList); err != nil {
					logf.Log.Error(err, "Failed to list Tenants for ConfigMap change")
					return []reconcile.Request{}
				}
				var requests []reconcile.Request
				for _, tenant := range tenantList.Items {
					requests = append(requests, reconcile.Request{
						NamespacedName: types.NamespacedName{
							Name: tenant.Name,
						},
					})
				}
				return requests
			}),
		).
		Named("tenant").
		Complete(r)
}
