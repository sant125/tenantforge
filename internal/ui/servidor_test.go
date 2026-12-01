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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"k8s.io/client-go/rest"
)

const imagemDeTeste = "nginx"

func servidorDeTeste() *Servidor {
	return &Servidor{
		Config:           &rest.Config{Host: "https://exemplo.invalido"},
		CabecalhoUsuario: "X-Remote-User",
		CabecalhoGrupos:  "X-Remote-Group",
	}
}

func TestRecusaRequisicaoSemIdentidade(t *testing.T) {
	// Sem identidade a interface recusa, em vez de agir com alguma identidade
	// propria. E a garantia de que ela nao se torna uma segunda fronteira de
	// autorizacao, conforme o comentario do pacote.
	s := servidorDeTeste()
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/tenants", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("esperava recusa por falta de identidade, veio %d: %s", w.Code, w.Body.String())
	}
}

func TestPersonificaQuemChamou(t *testing.T) {
	s := servidorDeTeste()
	r := httptest.NewRequest(http.MethodGet, "/api/tenants", nil)
	r.Header.Set("X-Remote-User", "dev@exemplo.br")
	r.Header.Add("X-Remote-Group", "times, plataforma")

	c, err := s.clienteDe(r)
	if err != nil {
		t.Fatalf("nao construiu o cliente: %v", err)
	}
	if c == nil {
		t.Fatal("cliente nulo")
	}

	// A configuracao base nao pode ser alterada: cada requisicao deriva a sua.
	if s.Config.Impersonate.UserName != "" {
		t.Errorf("a configuracao base foi contaminada com a identidade de uma requisicao")
	}
}

func TestIdentidadeSeparaGruposPorVirgula(t *testing.T) {
	s := servidorDeTeste()
	r := httptest.NewRequest(http.MethodGet, "/api/tenants", nil)
	r.Header.Set("X-Remote-User", "dev@exemplo.br")
	r.Header.Add("X-Remote-Group", "times, plataforma")
	r.Header.Add("X-Remote-Group", "sre")

	usuario, grupos, err := s.identidade(r)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if usuario != "dev@exemplo.br" {
		t.Errorf("usuario errado: %q", usuario)
	}
	if len(grupos) != 3 {
		t.Errorf("esperava tres grupos, veio %v", grupos)
	}
}

func TestCargaExigeProcessadorEMemoria(t *testing.T) {
	// A ResourceQuota do inquilino recusa carga sem essas declaracoes, entao a
	// interface pede antes, com mensagem propria.
	if _, err := montaCarga("inq", pedidoCarga{Nome: "app", Imagem: imagemDeTeste}); err == nil {
		t.Fatal("esperava recusa de carga sem processador e memoria")
	}

	carga, err := montaCarga("inq", pedidoCarga{
		Nome: "app", Imagem: imagemDeTeste, Replicas: 2, CPU: "100m", Memoria: "128Mi",
	})
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if carga.Namespace != "inq" || carga.Spec.Image != "nginx" || *carga.Spec.Replicas != 2 {
		t.Errorf("carga montada errada: %+v", carga.Spec)
	}
	if carga.Spec.Resources.Requests.Cpu().String() != "100m" {
		t.Errorf("processador errado: %v", carga.Spec.Resources.Requests)
	}
}

func TestPaginaTrazOsDoisFormularios(t *testing.T) {
	// A pagina e servida embutida no binario, entao uma alteracao que quebre o
	// formulario nao aparece em tempo de compilacao.
	s := servidorDeTeste()
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	corpo := w.Body.String()
	for _, marca := range []string{
		"forma-inquilino", "forma-carga",
		"/api/tenants", "/workloads",
		"carga-cpu", "carga-memoria",
	} {
		if !strings.Contains(corpo, marca) {
			t.Errorf("a pagina nao traz %q", marca)
		}
	}
}

func TestPaginaEServidaNaRaiz(t *testing.T) {
	s := servidorDeTeste()
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("a pagina nao foi servida: %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct == "" {
		t.Error("resposta sem tipo de conteudo")
	}
}
