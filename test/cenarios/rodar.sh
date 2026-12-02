#!/usr/bin/env bash
# Executa o roteiro de avaliacao do TCC em cluster local, do zero, o numero de
# vezes indicado. Cada rodada cria o cluster, instala a CRD, aplica o ConfigMap
# de parametros, sobe o controller, executa os cenarios e destroi o cluster.
#
# Uso: ./rodar.sh [rodadas] [diretorio-de-saida]
set -uo pipefail
cd "$(dirname "$0")/../.."

RODADAS="${1:-3}"
SAIDA="${2:-/tmp/tenantforge-avaliacao}"
IMAGEM="${IMAGEM:-kindest/node:v1.36.1}"
CLUSTER=tf-eval
mkdir -p "$SAIDA"

export KUBECONFIG="$SAIDA/kubeconfig"
CTX="kind-$CLUSTER"
K="kubectl --context $CTX"

mata_controller() {
  # O caminho do binario que "go run" gera mudou entre versoes do Go, entao o
  # padrao casa pelo argumento, que e estavel, e nao pelo caminho.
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

limpa() {
  mata_controller
  kind delete cluster --name "$CLUSTER" >/dev/null 2>&1
}
trap limpa EXIT

recusadas=0
for n in $(seq 1 "$RODADAS"); do
  rel="$SAIDA/rodada-$n.txt"
  log="$SAIDA/controller-$n.log"
  printf '\n######## RODADA %d de %d ########\n' "$n" "$RODADAS" | tee "$rel"

  limpa
  kind create cluster --name "$CLUSTER" --image "$IMAGEM" >/dev/null 2>&1 || { echo "falhou criar o cluster" | tee -a "$rel"; exit 1; }
  $K wait --for=condition=Ready node --all --timeout=120s >/dev/null

  {
    echo "cluster: $($K version -o json | python3 -c 'import sys,json; print(json.load(sys.stdin)["serverVersion"]["gitVersion"])')"
    echo "no: $($K get nodes --no-headers | awk '{print $1" "$5}')"
    echo "revisao do codigo: $(git rev-parse --short HEAD)$(git diff --quiet || echo ' (arvore com alteracoes nao commitadas)')"
    echo "plugin de rede: kindnet (a aplicacao de NetworkPolicy e verificada em C5)"
  } | tee -a "$rel"

  make install >/dev/null 2>&1
  $K create namespace tenantforge-system >/dev/null
  $K apply -n tenantforge-system -f - >/dev/null <<EOF
apiVersion: v1
kind: ConfigMap
metadata:
  name: tenantforge-config
data:
  config.yaml: |
    namespaceLabels: {}
    tiers:
      Small:
        cpu: "1"
        memory: 2Gi
      Medium:
        cpu: "2"
        memory: 4Gi
      Large:
        cpu: "4"
        memory: 8Gi
    instanceTypes: []
    maxSize: 0
EOF

  $K config use-context "$CTX" >/dev/null
  ENABLE_WEBHOOKS=false nohup go run ./cmd/main.go \
    --config-map-namespace=tenantforge-system --config-map-name=tenantforge-config \
    --metrics-bind-address=0 --health-probe-bind-address=0 > "$log" 2>&1 &
  for i in $(seq 1 60); do grep -q "Starting workers" "$log" && break; sleep 1; done
  grep -q "Starting workers" "$log" || { echo "o controller nao subiu" | tee -a "$rel"; exit 1; }

  ./test/cenarios/avaliacao.sh "$CTX" "$log" 2>&1 | tee -a "$rel"
  [ "${PIPESTATUS[0]}" -ne 0 ] && recusadas=$((recusadas+1))

  mata_controller
  sleep 2
done

printf '\n######## RESUMO ########\nrodadas: %d\nrodadas com cenario recusado: %d\nrelatorios em: %s\n' \
  "$RODADAS" "$recusadas" "$SAIDA"
exit $((recusadas > 0))
