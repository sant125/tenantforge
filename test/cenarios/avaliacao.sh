#!/usr/bin/env bash
# Executa os cenarios de avaliacao do TCC em cluster local e registra, para cada
# um, estado inicial, acao, resultado esperado, resultado observado e evidencia.
#
# Pre-requisitos: cluster kind com a CRD instalada, o ConfigMap de parametros
# aplicado e o controller em execucao contra esse cluster.
#
# Uso: ./avaliacao.sh <contexto-kubectl> <arquivo-de-log-do-controller>
set -uo pipefail

CTX="${1:?informe o contexto do kubectl}"
LOG="${2:?informe o arquivo de log do controller}"
K="kubectl --context $CTX"
NS_CFG=tenantforge-system
CM=tenantforge-config

falhas=0
cenario=""

cab() { cenario="$1"; printf '\n=== %s ===\n%s\n' "$1" "$2"; }
obs() { printf '  observado: %s\n' "$1"; }
ok()  { printf '  ACEITO\n'; }
nok() { printf '  RECUSADO: %s\n' "$1"; falhas=$((falhas+1)); }

# espera ate que o comando devolva sucesso, ou desiste em 30s
espera() {
  local i
  for i in $(seq 1 60); do
    if eval "$1" >/dev/null 2>&1; then return 0; fi
    sleep 0.5
  done
  return 1
}

rv() { $K get "$1" "$2" ${3:+-n "$3"} -o jsonpath='{.metadata.resourceVersion}' 2>/dev/null; }

# forca uma reconciliacao sem alterar nenhum objeto observado, anotando o
# ConfigMap de parametros, que o controller observa
reconcilia() {
  $K annotate configmap "$CM" -n "$NS_CFG" "tenantforge.io/gatilho=$(date +%s%N)" --overwrite >/dev/null
  sleep 3
}

cria_tenant() {
  $K apply -f - >/dev/null <<EOF
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata:
  name: $1
spec:
  clientName: $2
  tier: $3
  networkIsolation: $4
EOF
}

condicao() {
  $K get tenant "$1" -o jsonpath='{.status.conditions[?(@.type=="Available")].'"$2"'}' 2>/dev/null
}

# ---------------------------------------------------------------- C1
cab C1 "estado inicial: CRD instalada, ConfigMap presente, nenhum Tenant
  acao: criar Tenant 'acme' porte Medium com isolamento Isolated
  esperado: Namespace, cota e politica criados, cada um com ownerReference para o Tenant"
$K delete tenant --all >/dev/null 2>&1; sleep 2
cria_tenant acme acme Medium Isolated
if espera "$K get ns acme" && espera "$K get resourcequota acme-resource-quota -n acme" \
   && espera "$K get networkpolicy acme-network-policy -n acme"; then
  donos=$($K get ns acme -o jsonpath='{.metadata.ownerReferences[0].kind}/{.metadata.ownerReferences[0].name}')
  cpu=$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.cpu}')
  mem=$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.memory}')
  rot=$($K get ns acme -o jsonpath='{.metadata.labels.tenantforge\.io/tenant}')
  cli=$($K get ns acme -o jsonpath='{.metadata.labels.tenantforge\.io/client}')
  cond=$(condicao acme status)
  obs "ns dono=$donos rotulo=$rot cliente=$cli | cota cpu=$cpu mem=$mem | condicao Available=$cond"
  if [ "$donos" = "Tenant/acme" ] && [ "$cpu" = "2" ] && [ "$mem" = "4Gi" ] && [ "$cond" = "True" ]; then ok; else nok "valores divergentes"; fi
else
  nok "recursos derivados nao apareceram em 30s"
fi

# ---------------------------------------------------------------- C2
cab C2 "estado inicial: Tenant acme convergido
  acao: reaplicar o mesmo manifesto e forcar uma reconciliacao
  esperado: nenhuma escrita efetiva, pelos dois instrumentos do RNF01"
antes_ns=$(rv ns acme); antes_q=$(rv resourcequota acme-resource-quota acme); antes_p=$(rv networkpolicy acme-network-policy acme)
saida=$(cria_tenant acme acme Medium Isolated 2>&1; $K apply --dry-run=server -f - <<EOF 2>&1 | tail -1
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata:
  name: acme
spec:
  clientName: acme
  tier: Medium
  networkIsolation: Isolated
EOF
)
linha_ini=$(wc -l < "$LOG")
reconcilia
depois_ns=$(rv ns acme); depois_q=$(rv resourcequota acme-resource-quota acme); depois_p=$(rv networkpolicy acme-network-policy acme)
resultados=$(tail -n +$((linha_ini+1)) "$LOG" | grep -o '"Result": "[a-z]*"' | sort -u | tr '\n' ' ')
obs "resourceVersion ns $antes_ns->$depois_ns cota $antes_q->$depois_q netpol $antes_p->$depois_p"
obs "resultados registrados pelo laco: ${resultados:-nenhum}"
if [ "$antes_ns" = "$depois_ns" ] && [ "$antes_q" = "$depois_q" ] && [ "$antes_p" = "$depois_p" ] \
   && [ "$resultados" = '"Result": "unchanged" ' ]; then ok; else nok "houve escrita ou o laco nao reportou unchanged"; fi

