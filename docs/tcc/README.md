# TCC — TenantForge

Fonte LaTeX da monografia, em `abntex2` (classe que já implementa ABNT NBR 14724,
6023, 6024, 6027, 6028 e 10520).

## Compilar

```bash
latexmk -pdf main.tex     # gera main.pdf
latexmk -C                # limpa artefatos
```

Sem LaTeX na máquina? Sobe a pasta `docs/tcc` no Overleaf — `abntex2` já vem
instalado lá, não precisa configurar nada.

## Estrutura

| Arquivo | Conteúdo |
|---|---|
| `main.tex` | preâmbulo, dados do trabalho e todos os elementos pré/pós-textuais |
| `capitulos/01-introducao.tex` | **escrito** — contexto, problema, objetivos, justificativa, delimitação, organização |
| `capitulos/02-fundamentacao.tex` | esqueleto com seções definidas e ponteiros pro `docs/notas-aprendizado.md` |
| `capitulos/03-metodologia.tex` | esqueleto — DSR, ambiente, cenários de avaliação |
| `capitulos/04-desenvolvimento.tex` | esqueleto — projeto da CRD e implementação do reconciler |
| `capitulos/05-resultados.tex` | esqueleto — cenários, self-healing, discussão, ameaças à validade |
| `capitulos/06-conclusao.tex` | esqueleto — conclusão e trabalhos futuros |
| `referencias.bib` | 32 entradas em ABNT NBR 6023 |

Os esqueletos têm as seções já numeradas e, em comentário `%`, o que entra em
cada uma — inclusive de qual seção do `notas-aprendizado.md` sai o material.

## Antes de entregar

1. **Preencher tudo que está marcado `PREENCHER`** em `main.tex`: instituição,
   curso, cidade, orientador, banca, data da defesa, dedicatória/agradecimentos
   (opcionais pela norma) e o fecho do resumo.
2. **Abstract** — o resumo em inglês está como `PREENCHER`.
3. **Conferir as normas marcadas `% CONFERIR`** no `referencias.bib`: o ano da
   versão vigente da NBR 14724, 10520 e 6028 muda com as revisões da ABNT, e a
   edição do Gil também. Confirma na biblioteca da instituição.
4. **Checar o regulamento do curso** — muita faculdade tem modelo próprio que
   sobrepõe a ABNT em capa, margens e folha de aprovação. Se o teu curso exigir
   `.docx`, o conteúdo migra sem perda: o texto está todo em arquivos separados.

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
