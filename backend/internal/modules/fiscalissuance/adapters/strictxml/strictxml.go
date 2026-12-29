// Package strictxml reads the small XML subset used by fiscal documents and
// computes inclusive Canonical XML 1.0 for documents that use only default
// namespaces. Anything outside the subset is refused, never repaired.
package strictxml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var ErrSyntax = errors.New("strictxml: unsupported document")

const (
	maxDepth = 24
	maxNodes = 50_000
	maxAttrs = 12
)

var namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

type Attr struct{ Name, Value string }

// Node is an element. Start and End delimit its bytes in the input. An
// element holds either children or text.
type Node struct {
	Space, Name string
	Attrs       []Attr
	Children    []*Node
	Text        string
	Start, End  int

	parent *Node
	prefix string
	scope  map[string]string // Prefix to namespace, inherited and own.
	spaced bool              // Whitespace between children was discarded.
}

func (n *Node) Is(space, name string) bool { return n != nil && n.Space == space && n.Name == name }

func (n *Node) Attr(name string) (string, bool) {
	for _, a := range n.Attrs {
		if a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

// Parse accepts UTF-8 without DOCTYPE, comments, CDATA, processing
// instructions, prefixed attributes or mixed content.
func Parse(raw []byte, limit int) (*Node, error) {
	body := raw
	for _, declaration := range []string{`<?xml version="1.0" encoding="UTF-8"?>`, `<?xml version="1.0" encoding="utf-8"?>`} {
		if rest, ok := bytes.CutPrefix(raw, []byte(declaration)); ok {
			body = rest
		}
	}
	if len(raw) == 0 || len(raw) > limit || !utf8.Valid(raw) || bytes.Contains(body, []byte("<!")) || bytes.Contains(body, []byte("<?")) || bytes.ContainsRune(body, '\r') {
		return nil, ErrSyntax
	}
	base := len(raw) - len(body)
	d := xml.NewDecoder(bytes.NewReader(body))
	var root, current *Node
	depth, count := 0, 0
	for {
		start := int(d.InputOffset())
		token, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, ErrSyntax
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			count++
			if depth > maxDepth || count > maxNodes || current == nil && root != nil || current != nil && !current.space() {
				return nil, ErrSyntax
			}
			n, ok := element(t, current)
			if !ok {
				return nil, ErrSyntax
			}
			n.Start = base + start
			if current == nil {
				root = n
			} else {
				current.Children = append(current.Children, n)
			}
			current = n
		case xml.EndElement:
			if current == nil || t.Name.Local != current.Name || t.Name.Space != current.prefix {
				return nil, ErrSyntax
			}
			current.End = base + int(d.InputOffset())
			current = current.parent
			depth--
		case xml.CharData:
			switch {
			case current == nil || len(current.Children) > 0:
				if strings.Trim(string(t), " \t\n") != "" {
					return nil, ErrSyntax
				}
				if current != nil {
					current.spaced = true
				}
			default:
				current.Text += string(t)
			}
		default:
			return nil, ErrSyntax
		}
	}
	if root == nil || current != nil {
		return nil, ErrSyntax
	}
	return root, nil
}

// space converts text seen before the first child into ignorable whitespace.
func (n *Node) space() bool {
	if n.Text == "" {
		return true
	}
	if strings.Trim(n.Text, " \t\n") != "" {
		return false
	}
	n.Text, n.spaced = "", true
	return true
}

func element(t xml.StartElement, parent *Node) (*Node, bool) {
	n := &Node{Name: t.Name.Local, prefix: t.Name.Space, parent: parent, scope: map[string]string{}}
	if parent != nil {
		n.scope = parent.scope
	}
	if !namePattern.MatchString(n.Name) || len(t.Attr) > maxAttrs {
		return nil, false
	}
	own := map[string]string{}
	for _, a := range t.Attr {
		if strings.ContainsFunc(a.Value, func(r rune) bool { return r < ' ' }) {
			return nil, false
		}
		prefix, declared := "", false
		switch {
		case a.Name.Space == "xmlns":
			prefix, declared = a.Name.Local, true
			if a.Value == "" || !namePattern.MatchString(prefix) || strings.HasPrefix(strings.ToLower(prefix), "xml") {
				return nil, false
			}
		case a.Name.Space == "" && a.Name.Local == "xmlns":
			declared = true
		}
		if declared {
			if _, repeated := own[prefix]; repeated {
				return nil, false
			}
			own[prefix] = a.Value
			continue
		}
		if _, repeated := n.Attr(a.Name.Local); repeated || a.Name.Space != "" || !namePattern.MatchString(a.Name.Local) {
			return nil, false
		}
		n.Attrs = append(n.Attrs, Attr{a.Name.Local, a.Value})
	}
	if len(own) > 0 {
		scope := make(map[string]string, len(n.scope)+len(own))
		for _, m := range []map[string]string{n.scope, own} {
			for k, v := range m {
				scope[k] = v
			}
		}
		n.scope = scope
	}
	space, known := n.scope[n.prefix]
	n.Space = space
	return n, known || n.prefix == ""
}

// Compact reports that no whitespace was discarded inside this element.
func (n *Node) Compact() bool {
	return !n.spaced && !slices.ContainsFunc(n.Children, func(c *Node) bool { return !c.Compact() })
}

// Canonical returns the inclusive C14N 1.0 bytes of this element in place.
// Inclusive canonicalization copies every prefix in scope, so a document
// that declares one is refused instead of partially supported.
func (n *Node) Canonical() ([]byte, error) {
	var b bytes.Buffer
	if !n.canonical(&b, "") {
		return nil, ErrSyntax
	}
	return b.Bytes(), nil
}

var (
	textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#xD;")
	attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;")
)

func (n *Node) canonical(b *bytes.Buffer, inherited string) bool {
	if _, plain := n.scope[""]; n.spaced || len(n.scope) > 1 || len(n.scope) == 1 && !plain {
		return false
	}
	b.WriteString("<" + n.Name)
	if n.Space != inherited {
		b.WriteString(` xmlns="` + attrEscaper.Replace(n.Space) + `"`)
	}
	attrs := slices.Clone(n.Attrs)
	slices.SortFunc(attrs, func(x, y Attr) int { return strings.Compare(x.Name, y.Name) })
	for _, a := range attrs {
		b.WriteString(" " + a.Name + `="` + attrEscaper.Replace(a.Value) + `"`)
	}
	b.WriteString(">" + textEscaper.Replace(n.Text))
	for _, c := range n.Children {
		if !c.canonical(b, n.Space) {
			return false
		}
	}
	b.WriteString("</" + n.Name + ">")
	return true
}
