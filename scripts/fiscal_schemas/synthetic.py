"""Non-issuable synthetic documents for the Sorriso schema checks."""

from xml.etree import ElementTree as ET

NFE = "{http://www.portalfiscal.inf.br/nfe}"
DS = "http://www.w3.org/2000/09/xmldsig#"
C14N = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
MODELS = ("55", "65")


class Invalid(ValueError):
    """A package or fixture failed the restricted verification."""


def identity(model):
    if model not in MODELS:
        raise Invalid("model outside beta scope")
    # Deliberately synthetic federal IDs, number, random code and placeholder DV.
    issuer = "ZZTEST00000000" if model == "55" else "00000000000000"
    return issuer, f"512612{issuer}{model}0010000000011000000010"


def fixture(model):
    issuer, key = identity(model)
    supplemental = ""
    if model == "65":
        supplemental = f"""<infNFeSupl>
          <qrCode>https://example.invalid/qr?p={key}|3|2</qrCode>
          <urlChave>https://example.invalid/consulta</urlChave>
        </infNFeSupl>"""
    # XMLDSig algorithm identifiers reproduce the XSD's fixed string values.
    # The base64 placeholders contain no digest, signature or real certificate.
    return f"""<NFe xmlns="http://www.portalfiscal.inf.br/nfe">
      <infNFe versao="4.00" Id="NFe{key}">
        <ide>
          <cUF>51</cUF><cNF>00000001</cNF><natOp>TESTE SEM VALOR FISCAL</natOp>
          <mod>{model}</mod><serie>1</serie><nNF>1</nNF>
          <dhEmi>2026-12-28T12:00:00-04:00</dhEmi>
          <tpNF>1</tpNF><idDest>1</idDest><cMunFG>5107925</cMunFG>
          <cMunFGIBS>5107925</cMunFGIBS><tpImp>{1 if model == "55" else 4}</tpImp>
          <tpEmis>1</tpEmis><cDV>0</cDV><tpAmb>2</tpAmb><finNFe>1</finNFe>
          <indFinal>1</indFinal><indPres>1</indPres><procEmi>0</procEmi>
          <verProc>fixture</verProc>
        </ide>
        <emit>
          <CNPJ>{issuer}</CNPJ><xNome>TESTE SINTETICO</xNome>
          <enderEmit><xLgr>FICTICIO</xLgr><nro>0</nro><xBairro>TESTE</xBairro>
            <cMun>5107925</cMun><xMun>SORRISO</xMun><UF>MT</UF><CEP>00000000</CEP>
          </enderEmit>
          <IE>000000000</IE><CRT>1</CRT>
        </emit>
        <dest><CPF>00000000000</CPF>
          <xNome>NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL</xNome>
          <indIEDest>9</indIEDest>
        </dest>
        <det nItem="1">
          <prod>
            <cProd>TESTE</cProd><cEAN>SEM GTIN</cEAN>
            <xProd>NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL</xProd>
            <NCM>00000000</NCM><CFOP>5102</CFOP>
            <uCom>UN</uCom><qCom>1.0000</qCom><vUnCom>1.00</vUnCom><vProd>1.00</vProd>
            <cEANTrib>SEM GTIN</cEANTrib><uTrib>UN</uTrib><qTrib>1.0000</qTrib>
            <vUnTrib>1.00</vUnTrib><indTot>1</indTot>
          </prod>
          <imposto>
            <ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS>
            <PIS><PISNT><CST>08</CST></PISNT></PIS>
            <COFINS><COFINSNT><CST>08</CST></COFINSNT></COFINS>
            <IBSCBS><CST>000</CST><cClassTrib>000000</cClassTrib></IBSCBS>
          </imposto>
        </det>
        <total><ICMSTot>
          <vBC>0.00</vBC><vICMS>0.00</vICMS><vICMSDeson>0.00</vICMSDeson>
          <vFCP>0.00</vFCP><vBCST>0.00</vBCST><vST>0.00</vST>
          <vFCPST>0.00</vFCPST><vFCPSTRet>0.00</vFCPSTRet><vProd>1.00</vProd>
          <vFrete>0.00</vFrete><vSeg>0.00</vSeg><vDesc>0.00</vDesc><vII>0.00</vII>
          <vIPI>0.00</vIPI><vIPIDevol>0.00</vIPIDevol><vPIS>0.00</vPIS>
          <vCOFINS>0.00</vCOFINS><vOutro>0.00</vOutro><vNF>1.00</vNF>
        </ICMSTot></total>
        <transp><modFrete>9</modFrete></transp>
        <pag><detPag><tPag>01</tPag><vPag>1.00</vPag></detPag></pag>
      </infNFe>
      {supplemental}
      <Signature xmlns="{DS}">
        <SignedInfo>
          <CanonicalizationMethod Algorithm="{C14N}"/>
          <SignatureMethod Algorithm="{DS}rsa-sha1"/>
          <Reference URI="#NFe{key}">
            <Transforms>
              <Transform Algorithm="{DS}enveloped-signature"/>
              <Transform Algorithm="{C14N}"/>
            </Transforms>
            <DigestMethod Algorithm="{DS}sha1"/><DigestValue>AA==</DigestValue>
          </Reference>
        </SignedInfo>
        <SignatureValue>AA==</SignatureValue>
        <KeyInfo><X509Data><X509Certificate>AA==</X509Certificate></X509Data></KeyInfo>
      </Signature>
    </NFe>""".encode()


def guard(document, model):
    """Keep environment and local fixture choices distinct from XSD rules."""
    issuer, key = identity(model)
    root = ET.fromstring(document)
    if root.tag != NFE + "NFe":
        raise Invalid("unexpected document root")
    expected = {
        "mod": model,
        "tpAmb": "2",
        "cUF": "51",
        "cMunFG": "5107925",
        "cMunFGIBS": "5107925",
        "CNPJ": issuer,
        "cMun": "5107925",
        "UF": "MT",
    }
    if model == "65":
        expected["qrCode"] = f"https://example.invalid/qr?p={key}|3|2"
        expected["urlChave"] = "https://example.invalid/consulta"
    elif root.find(NFE + "infNFeSupl") is not None:
        raise Invalid("unexpected supplemental data")
    for name, value in expected.items():
        if [v.text for v in root.iter(NFE + name)] != [value]:
            raise Invalid(f"unexpected {name} in the model {model} fixture")
    if [n.get("Id") for n in root.iter(NFE + "infNFe")] != ["NFe" + key]:
        raise Invalid("unexpected model or access key")


def controls(document, model):
    cases = {
        "unsupported model": document.replace(f"<mod>{model}".encode(), b"<mod>57"),
        "invalid environment": document.replace(b"<tpAmb>2", b"<tpAmb>3"),
        "invalid tax classification": document.replace(
            b"<cClassTrib>000000", b"<cClassTrib>ABC"
        ),
        "missing signature": document.split(b"<Signature ", 1)[0] + b"</NFe>",
    }
    if model == "65":
        cases["invalid QR version"] = document.replace(
            b"|3|2</qrCode>", b"|9|2</qrCode>"
        )
    return cases
