#!/usr/bin/env bash
# Sobe a demonstracao local: cluster kind, operator, interface e o proxy de
# identidade que ocupa o lugar do autenticador.
#
# Cria dois usuarios para que a demonstracao mostre os dois lados da
# autorizacao: um com permissao sobre inquilinos e outro sem. Como a interface
# personifica quem chama, o segundo recebe recusa do proprio servidor de API, e
# nao da interface.
#
# Uso: ./demo-local.sh [parar]
set -uo pipefail
cd "$(dirname "$0")/.."

CLUSTER=tf-demo
SAIDA="${SAIDA:-/tmp/tenantforge-demo}"
export KUBECONFIG="$SAIDA/kubeconfig"
K="kubectl --context kind-$CLUSTER"

para_tudo() {
  pkill -f -- '--config-map-name=tenantforge-config' >/dev/null 2>&1
  pkill -f -- 'cmd/ui' >/dev/null 2>&1
  pkill -f -- 'proxy-identidade.py' >/dev/null 2>&1
  sleep 1
}

if [ "${1:-}" = parar ]; then
  para_tudo
  kind delete cluster --name "$CLUSTER" >/dev/null 2>&1
  echo "demonstracao encerrada"
  exit 0
fi

mkdir -p "$SAIDA"
para_tudo
kind delete cluster --name "$CLUSTER" >/dev/null 2>&1
echo "criando o cluster"
kind create cluster --name "$CLUSTER" --image kindest/node:v1.36.1 >/dev/null 2>&1
$K wait --for=condition=Ready node --all --timeout=180s >/dev/null

echo "instalando a CRD e os parametros"
make install >/dev/null 2>&1
$K create namespace tenantforge-system >/dev/null
$K apply -n tenantforge-system -f - >/dev/null <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata: { name: tenantforge-config }
data:
  config.yaml: |
    tiers:
      Small:  { cpu: "1", memory: 2Gi }
      Medium: { cpu: "2", memory: 4Gi }
      Large:  { cpu: "4", memory: 8Gi }
EOF

echo "concedendo permissao a quem vai usar a interface"
$K apply -f - >/dev/null <<'EOF'
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: { name: tenantforge-solicitante }
rules:
  - apiGroups: ["multitenancy.tenantforge.io"]
    resources: ["tenants", "tenantworkloads"]
    verbs: ["get", "list", "watch", "create"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: { name: tenantforge-solicitante }
roleRef: { apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: tenantforge-solicitante }
subjects:
  - { kind: User, name: "santiago@exemplo.br", apiGroup: rbac.authorization.k8s.io }
EOF

$K config use-context "kind-$CLUSTER" >/dev/null
ENABLE_WEBHOOKS=false nohup go run ./cmd/main.go \
  --config-map-namespace=tenantforge-system --config-map-name=tenantforge-config \
  --metrics-bind-address=0 --health-probe-bind-address=0 > "$SAIDA/controller.log" 2>&1 &
for i in $(seq 1 90); do grep -q "Starting workers" "$SAIDA/controller.log" && break; sleep 1; done
grep -q "Starting workers" "$SAIDA/controller.log" || { echo "o controller nao subiu"; exit 1; }
echo "controller no ar"

nohup go run ./cmd/ui --bind-address=127.0.0.1:8080 > "$SAIDA/ui.log" 2>&1 &
for i in $(seq 1 90); do curl -s -o /dev/null "http://127.0.0.1:8080/" && break; sleep 1; done
echo "interface no ar"

nohup python3 hack/proxy-identidade.py 8090 http://127.0.0.1:8080 "santiago@exemplo.br" "plataforma" \
  > "$SAIDA/proxy.log" 2>&1 &
nohup python3 hack/proxy-identidade.py 8091 http://127.0.0.1:8080 "visitante@exemplo.br" \
  > "$SAIDA/proxy-sem-permissao.log" 2>&1 &
sleep 2

echo "criando dois inquilinos de exemplo"
$K apply -f - >/dev/null <<'EOF'
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata: { name: loja-online }
spec: { clientName: loja-online, tier: Medium, networkIsolation: Isolated }
---
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata: { name: financeiro }
spec: { clientName: acme, tier: Large, networkIsolation: Open }
EOF
sleep 5

cat <<FIM

  pronto.

  http://127.0.0.1:8090   como santiago@exemplo.br, com permissao
  http://127.0.0.1:8091   como visitante@exemplo.br, sem permissao

  o segundo mostra a recusa vindo do servidor de API, nao da interface.
  para encerrar: ./hack/demo-local.sh parar

FIM
