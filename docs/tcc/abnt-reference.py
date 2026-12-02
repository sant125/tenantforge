#!/usr/bin/env python3
"""Gera o reference.docx que impoe a formatacao ABNT na saida do pandoc.

O pandoc nao tem opcoes de margem, fonte ou entrelinha: ele copia tudo isso de
um documento modelo. Este script parte do modelo padrao do proprio pandoc e
sobrescreve o que a NBR 14724 exige:

  papel A4, margens 3 cm (esquerda/superior) e 2 cm (direita/inferior);
  Times New Roman 12 no corpo, entrelinha 1,5 e recuo de 1,25 cm na primeira
  linha; titulos de secao em preto, nao em azul, com o capitulo comecando em
  pagina nova; legendas e fonte de tabela em 10 com entrelinha simples;
  referencias alinhadas a esquerda, entrelinha simples, separadas por espaco;
  numero de pagina no canto superior direito, a partir da introducao.
"""
import re
import shutil
import subprocess
import sys
import zipfile
from pathlib import Path

W = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
CM = 567          # twips por centimetro
LINHA_15 = 360    # 240 = simples; 360 = 1,5
RECUO = 709       # 1,25 cm

HEADER = """<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:hdr xmlns:w="%s" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <w:p>
    <w:pPr><w:jc w:val="right"/><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr>
    <w:r><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman"/><w:sz w:val="20"/></w:rPr><w:fldChar w:fldCharType="begin"/></w:r>
    <w:r><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman"/><w:sz w:val="20"/></w:rPr><w:instrText xml:space="preserve"> PAGE </w:instrText></w:r>
    <w:r><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman"/><w:sz w:val="20"/></w:rPr><w:fldChar w:fldCharType="separate"/></w:r>
    <w:r><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman"/><w:sz w:val="20"/></w:rPr><w:t>1</w:t></w:r>
    <w:r><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman"/><w:sz w:val="20"/></w:rPr><w:fldChar w:fldCharType="end"/></w:r>
  </w:p>
</w:hdr>
""" % W

SECTPR = """<w:sectPr>
  <w:headerReference w:type="default" r:id="rIdAbntHeader"/>
  <w:pgSz w:w="11906" w:h="16838"/>
  <w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="%d" w:footer="%d" w:gutter="0"/>
</w:sectPr>""" % (3 * CM, 2 * CM, 2 * CM, 3 * CM, 2 * CM - 284, 567)

FONTE = '<w:rFonts w:ascii="Times New Roman" w:eastAsia="Times New Roman" w:hAnsi="Times New Roman" w:cs="Times New Roman"/>'


def pPr(**kw):
    partes = []
    if kw.get("quebra"):
        partes.append("<w:pageBreakBefore/>")
    if kw.get("manter"):
        partes.append("<w:keepNext/>")
    if kw.get("linhas_juntas"):
        partes.append("<w:keepLines/>")
    partes.append('<w:spacing w:before="%d" w:after="%d" w:line="%d" w:lineRule="auto"/>'
                  % (kw.get("antes", 0), kw.get("depois", 0), kw.get("linha", LINHA_15)))
    # sempre explicito, mesmo zerado: Compact herda de BodyText, e sem isto
    # levaria o recuo de 1,25 cm para dentro das celulas de tabela
    partes.append('<w:ind w:left="%d" w:firstLine="%d"/>'
                  % (kw.get("recuo_esq", 0), kw.get("recuo_1a", 0)))
    partes.append('<w:jc w:val="%s"/>' % kw.get("jc", "both"))
    return "<w:pPr>%s</w:pPr>" % "".join(partes)


def rPr(tam=24, negrito=False, caixa_alta=False, mono=False):
    fonte = ('<w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:cs="Courier New"/>'
             if mono else FONTE)
    return "<w:rPr>%s%s%s<w:color w:val=\"auto\"/><w:sz w:val=\"%d\"/><w:szCs w:val=\"%d\"/></w:rPr>" % (
        fonte, "<w:b/>" if negrito else "", "<w:caps/>" if caixa_alta else "", tam, tam)


# estilo -> (pPr, rPr). Substitui o corpo do estilo ja existente no modelo.
ESTILOS = {
    "BodyText":       (pPr(recuo_1a=RECUO), rPr()),
    "FirstParagraph": (pPr(recuo_1a=RECUO), rPr()),
    "Compact":        (pPr(recuo_1a=0), rPr()),
    "Heading1":       (pPr(jc="left", depois=360, quebra=True, manter=True, linha=LINHA_15), rPr(negrito=True, caixa_alta=True)),
    "Heading2":       (pPr(jc="left", antes=360, depois=240, manter=True), rPr(negrito=True)),
    "Heading3":       (pPr(jc="left", antes=360, depois=240, manter=True), rPr(negrito=True)),
    "Heading4":       (pPr(jc="left", antes=360, depois=240, manter=True), rPr()),
    "Caption":        (pPr(jc="left", depois=120, linha=240), rPr(tam=20)),
    "ImageCaption":   (pPr(jc="left", depois=120, linha=240), rPr(tam=20)),
    "TableCaption":   (pPr(jc="left", depois=120, linha=240), rPr(tam=20)),
    "Bibliography":   (pPr(jc="left", depois=240, linha=240), rPr()),
    "SourceCode":     (pPr(jc="left", linha=240, linhas_juntas=True), rPr(tam=20, mono=True)),
    "CodeCaption":    (pPr(jc="left", depois=120, linha=240, manter=True), rPr(tam=20)),
    "Author":         (pPr(jc="center"), rPr()),
    "Title":          (pPr(jc="center", depois=240), rPr(negrito=True)),
}

