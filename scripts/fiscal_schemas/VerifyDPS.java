// B-BR-FIS-NFS-006. Java 21 source mode, synthetic fixtures only.
// stdin: one line of base64 DER supplied by the fixture, then the signed XML.
// This checks interoperability, not certificate trust or authorization.
import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.cert.CertificateException;
import java.security.cert.CertificateFactory;
import java.security.cert.X509Certificate;
import java.security.interfaces.RSAPublicKey;
import java.util.Arrays;
import java.util.Base64;
import javax.xml.XMLConstants;
import javax.xml.crypto.MarshalException;
import javax.xml.crypto.URIReferenceException;
import javax.xml.crypto.dsig.*;
import javax.xml.crypto.dsig.dom.DOMValidateContext;
import javax.xml.parsers.DocumentBuilder;
import javax.xml.parsers.DocumentBuilderFactory;
import org.w3c.dom.*;
import org.xml.sax.SAXException;
import org.xml.sax.helpers.DefaultHandler;

class VerifyDPS {
    static final String NFSE = "http://www.sped.fazenda.gov.br/nfse";
    static final int MAX_DER = 16384, MAX_PIN = 4 * ((MAX_DER + 2) / 3), MAX_XML = 1 << 20;

    static void require(boolean valid) {
        if (!valid) throw new IllegalArgumentException();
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
        f.setAttribute("jdk.xml.elementAttributeLimit", "32");
        f.setAttribute("jdk.xml.maxXMLNameLimit", "96");
        f.setXIncludeAware(false);
        f.setExpandEntityReferences(false);
        var builder = f.newDocumentBuilder();
        builder.setErrorHandler(new DefaultHandler());
        builder.setEntityResolver((publicId, systemId) -> { throw new SAXException(); });
        return builder;
    }

    // Exact direct children of DPS or its signature containers, in order.
    static Element[] children(Element parent, String... names) {
        var out = new Element[names.length];
        int i = 0;
        for (var n = parent.getFirstChild(); n != null; n = n.getNextSibling()) {
            if (n instanceof Element e) {
                require(i < names.length && names[i].equals(e.getLocalName()) && e.getPrefix() == null);
                String ns = names[i].equals("infDPS") ? NFSE : XMLSignature.XMLNS;
                require(ns.equals(e.getNamespaceURI()));
                out[i++] = e;
            } else require(n.getNodeType() == Node.TEXT_NODE && n.getNodeValue().isBlank());
        }
        require(i == names.length);
        return out;
    }

    static void algorithm(Element e, String uri) {
        require(uri.equals(e.getAttribute("Algorithm")) && e.getAttributes().getLength() == 1);
        children(e);
    }

    static void verify(Document doc, X509Certificate leaf, String pin, XMLSignatureFactory factory)
            throws MarshalException, XMLSignatureException {
        var root = doc.getDocumentElement();
        require(NFSE.equals(root.getNamespaceURI()) && "DPS".equals(root.getNodeName()) && "1.02".equals(root.getAttribute("versao")));
        var parts = children(root, "infDPS", "Signature");
        var info = parts[0];
        var signature = parts[1];
        String id = info.getAttribute("Id");
        require(id.matches("DPS[0-9]{7}2[0-9A-Z]{14}[0-9]{20}"));
        var env = doc.getElementsByTagNameNS(NFSE, "tpAmb");
        require(env.getLength() == 1 && env.item(0).getParentNode() == info && "2".equals(env.item(0).getTextContent()));
        require(doc.getElementsByTagNameNS("*", "infDPS").getLength() == 1);
        require(doc.getElementsByTagNameNS("*", "Signature").getLength() == 1);
        var elements = doc.getElementsByTagName("*");
        for (int i = 0, count = elements.getLength(); i < count; i++) {
            var e = elements.item(i);
            require(e.getPrefix() == null);
            var attrs = e.getAttributes();
            for (int j = 0; j < attrs.getLength(); j++) {
                var a = attrs.item(j);
                if ("Id".equalsIgnoreCase(a.getLocalName())) require(e == info && "Id".equals(a.getNodeName()));
            }
        }

        var sig = children(signature, "SignedInfo", "SignatureValue", "KeyInfo");
        var signed = children(sig[0], "CanonicalizationMethod", "SignatureMethod", "Reference");
        algorithm(signed[0], CanonicalizationMethod.INCLUSIVE);
        algorithm(signed[1], SignatureMethod.RSA_SHA256);
        String target = "#" + id;
        require(target.equals(signed[2].getAttribute("URI")));
        var ref = children(signed[2], "Transforms", "DigestMethod", "DigestValue");
        var transforms = children(ref[0], "Transform", "Transform");
        algorithm(transforms[0], Transform.ENVELOPED);
        algorithm(transforms[1], CanonicalizationMethod.INCLUSIVE);
        algorithm(ref[1], DigestMethod.SHA256);
        var cert = children(children(sig[2], "X509Data")[0], "X509Certificate")[0];
        require(cert.getChildNodes().getLength() == 1 && cert.getFirstChild().getNodeType() == Node.TEXT_NODE);
        require(pin.equals(cert.getTextContent().replaceAll("[\\t\\r\\n ]", "")));

        // Only the pinned leaf supplies the verification key. No KeyInfo lookup.
        var context = new DOMValidateContext(leaf.getPublicKey(), signature);
        context.setProperty("org.jcp.xml.dsig.secureValidation", Boolean.TRUE);
        context.setIdAttributeNS(info, null, "Id");
        var resolver = factory.getURIDereferencer();
        context.setURIDereferencer((uri, ctx) -> {
            if (!target.equals(uri.getURI()) || context.getElementById(id) != info) throw new URIReferenceException();
            return resolver.dereference(uri, ctx);
        });
        require(factory.unmarshalXMLSignature(context).validate(context));
    }

    public static void main(String[] args) {
        try {
            var builder = parser();
            var certificates = CertificateFactory.getInstance("X.509");
            var factory = XMLSignatureFactory.getInstance("DOM");
            var raw = System.in.readNBytes(MAX_PIN + 1 + MAX_XML + 1);
            try {
                int lf = 0;
                while (lf < raw.length && raw[lf] != '\n') lf++;
                require(args.length == 0 && lf > 0 && lf <= MAX_PIN && lf + 1 < raw.length && raw.length - lf - 1 <= MAX_XML);
                var pin = new String(raw, 0, lf, StandardCharsets.US_ASCII);
                var der = Base64.getDecoder().decode(pin);
                require(der.length <= MAX_DER);
                var leaf = (X509Certificate) certificates.generateCertificate(new ByteArrayInputStream(der));
                require(Arrays.equals(leaf.getEncoded(), der) && Base64.getEncoder().encodeToString(der).equals(pin));
                require(leaf.getBasicConstraints() < 0 && leaf.getPublicKey() instanceof RSAPublicKey rsa && rsa.getModulus().bitLength() >= 2048);
                verify(builder.parse(new ByteArrayInputStream(raw, lf + 1, raw.length - lf - 1)), leaf, pin, factory);
                System.out.println("PASS");
            } catch (IllegalArgumentException | CertificateException | SAXException | IOException | MarshalException | XMLSignatureException invalid) {
                System.out.println("INVALID");
                System.exit(3);
            }
        } catch (Exception | Error fault) {
            System.exit(2);
        }
    }
}
