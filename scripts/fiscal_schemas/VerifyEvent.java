// B-BR-FIS-170. Java 21 source mode, offline synthetic XMLDSig check for
// evento and inutNFe. stdin holds one base64 DER leaf line, then the XML.
// The JDK canonicalizer is independent of the Go producer. No certificate
// trust, fiscal rule, user credential or URI lookup is evaluated.
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.security.*;
import java.security.cert.*;
import java.util.*;
import javax.xml.XMLConstants;
import javax.xml.crypto.*;
import javax.xml.crypto.dsig.*;
import javax.xml.crypto.dsig.dom.DOMValidateContext;
import javax.xml.crypto.dsig.spec.TransformParameterSpec;
import javax.xml.parsers.DocumentBuilderFactory;
import org.w3c.dom.*;
import org.xml.sax.SAXException;
import org.xml.sax.helpers.DefaultHandler;

class VerifyEvent {
    static final String NFE = "http://www.portalfiscal.inf.br/nfe", DS = XMLSignature.XMLNS;
    static final int MAX = 48 << 10;

    static void require(boolean ok) {
        if (!ok) throw new IllegalArgumentException();
    }

    static Element[] children(Node parent, String ns, String... names) {
        var nodes = parent.getChildNodes();
        require(nodes.getLength() == names.length);
        var out = new Element[names.length];
        for (int i = 0; i < names.length; i++) {
            require(nodes.item(i) instanceof Element e && ns.equals(e.getNamespaceURI()) && names[i].equals(e.getNodeName()));
            out[i] = (Element) nodes.item(i);
        }
        return out;
    }

    static void algorithm(Element e, String uri) {
        require(!e.hasChildNodes() && e.getAttributes().getLength() == 1 && uri.equals(e.getAttribute("Algorithm")));
    }

    static void collect(Node n, List<Node> out) {
        out.add(n);
        var attrs = n.getAttributes();
        if (attrs != null) for (int i = 0; i < attrs.getLength(); i++) out.add(attrs.item(i));
        for (var c = n.getFirstChild(); c != null; c = c.getNextSibling()) collect(c, out);
    }

    static byte[] canonical(Element root, DOMValidateContext ctx) throws Exception {
        var nodes = new ArrayList<Node>();
        collect(root, nodes);
        var service = TransformService.getInstance(CanonicalizationMethod.INCLUSIVE, "DOM");
        service.init((TransformParameterSpec) null);
        return ((OctetStreamData) service.transform((NodeSetData<Node>) nodes::iterator, ctx)).getOctetStream().readAllBytes();
    }

    static void verify(Document doc, java.security.cert.Certificate leaf, String pin) throws Exception {
        var root = doc.getDocumentElement();
        boolean event = "evento".equals(root.getNodeName());
        require(event || "inutNFe".equals(root.getNodeName()));
        require(NFE.equals(root.getNamespaceURI()) && root.getChildNodes().getLength() == 2);
        var target = (Element) root.getFirstChild();
        require(NFE.equals(target.getNamespaceURI()) && (event ? "infEvento" : "infInut").equals(target.getNodeName()));
        require(doc.getElementsByTagNameNS("*", "Signature").getLength() == 1);
        var signature = (Element) root.getLastChild();
        require(DS.equals(signature.getNamespaceURI()) && "Signature".equals(signature.getNodeName()));
        var parts = children(signature, DS, "SignedInfo", "SignatureValue", "KeyInfo");
        var info = children(parts[0], DS, "CanonicalizationMethod", "SignatureMethod", "Reference");
        algorithm(info[0], CanonicalizationMethod.INCLUSIVE);
        algorithm(info[1], SignatureMethod.RSA_SHA1);
        require(!target.getAttribute("Id").isEmpty() && ("#" + target.getAttribute("Id")).equals(info[2].getAttribute("URI")));
        var ref = children(info[2], DS, "Transforms", "DigestMethod", "DigestValue");
        var transforms = children(ref[0], DS, "Transform", "Transform");
        algorithm(transforms[0], Transform.ENVELOPED);
        algorithm(transforms[1], CanonicalizationMethod.INCLUSIVE);
        algorithm(ref[1], DigestMethod.SHA1);
        var data = children(parts[2], DS, "X509Data")[0];
        require(pin.equals(children(data, DS, "X509Certificate")[0].getTextContent()));

        // Legacy algorithms stay confined to this synthetic check.
        var ctx = new DOMValidateContext(leaf.getPublicKey(), signature);
        ctx.setURIDereferencer((uri, context) -> { throw new URIReferenceException(); });
        var digest = MessageDigest.getInstance("SHA-1").digest(canonical(target, ctx));
        require(Base64.getEncoder().encodeToString(digest).equals(ref[2].getTextContent()));
        var verifier = Signature.getInstance("SHA1withRSA");
        verifier.initVerify(leaf.getPublicKey());
        verifier.update(canonical(parts[0], ctx));
        require(verifier.verify(Base64.getDecoder().decode(parts[1].getTextContent())));
    }

    public static void main(String[] args) {
        try {
            var f = DocumentBuilderFactory.newDefaultNSInstance();
            f.setFeature(XMLConstants.FEATURE_SECURE_PROCESSING, true);
            f.setFeature("http://apache.org/xml/features/disallow-doctype-decl", true);
            f.setAttribute(XMLConstants.ACCESS_EXTERNAL_DTD, "");
            f.setAttribute(XMLConstants.ACCESS_EXTERNAL_SCHEMA, "");
            f.setXIncludeAware(false);
            f.setExpandEntityReferences(false);
            var builder = f.newDocumentBuilder();
            builder.setErrorHandler(new DefaultHandler());
            builder.setEntityResolver((publicId, systemId) -> { throw new SAXException(); });
            var raw = System.in.readNBytes(MAX + 1);
            try {
                int lf = 0;
                while (lf < raw.length && raw[lf] != '\n') lf++;
                require(args.length == 0 && lf > 0 && lf + 1 < raw.length && raw.length <= MAX);
                var pin = new String(raw, 0, lf, StandardCharsets.US_ASCII);
                var leaf = CertificateFactory.getInstance("X.509").generateCertificate(new ByteArrayInputStream(Base64.getDecoder().decode(pin)));
                verify(builder.parse(new ByteArrayInputStream(raw, lf + 1, raw.length - lf - 1)), leaf, pin);
                System.out.println("PASS");
            } catch (IllegalArgumentException | CertificateException | SAXException | SignatureException invalid) {
                System.out.println("INVALID");
                System.exit(3);
            }
        } catch (Exception | Error fault) {
            System.exit(2);
        }
    }
}
