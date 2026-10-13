#!/usr/bin/env bash
# Gera os PDFs recortados por entrega a partir do main.tex.
# Cada recorte reutiliza o mesmo preâmbulo e os mesmos capítulos: a única
# diferença é a lista de \include. Uso: ./build-entregas.sh
set -euo pipefail
cd "$(dirname "$0")"

gerar() {
  local saida=$1; shift
  local lista=""
  for cap in "$@"; do
    lista+="\\include{capitulos/${cap}}"$'\n'
  done

  awk -v lista="$lista" '
    /^\\include\{capitulos\// { if (!feito) { printf "%s", lista; feito=1 } ; next }
    { print }
  ' main.tex > "${saida}.tex"

  latexmk -pdf -interaction=nonstopmode "${saida}.tex" >/dev/null 2>&1 || true
  rm -f "${saida}.tex"

  if [[ -f "${saida}.pdf" ]]; then
    echo "${saida}.pdf: $(pdfinfo "${saida}.pdf" | awk '/^Pages/{print $2}') páginas"
  else
    echo "${saida}.pdf: FALHOU, veja ${saida}.log" >&2
    return 1
  fi
}

# 1a entrega: objetivos, justificativa e fundamentação teórica.
gerar entrega1-tcc-santiago 01-introducao 02-fundamentacao

# 2a entrega: cumulativa, acrescenta metodologia, requisitos e modelagem.
gerar entrega2-tcc-santiago 01-introducao 02-fundamentacao 03-metodologia \
                            04-requisitos 05-modelagem

# Documento completo, com os capítulos ainda em esqueleto.
latexmk -pdf -interaction=nonstopmode main.tex >/dev/null 2>&1 || true
echo "main.pdf: $(pdfinfo main.pdf | awk '/^Pages/{print $2}') páginas"
