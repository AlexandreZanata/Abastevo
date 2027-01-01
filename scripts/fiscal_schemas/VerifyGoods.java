// B-BR-FIS-032. Java 21 source mode, offline synthetic XMLDSig interoperability.
// stdin contains one base64 DER leaf line, then the synthetic XML to EOF.
// No certificate trust, fiscal authorization, user credentials or URI lookups.
import java.io.*;
import java.math.*;
import java.nio.charset.StandardCharsets;
import java.security.*;
import java.security.cert.*;
import java.security.interfaces.RSAPublicKey;
import java.util.*;
import javax.security.auth.x500.X500Principal;
import javax.xml.XMLConstants;
import javax.xml.crypto.*;
import javax.xml.crypto.dsig.*;
import javax.xml.crypto.dsig.dom.DOMValidateContext;
import javax.xml.crypto.dsig.spec.TransformParameterSpec;
import javax.xml.parsers.*;
import org.w3c.dom.*;
import org.xml.sax.SAXException;
import org.xml.sax.helpers.DefaultHandler;

class VerifyGoods {
    static final String NFE = "http://www.portalfiscal.inf.br/nfe", DS = XMLSignature.XMLNS;
    static final int MAX_DER = 4096, MAX_PIN = 4 * ((MAX_DER + 2) / 3), MAX_SINGLE = 16384, MAX_XML = 40960;
    static final String ISSUED = "2026-12-22T11:00:00-04:00", ISSUER = "ZZTEST00000101";

    static void require(boolean ok) {
        if (!ok) throw new IllegalArgumentException();
    }

    static DocumentBuilder parser() throws Exception {
        var f = DocumentBuilderFactory.newDefaultNSInstance();
        f.setFeature(XMLConstants.FEATURE_SECURE_PROCESSING, true);
        f.setFeature("http://apache.org/xml/features/disallow-doctype-decl", true);
        f.setFeature("http://xml.org/sax/features/external-general-entities", false);
        f.setFeature("http://xml.org/sax/features/external-parameter-entities", false);
        f.setFeature("http://apache.org/xml/features/nonvalidating/load-external-dtd", false);
        f.setAttribute(XMLConstants.ACCESS_EXTERNAL_DTD, "");
        f.setAttribute(XMLConstants.ACCESS_EXTERNAL_SCHEMA, "");
        f.setAttribute("jdk.xml.maxElementDepth", "48");
        f.setAttribute("jdk.xml.elementAttributeLimit", "8");
        f.setAttribute("jdk.xml.maxXMLNameLimit", "96");
        f.setXIncludeAware(false);
        f.setExpandEntityReferences(false);
        var builder = f.newDocumentBuilder();
        builder.setErrorHandler(new DefaultHandler());
        builder.setEntityResolver((publicId, systemId) -> { throw new SAXException(); });
        return builder;
    }

    // The fixture is compact and unprefixed. Only the outer roots bind a
    // namespace. No alternative IDs, xml:base, comments or extension nodes.
    static void inspect(Element e, String ns, boolean items) {
        require(ns.equals(e.getNamespaceURI()) && e.getPrefix() == null);
        var attrs = switch (e.getTagName()) {
            case "infNFe" -> List.of("versao", "Id");
            case "det" -> List.of("nItem");
            case "Signature" -> List.of("xmlns");
            case "Reference" -> List.of("URI");
            case "CanonicalizationMethod", "SignatureMethod", "Transform", "DigestMethod" -> List.of("Algorithm");
            default -> List.<String>of();
        };
        require(e.getAttributes().getLength() == attrs.size() && attrs.stream().allMatch(e::hasAttribute));
        var seen = new HashSet<String>();
        for (var n = e.getFirstChild(); n != null; n = n.getNextSibling()) {
            if (n instanceof Element child) {
                String tag = child.getTagName();
                require(seen.add(tag) || DS.equals(ns) && "Transform".equals(tag) || items && List.of("det", "detPag").contains(tag));
                inspect(child, ns, items);
            } else require(n.getNodeType() == Node.TEXT_NODE && n.getNextSibling() == null && n.getPreviousSibling() == null);
        }
    }