# ---------------------------------------------------------------- C3a
cab C3a "estado inicial: Tenant convergido, controller em execucao
  acao: remover o Namespace
  esperado: Namespace recriado sem reinicio do processo"
uid_antes=$($K get ns acme -o jsonpath='{.metadata.uid}')
$K delete ns acme --wait=true >/dev/null 2>&1
if espera "$K get ns acme -o jsonpath='{.status.phase}' | grep -q Active"; then
  uid_depois=$($K get ns acme -o jsonpath='{.metadata.uid}')
  obs "uid antes=$uid_antes depois=$uid_depois (objeto novo = recriacao)"
  [ "$uid_antes" != "$uid_depois" ] && ok || nok "o Namespace nao foi recriado"
else
  nok "Namespace nao voltou em 30s"
fi
espera "$K get resourcequota acme-resource-quota -n acme" >/dev/null

# ---------------------------------------------------------------- C3b
cab C3b "estado inicial: Tenant convergido
  acao: remover cota e politica individualmente, mantendo o Namespace
  esperado: cada recurso recriado, sem afetar os demais"
ns_antes=$(rv ns acme)
$K delete resourcequota acme-resource-quota -n acme >/dev/null 2>&1
$K delete networkpolicy acme-network-policy -n acme >/dev/null 2>&1
if espera "$K get resourcequota acme-resource-quota -n acme" && espera "$K get networkpolicy acme-network-policy -n acme"; then
  ns_depois=$(rv ns acme)
  obs "cota e politica recriadas; resourceVersion do Namespace $ns_antes->$ns_depois"
  [ "$ns_antes" = "$ns_depois" ] && ok || nok "o Namespace foi alterado sem necessidade"
else
  nok "recursos nao voltaram em 30s"
fi

# ---------------------------------------------------------------- C3c
cab C3c "estado inicial: Tenant convergido
  acao: alterar cota e politica sem remove-las
  esperado: especificacao de cada recurso restaurada ao estado declarado"
$K patch resourcequota acme-resource-quota -n acme --type=merge -p '{"spec":{"hard":{"cpu":"99","memory":"99Gi"}}}' >/dev/null
$K patch networkpolicy acme-network-policy -n acme --type=merge -p '{"spec":{"policyTypes":["Ingress"]}}' >/dev/null
sleep 1
if espera "[ \"\$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.cpu}')\" = '2' ]" \
   && espera "$K get networkpolicy acme-network-policy -n acme -o jsonpath='{.spec.policyTypes}' | grep -q Egress"; then
  cpu=$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.cpu}')
  tipos=$($K get networkpolicy acme-network-policy -n acme -o jsonpath='{.spec.policyTypes}')
  obs "cota cpu restaurada para $cpu; politica policyTypes=$tipos"
  ok
else
  nok "o desvio nao foi corrigido em 30s"
fi

# ---------------------------------------------------------------- C4
cab C4 "estado inicial: Tenant porte Medium convergido
  acao: alterar o porte para Large
  esperado: cota convergida para os novos limites, demais recursos inalterados"
p_antes=$(rv networkpolicy acme-network-policy acme); n_antes=$(rv ns acme)
cria_tenant acme acme Large Isolated
if espera "[ \"\$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.cpu}')\" = '4' ]"; then
  cpu=$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.cpu}')
  mem=$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.memory}')
  p_depois=$(rv networkpolicy acme-network-policy acme); n_depois=$(rv ns acme)
  obs "cota cpu=$cpu mem=$mem | netpol $p_antes->$p_depois | ns $n_antes->$n_depois"
  if [ "$mem" = "8Gi" ] && [ "$p_antes" = "$p_depois" ] && [ "$n_antes" = "$n_depois" ]; then ok; else nok "outros recursos foram tocados"; fi
else
  nok "a cota nao convergiu em 30s"
fi

# ---------------------------------------------------------------- C8
cab C8 "estado inicial: dois Tenants convergidos
  acao: alterar os limites do porte no ConfigMap de parametros
  esperado: todos os Tenants reconciliados com os novos parametros, sem reinicio"
