#!/usr/bin/env bash
set -euo pipefail
contexto=${1:?Uso: bash test/cenarios/c7-eks.sh CONTEXTO-EKS-DE-LABORATORIO}
saida=$(mktemp -d "${TMPDIR:-/tmp}/tenantforge-c7-XXXXXXXX")
echo "Evidências em $saida"
k() { kubectl --context "$contexto" "$@"; }
k version -o json | jq -e '.serverVersion.gitVersion | select(contains("eks"))' > "$saida/kubernetes.json"
k get crd tenants.multitenancy.tenantforge.io nodepools.karpenter.sh nodeclaims.karpenter.sh >/dev/null
k get nodes -o json | jq '[.items[].metadata.uid]' > "$saida/nos-iniciais.json"
tenant=""
uid=""
limpa() {
  if [[ -z "$tenant" ]]; then return; fi
  local atual
  atual=$(k get tenant "$tenant" --ignore-not-found -o jsonpath='{.metadata.uid}') || return 1
  if [[ -n "$atual" ]]; then
    [[ "$atual" == "$uid" ]] || return 1
    k delete tenant "$tenant" --wait --timeout=4m || return 1
  fi
  local limite=$((SECONDS + 600))
  local restantes
  while (( SECONDS < limite )); do
    restantes=$(k get nodeclaims,nodes -l "karpenter.sh/nodepool=$tenant" -o name) || return 1
    if [[ -z "$restantes" ]]; then
      restantes=$(k get nodepool "$tenant" --ignore-not-found -o name) || return 1
      if [[ -z "$restantes" ]]; then return 0; fi
    fi
    sleep 5
  done
  echo "Conferir a remoção de nós e instâncias no EKS para o pool $tenant" >&2
  return 1
}
ao_sair() {
  local codigo=$?
  trap - EXIT
  limpa || codigo=1
  if [[ "$codigo" -eq 0 ]]; then
    echo "C7 aceito: nó novo, carga pronta e recursos de capacidade removidos da API" | tee "$saida/resultado.txt"
  fi
  exit "$codigo"
}
trap ao_sair EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
k create -f - -o json > "$saida/tenant.json" <<'YAML'
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata:
  generateName: tcc-c7-
spec:
  clientName: tcc
  tier: Small
  networkIsolation: Open
  nodePool: true
YAML
tenant=$(jq -er '.metadata.name' "$saida/tenant.json")
uid=$(jq -er '.metadata.uid' "$saida/tenant.json")
echo "Tenant do ensaio: $tenant"
k wait --for=condition=Available "tenant/$tenant" --timeout=3m
k get nodepool "$tenant" -o json > "$saida/pool.json"
jq -e --arg uid "$uid" 'any(.metadata.ownerReferences[]; .controller and .uid == $uid)' "$saida/pool.json" >/dev/null
k -n "$tenant" create -f - -o json > "$saida/admissao.json" <<'YAML'
apiVersion: v1
kind: Pod
metadata:
  name: prova
spec:
  containers:
    - name: prova
      image: registry.k8s.io/pause:3.10
      resources:
        requests: {cpu: 50m, memory: 32Mi}
        limits: {cpu: 100m, memory: 64Mi}
YAML
jq -e --arg tenant "$tenant" '
  .spec.nodeSelector["tenantforge.io/tenant"] == $tenant and
  any(.spec.tolerations[]; .key == "tenantforge.io/tenant" and .value == $tenant and .effect == "NoSchedule")
' "$saida/admissao.json" >/dev/null
k -n "$tenant" wait --for=condition=Ready pod/prova --timeout=12m
no=$(k -n "$tenant" get pod/prova -o jsonpath='{.spec.nodeName}')
k get node "$no" -o json > "$saida/no.json"
jq -e --arg tenant "$tenant" --slurpfile anteriores "$saida/nos-iniciais.json" '
  .metadata.uid as $uid | ($anteriores[0] | index($uid)) == null and
  .metadata.labels["tenantforge.io/tenant"] == $tenant and
  .metadata.labels["karpenter.sh/nodepool"] == $tenant and
  (.spec.providerID | startswith("aws://")) and
  any(.spec.taints[]; .key == "tenantforge.io/tenant" and .value == $tenant and .effect == "NoSchedule")
' "$saida/no.json" >/dev/null
k get nodeclaims -l "karpenter.sh/nodepool=$tenant" -o json > "$saida/claims.json"
jq -e --slurpfile no "$saida/no.json" --slurpfile pool "$saida/pool.json" '
  any(.items[]; .status.providerID == $no[0].spec.providerID and
    any(.metadata.ownerReferences[]; .kind == "NodePool" and .uid == $pool[0].metadata.uid))
' "$saida/claims.json" >/dev/null
k -n "$tenant" get pod/prova -o json > "$saida/pod.json"
echo "Pod pronto no novo nó $no"