    static Element[] children(Element parent, String... tags) {
        var nodes = parent.getChildNodes();
        require(nodes.getLength() == tags.length);
        var result = new Element[tags.length];
        for (int i = 0; i < tags.length; i++) {
            require(nodes.item(i) instanceof Element && tags[i].equals(nodes.item(i).getNodeName()));
            result[i] = (Element) nodes.item(i);
        }
        return result;
    }

    static String text(Element e) {
        require(e.getChildNodes().getLength() == 1 && e.getFirstChild().getNodeType() == Node.TEXT_NODE);
        return e.getTextContent();
    }

    static String field(Element parent, String tag) {
        var nodes = parent.getElementsByTagName(tag);
        require(nodes.getLength() == 1);
        return text((Element) nodes.item(0));
    }

    static List<Element> named(Element parent, String tag) {
        var list = new ArrayList<Element>();
        for (var n = parent.getFirstChild(); n != null; n = n.getNextSibling())
            if (n instanceof Element child && tag.equals(child.getTagName())) list.add(child);
        return list;
    }

    // Zero when the optional amount is absent. Never a binary float.
    static BigDecimal amount(Element parent, String tag) {
        var list = named(parent, tag);
        require(list.size() <= 1);
        if (list.isEmpty()) return new BigDecimal("0.00");
        var value = new BigDecimal(text(list.get(0)));
        require(value.scale() == 2 && value.signum() >= 0);
        return value;
    }

    static BigDecimal rounded(BigDecimal base, String percent) {
        return base.multiply(new BigDecimal(percent)).movePointLeft(2).setScale(2, RoundingMode.HALF_UP);
    }

    // B-BR-FIS-260 to 263. Recompute every sum of a document with several
    // items from its lines, apart from the serializer and the tax engine.
    static void checkDocument(Element info) {
        var rows = named(info, "det");
        var icms = named(named(info, "total").get(0), "ICMSTot").get(0);
        boolean invoice = "55".equals(field(named(info, "ide").get(0), "mod"));
        boolean assessed = "3".equals(field(named(info, "emit").get(0), "CRT"));
        require(!rows.isEmpty() && rows.size() <= 20);
        BigDecimal zero = new BigDecimal("0.00"), products = zero, freight = zero, discount = zero, ibs = zero, cbs = zero;
        for (int i = 0; i < rows.size(); i++) {
            var row = rows.get(i);
            require(String.valueOf(i + 1).equals(row.getAttribute("nItem")));
            var parts = children(row, "prod", "imposto");
            BigDecimal value = amount(parts[0], "vProd"), carried = amount(parts[0], "vFrete"), less = amount(parts[0], "vDesc");
            require(value.signum() > 0 && less.compareTo(value) <= 0 && "5102".equals(field(parts[0], "CFOP")));
            require(new BigDecimal(field(parts[0], "qCom")).multiply(new BigDecimal(field(parts[0], "vUnCom")))
                    .subtract(value).abs().compareTo(new BigDecimal("0.005")) < 0);
            products = products.add(value);
            freight = freight.add(carried);
            discount = discount.add(less);
            if (!assessed) {
                children(parts[1], "ICMS", "PIS", "COFINS");
                require("102".equals(field(parts[1], "CSOSN")));
                continue;
            }
            var group = children(parts[1], "ICMS", "PIS", "COFINS", "IBSCBS")[3];
            var net = value.add(carried).subtract(less);
            require("000".equals(field(group, "CST")) && "000001".equals(field(group, "cClassTrib")));
            require("0.1000".equals(field(group, "pIBSUF")) && "0.0000".equals(field(group, "pIBSMun")) && "0.9000".equals(field(group, "pCBS")));
            require(net.equals(new BigDecimal(field(group, "vBC"))) && rounded(net, "0.1").equals(new BigDecimal(field(group, "vIBS"))));
            require(rounded(net, "0.9").equals(new BigDecimal(field(group, "vCBS"))));
            ibs = ibs.add(rounded(net, "0.1"));
            cbs = cbs.add(rounded(net, "0.9"));
        }
        var total = products.add(freight).subtract(discount);
        require(products.equals(amount(icms, "vProd")) && freight.equals(amount(icms, "vFrete")) && discount.equals(amount(icms, "vDesc")));
        require(total.equals(amount(icms, "vNF")) && total.signum() > 0);
        var sums = named(named(info, "total").get(0), "IBSCBSTot");
        require(sums.size() == (assessed ? 1 : 0));
        if (assessed) require(total.equals(amount(sums.get(0), "vBCIBSCBS")) && cbs.equals(new BigDecimal(field(sums.get(0), "vCBS")))
                && ibs.equals(new BigDecimal(field(sums.get(0), "vIBS"))));
        require((freight.signum() > 0 ? "0" : "9").equals(field(named(info, "transp").get(0), "modFrete")) && (invoice || freight.signum() == 0));
        var payments = named(named(info, "pag").get(0), "detPag");
        var paid = zero;
        for (int i = 0; i < payments.size(); i++) {
            var p = payments.get(i);
            String method = field(p, "tPag");
            require(List.of("01", "03", "04", "17").contains(method));
            paid = paid.add(amount(p, "vPag"));
            if ("01".equals(method)) { children(p, "indPag", "tPag", "vPag"); continue; }
            var card = children(p, "indPag", "tPag", "vPag", "card")[3];
            children(card, ("17".equals(method) ? "tpIntegra CNPJ cAut" : "tpIntegra CNPJ tBand cAut").split(" "));
            require("1".equals(field(card, "tpIntegra")) && "ZZADQUIRENTE04".equals(field(card, "CNPJ"))
                    && ("SIMULADO-" + (i + 1)).equals(field(card, "cAut")));
        }
        require(paid.equals(total));
    }

