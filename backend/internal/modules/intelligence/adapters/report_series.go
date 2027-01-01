package adapters

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"time"

	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

const (
	volumeRows  = reportRows
	volumeLimit = 200
)

type reportSeries struct {
	start, end, asset string
	indexID, expected string
	volume            int
}

func parseSeries(params map[string]any) (reportSeries, error) {
	var s reportSeries
	if len(params) == 0 {
		return s, nil
	}
	if id, ok := params["index_id"].(string); ok {
		n, number := params["volume"].(float64)
		if len(params) != 2 || !domain.ValidID(id) || !number || n < 1 || n > volumeLimit || n != float64(int(n)) {
			return s, domain.ErrInvalid
		}
		s.indexID, s.volume = id, int(n)
		return s, nil
	}
	s.start, _ = params["period_start"].(string)
	s.end, _ = params["period_end"].(string)
	if len(params) != 2 {
		s.asset, _ = params["asset_id"].(string)
		if len(params) != 3 || !domain.ValidID(s.asset) {
			return s, domain.ErrInvalid
		}
	}
	for _, d := range []string{s.start, s.end} {
		at, err := time.Parse(time.DateOnly, d)
		if err != nil || at.Year() < 1 || s.start > s.end {
			return s, domain.ErrInvalid
		}
	}
	return s, nil
}
func (s reportSeries) limit() int32 {
	if s.start == "" {
		return reportRows + 1
	}
	return volumeLimit*volumeRows + 1
}

// approvedBasis is the review basis of every period report (BR-RPT-007).
const approvedBasis = "   /   Somente aprovados"

func volumeFingerprint(rows []reportEntry) string {
	h := sha256.New()
	for _, v := range rows {
		fmt.Fprintln(h, v.source)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// A one-row-per-volume index commits to the full ordered contents. Rebuild it
// at the original cutoff and compare the published PDF before issuing a part.
// Late reviews, changed source rows or presentation changes must fail closed.
func (s reportSeries) document(ctx context.Context, r reportPDF) (reportPDF, error) {
	if s.start == "" {
		return r, nil
	}
	if len(r.rows) > volumeRows*volumeLimit {
		return reportPDF{}, domain.ErrTooLarge
	}
	if r.pendingDay {
		return reportPDF{}, exportapp.ErrUnavailable
	}
	if r.invalid {
		return reportPDF{}, domain.ErrInvalid
	}
	parts := (len(r.rows) + volumeRows - 1) / volumeRows
	index := r
	if s.volume > 0 {
		index.exportID = s.indexID
	}
	index.index = true
	index.rows = nil
	index.title = "Índice • " + r.title
	index.empty = "Nenhum registro no período e filtro selecionados."
	period := displayDay(s.start) + " a " + displayDay(s.end)
	index.basis = period
	if s.asset != "" {
		index.basis += "   /   Veículo " + s.asset
	}
	stated := index.basis
	index.basis += approvedBasis
	index.cards = [3]reportMetric{{"Registros", strconv.Itoa(len(r.rows))}, {"Volumes", strconv.Itoa(parts)}, {"Por volume", "Até 200"}}
	index.columns = [4]string{"Volume", "Linhas", "Registros", "Veículos"}
	if r.kind == FuelingStatementPDFKind {
		index.cards[2] = reportMetric{"Total dos registros", amountBRL(r.paid)}
		index.columns[3] = "Valor total"
	}
	var volume reportPDF
	for n := 1; n <= parts; n++ {
		first, last := (n-1)*volumeRows, min(n*volumeRows, len(r.rows))
		rows := r.rows[first:last]
		owners := map[string]bool{}
		var total int64
		internal := 0
		for _, row := range rows {
			owners[row.asset] = true
			total += row.amount
			if row.internal {
				internal++
			}
		}
		value := strconv.Itoa(len(owners))
		if r.kind == FuelingStatementPDFKind {
			value = amountBRL(total)
		}
		digest := volumeFingerprint(rows)
		index.rows = append(index.rows, reportEntry{
			columns: [4]string{fmt.Sprintf("%d de %d", n, parts), fmt.Sprintf("%d a %d", first+1, last), strconv.Itoa(len(rows)), value},
			detail:  "SHA-256   /   " + digest,
			source:  fmt.Sprintf("volume=%d first=%d last=%d sha256=%s", n, first+1, last, digest),
		})
		if n == s.volume {
			volume = r
			volume.paid, volume.internal = total, internal
			volume.rows = rows
			volume.basis = fmt.Sprintf("Volume %d de %d   /   %s%s   /   Índice %s", n, parts, period, approvedBasis, domain.ReportSerial(s.indexID))
			volume.vehicleFilter = s.asset
			if volume.kind == TripLogbookPDFKind {
				// The part digest occupies the logbook's usual footnote.
				volume.columns[2] = "Veículo (ID curto)"
			}
			volume.partDigest = digest
		}
	}
	if s.volume == 0 {
		return index, nil
	}
	if s.volume > parts {
		return reportPDF{}, domain.ErrInvalid
	}
	raw, err := index.render(ctx)
	if err != nil {
		return reportPDF{}, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != s.expected {
		// An index published before it stated the review basis stays valid.
		index.basis = stated
		if raw, err = index.render(ctx); err != nil {
			return reportPDF{}, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != s.expected {
			return reportPDF{}, domain.ErrIntegrity
		}
	}
	return volume, nil
}
