#!/usr/bin/env bash
# Cenario C5: verifica se a NetworkPolicy do nivel Isolated e efetivamente
# aplicada, por trafego, e nao pela existencia do objeto.
#
# O roteiro tem duas salvaguardas, porque "bloqueado" por si so nao prova que
# foi a politica que bloqueou:
#
#   1. confirma que o plugin de rede do cluster de fato aplica NetworkPolicy,
#      com uma politica que nega tudo em um Namespace de prova;
#   2. mede o mesmo inquilino primeiro em Open, sem politica, como linha de base.
#      Se o trafego ja nao passa ali, o arranjo esta quebrado e a medicao
#      seguinte nao significa nada.
#
# Uso: ./c5-rede.sh [diretorio-de-saida]
set -uo pipefail
cd "$(dirname "$0")/../.."

SAIDA="${1:-/tmp/tenantforge-c5}"
IMAGEM="${IMAGEM:-kindest/node:v1.36.1}"
mkdir -p "$SAIDA"
export KUBECONFIG="$SAIDA/kubeconfig"
K="kubectl --context kind-tf-c5"
falhas=0

mata_controller() {
  pkill -f -- '--config-map-name=tenantforge-config' >/dev/null 2>&1
  pkill -f -- 'go run ./cmd/main.go' >/dev/null 2>&1
  local i
  for i in $(seq 1 20); do
    pgrep -f -- '--config-map-name=tenantforge-config' >/dev/null 2>&1 || return 0
    sleep 0.5
  done
  pkill -9 -f -- '--config-map-name=tenantforge-config' >/dev/null 2>&1
  sleep 1
}
limpa() { mata_controller; kind delete cluster --name tf-c5 >/dev/null 2>&1; }
trap limpa EXIT

conecta() {
  if $K exec -n "$1" "$2" -- timeout 5 wget -q -O- "http://$3" >/dev/null 2>&1
  then echo ok; else echo bloqueado; fi
}

pod() {
  $K apply -f - >/dev/null <<POD
apiVersion: v1
kind: Pod
metadata:
  name: $1
  namespace: $2
spec:
  containers:
  - name: app
    image: $3
    $4
    resources:
      requests: { cpu: 50m, memory: 64Mi }
      limits:   { cpu: 200m, memory: 192Mi }
POD
}

echo "=== preparando o cluster ==="
kind delete cluster --name tf-c5 >/dev/null 2>&1
kind create cluster --name tf-c5 --image "$IMAGEM" >/dev/null 2>&1
$K wait --for=condition=Ready node --all --timeout=180s >/dev/null 2>&1
cni=$($K -n kube-system get ds kindnet -o jsonpath='{.spec.template.spec.containers[0].image}' 2>/dev/null)
echo "  plugin de rede: ${cni:-desconhecido}"

# --- salvaguarda 1: o plugin aplica NetworkPolicy? -------------------------
echo "=== conferindo se o plugin de rede aplica NetworkPolicy ==="
$K create namespace prova >/dev/null 2>&1
pod alvo  prova nginx:latest 'ports: [{containerPort: 80}]'
pod sonda prova alpine:3.20  'command: ["sleep","3600"]'
$K wait --for=condition=Ready pod/alvo pod/sonda -n prova --timeout=240s >/dev/null 2>&1
IP_PROVA=$($K get pod alvo -n prova -o jsonpath='{.status.podIP}')
antes=$(conecta prova sonda "$IP_PROVA")
$K apply -f - >/dev/null <<'EOF'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: { name: nega-tudo, namespace: prova }
spec:
  podSelector: {}
  policyTypes: [Ingress, Egress]
EOF
sleep 5
depois=$(conecta prova sonda "$IP_PROVA")
printf '  sem politica: %s | com politica que nega tudo: %s\n' "$antes" "$depois"
if [ "$antes" != ok ] || [ "$depois" != bloqueado ]; then
  echo "  ARRANJO INVALIDO: o plugin nao aplica NetworkPolicy, ou o trafego nao passa nem sem politica"
  exit 1
fi
echo "  confirmado: o plugin aplica NetworkPolicy"
$K delete namespace prova --wait=false >/dev/null 2>&1

# --- o artefato ------------------------------------------------------------
make install >/dev/null 2>&1
$K create namespace tenantforge-system >/dev/null
$K apply -n tenantforge-system -f - >/dev/null <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata: { name: tenantforge-config }
data:
  config.yaml: |
    tiers:
      Medium:
        cpu: "2"
        memory: 4Gi