# estilos novos, para capa e folha de rosto
NOVOS = {
    "Capa":      ("Capa", pPr(jc="center", linha=LINHA_15), rPr()),
    "CapaTitulo": ("Capa Titulo", pPr(jc="center", antes=2600, depois=1200, linha=LINHA_15), rPr(negrito=True, caixa_alta=True)),
    "CapaRodape": ("Capa Rodape", pPr(jc="center", antes=3600, linha=LINHA_15), rPr()),
    "Preambulo": ("Preambulo", pPr(jc="both", recuo_esq=8 * CM, linha=240), rPr()),
}


def main():
    destino = Path(sys.argv[1] if len(sys.argv) > 1 else "abnt-reference.docx").resolve()
    tmp = destino.parent / ".abnt-ref"
    if tmp.exists():
        shutil.rmtree(tmp)
    tmp.mkdir(parents=True)

    base = tmp / "base.docx"
    with open(base, "wb") as fh:
        subprocess.run(["pandoc", "--print-default-data-file", "reference.docx"],
                       stdout=fh, check=True)
    with zipfile.ZipFile(base) as z:
        z.extractall(tmp / "u")
    u = tmp / "u"

    # ---- styles.xml ----
    p = u / "word/styles.xml"
    s = p.read_text(encoding="utf-8")
    s = s.replace('<w:rFonts w:asciiTheme="minorHAnsi" w:eastAsiaTheme="minorHAnsi" '
                  'w:hAnsiTheme="minorHAnsi" w:cstheme="minorBidi" />', FONTE)
    s = s.replace('<w:pPr>\n        <w:spacing w:after="200" />\n      </w:pPr>',
                  '<w:pPr><w:spacing w:after="0" w:line="%d" w:lineRule="auto"/></w:pPr>' % LINHA_15)

    # O modelo do pandoc nao define todos os estilos que o proprio pandoc
    # referencia na saida (SourceCode e um deles). O que existe e sobrescrito,
    # o que falta e criado.
    faltando = []
    for sid, (ppr, rpr) in ESTILOS.items():
        padrao = re.compile(r'(<w:style [^>]*w:styleId="%s"[^>]*>)(.*?)(</w:style>)' % sid, re.S)
        m = padrao.search(s)
        if not m:
            faltando.append((sid, ppr, rpr))
            continue
        miolo = m.group(2)
        miolo = re.sub(r"<w:pPr>.*?</w:pPr>", "", miolo, flags=re.S)
        miolo = re.sub(r"<w:rPr>.*?</w:rPr>", "", miolo, flags=re.S)
        s = s[:m.start()] + m.group(1) + miolo + ppr + rpr + m.group(3) + s[m.end():]
    for sid, ppr, rpr in faltando:
        NOVOS[sid] = (sid, ppr, rpr)

    novos = "".join(
        '<w:style w:type="paragraph" w:customStyle="1" w:styleId="%s"><w:name w:val="%s"/>'
        '<w:basedOn w:val="Normal"/><w:qFormat/>%s%s</w:style>' % (sid, nome, ppr, rpr)
        for sid, (nome, ppr, rpr) in NOVOS.items())
    s = s.replace("</w:styles>", novos + "</w:styles>")
    p.write_text(s, encoding="utf-8")

    # ---- document.xml: secao com papel, margens e cabecalho ----
    p = u / "word/document.xml"
    s = p.read_text(encoding="utf-8")
    if "<w:sectPr" in s:
        s = re.sub(r"<w:sectPr.*?</w:sectPr>", SECTPR, s, flags=re.S)
    else:
        s = s.replace("</w:body>", SECTPR + "</w:body>")
    p.write_text(s, encoding="utf-8")

    (u / "word/header1.xml").write_text(HEADER, encoding="utf-8")

    p = u / "word/_rels/document.xml.rels"
    s = p.read_text(encoding="utf-8")
    s = s.replace("</Relationships>",
                  '<Relationship Id="rIdAbntHeader" Type="http://schemas.openxmlformats.org/'
                  'officeDocument/2006/relationships/header" Target="header1.xml"/></Relationships>')
    p.write_text(s, encoding="utf-8")

    p = u / "[Content_Types].xml"
    s = p.read_text(encoding="utf-8")
    s = s.replace("</Types>",
                  '<Override PartName="/word/header1.xml" ContentType="application/vnd.'
                  'openxmlformats-officedocument.wordprocessingml.header+xml"/></Types>')
    p.write_text(s, encoding="utf-8")

    if destino.exists():
        destino.unlink()
    subprocess.run(["zip", "-XrDq", destino.as_posix(), "."], cwd=u, check=True)
    shutil.rmtree(tmp)
    print("  %s" % destino.name)


if __name__ == "__main__":
    main()
