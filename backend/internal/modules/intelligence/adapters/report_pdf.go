package adapters

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	qr "github.com/skip2/go-qrcode"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// The reference image is the visible PDF page. The text layer is selectable
// with Unicode ActualText and uses invisible PDF rendering mode 3. No viewer
// font substitution can change the issued pixels.
const (
	pageRows  = 10
	reportURL = "https://abastevo.com.br/empresas/verificar/#"
	regular   = 0
	bold      = 1
	mono      = 2
	ink       = 0x122132
	blue      = 0x1454bf
	muted     = 0x45576a
	paper     = 0xffffff
)

var reportFonts = sync.OnceValues(func() ([3]*opentype.Font, error) {
	var fonts [3]*opentype.Font
	for i, raw := range [][]byte{goregular.TTF, gobold.TTF, gomono.TTF} {
		ft, err := opentype.Parse(raw)
		if err != nil {
			return fonts, err
		}
		fonts[i] = ft
	}
	return fonts, nil
})

type sheet struct {
	*image.RGBA
	fonts      [3]*opentype.Font
	faces      map[[2]int]font.Face
	text       bytes.Buffer
	imageBytes bytes.Buffer
	compressor *zlib.Writer
	err        error
}

func dye(c int) *image.Uniform {
	return image.NewUniform(color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255})
}
func (p *sheet) box(x, y, w, h, c int) {
	draw.Draw(p.RGBA, image.Rect(x, y, x+w, y+h), dye(c), image.Point{}, draw.Src)
}
func (p *sheet) face(style, size int) font.Face {
	key := [2]int{style, size}
	if f := p.faces[key]; f != nil {
		return f
	}
	f, err := opentype.NewFace(p.fonts[style], &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		p.err = err
		return nil
	}
	p.faces[key] = f
	return f
}

// User-controlled text is never interpolated in PDF operators. Escape invisible
// controls and unsupported glyphs visibly instead of silently dropping them.
func safeLabel(face font.Face, s string) string {
	var b strings.Builder
	for _, ch := range norm.NFC.String(s) {
		if _, ok := face.GlyphAdvance(ch); !ok || !unicode.IsPrint(ch) {
			fmt.Fprintf(&b, "[U+%04X]", ch)
		} else {
			b.WriteRune(ch)
		}
	}
	return b.String()
}

func (p *sheet) label(x, y, w, size, style, c int, text string) {
	if p.err != nil || text == "" {
		return
	}
	f := p.face(style, size)
	if f == nil {
		return
	}
	text = safeLabel(f, text)
	for font.MeasureString(f, text).Ceil() > w && size > 13 {
		size--
		f = p.face(style, size)
		if f == nil {
			return
		}
	}
	b, _ := font.BoundString(f, text)
	if b.Max.X.Ceil() > w+2 || x+b.Min.X.Floor() < 0 || x+b.Max.X.Ceil() > domain.ReportWidth ||
		y+b.Min.Y.Floor() < 0 || y+b.Max.Y.Ceil() > domain.ReportHeight {
		p.err = domain.ErrTooLarge
		return
	}
	d := font.Drawer{Dst: p.RGBA, Src: dye(c), Face: f, Dot: fixed.P(x, y)}
	d.DrawString(text)
	fmt.Fprint(&p.text, "/Span << /ActualText <FEFF")
	for _, u := range utf16.Encode([]rune(text)) {
		fmt.Fprintf(&p.text, "%04X", u)
	}
	fmt.Fprintln(&p.text, "> >> BDC")
	encoded, err := charmap.Windows1252.NewEncoder().Bytes([]byte(text))
	if err != nil {
		encoded = []byte(strings.Repeat(" ", len([]rune(text))))
	}
	fmt.Fprintf(&p.text, "BT /F1 %.1f Tf 3 Tr %.1f %.1f Td <%s> Tj ET\nEMC\n", float64(size)/2, float64(x)/2, 842-float64(y)/2, hex.EncodeToString(encoded))
}
func (p *sheet) note(s string) {
	// Canonical source fields retain exact base units for audit and reconciliation.
	// A comment cannot end early or introduce an object or marker.
	fmt.Fprintf(&p.text, "%% %s\n", strings.Map(func(c rune) rune {
		if c < 32 || c > 126 || c == '%' || c == '/' {
			return ' '
		}
		return c
	}, s))
}
func (p *sheet) name(s string) {
	f := p.face(bold, 21)
	if f == nil {
		return
	}
	text := safeLabel(f, s)
	if font.MeasureString(f, text).Ceil() <= 1046 {
		p.label(72, 211, 1046, 24, bold, ink, text)
		return
	}
	f = p.face(bold, 16)
	if f == nil {
		return
	}
	var start int
	for i, r := range text {
		end := i + len(string(r))
		if font.MeasureString(f, text[start:end]).Ceil() > 1044 {
			p.label(72, 195, 1046, 16, bold, ink, text[:i])
			p.label(72, 217, 1046, 16, bold, ink, p.shorten(text[i:]))
			return
		}
	}
	p.label(72, 211, 1046, 16, bold, ink, text)
}