    static String checkGoods(Element info, boolean items) {
        String model = field(info, "mod");
        boolean invoice = "55".equals(model);
        require(invoice || "65".equals(model));
        // A consumer is absent or named by the document alone (B-BR-FIS-101).
        boolean buyer = info.getElementsByTagName("dest").getLength() == 1;
        require(buyer || !invoice);
        int rows = items ? named(info, "det").size() : 1;
        require(rows > 0);
        var parts = children(info, ((buyer ? "ide emit dest" : "ide emit") + " det".repeat(rows) + " total transp pag").split(" "));
        var ide = parts[0];
        String digit = invoice ? "7" : "0";
        String id = "NFe512612" + ISSUER + model + "001000000007148261537" + digit;
        require("4.00".equals(info.getAttribute("versao")) && id.equals(info.getAttribute("Id")));
        require("2".equals(field(info, "tpAmb")) && "2".equals(field(ide, "tpAmb")) && model.equals(field(ide, "mod")));
        require("51".equals(field(ide, "cUF")) && "5107925".equals(field(ide, "cMunFG")));
        require(ISSUED.equals(field(ide, "dhEmi")) && "1".equals(field(ide, "tpEmis")));
        require("1".equals(field(ide, "serie")) && "7".equals(field(ide, "nNF")));
        require("48261537".equals(field(ide, "cNF")) && digit.equals(field(ide, "cDV")));
        require((invoice ? "1" : "4").equals(field(ide, "tpImp")) && "1".equals(field(ide, "finNFe")));
        require(ISSUER.equals(field(parts[1], "CNPJ")) && (items || "1".equals(field(parts[1], "CRT"))));
        if (buyer) require("ZZBUYER0000140".equals(field(parts[2], "CNPJ")));
        if (buyer && !invoice) children(parts[2], "CNPJ", "xNome", "indIEDest");
        for (int i = 1; i <= (invoice ? 2 : 1); i++)
            require("5107925".equals(field(parts[i], "cMun")) && "MT".equals(field(parts[i], "UF")));
        for (var tag : List.of("infNFeSupl", "qrCode", "urlChave", items ? "vTroco" : "IBSCBS", "CEST"))
            require(info.getElementsByTagName(tag).getLength() == 0);
        if (items) checkDocument(info);
        return id;
    }

