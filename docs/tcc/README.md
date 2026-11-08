# TCC — TenantForge

Fonte LaTeX da monografia, em `abntex2` (classe que já implementa ABNT NBR 14724,
6023, 6024, 6027, 6028 e 10520).

## Compilar

```bash
./build-entregas.sh       # gera os 2 PDFs de entrega + o documento completo
./tex2docx.py entrega1-tcc-santiago.docx 01-introducao 02-fundamentacao
./tex2docx.py entrega2-tcc-santiago.docx 01-introducao 02-fundamentacao \
              03-metodologia 04-requisitos 05-modelagem
latexmk -pdf main.tex     # gera só o main.pdf
latexmk -C                # limpa artefatos
```

| PDF | Capítulos | Para quê |
|---|---|---|
| `entrega1-tcc-santiago.pdf` | 1 e 2 | 1ª entrega: objetivos, justificativa, fundamentação |
| `entrega2-tcc-santiago.pdf` | 1 a 5 | 2ª entrega, cumulativa: acrescenta metodologia, requisitos e modelagem |
| `main.pdf` | 1 a 8 | documento completo, com 6, 7 e 8 ainda em esqueleto |

Os recortes saem do mesmo `main.tex`, trocando só a lista de `\include`. Referência
cruzada entre capítulos usa número literal ("o Capítulo 6") em vez de `\ref`,
porque um `\ref` para capítulo fora do recorte renderiza `??`. Se reordenar
capítulos, confira esses números.

Sem LaTeX na máquina? Sobe a pasta `docs/tcc` no Overleaf — `abntex2` já vem
instalado lá, não precisa configurar nada.

## Estrutura

| Arquivo | Conteúdo |
|---|---|
| `main.tex` | preâmbulo, dados do trabalho e todos os elementos pré/pós-textuais |
| `capitulos/01-introducao.tex` | **escrito** |
| `capitulos/02-fundamentacao.tex` | **escrito** — inclui trabalhos correlatos e justificativa técnica das escolhas |
| `capitulos/03-metodologia.tex` | **escrito** — DSR, condução, ambiente e cenários |
| `capitulos/04-requisitos.tex` | **escrito** — RF01-RF12, RNF01-RNF08, RN01-RN07 |
| `capitulos/05-modelagem.tex` | **escrito** — atores, casos de uso, arquitetura, fluxo de reconciliação |
| `capitulos/06-desenvolvimento.tex` | esqueleto |
| `capitulos/07-resultados.tex` | esqueleto |
| `capitulos/08-conclusao.tex` | esqueleto |
| `referencias.bib` | 34 entradas em ABNT NBR 6023 |

## Versão .docx

O PDF do abnTeX2 e o `.docx` saem dos mesmos `.tex`, então não existe cópia
divergente do texto. O `.docx` é gerado pelo `tex2docx.py` e segue a NBR 14724:
capa, folha de rosto, resumo, abstract, sumário com páginas, A4 com margens
3/2/3/2, Times New Roman 12, entrelinha 1,5, recuo de 1,25 cm, capítulo em
página nova e numeração no alto à direita a partir da introdução.

Rode `./build-entregas.sh` antes: o conversor depende dos `.aux` (números das
referências cruzadas) e do `.bbl` da entrega (citações e lista de referências).

A formatação vem de um modelo gerado pelo `abnt-reference.py`, porque o pandoc
não tem opções de margem, fonte ou entrelinha: ele copia isso de um documento
de referência.

O que o conversor corrige, e que o pandoc sozinho erraria:

| Problema | Tratamento |
|---|---|
| Diagramas TikZ | compilados isolados com `standalone` e inseridos como PNG a 200 dpi |
| `\begin{center}` na figura | removido: faz o pandoc emitir HTML cru, que o escritor de docx descarta, e a imagem sumiria |
| `\ref` entre capítulos | substituído pelo número real lido dos `.aux` |
| `\fonte`, `alineas`, `\citeonline` | convertidos para equivalentes que o pandoc entende |
| Citações e referências | lidas do `.bbl`, não do citeproc |
| Sumário | estático, com as páginas medidas em renderizações sucessivas até estabilizar |
| Largura das colunas | imposta a partir das specs `p{Ncm}` do LaTeX, com `tblLayout` fixo e `w:tcW` por célula |
| Legenda de figura | movida para cima da ilustração |
| `Tabela N`, `Figura N` | numeração inserida nas legendas |
| Cabeçalho de página | religado no `sectPr`, que o pandoc emite vazio |
| Capa e folha de rosto | formatação direta em OOXML, não estilo nomeado: o Google Docs descarta estilo customizado na importação e achatava o título em texto corrido |
| `\\noindent` no abstract | removido antes do markdown, senão impedia o negrito de fechar e imprimia `*Keywords**` |

