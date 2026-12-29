package strictxml

import (
	"strings"
	"testing"
)

func TestCanonical(t *testing.T) {
	const ns = `xmlns="urn:a"`
	for name, c := range map[string][2]string{
		"attribute order":   {`<r ` + ns + `><t versao="1" Id="x">v</t></r>`, `<t xmlns="urn:a" Id="x" versao="1">v</t>`},
		"entities":          {`<r ` + ns + `><t a="&lt;&quot;&amp;'&gt;">&lt;&#34;&amp;&#39;&gt;&#13;</t></r>`, `<t xmlns="urn:a" a="&lt;&quot;&amp;'>">&lt;"&amp;'&gt;&#xD;</t>`},
		"empty element":     {`<r ` + ns + `><t><u/></t></r>`, `<t xmlns="urn:a"><u></u></t>`},
		"superfluous scope": {`<r ` + ns + `><t ` + ns + `><u ` + ns + `>1</u></t></r>`, `<t xmlns="urn:a"><u>1</u></t>`},
		"changed scope":     {`<r ` + ns + `><t><u xmlns="urn:b"><w>1</w></u></t></r>`, `<t xmlns="urn:a"><u xmlns="urn:b"><w>1</w></u></t>`},
		"cleared scope":     {`<r ` + ns + `><t><u xmlns="">1</u></t></r>`, `<t xmlns="urn:a"><u xmlns="">1</u></t>`},
		"latin text":        {`<r ` + ns + `><t>çã º</t></r>`, `<t xmlns="urn:a">çã º</t>`},
	} {
		root, err := Parse([]byte(c[0]), 1<<10)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := root.Children[0].Canonical()
		if err != nil || string(got) != c[1] {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// A prefix anywhere in scope changes inclusive C14N, so it is refused.
	for name, doc := range map[string]string{
		"ancestor prefix": `<r xmlns="urn:a" xmlns:x="urn:b"><t>1</t></r>`,
		"child prefix":    `<r xmlns="urn:a"><t xmlns:x="urn:b"><x:u>1</x:u></t></r>`,
		"own whitespace":  "<r xmlns=\"urn:a\"><t>\n<u>1</u></t></r>",
	} {
		root, err := Parse([]byte(doc), 1<<10)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := root.Children[0].Canonical(); err != ErrSyntax {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestParse(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8"?><s:e xmlns:s="urn:s"> <s:b><r xmlns="urn:r" v="1"><f>a&amp;b</f></r></s:b></s:e>`
	root, err := Parse([]byte(doc), 1<<10)
	if err != nil || !root.Is("urn:s", "e") || !root.Children[0].Is("urn:s", "b") {
		t.Fatal("valid prefixed document refused", err)
	}
	r := root.Children[0].Children[0]
	if v, ok := r.Attr("v"); !ok || v != "1" || !r.Is("urn:r", "r") || r.Children[0].Text != "a&b" || doc[r.Start:r.End] != `<r xmlns="urn:r" v="1"><f>a&amp;b</f></r>` {
		t.Fatal("unexpected tree")
	}
	if root.Compact() || !root.Children[0].Compact() {
		t.Fatal("whitespace not reported")
	}
	for name, doc := range map[string]string{
		"empty": "", "text": "x", "unclosed": "<r>", "mismatch": "<r></s>", "prefix mismatch": `<a:r xmlns:a="u" xmlns:b="u"></b:r>`,
		"two roots": "<r/><r/>", "trailing text": "<r/>x", "mixed before": "<r>x<s/></r>", "mixed after": "<r><s/>x</r>", "nbsp mixed": "<r>\u00a0<s/></r>",
		"comment": "<r><!--x--></r>", "cdata": "<r><![CDATA[x]]></r>", "doctype": "<!DOCTYPE r><r/>", "entity": "<r>&x;</r>",
		"instruction": "<r><?x y?></r>", "other encoding": `<?xml version="1.0" encoding="ISO-8859-1"?><r/>`,
		"two declarations": `<?xml version="1.0" encoding="UTF-8"?><?xml version="1.0" encoding="utf-8"?><r/>`,
		"undefined prefix": "<x:r/>", "xml attribute": `<r xml:lang="pt"/>`, "prefixed attribute": `<r xmlns:x="u" x:a="1"/>`,
		"duplicate attribute": `<r a="1" a="2"/>`, "duplicate scope": `<r xmlns="u" xmlns="u"/>`, "empty prefix scope": `<r xmlns:x=""/>`,
		"attribute newline": "<r a=\"1\n2\"/>", "attribute reference": `<r a="1&#10;2"/>`, "carriage return": "<r>\r</r>",
		"invalid utf8": "<r>\xff</r>", "control": "<r>\x01</r>", "bom": "\ufeff<r/>", "unquoted": "<r a=1/>", "odd name": "<r\u00e7/>",
		"depth": strings.Repeat("<r>", 40) + strings.Repeat("</r>", 40), "size": "<r>" + strings.Repeat("a", 1<<10) + "</r>",
	} {
		if root, err := Parse([]byte(doc), 1<<10); err != ErrSyntax || root != nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`<r xmlns="urn:a"><t b="1" a="&quot;">x &amp; y</t></r>`))
	f.Add([]byte(`<r><s/></r>`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		root, err := Parse(raw, 4<<10)
		if err != nil {
			return
		}
		first, err := root.Canonical()
		if err != nil {
			return
		}
		// Canonical output is accepted and is its own canonical form.
		again, err := Parse(first, 16<<10)
		if err != nil {
			t.Fatalf("canonical form refused: %q", first)
		}
		if second, err := again.Canonical(); err != nil || string(second) != string(first) {
			t.Fatalf("unstable canonical form: %q", first)
		}
	})
}
