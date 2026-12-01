#!/usr/bin/env bash
set -euo pipefail
trap 'echo "C9 interrompido na linha $LINENO" >&2' ERR
cd "$(dirname "$0")/../.."

saida=$(mktemp -d "${TMPDIR:-/tmp}/tenantforge-c9-XXXXXXXX")
cluster="tf-c9-${saida##*-}"
cluster=${cluster,,}
export KUBECONFIG="$saida/kubeconfig"
imagem=${IMG:-tenantforge:avaliacao}
nome_lease=361d8f22.tenantforge.io
echo "Evidências em $saida"
kind create cluster --name "$cluster" --image "${IMAGEM:-kindest/node:v1.36.1}" --wait 120s
trap 'kind delete cluster --name "$cluster"' EXIT
k() { kubectl --context "kind-$cluster" "$@"; }
sistema() { k -n system "$@"; }
kind load docker-image "$imagem" --name "$cluster"
k apply -f config/crd/bases/
k wait --for=condition=Established crd/tenants.multitenancy.tenantforge.io --timeout=60s
k create namespace system
sistema apply -k config/rbac/
k apply -f config/manager/configmap.yaml
for replica in c9-a c9-b; do
  sistema run "$replica" --image="$imagem" --image-pull-policy=Never --restart=Never \
    --env=ENABLE_WEBHOOKS=false --overrides='{"spec":{"serviceAccountName":"controller-manager"}}' \
    -- --leader-elect --config-map-namespace=system --config-map-name=config
done
sistema wait --for=condition=Ready pod/c9-a pod/c9-b --timeout=120s
k apply -f config/samples/multitenancy_v1alpha1_tenant.yaml
k wait --for=condition=Available tenant/tenant-sample --timeout=90s
quota() { k -n tenant-sample "$@" resourcequota/tenant-sample-resource-quota; }
test "$(quota get -o jsonpath='{.spec.hard.cpu}')" = 1
sistema get lease "$nome_lease" -o json > "$saida/antes.json"
lider=$(jq -r '.spec.holderIdentity | split("_")[0]' "$saida/antes.json")
case "$lider" in
  c9-a) sucessora=c9-b ;;
  c9-b) sucessora=c9-a ;;
  *) echo "Titular inesperado: $lider" >&2; exit 1 ;;
esac
sistema logs "$sucessora" --timestamps > "$saida/espera.log"
grep -iq 'attempting to acquire leader lease' "$saida/espera.log"
if grep -q 'Reconciling Tenant' "$saida/espera.log"; then exit 1; fi
sistema logs -f "$lider" --timestamps > "$saida/lider.log" &
coleta=$!
inicio=$(date +%s%3N)
sistema delete pod "$lider" --wait=true --timeout=45s
wait "$coleta"
k -n tenant-sample patch resourcequota tenant-sample-resource-quota --type=merge \
  -p '{"spec":{"hard":{"cpu":"99"}}}' -o json > "$saida/desvio.json"
test "$(jq -r '.spec.hard.cpu' "$saida/desvio.json")" = 99
k -n tenant-sample wait --for=jsonpath='{.spec.hard.cpu}'=1 \
  resourcequota/tenant-sample-resource-quota --timeout=90s
fim=$(date +%s%3N)
sistema get lease "$nome_lease" -o json > "$saida/depois.json"
sistema logs "$sucessora" --timestamps > "$saida/sucessora.log"
test "$(jq -r '.spec.holderIdentity | split("_")[0]' "$saida/depois.json")" = "$sucessora"
test "$(jq '.spec.leaseTransitions' "$saida/depois.json")" -eq "$(( $(jq '.spec.leaseTransitions' "$saida/antes.json") + 1 ))"
grep -q 'Reconciling Tenant' "$saida/lider.log"
grep -q 'Successfully reconciled ResourceQuota.*updated' "$saida/sucessora.log"
ultimo=$(awk '/Reconciling Tenant/ {stamp=$1} END {print stamp}' "$saida/lider.log")
primeiro=$(awk '/Reconciling Tenant/ {print $1; exit}' "$saida/sucessora.log")
test -n "$primeiro"
test "$(date -d "$ultimo" +%s%N)" -lt "$(date -d "$primeiro" +%s%N)"
{
  echo "C9 aceito"
  echo "Imagem do manager: $(docker image inspect "$imagem" --format '{{.Id}}')"
  echo "Kubernetes: $(k version -o json | jq -r '.serverVersion.gitVersion')"
  echo "Lease: $lider -> $sucessora; uma transição"
  echo "Último início de reconciliação na líder: $ultimo"
  echo "Primeiro início de reconciliação na sucessora: $primeiro"
  echo "CPU na cota: 1 -> 99 -> 1"
  echo "Pedido de encerramento até observação da cota restaurada: $((fim-inicio)) ms"
} | tee "$saida/resultado.txt"