// shorten ends a name in an ellipsis when the smallest letters do not hold it.
// A character without a glyph takes the width of its whole code, so a valid
// name can be ten times longer on the page.
func (p *sheet) shorten(name string) string {
	f := p.face(bold, 13)
	if f == nil || font.MeasureString(f, name).Ceil() <= 1046 {
		return name
	}
	end := 0
	for i, r := range name {
		next := i + utf8.RuneLen(r)
		if font.MeasureString(f, name[:next]+"…").Ceil() > 1046 {
			break
		}
		end = next
	}
	return name[:end] + "…"
}
func (p *sheet) footer(r reportPDF, serial string, page int) error {
	p.box(72, 1380, 1046, 2, ink)
	url := reportURL + serial + "/" + strconv.Itoa(page)
	code, err := qr.New(url, qr.Medium)
	if err != nil {
		return err
	}
	mask := code.Bitmap()
	cell := 238 / len(mask)
	if cell < 3 {
		return domain.ErrTooLarge
	}
	for y, row := range mask {
		for x, on := range row {
			if on {
				p.box(57+x*cell, 1395+y*cell, cell, cell, 0x000000)
			}
		}
	}
	p.label(295, 1448, 829, 24, bold, ink, "Verificação de autenticidade")
	p.label(295, 1494, 829, 28, mono, blue, serial)
	p.label(295, 1535, 829, 20, regular, ink, "Leia o QR desta página e selecione o arquivo PDF original para conferir.")
	p.label(295, 1569, 829, 20, regular, muted, "O código identifica a emissão. A conferência integral exige o arquivo.")
	p.label(295, 1603, 829, 19, bold, ink, "abastevo.com.br/empresas/verificar/")
	p.label(72, 1651, 1050, 16, regular, muted, "Emissão "+r.exportID+"     /     Vínculo solicitante "+r.requester)
	p.note("ABASTEVO " + serial + " page " + strconv.Itoa(page))
	return p.err
}

