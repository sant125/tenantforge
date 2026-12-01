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

// Package ui serve a interface de preenchimento do recurso Tenant.
//
// A decisao de projeto que organiza este pacote e a seguinte: a interface nao
// possui identidade propria perante o cluster. Toda requisicao ao servidor de
// API e feita em nome de quem usa a interface, por personificacao.
//
// A razao e a mesma que a Secao 2.7.1 do trabalho desenvolve. O isolamento
// entre inquilinos e sustentado pela avaliacao de regras de autorizacao no
// plano de controle compartilhado. Uma interface que escrevesse com conta de
// servico propria se tornaria uma segunda fronteira de autorizacao, fora do
// alcance do RBAC do cluster: quem alcancasse a interface poderia criar
// inquilinos independentemente das permissoes que possui. Com personificacao,
// quem decide continua sendo o servidor de API, e a interface so muda o
// vocabulario do pedido.
package ui

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

//go:embed estatico/*
var estatico embed.FS

// Servidor expoe a interface e traduz cada requisicao em escrita na API do
// cluster, sempre em nome de quem fez a requisicao.
type Servidor struct {
	// Config e a configuracao base de acesso ao cluster. Ela nunca e usada
	// diretamente: cada requisicao deriva dela uma copia com a identidade de
	// quem chamou.
	Config *rest.Config
	// Scheme precisa conhecer os tipos do artefato.
	Scheme *runtime.Scheme
	// CabecalhoUsuario e CabecalhoGrupos nomeiam os cabecalhos de onde a
	// identidade e lida. Quem os preenche e o proxy de autenticacao colocado
	// na frente desta interface, que fica fora do recorte deste trabalho.
	CabecalhoUsuario string
	CabecalhoGrupos  string
}

// identidade extrai de quem e a requisicao. Ausencia de identidade e recusa, e
// nao acesso anonimo: sem isso a interface voltaria a ser uma fronteira de
// autorizacao propria, que e exatamente o que o desenho evita.
func (s *Servidor) identidade(r *http.Request) (string, []string, error) {
	usuario := strings.TrimSpace(r.Header.Get(s.CabecalhoUsuario))
	if usuario == "" {
		return "", nil, fmt.Errorf("requisicao sem identidade no cabecalho %s", s.CabecalhoUsuario)
	}
	var grupos []string
	for _, g := range r.Header.Values(s.CabecalhoGrupos) {
		for parte := range strings.SplitSeq(g, ",") {
			if p := strings.TrimSpace(parte); p != "" {
				grupos = append(grupos, p)
			}
		}
	}
	return usuario, grupos, nil
}

// clienteDe devolve um cliente que age como quem fez a requisicao.
func (s *Servidor) clienteDe(r *http.Request) (client.Client, error) {
	usuario, grupos, err := s.identidade(r)
	if err != nil {
		return nil, err
	}
	cfg := rest.CopyConfig(s.Config)
	cfg.Impersonate = rest.ImpersonationConfig{UserName: usuario, Groups: grupos}
	return client.New(cfg, client.Options{Scheme: s.Scheme})
}

// Handler monta as rotas da interface.
func (s *Servidor) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/tenants", s.listarInquilinos)
	mux.HandleFunc("POST /api/tenants", s.criarInquilino)
	mux.HandleFunc("GET /api/tenants/{nome}/workloads", s.listarCargas)
	mux.HandleFunc("POST /api/tenants/{nome}/workloads", s.criarCarga)

	paginas, err := fs(estatico)
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(paginas)))
	return mux
}

type inquilinoResumo struct {
	Nome        string `json:"nome"`
	Cliente     string `json:"cliente"`
	Porte       string `json:"porte"`
	Isolamento  string `json:"isolamento"`
	NosProprios bool   `json:"nosProprios"`
	Estado      string `json:"estado"`
	Motivo      string `json:"motivo"`
	Mensagem    string `json:"mensagem"`
}

// resumoDe traduz o objeto da API no que a tela mostra. O estado vem de
// status.conditions, publicado pelo laco: e esse campo que permite responder
// "o inquilino esta pronto" sem pedir a quem olha que conheca os recursos
// derivados, que e o ponto do UC04.
func resumoDe(t multitenancyv1alpha1.Tenant) inquilinoResumo {
	r := inquilinoResumo{
		Nome:        t.Name,
		Cliente:     t.Spec.ClientName,
		Porte:       string(t.Spec.TenantTier),
		Isolamento:  string(t.Spec.NetworkIsolation),
		NosProprios: t.Spec.NodePool,
		Estado:      "Desconhecido",
	}
	if c := meta.FindStatusCondition(t.Status.Conditions, "Available"); c != nil {
		r.Estado = string(c.Status)
		r.Motivo = c.Reason
		r.Mensagem = c.Message
	}
	return r
}

func (s *Servidor) listarInquilinos(w http.ResponseWriter, r *http.Request) {
	c, err := s.clienteDe(r)
	if err != nil {
		responde(w, http.StatusUnauthorized, mapa{chaveErro: err.Error()})
		return
	}
	var lista multitenancyv1alpha1.TenantList
	if err := c.List(r.Context(), &lista); err != nil {
		respondeErroDaAPI(w, err)
		return
	}
	saida := make([]inquilinoResumo, 0, len(lista.Items))
	for _, t := range lista.Items {
		saida = append(saida, resumoDe(t))
	}
	responde(w, http.StatusOK, saida)
}