cria_tenant beta beta Large Open
espera "$K get resourcequota beta-resource-quota -n beta" >/dev/null
$K get configmap "$CM" -n "$NS_CFG" -o jsonpath='{.data.config\.yaml}' > /tmp/cfg.$$
sed 's/cpu: "4"/cpu: "6"/' /tmp/cfg.$$ > /tmp/cfg2.$$
$K create configmap "$CM" -n "$NS_CFG" --from-file=config.yaml=/tmp/cfg2.$$ --dry-run=client -o yaml | $K apply -f - >/dev/null
if espera "[ \"\$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.cpu}')\" = '6' ]" \
   && espera "[ \"\$($K get resourcequota beta-resource-quota -n beta -o jsonpath='{.spec.hard.cpu}')\" = '6' ]"; then
  obs "acme e beta convergiram para cpu=6 apos a alteracao do ConfigMap"
  ok
else
  obs "acme=$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.cpu}') beta=$($K get resourcequota beta-resource-quota -n beta -o jsonpath='{.spec.hard.cpu}')"
  nok "nem todos os inquilinos reconciliaram"
fi
$K create configmap "$CM" -n "$NS_CFG" --from-file=config.yaml=/tmp/cfg.$$ --dry-run=client -o yaml | $K apply -f - >/dev/null
rm -f /tmp/cfg.$$ /tmp/cfg2.$$
espera "[ \"\$($K get resourcequota acme-resource-quota -n acme -o jsonpath='{.spec.hard.cpu}')\" = '4' ]" >/dev/null

# ---------------------------------------------------------------- C12
cab C12 "estado inicial: Tenant convergido, com condicao favoravel publicada
  acao: remover o ConfigMap de parametros e depois recria-lo
  esperado: condicao desfavoravel com motivo, nenhum recurso alterado, e retomada apos recriar"
antes_status=$(condicao acme status); antes_t=$(condicao acme lastTransitionTime)
q_antes=$(rv resourcequota acme-resource-quota acme)
$K get configmap "$CM" -n "$NS_CFG" -o yaml > /tmp/cm.$$
$K delete configmap "$CM" -n "$NS_CFG" >/dev/null
$K annotate tenant acme "tenantforge.io/gatilho=$(date +%s%N)" --overwrite >/dev/null
if espera "[ \"\$(condicao acme status)\" = 'False' ]" 2>/dev/null || espera "$K get tenant acme -o jsonpath='{.status.conditions[0].status}' | grep -q False"; then
  st=$(condicao acme status); mot=$(condicao acme reason); dep_t=$(condicao acme lastTransitionTime)
  q_depois=$(rv resourcequota acme-resource-quota acme)
  obs "condicao $antes_status->$st motivo=$mot transicao $antes_t->$dep_t | cota $q_antes->$q_depois"
  if [ "$st" = "False" ] && [ "$mot" = "ConfigMapIndisponivel" ] && [ "$antes_t" != "$dep_t" ] && [ "$q_antes" = "$q_depois" ]; then ok; else nok "estado ou efeito colateral inesperado"; fi
else
  nok "a condicao desfavoravel nao foi publicada em 30s"
fi
$K apply -f /tmp/cm.$$ >/dev/null 2>&1; rm -f /tmp/cm.$$
if espera "[ \"\$(condicao acme status)\" = 'True' ]" 2>/dev/null || espera "$K get tenant acme -o jsonpath='{.status.conditions[0].status}' | grep -q True"; then
  printf '  retomada: condicao voltou a %s apos recriar o ConfigMap\n' "$(condicao acme status)"
else
  nok "nao retomou apos recriar o ConfigMap"
fi

# ---------------------------------------------------------------- C6
cab C6 "estado inicial: Tenants convergidos
  acao: remover o Tenant acme
  esperado: recursos derivados efetivamente removidos pelo coletor de lixo"
t0=$(date +%s)
$K delete tenant acme --wait=true >/dev/null
if espera "! $K get ns acme >/dev/null 2>&1"; then
  t1=$(date +%s)
  restantes=$($K get resourcequota,networkpolicy -n acme --no-headers 2>/dev/null | wc -l)
  obs "Namespace e derivados removidos em $((t1-t0))s; objetos restantes no namespace: $restantes"
  ok
else
  fase=$($K get ns acme -o jsonpath='{.status.phase}' 2>/dev/null)
  obs "Namespace ainda presente, fase=$fase"
  nok "a cascata nao concluiu em 30s"
fi

printf '\n===================================\ncenarios recusados: %d\n' "$falhas"
exit $((falhas > 0))
