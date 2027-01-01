"""Export reviewed references offline. No URL is an executable instruction."""

import json
import re
from pathlib import Path
from urllib.parse import parse_qsl, urlsplit

ROOT = Path(__file__).resolve().parents[2]
DIRECTORY = ROOT / "docs/enterprise/fiscal"
DOCUMENTS = (
    "official-sources",
    "regulatory-calendar",
    "sorriso-mt",
    "tax-calculation",
    "products",
    "goods-preview",
    "goods-document",
    "ncm",
    "nfce-contingency",
    "nfe-validation",
    "nfe-integration",
    "nfe-events",
    "nfse-integration",
    "nfse-cancellation",
    "nfse-review",
    "nfse-variants",
    "implementation",
    "../modules/fiscal-issuance",
)
HOSTS = {
    "acraiz.icpbrasil.gov.br",
    "adn.nfse.gov.br",
    "adn.producaorestrita.nfse.gov.br",
    "app1.sefaz.mt.gov.br",
    "atendimento.receita.rs.gov.br",
    "cff.svrs.rs.gov.br",
    "cgibs.gov.br",
    "dfe-portal.svrs.rs.gov.br",
    "homologacao.sefaz.mt.gov.br",
    "legis.senado.leg.br",
    "moc.sped.fazenda.pr.gov.br",
    "nfce.sefaz.mt.gov.br",
    "nfe.sefaz.mt.gov.br",
    "normas.receita.fazenda.gov.br",
    "piloto-cbs.tributos.gov.br",
    "portal.fazenda.sp.gov.br",
    "portal.stf.jus.br",
    "portaldalegislacao.presidencia.gov.br",
    "portalunico.siscomex.gov.br",
    "repositorio.iti.gov.br",
    "sefin.nfse.gov.br",
    "sefin.producaorestrita.nfse.gov.br",
    "site.sorriso.mt.gov.br",
    "sorriso.mt.leg.br",
    "sped.fazenda.pr.gov.br",
    "www.cgibs.gov.br",
    "www.confaz.fazenda.gov.br",
    "www.gov.br",
    "www.ibge.gov.br",
    "www.in.gov.br",
    "www.nfe.fazenda.gov.br",
    "www2.camara.leg.br",
    "www5.sefaz.mt.gov.br",
}
PARAMETERS = {
    "AspxAutoDetectCookieSupport",
    "Informe",
    "OpenDocument",
    "c",
    "conteudo",
    "e",
    "ehCTG",
    "ext",
    "id",
    "idAto",
    "lblTiposAtosSelecionados",
    "nomeArquivo",
    "orgaosSelecionados",
    "s",
    "sistema",
    "tipoArquivo",
    "tipoData",
    "tiposAtosSelecionados",
    "wsdl",
}
REFERENCE = re.compile(r"\[([^\[\]]+)\]\((https?://[^)\s]+)\)")
SHA = re.compile(r"`([0-9a-f]{64})`")


def publisher(url):
    part = urlsplit(url)
    if part.netloc == "www.in.gov.br" and url != (
        "https://www.in.gov.br/web/dou/-/resolucao-gecex-n-948-de-4-de-agosto-de-2026-723734269"
    ):
        raise ValueError("unreviewed gazette reference")
    if part.netloc == "portal.stf.jus.br" and part.path == "/processos/detalhe.asp":
        if url not in {
            "https://portal.stf.jus.br/processos/detalhe.asp?incidente=7761308",
            "https://portal.stf.jus.br/processos/detalhe.asp?incidente=7773512",
        }:
            raise ValueError("unreviewed court docket")
        return part.netloc
    if (
        not url.isascii()
        or not url.isprintable()
        or " " in url
        or "\\" in url
        or part.scheme != "https"
        or part.netloc not in HOSTS
        or not part.path.startswith("/")
        or any(
            k not in PARAMETERS
            for k, _ in parse_qsl(part.query, keep_blank_values=True)
        )
    ):
        raise ValueError("unreviewed source location")
    return part.netloc


def index():
    rows = {}
    review = None
    for name in DOCUMENTS:
        file = (DIRECTORY / (name + ".md")).resolve()
        text = file.read_text(encoding="utf-8")
        if name == "official-sources":
            review = re.search(r"Review date \*\*(\d{4}-\d{2}-\d{2})\*\*", text)
            if not review:
                raise ValueError("missing review date")
        found = list(REFERENCE.finditer(text))
        if len(found) != len(re.findall(r"https?://", text)):
            raise ValueError(f"unrecognized reference syntax in {file.name}")
        for match in found:
            label, url = match.groups()
            host = publisher(url)
            row = rows.setdefault(url, {"url": url, "host": host, "references": []})
            row["references"].append(
                {
                    "file": file.relative_to(ROOT).as_posix(),
                    "line": text.count("\n", 0, match.start()) + 1,
                    "label": " ".join(label.split()),
                }
            )
            digest = None
            if name == "nfse-integration" and label in (
                "Taxpayer API manual",
                "Restricted XSD",
                "Restricted Annex I",
                "Restricted Annex II",
            ):
                digest = SHA.search(text[match.end() :].splitlines()[0])
            if (name, label) in (
                ("ncm", "official MDIC workbook"),
                ("nfe-validation", "official ZIP"),
            ):
                digest = SHA.search(text[match.end() :].split("\n\n", 1)[0])
            if digest:
                row["sha256"] = digest.group(1)
    if not review or sum("sha256" in row for row in rows.values()) != 6:
        raise ValueError("review the six public archive and documentation pins")
    return {
        "format_version": 1,
        "review_date": review.group(1),
        "network_authorized": False,
        "sources": [rows[url] for url in sorted(rows)],
    }


if __name__ == "__main__":
    print(json.dumps(index(), indent=2, ensure_ascii=False))