func (p *sheet) paint(r reportPDF, serial string, page, pages int) error {
	p.box(0, 0, 1190, 1684, paper)
	fmt.Fprintln(&p.text, "q 595 0 0 842 0 0 cm /Im1 Do Q")
	p.box(72, 49, 9, 36, blue)
	p.label(99, 78, 240, 32, bold, ink, "ABASTEVO")
	p.label(307, 76, 440, 19, regular, muted, "EMPRESAS   /   RELATÓRIOS")
	p.label(934, 76, 184, 20, bold, ink, fmt.Sprintf("Página %02d de %02d", page, pages))
	p.label(72, 161, 1046, 54, bold, ink, r.title)
	p.name(r.orgName)
	p.label(72, 257, 1046, 20, regular, muted, "Referência "+r.asOf.In(r.location).Format("02/01/2006 às 15:04:05")+"   /   "+r.zone+"   /   Registros exibidos "+strconv.Itoa(len(r.rows)))
	p.box(72, 286, 1046, 112, 0xeff4fa)
	p.box(72, 286, 6, 112, blue)
	for i, card := range r.cards {
		x := 100 + i*348
		if i > 0 {
			p.box(x-26, 307, 2, 72, 0xd4dfec)
		}
		p.label(x, 328, 300, 20, regular, muted, card.label)
		p.label(x, 374, 300, 32, bold, ink, card.value)
	}
	if r.vehicleFilter != "" {
		p.label(72, 427, 1046, 21, bold, blue, r.basis)
		p.label(72, 454, 1046, 18, regular, muted, "Filtro por veículo   /   "+r.vehicleFilter)
	} else {
		p.label(72, 447, 1046, 21, bold, blue, r.basis)
	}
	p.box(72, 470, 1046, 58, ink)
	x := [4]int{90, 355, 637, 865}
	w := [4]int{250, 268, 215, 239}
	for i, v := range r.columns {
		p.label(x[i], 508, w[i], 19, bold, paper, v)
	}
	if len(r.rows) == 0 {
		p.label(90, 596, 999, 24, regular, muted, r.empty)
	}
	first := (page - 1) * pageRows
	for i, row := range r.rows[first:min(first+pageRows, len(r.rows))] {
		y := 528 + i*76
		if i%2 != 0 {
			p.box(72, y, 1046, 76, 0xf6f9fc)
		}
		p.box(72, y+75, 1046, 1, 0xd7e1eb)
		base := y + 32
		if row.detail == "" {
			base = y + 47
		}
		for j, v := range row.columns {
			fontID := regular
			if j == 3 || j == 0 {
				fontID = bold
			}
			p.label(x[j], base, w[j], 21, fontID, ink, v)
		}
		p.label(90, y+60, 1009, 16, regular, muted, row.detail)
		p.note(row.source)
	}
	if page == 1 {
		for _, v := range r.sourceNotes {
			p.note(v)
		}
	}
	// Give a short summary a compact chart on the same page as its source table.
	if r.kind == PeriodSummaryPDFKind && len(r.rows) >= 1 && len(r.rows) <= 5 && r.paid > 0 {
		y := 585 + len(r.rows)*76
		p.label(72, y, 1046, 24, bold, ink, "Participação nos custos aprovados")
		for i, row := range r.rows {
			y0 := y + 56 + i*55
			p.label(72, y0, 257, 20, regular, muted, row.columns[0])
			fraction := float64(row.amount) / float64(r.paid)
			if fraction < 0 || fraction > 1 {
				return domain.ErrInvalid
			}
			p.box(350, y0-16, 613, 17, 0xeff4fa)
			p.box(350, y0-16, int(fraction*613+0.5), 17, blue)
			p.label(991, y0, 125, 20, bold, ink, strings.Replace(fmt.Sprintf("%.1f%%", 100*fraction), ".", ",", 1))
		}
	}
	if r.index {
		p.label(72, 1325, 1046, 19, bold, ink, "Confira a série deste índice e o SHA-256 dos registros em cada volume.")
		p.label(72, 1357, 1046, 17, regular, muted, "Cada PDF tem seu próprio número de série e pode ser conferido separadamente.")
	} else if r.partDigest != "" {
		notice := "Valores aprovados dos abastecimentos internos e externos deste volume."
		if r.kind == TripLogbookPDFKind {
			notice = "Registro operacional. Não serve como controle de ponto ou jornada."
			p.note("Operational record, not a time or journey record.")
		}
		p.label(72, 1325, 1046, 19, bold, ink, notice)
		p.label(72, 1357, 1046, 17, regular, muted, "SHA-256 dos registros   /   "+r.partDigest)
	} else {
		switch r.kind {
		case TripLogbookPDFKind:
			p.label(72, 1325, 1046, 19, bold, ink, "Registro operacional. Não serve como controle de ponto ou jornada.")
			p.label(72, 1357, 1046, 17, regular, muted, "¹ Código abreviado do veículo. A linha de apoio traz os identificadores completos.")
			p.note("Operational record, not a time or journey record.")
		case FuelingStatementPDFKind:
			p.label(72, 1325, 1046, 19, bold, ink, "Valores e quantidades das revisões aprovadas. No tanque interno, o valor é o custo do combustível.")
			p.label(72, 1357, 1046, 17, regular, muted, "Cada lançamento informa a origem, o veículo e o registro. As quantidades respeitam a unidade do produto.")
		case PeriodSummaryPDFKind:
			p.label(72, 1325, 1046, 19, bold, ink, "O período se aplica aos custos. Os valores pendentes ficam fora do total aprovado.")
			p.label(72, 1357, 1046, 17, regular, muted, "Ordens de serviço e achados abertos refletem toda a empresa na geração do relatório.")
		}
	}
	return p.footer(r, serial, page)
}

