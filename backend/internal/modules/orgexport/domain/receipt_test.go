package domain_test

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

func TestReportRejectsMalformedOrUnboundedPageLayers(t *testing.T) {
	id := "1a212731-18af-41fc-8b85-bcc0f7605001"
	serial := domain.ReportSerial(id)
	if !domain.ValidSerial(serial) || serial == domain.ReportSerial("1a212731-18af-41fc-8b85-bcc0f7605002") {
		t.Fatal("non-distinct serial")
	}
	compress := func(size int) []byte {
		var b bytes.Buffer
		z := zlib.NewWriter(&b)
		if _, err := z.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	wrap := func(data []byte) []byte {
		return fmt.Appendf(nil, "%s%s 1\n/Type /Page \n%%ABASTEVO-TEXT 1 %d\nstream\n%s\nendstream\n%%ABASTEVO-IMAGE 1 %d\nstream\n%s\nendstream\n%%%%EOF\n", domain.ReportPrefix, serial, len(serial), serial, len(data), data)
	}
	reject := func(raw []byte) {
		t.Helper()
		if _, err := domain.InspectReport(id, raw); !errors.Is(err, domain.ErrIntegrity) {
			t.Fatal("invalid reference accepted", err)
		}
	}
	image := compress(domain.ReportPixels)
	reject(nil)
	reject(wrap(compress(domain.ReportPixels - 1)))
	reject(wrap(compress(domain.ReportPixels + 1)))
	reject(wrap(append(bytes.Clone(image), 0)))
	reject(wrap(image[:len(image)-1]))
	reject(wrap([]byte("not zlib")))
	raw := wrap(image)
	for _, pair := range [][2]string{
		{serial + " 1", serial + " 33"}, {serial + " 1", serial + " 0"},
		{"TEXT 1 32", "TEXT 1 0"}, {"TEXT 1 32", "TEXT 1 032"}, {"TEXT 1 32", "TEXT 1 320000000"},
		{"IMAGE 1 ", "IMAGE 2 "}, {"IMAGE 1 ", "IMAGE 1 -"}, {"endstream", "invalid"}, {"%%EOF", "%%INVALID"},
	} {
		reject(bytes.Replace(raw, []byte(pair[0]), []byte(pair[1]), 1))
	}
}

func TestReportProofRequiresAnExactObjectAndBothPageDigests(t *testing.T) {
	id := "1a212731-18af-41fc-8b85-bcc0f7605001"
	proof := domain.ReportProof{Serial: domain.ReportSerial(id), File: domain.SerialHash("synthetic")}
	if proof.ValidFor(id) {
		t.Fatal("no pages")
	}
	page := domain.PageProof{Text: domain.SerialHash("text"), Image: domain.SerialHash("image")}
	proof.Pages = []domain.PageProof{page}
	if !proof.ValidFor(id) || proof.ValidFor("1a212731-18af-41fc-8b85-bcc0f7605002") {
		t.Fatal("wrong identity")
	}
	proof.Pages[0].Text = ""
	if proof.ValidFor(id) {
		t.Fatal("missing text")
	}
	proof.Pages[0] = page
	proof.Pages[0].Image = ""
	if proof.ValidFor(id) {
		t.Fatal("missing image")
	}
	proof.Pages[0] = page
	proof.File = ""
	if proof.ValidFor(id) {
		t.Fatal("missing file")
	}
}