    static void algorithm(Element e, String uri) {
        require(!e.hasChildNodes() && uri.equals(e.getAttribute("Algorithm")));
    }

    static void collect(Node n, List<Node> out) {
        out.add(n);
        var attrs = n.getAttributes();
        if (attrs != null) for (int i = 0; i < attrs.getLength(); i++) out.add(attrs.item(i));
        for (var child = n.getFirstChild(); child != null; child = child.getNextSibling()) collect(child, out);
    }

    // The only Signature is a sibling of infNFe, already outside the node
    // set. Canonicalize in place so inclusive C14N sees the inherited xmlns.
    static byte[] canonical(Element root, DOMValidateContext ctx) throws Exception {
        var nodes = new ArrayList<Node>();
        collect(root, nodes);
        var c14n = TransformService.getInstance(CanonicalizationMethod.INCLUSIVE, "DOM");
        c14n.init((TransformParameterSpec) null);
        var data = (OctetStreamData) c14n.transform((NodeSetData<Node>) nodes::iterator, ctx);
        return data.getOctetStream().readAllBytes();
    }

    // B-BR-FIS-038. Pin the entire synthetic receipt. The protocol is a
    // sibling outside the signed target and cannot be trusted via XMLDSig.
    static void checkProtocol(Element protocol, String id, String digest) {
        final String number = "151260000000001";
        require(NFE.equals(protocol.getNamespaceURI()) && protocol.getAttributes().getLength() == 1
                && "4.00".equals(protocol.getAttribute("versao")));
        var info = children(protocol, "infProt")[0];
        require(NFE.equals(info.getNamespaceURI()) && info.getAttributes().getLength() == 1
                && ("ID" + number).equals(info.getAttribute("Id")));
        var fields = children(info, "tpAmb", "verAplic", "chNFe", "dhRecbto", "nProt", "digVal", "cStat", "xMotivo");
        var expected = List.of("2", "MTTEST", id.substring(3), "2026-12-22T11:01:00-04:00",
                number, digest, "100", "Teste");
        for (int i = 0; i < fields.length; i++) {
            var e = fields[i];
            require(NFE.equals(e.getNamespaceURI()) && !e.hasAttributes() && expected.get(i).equals(text(e)));
        }
    }

    // B-BR-FIS-041. Inspect the captured MT test request in place. Allow
    // both tested SOAP spellings here so the signature check itself must
    // reject the added ancestor prefix under inclusive canonicalization.
    static Element checkEnvelope(Element root) {
        String soap = "http://www.w3.org/2003/05/soap-envelope";
        String service = NFE + "/wsdl/NFeAutorizacao4";
        boolean prefixed = "s:Envelope".equals(root.getTagName());
        require((prefixed || "Envelope".equals(root.getTagName())) && soap.equals(root.getNamespaceURI()));
        require(root.getAttributes().getLength() == 1 && soap.equals(root.getAttribute(prefixed ? "xmlns:s" : "xmlns")));
        var body = children(root, prefixed ? "s:Body" : "Body")[0];
        require(soap.equals(body.getNamespaceURI()) && !body.hasAttributes());
        var message = children(body, "nfeDadosMsg")[0];
        require(service.equals(message.getNamespaceURI()) && service.equals(message.getAttribute("xmlns"))
                && message.getAttributes().getLength() == 1);
        var batch = children(message, "enviNFe")[0];
        require(NFE.equals(batch.getNamespaceURI()) && NFE.equals(batch.getAttribute("xmlns"))
                && "4.00".equals(batch.getAttribute("versao")) && batch.getAttributes().getLength() == 2);
        var items = children(batch, "idLote", "indSinc", "NFe");
        for (int i = 0; i < 2; i++) require(!items[i].hasAttributes() && NFE.equals(items[i].getNamespaceURI()));
        require("42".equals(text(items[0])) && "1".equals(text(items[1])));
        return items[2];
    }