Duas decisões que valem registro. O citeproc com o CSL da ABNT foi testado e
descartado: punha a letra de desambiguação antes do ano (`e2026`), não
maiusculizava o sobrenome dentro do parêntese e errava o nome na citação
textual. O `.bbl` já traz as duas formas prontas, porque o `abntex2cite` as
grava no `\abntrefinfo`. E o sumário é estático em vez de campo `TOC`, porque
campo só se resolve quando o editor atualiza, e nem todos atualizam.

### Se o documento for para o Google Docs

O Google Docs repagina o arquivo, então o sumário estático do `.docx` fica com
números defasados. Ao importar, troque-o pelo sumário nativo (Inserir →
Elementos de página → Sumário, o modelo com pontos) e tire RESUMO, ABSTRACT e
SUMÁRIO do nível Título 1, senão eles se listam no próprio sumário, o que a
NBR 6027 não quer. O cabeçalho com número de página sobrevive à importação.

Verificação: o `tex2docx.py` renderiza o resultado com o LibreOffice para medir
a paginação, então um erro de geração aparece como falha de conversão. Ainda
assim, abra uma vez no editor que o orientador usa antes de entregar.

## Mapeamento das entregas

| Cobrança do professor | Onde está | Situação |
|---|---|---|
| 1ª entrega: objetivos | 1.2 | pronto |
| 1ª entrega: justificativa | 1.3 | pronto |
| 1ª entrega: fundamentação teórica | cap. 2 | pronto |
| 1ª entrega: trabalhos correlatos | 2.7.4 | pronto, com quadro comparativo |
| 2ª entrega: metodologia | cap. 3 | pronto |
| 2ª entrega: requisitos | cap. 4 | pronto |
| 2ª entrega: modelagem | cap. 5 | pronto |
| 2ª entrega: revisão da 1ª | caps. 1 e 2 | pronto |

Falta escrever os capítulos 6, 7 e 8, que não são cobrados nestas duas entregas.

Os esqueletos têm as seções já numeradas e, em comentário `%`, o que entra em
cada uma — inclusive de qual seção do `notas-aprendizado.md` sai o material.

## Antes de entregar

1. **Nome completo do orientador** em `main.tex` (`\orientador{}`). Hoje está
   `Prof. Eduardo`, sem sobrenome e sem titulação. É o único campo que falta e
   aparece na folha de rosto.
2. **Edição do Gil** marcada `% CONFERIR` no `referencias.bib`. Só afeta a 2ª
   entrega, que é onde ele é citado (capítulo 3). As normas da ABNT estão no
   `.bib` mas não são citadas no texto, então não entram na lista de
   referências e o ano delas é irrelevante enquanto seguir assim.
3. **Checar o regulamento do curso** — muita faculdade tem modelo próprio que
   sobrepõe a ABNT em capa, margens e folha de aprovação. Se o teu curso exigir
   `.docx`, o conteúdo migra sem perda: o texto está todo em arquivos separados.

Já resolvido: instituição, curso, cidade, preâmbulo, resumo e abstract.
Folha de aprovação, dedicatória, agradecimentos e epígrafe seguem comentados
em `main.tex`, de propósito, porque imprimiriam página em branco numa entrega
parcial. O cabeçalho do arquivo explica como religar cada um.

## Detalhes de norma que já estão resolvidos

- Fonte Times New Roman 12 no corpo; Helvetica nos títulos; Courier em código.
  Para o documento todo em Arial, descomenta o `\renewcommand{\familydefault}`.
- Recuo de parágrafo 1,3 cm e indentação do primeiro parágrafo de seção.
- Citação autor-data (`\usepackage[alf]{abntex2cite}`). Para numérico, troca
  `[alf]` por `[num]`.
- Citação direta com mais de três linhas: usa `\begin{citacao}` (a classe já
  aplica recuo de 4 cm, corpo 10 e espaçamento simples).
- Alíneas: `\begin{alineas}` + `\item` (gera a), b), c) ... como a norma pede).
- Só aparece em **Referências** o que foi efetivamente citado no texto — é o
  comportamento correto pela NBR 6023. As entradas restantes do `.bib` ficam
  disponíveis pra quando tu citar.
5. **Capa** — a classe imprime autor, título, local e ano (o que a NBR 14724
   exige). Se o teu curso pedir nome ou logo da instituição na capa, isso entra
   manualmente em `main.tex`.
6. **Links em azul** — o `hypersetup` do `main.tex` usa `colorlinks=true`, bom pra
   versão digital. Pra impressão, troca as cores por `black`.
