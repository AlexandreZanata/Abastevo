package domain

import (
	"bytes"
	"compress/zlib"
	"errors"
	"testing"
)

// document is a small PDF: one catalog entry and one compressed stream.
func document(entry string, data []byte) []byte {
	body := []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog " + entry + " >>\nendobj\n2 0 obj\n<< /Length 9 /Filter /FlateDecode >>\nstream\r\n")
	return append(append(body, data...), []byte("\nendstream\nendobj\ntrailer\n<< /Root 1 0 R >>\n%%EOF\n")...)
}

func TestActiveContentIsRefusedHoweverItsNameIsWritten(t *testing.T) {
	for _, entry := range []string{
		"/Encrypt 5 0 R", "/OpenAction << /S /JavaScript /JS (x) >>", "/Names << /EmbeddedFiles 3 0 R >>", "/AA << /O << /S /Launch >> >>", "/AcroForm << /XFA 4 0 R >>",
		// Any character of a name may be written as # and two hex digits.
		"/#45ncrypt 5 0 R", "/S /J#61vaScript", "/S/Java#53cript/X 1", "/Names << /Embedded#46iles 3 0 R >>", "/S /#4caunch", "/S /#4Caunch", "/#58#46#41 4 0 R",
		"/XFATemplate 4 0 R", "/#6aAVAscript 1",
		"/JS (x)", "/JS(x)", "/#4aS 5 0 R", "/J#53<41>",
		"/A << /S /SubmitForm >>", "/A << /S /Rendition >>", "/Subtype /RichMedia", "/Subtype /Movie", "/S/Sound",
		// A file may be attached to a page as well as to the document.
		"/Annots [<< /Subtype /FileAttachment /FS 6 0 R >>]", "/Subtype/File#41ttachment/FS 6 0 R", "/AF [<< /EF << /F 7 0 R >> >>] /Type /EmbeddedFile",
	} {
		if err := ValidateProofBytes("doc.pdf", "application/pdf", document(entry, nil)); !errors.Is(err, ErrProofActive) {
			t.Errorf("%s: %v", entry, err)
		}
	}
}

// Text that says stream does not hide what follows it.
func TestActiveContentInsideAStreamIsRefused(t *testing.T) {
	for _, data := range []string{"1 0 obj << /S /JavaScript >> endobj", "/S /L#61unch", "/A << /S /SubmitForm >>"} {
		if err := ValidateProofBytes("doc.pdf", "application/pdf", document("", []byte(data))); !errors.Is(err, ErrProofActive) {
			t.Errorf("%s: %v", data, err)
		}
	}
	for name, body := range map[string]string{
		"comment":          "%PDF-1.7\n% stream\n<< /JS (x) >>\n% endstream\n",
		"text":             "%PDF-1.7\n<< /Title (a stream\n) /JS (x) >>\n",
		"after the stream": "%PDF-1.7\n<< /Length 1 >>\nstream\nx\nendstream\n<< /JS (x) >>\n",
	} {
		if err := ValidateProofBytes("doc.pdf", "application/pdf", []byte(body)); !errors.Is(err, ErrProofActive) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOrdinaryDocumentsAreAccepted(t *testing.T) {
	var compressed bytes.Buffer
	w := zlib.NewWriter(&compressed)
	_, _ = w.Write(bytes.Repeat([]byte("BT /F1 12 Tf (procuracao) Tj ET\n"), 100))
	_ = w.Close()
	for name, body := range map[string][]byte{
		"link, first page and compressed objects": document("/OpenAction [3 0 R /Fit] /A << /S /URI /URI (https://validar.example/js/movie?x=/sound) >> /Type /ObjStm", compressed.Bytes()),
		"names that only begin alike":             document("/JSON 1 /MovieTitle (x) /J 1 /JS1 7 0 R /SoundX 1 /Submit#46ormX 1 /FileAttachments 1 /FileAttach 1", nil),
		"short letters in compressed data":        document("", []byte("\x00\x9c/JS \xff/#4aS(\x01")),
		"broken escapes":                          document("/J#5 1 /J#zz 1 /J# 1 /# 1", nil),
		"unfinished stream":                       []byte("%PDF-1.7\n<< /Length 9 >>\nstream\n\x01/JS "),
	} {
		if err := ValidateProofBytes("doc.pdf", "application/pdf", body); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The largest documents made only of what the check looks for: a check that
// started again at each of them would take minutes and end the test run.
func TestTheLargestDocumentIsCheckedInOnePass(t *testing.T) {
	for _, unit := range []string{"/", "/J#5", "/JavaScrip", ">>stream\n", "stream\n", "endstream", "/#4a#4a"} {
		body := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(unit), (MaxProofBytes-9)/len(unit))...)
		if err := ValidateProofBytes("doc.pdf", "application/pdf", body); err != nil {
			t.Errorf("%q: %v", unit, err)
		}
	}
}
