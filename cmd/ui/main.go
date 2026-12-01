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

// Comando da interface de preenchimento do recurso Tenant.
//
// A autenticacao de quem usa a interface fica fora do recorte do trabalho: ela
// e delegada a um proxy reverso que preenche os cabecalhos de identidade. O que
// esta implementado aqui, e o que importa para o argumento do trabalho, e que a
// autorizacao permanece no servidor de API, porque cada requisicao e feita em
// nome de quem chamou, por personificacao.
package main

import (
	"flag"
	"net/http"
	"os"
	"time"

	multitenancyv1alpha1 "github.com/sant125/tenantforge/api/v1alpha1"
	"github.com/sant125/tenantforge/internal/ui"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

func main() {
	var endereco, cabecalhoUsuario, cabecalhoGrupos string
	flag.StringVar(&endereco, "bind-address", ":8080", "Endereco em que a interface escuta")
	flag.StringVar(&cabecalhoUsuario, "user-header", "X-Remote-User",
		"Cabecalho de onde a identidade de quem usa a interface e lida")
	flag.StringVar(&cabecalhoGrupos, "groups-header", "X-Remote-Group",
		"Cabecalho de onde os grupos de quem usa a interface sao lidos")
	opts := zap.Options{Development: true}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	log := logf.Log.WithName("ui")

	esquema := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(esquema))
	utilruntime.Must(multitenancyv1alpha1.AddToScheme(esquema))

	servidor := &ui.Servidor{
		Config:           ctrl.GetConfigOrDie(),
		Scheme:           esquema,
		CabecalhoUsuario: cabecalhoUsuario,
		CabecalhoGrupos:  cabecalhoGrupos,
	}

	servico := &http.Server{
		Addr:              endereco,
		Handler:           servidor.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Info("Interface no ar", "endereco", endereco, "cabecalhoDeIdentidade", cabecalhoUsuario)
	if err := servico.ListenAndServe(); err != nil {
		log.Error(err, "A interface encerrou")
		os.Exit(1)
	}
}