    // B-BR-FIS-048. The reference does not cover this sibling. Pin both the
    // parsed values and the exact fixture bytes, including entity spelling.
    static void checkSupplement(Element group, String id, byte[] raw, int offset) {
        inspect(group, NFE, false);
        var fields = children(group, "qrCode", "urlChave");
        String qr = "https://example.invalid/qr?p=" + id.substring(3) + "|3|2";
        String lookup = "https://example.invalid/consulta";
        require(qr.equals(text(fields[0])) && lookup.equals(text(fields[1])));
        String boundary = "</infNFe><infNFeSupl><qrCode>" + qr + "</qrCode><urlChave>" + lookup
                + "</urlChave></infNFeSupl><Signature ";
        // ISO-8859-1 preserves bytes one-to-one for this ASCII comparison.
        var xml = new String(raw, offset, raw.length - offset, StandardCharsets.ISO_8859_1);
        int start = xml.indexOf("</infNFe>");
        require(start >= 0 && xml.startsWith(boundary, start) && start == xml.lastIndexOf("</infNFe>"));
    }

    static void verify(Document doc, X509Certificate leaf, String pin, boolean processed, boolean soap, boolean items,
            byte[] raw, int offset) throws Exception {
        var root = doc.getDocumentElement();
        require(doc.getChildNodes().getLength() == 1);
        var invoice = soap ? checkEnvelope(root) : root;
        if (processed) {
            require("nfeProc".equals(root.getTagName()) && NFE.equals(root.getNamespaceURI()));
            require(NFE.equals(root.getAttribute("xmlns")) && "4.00".equals(root.getAttribute("versao"))
                    && root.getAttributes().getLength() == 2);
            // Keep the subtree attached. Inclusive C14N sees the actual ancestors.
            invoice = children(root, "NFe", "protNFe")[0];
        }
        require("NFe".equals(invoice.getTagName()) && NFE.equals(invoice.getNamespaceURI()));
        require(NFE.equals(invoice.getAttribute("xmlns")) && invoice.getAttributes().getLength() == 1);
        boolean withQR = invoice.getChildNodes().getLength() == 3;
        var parts = withQR ? children(invoice, "infNFe", "infNFeSupl", "Signature")
                : children(invoice, "infNFe", "Signature");
        var signature = parts[parts.length - 1];
        inspect(parts[0], NFE, items);
        inspect(signature, DS, false);
        for (var tag : List.of("NFe", "infNFe", "Signature", "SignedInfo", "Reference", "KeyInfo", "X509Certificate"))
            require(doc.getElementsByTagNameNS("*", tag).getLength() == 1);
        String id = checkGoods(parts[0], items);
        require(withQR == "65".equals(field(parts[0], "mod")));
        if (withQR) checkSupplement(parts[1], id, raw, offset);
        var sig = children(signature, "SignedInfo", "SignatureValue", "KeyInfo");
        var signed = children(sig[0], "CanonicalizationMethod", "SignatureMethod", "Reference");
        algorithm(signed[0], CanonicalizationMethod.INCLUSIVE);
        algorithm(signed[1], SignatureMethod.RSA_SHA1);
        require(("#" + id).equals(signed[2].getAttribute("URI")));
        var ref = children(signed[2], "Transforms", "DigestMethod", "DigestValue");
        var transforms = children(ref[0], "Transform", "Transform");
        algorithm(transforms[0], Transform.ENVELOPED);
        algorithm(transforms[1], CanonicalizationMethod.INCLUSIVE);
        algorithm(ref[1], DigestMethod.SHA1);
        require(pin.equals(text(children(children(sig[2], "X509Data")[0], "X509Certificate")[0])));

        // Only this synthetic MOC compatibility check uses legacy algorithms.
        // Evaluate no submitted transform or URI. Keep JDK security policy intact.
        var ctx = new DOMValidateContext(leaf.getPublicKey(), signature);
        ctx.setProperty("org.jcp.xml.dsig.secureValidation", Boolean.TRUE);
        ctx.setURIDereferencer((uri, context) -> { throw new URIReferenceException(); });
        var digest = Base64.getEncoder().encodeToString(MessageDigest.getInstance("SHA-1").digest(canonical(parts[0], ctx)));
        require(digest.equals(text(ref[2])));
        var verifier = Signature.getInstance("SHA1withRSA");
        verifier.initVerify(leaf.getPublicKey());
        verifier.update(canonical(sig[0], ctx));
        var value = Base64.getDecoder().decode(text(sig[1]));
        require(Base64.getEncoder().encodeToString(value).equals(text(sig[1])) && verifier.verify(value));
        if (processed) checkProtocol((Element) root.getLastChild(), id, digest);
    }