func (p *sheet) compressed() ([]byte, error) {
	out := &p.imageBytes
	out.Reset()
	if p.compressor == nil {
		p.compressor = zlib.NewWriter(out)
	} else {
		p.compressor.Reset(out)
	}
	z := p.compressor
	var line [3 * domain.ReportWidth]byte
	for y := range domain.ReportHeight {
		row := p.Pix[y*p.Stride:]
		for x := range domain.ReportWidth {
			copy(line[x*3:x*3+3], row[x*4:x*4+3])
		}
		if _, err := z.Write(line[:]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func (r reportPDF) render(ctx context.Context) ([]byte, error) {
	out, _ := domain.NewSink(domain.DefaultLimits())
	if err := r.renderTo(ctx, out); err != nil {
		return nil, err
	}
	file, err := out.Take()
	return file.Bytes, err
}

func (r reportPDF) renderTo(ctx context.Context, out *domain.Sink) error {
	if out.Len() != 0 {
		return domain.ErrInvalid
	}
	if r.invalid || !domain.ValidID(r.exportID) {
		return domain.ErrInvalid
	}
	r = r.prepare()
	pages := max(1, (len(r.rows)+pageRows-1)/pageRows)
	if pages > domain.MaxReportPages {
		return domain.ErrTooLarge
	}
	fonts, err := reportFonts()
	if err != nil {
		return err
	}
	p := sheet{RGBA: image.NewRGBA(image.Rect(0, 0, domain.ReportWidth, domain.ReportHeight)), fonts: fonts, faces: map[[2]int]font.Face{}}
	defer func() {
		for _, f := range p.faces {
			_ = f.Close()
		}
	}()
	serial := domain.ReportSerial(r.exportID)

	fmt.Fprintf(out, "%s%s %d\n", domain.ReportPrefix, serial, pages)
	var offsets []int
	object := func(content string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(out, "%d 0 obj\n%s\nendobj\n", len(offsets), content)
	}
	layer := func(page int, kind, attributes string, data []byte) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(out, "%d 0 obj\n<< %s /Length %d >>\n%%ABASTEVO-%s %d %d\nstream\n", len(offsets), attributes, len(data), kind, page, len(data))
		out.Write(data)
		fmt.Fprint(out, "\nendstream\nendobj\n")
	}
	kids := make([]string, pages)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", 4+i*3)
	}
	object("<< /Type /Catalog /Lang (pt-BR) /Pages 2 0 R >>")
	object(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages))
	object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	for i := range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		p.text.Reset()
		if err := p.paint(r, serial, i+1, pages); err != nil {
			return err
		}
		data, err := p.compressed()
		if err != nil {
			return err
		}
		if i == 0 {
			// The first raster usually includes the densest page. Avoid repeated
			// growth and copies of the whole document for later pages.
			out.Reserve(int64(pages) * int64(len(data)+p.text.Len()+8192))
		}
		object(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> /XObject << /Im1 %d 0 R >> >> >>", 5+i*3, 6+i*3))
		layer(i+1, "TEXT", "", p.text.Bytes())
		layer(i+1, "IMAGE", "/Type /XObject /Subtype /Image /ColorSpace /DeviceRGB /BitsPerComponent 8 /Width 1190 /Height 1684 /Filter /FlateDecode", data)
		if out.Failed() {
			return domain.ErrTooLarge
		}
	}
	xref := out.Len()
	fmt.Fprintf(out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, v := range offsets {
		fmt.Fprintf(out, "%010d 00000 n \n", v)
	}
	fmt.Fprintf(out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	if out.Failed() {
		return domain.ErrTooLarge
	}
	return nil
}
