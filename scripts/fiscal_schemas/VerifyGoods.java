// B-BR-FIS-032. Java 21 source mode, offline synthetic XMLDSig interoperability.
// stdin contains one base64 DER leaf line, then the synthetic XML to EOF.
// No certificate trust, fiscal authorization, user credentials or URI lookups.
import java.io.*;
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
    static final int MAX_DER = 4096, MAX_PIN = 4 * ((MAX_DER + 2) / 3), MAX_XML = 16384;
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
    static void inspect(Element e, String ns) {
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
                require(seen.add(child.getTagName()) || DS.equals(ns) && "Transform".equals(child.getTagName()));
                inspect(child, ns);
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

    static String checkGoods(Element info) {
        String model = field(info, "mod");
        boolean invoice = "55".equals(model);
        require(invoice || "65".equals(model));
        // A consumer is absent or named by the document alone (B-BR-FIS-101).
        boolean named = info.getElementsByTagName("dest").getLength() == 1;
        require(named || !invoice);
        var parts = children(info, (named ? "ide emit dest det total transp pag" : "ide emit det total transp pag").split(" "));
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
        require(ISSUER.equals(field(parts[1], "CNPJ")) && "1".equals(field(parts[1], "CRT")));
        if (named) require("ZZBUYER0000140".equals(field(parts[2], "CNPJ")));
        if (named && !invoice) children(parts[2], "CNPJ", "xNome", "indIEDest");
        for (int i = 1; i <= (invoice ? 2 : 1); i++)
            require("5107925".equals(field(parts[i], "cMun")) && "MT".equals(field(parts[i], "UF")));
        for (var tag : List.of("infNFeSupl", "qrCode", "urlChave", "IBSCBS", "CEST"))
            require(info.getElementsByTagName(tag).getLength() == 0);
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
        inspect(group, NFE);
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

    static void verify(Document doc, X509Certificate leaf, String pin, boolean processed, boolean soap,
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
        inspect(parts[0], NFE);
        inspect(signature, DS);
        for (var tag : List.of("NFe", "infNFe", "Signature", "SignedInfo", "Reference", "KeyInfo", "X509Certificate"))
            require(doc.getElementsByTagNameNS("*", tag).getLength() == 1);
        String id = checkGoods(parts[0]);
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
                require(args.length == 0 || processed || soap);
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
                        leaf, pin, processed, soap, raw, lf + 1);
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