EOF
$K config use-context kind-tf-c5 >/dev/null
ENABLE_WEBHOOKS=false nohup go run ./cmd/main.go \
  --config-map-namespace=tenantforge-system --config-map-name=tenantforge-config \
  --metrics-bind-address=0 --health-probe-bind-address=0 > "$SAIDA/controller.log" 2>&1 &
for i in $(seq 1 90); do grep -q "Starting workers" "$SAIDA/controller.log" && break; sleep 1; done

tenant() {
  $K apply -f - >/dev/null <<EOF
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata:
  name: inquilino
spec:
  clientName: inquilino
  tier: Medium
  networkIsolation: $1
EOF
}

tenant Open
for i in $(seq 1 60); do $K get ns inquilino >/dev/null 2>&1 && break; sleep 1; done
$K create namespace vizinho >/dev/null 2>&1
pod servidor inquilino nginx:latest 'ports: [{containerPort: 80}]'
pod cliente  inquilino alpine:3.20  'command: ["sleep","3600"]'
pod externo  vizinho   alpine:3.20  'command: ["sleep","3600"]'
$K wait --for=condition=Ready pod/servidor pod/cliente -n inquilino --timeout=240s >/dev/null 2>&1
$K wait --for=condition=Ready pod/externo -n vizinho --timeout=240s >/dev/null 2>&1
IP=$($K get pod servidor -n inquilino -o jsonpath='{.status.podIP}')
printf '  arranjo: servidor=%s servicos-clusterip=%s\n' "${IP:-SEM-IP}" \
  "$($K exec -n inquilino cliente -- timeout 5 nc -z -w3 10.96.0.1 443 >/dev/null 2>&1 && echo funcionam || echo NAO-FUNCIONAM)"
[ -n "$IP" ] || { echo "  arranjo invalido: o servidor nao tem IP"; exit 1; }

# O nome precisa ser completo: o nslookup do busybox nao aplica o caminho de
# busca do resolv.conf, e um nome curto falharia mesmo com o DNS funcionando.
resolve() {
  if $K exec -n inquilino cliente -- timeout 5 nslookup kubernetes.default.svc.cluster.local >/dev/null 2>&1
  then echo ok; else echo bloqueado; fi
}

mede() {
  printf '%s %s %s' "$(conecta vizinho externo "$IP")" "$(conecta inquilino cliente "$IP")" "$(resolve)"
}

# --- salvaguarda 2: linha de base sem politica -----------------------------
printf '\n=== C5 ===\n'
printf 'estado inicial: inquilino em Open, sem politica de rede\n'
read -r base_fora base_dentro base_dns <<< "$(mede)"
printf '  linha de base: de outro Namespace=%s | do proprio Namespace=%s | resolucao de nomes=%s\n' \
  "$base_fora" "$base_dentro" "$base_dns"
if [ "$base_fora" != ok ] || [ "$base_dentro" != ok ] || [ "$base_dns" != ok ]; then
  echo "  ARRANJO INVALIDO: sem politica o trafego ja nao passa"
  exit 1
fi

printf '  acao: declarar isolamento de rede no mesmo inquilino\n'
tenant Isolated
for i in $(seq 1 60); do $K get networkpolicy inquilino-network-policy -n inquilino >/dev/null 2>&1 && break; sleep 1; done
sleep 5
pol=$($K get networkpolicy inquilino-network-policy -n inquilino -o jsonpath='{.spec.policyTypes}')
read -r iso_fora iso_dentro iso_dns <<< "$(mede)"
printf '  politica criada: %s\n' "$pol"
printf '  resultado observado: de outro Namespace=%s | do proprio Namespace=%s | resolucao de nomes=%s\n' \
  "$iso_fora" "$iso_dentro" "$iso_dns"
printf '  resultado esperado pela RN04: bloqueado | ok | ok\n'

if [ "$iso_fora" = bloqueado ] && [ "$iso_dentro" = ok ] && [ "$iso_dns" = ok ]; then
  echo "  ACEITO"
else
  echo "  RECUSADO: o comportamento observado difere do declarado na RN04"
  falhas=$((falhas+1))
fi

printf '\ncenarios recusados: %d\n' "$falhas"
exit $((falhas > 0))