type pedidoInquilino struct {
	Nome        string `json:"nome"`
	Cliente     string `json:"cliente"`
	Porte       string `json:"porte"`
	Isolamento  string `json:"isolamento"`
	NosProprios bool   `json:"nosProprios"`
}

func (s *Servidor) criarInquilino(w http.ResponseWriter, r *http.Request) {
	var pedido pedidoInquilino
	if err := json.NewDecoder(r.Body).Decode(&pedido); err != nil {
		responde(w, http.StatusBadRequest, mapa{chaveErro: "corpo invalido"})
		return
	}
	c, err := s.clienteDe(r)
	if err != nil {
		responde(w, http.StatusUnauthorized, mapa{chaveErro: err.Error()})
		return
	}

	// A validacao de formato e de valores aceitos nao e refeita aqui. Ela esta
	// no esquema da CRD e e aplicada pelo servidor de API na escrita, de modo
	// que repeti-la na interface criaria uma segunda definicao do que e valido,
	// sujeita a divergir da primeira.
	inquilino := &multitenancyv1alpha1.Tenant{
		ObjectMeta: metav1.ObjectMeta{Name: pedido.Nome},
		Spec: multitenancyv1alpha1.TenantSpec{
			ClientName:       pedido.Cliente,
			TenantTier:       multitenancyv1alpha1.TenantTier(pedido.Porte),
			NetworkIsolation: multitenancyv1alpha1.NetworkIsolationLevel(pedido.Isolamento),
			NodePool:         pedido.NosProprios,
		},
	}
	if err := c.Create(r.Context(), inquilino); err != nil {
		respondeErroDaAPI(w, err)
		return
	}
	responde(w, http.StatusCreated, resumoDe(*inquilino))
}

type cargaResumo struct {
	Nome     string `json:"nome"`
	Imagem   string `json:"imagem"`
	Replicas int32  `json:"replicas"`
	Estado   string `json:"estado"`
	Motivo   string `json:"motivo"`
}

func (s *Servidor) listarCargas(w http.ResponseWriter, r *http.Request) {
	c, err := s.clienteDe(r)
	if err != nil {
		responde(w, http.StatusUnauthorized, mapa{chaveErro: err.Error()})
		return
	}
	var lista multitenancyv1alpha1.TenantWorkloadList
	if err := c.List(r.Context(), &lista, client.InNamespace(r.PathValue("nome"))); err != nil {
		respondeErroDaAPI(w, err)
		return
	}
	saida := make([]cargaResumo, 0, len(lista.Items))
	for _, t := range lista.Items {
		item := cargaResumo{Nome: t.Name, Imagem: t.Spec.Image, Estado: "Desconhecido"}
		if t.Spec.Replicas != nil {
			item.Replicas = *t.Spec.Replicas
		}
		if cond := meta.FindStatusCondition(t.Status.Conditions, "Applied"); cond != nil {
			item.Estado = string(cond.Status)
			item.Motivo = cond.Reason
		}
		saida = append(saida, item)
	}
	responde(w, http.StatusOK, saida)
}

type pedidoCarga struct {
	Nome     string `json:"nome"`
	Imagem   string `json:"imagem"`
	Replicas int32  `json:"replicas"`
	CPU      string `json:"cpu"`
	Memoria  string `json:"memoria"`
}

func (s *Servidor) criarCarga(w http.ResponseWriter, r *http.Request) {
	var pedido pedidoCarga
	if err := json.NewDecoder(r.Body).Decode(&pedido); err != nil {
		responde(w, http.StatusBadRequest, mapa{chaveErro: "corpo invalido"})
		return
	}
	c, err := s.clienteDe(r)
	if err != nil {
		responde(w, http.StatusUnauthorized, mapa{chaveErro: err.Error()})
		return
	}
	carga, err := montaCarga(r.PathValue("nome"), pedido)
	if err != nil {
		responde(w, http.StatusBadRequest, mapa{chaveErro: err.Error()})
		return
	}
	if err := c.Create(r.Context(), carga); err != nil {
		respondeErroDaAPI(w, err)
		return
	}
	responde(w, http.StatusCreated, mapa{"nome": carga.Name, "namespace": carga.Namespace})
}

type mapa map[string]any

// chaveErro e a chave usada em toda resposta de falha, para que quem consome a
// interface encontre sempre o mesmo formato.
const chaveErro = "erro"

func responde(w http.ResponseWriter, codigo int, corpo any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(codigo)
	_ = json.NewEncoder(w).Encode(corpo)
}

// respondeErroDaAPI preserva a distincao entre recusa por autorizacao e demais
// falhas. Uma recusa por autorizacao nao e defeito da interface: e o RBAC
// fazendo o que deve, e precisa chegar a quem pediu com essa leitura.
func respondeErroDaAPI(w http.ResponseWriter, err error) {
	switch {
	case apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		responde(w, http.StatusForbidden, mapa{
			"erro":   err.Error(),
			"origem": "autorizacao do cluster",
		})
	case apierrors.IsAlreadyExists(err):
		responde(w, http.StatusConflict, mapa{chaveErro: err.Error()})
	case apierrors.IsInvalid(err):
		responde(w, http.StatusBadRequest, mapa{
			"erro":   err.Error(),
			"origem": "validacao do esquema da CRD",
		})
	default:
		responde(w, http.StatusBadGateway, mapa{chaveErro: err.Error()})
	}
}