    public static void main(String[] args) {
        try {
            var builder = parser();
            var certificates = CertificateFactory.getInstance("X.509");
            var raw = System.in.readNBytes(MAX_PIN + 1 + MAX_XML + 1);
            try {
                int lf = 0;
                while (lf < raw.length && raw[lf] != '\n') lf++;
                boolean processed = args.length == 1 && "--nfe-proc".equals(args[0]);
                boolean soap = args.length == 1 && "--soap-batch".equals(args[0]);
                boolean items = args.length == 1 && "--document".equals(args[0]);
                require(args.length == 0 || processed || soap || items);
                require(items || raw.length - lf - 1 <= MAX_SINGLE);
                require(lf > 0 && lf <= MAX_PIN && lf + 1 < raw.length && raw.length - lf - 1 <= MAX_XML);
                var pin = new String(raw, 0, lf, StandardCharsets.US_ASCII);
                var der = Base64.getDecoder().decode(pin);
                require(der.length <= MAX_DER && Base64.getEncoder().encodeToString(der).equals(pin));
                var leaf = (X509Certificate) certificates.generateCertificate(new ByteArrayInputStream(der));
                require(Arrays.equals(leaf.getEncoded(), der) && leaf.getVersion() == 3 && leaf.getBasicConstraints() < 0);
                require(!leaf.hasUnsupportedCriticalExtension() && "1.2.840.113549.1.1.11".equals(leaf.getSigAlgOID()));
                require(leaf.getSubjectX500Principal().equals(new X500Principal("CN=Abastevo Fiscal synthetic goods")));
                require(leaf.getIssuerX500Principal().equals(leaf.getSubjectX500Principal()));
                require(leaf.getPublicKey() instanceof RSAPublicKey rsa && rsa.getModulus().bitLength() == 2048
                        && rsa.getPublicExponent().equals(java.security.spec.RSAKeyGenParameterSpec.F4));
                var usage = leaf.getKeyUsage();
                require(usage != null && usage.length >= 2);
                for (int i = 0; i < usage.length; i++) require(usage[i] == (i < 2));
                // Fixed fixture DER: wrapped SAN with one otherName 2.16.76.1.3.3 and an ASCII issuer.
                var san = HexFormat.of().parseHex("041d301ba0190605604c010303a010040e"
                        + HexFormat.of().formatHex(ISSUER.getBytes(StandardCharsets.US_ASCII)));
                require(Arrays.equals(san, leaf.getExtensionValue("2.5.29.17")));
                leaf.checkValidity(Date.from(java.time.OffsetDateTime.parse(ISSUED).toInstant()));
                leaf.verify(leaf.getPublicKey());
                verify(builder.parse(new ByteArrayInputStream(raw, lf + 1, raw.length - lf - 1)),
                        leaf, pin, processed, soap, items, raw, lf + 1);
                System.out.println("PASS");
            } catch (IllegalArgumentException | CertificateException | SAXException | IOException | InvalidKeyException | SignatureException invalid) {
                System.out.println("INVALID");
                System.exit(3);
            }
        } catch (Exception | Error fault) {
            System.exit(2);
        }
    }
}
