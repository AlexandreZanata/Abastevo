package domain_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/ReportsExport.lean.

type leanListOmission struct{ Column, Reason string }

type leanListCase struct {
	Spec struct {
		Columns []struct {
			Name, Type, Unit string
		}
		Omitted  []leanListOmission
		Ordering []string
	}
	Rows [][]struct {
		Kind, Text string
		Number     int64
	}
}

type leanListFile struct {
	OK      bool
	Table   string
	Omitted []leanListOmission
	Count   int64
}

// leanList writes the case through the product writer and opens the package
// that it made: the table as it is and what the manifest says.
func leanList(t *testing.T, c leanListCase) leanListFile {
	t.Helper()
	none := leanListFile{Omitted: []leanListOmission{}}
	spec := listSpec()
	spec.Columns, spec.Omitted, spec.Ordering = nil, nil, c.Spec.Ordering
	for _, column := range c.Spec.Columns {
		spec.Columns = append(spec.Columns, domain.Column{Name: column.Name, Type: domain.ColumnType(column.Type), Unit: column.Unit})
	}
	for _, o := range c.Spec.Omitted {
		spec.Omitted = append(spec.Omitted, domain.Omission{Column: o.Column, Reason: o.Reason, Note: "Synthetic."})
	}
	sink, err := domain.NewSink(domain.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	writer, err := domain.NewListWriter(sink, spec, listBasis())
	if (err == nil) != (spec.Validate() == nil) {
		t.Errorf("%+v: the writer takes another spec", c)
	}
	if err != nil {
		return none
	}
	refused := false
	for _, row := range c.Rows {
		cells := make([]domain.Cell, 0, len(row))
		for _, cell := range row {
			switch cell.Kind {
			case "":
				cells = append(cells, domain.Empty())
			case "TEXT":
				cells = append(cells, domain.Text(cell.Text))
			case "INTEGER":
				cells = append(cells, domain.Integer(cell.Number))
			case "INSTANT":
				at, err := time.Parse(time.RFC3339, cell.Text)
				if err != nil {
					t.Fatal(err)
				}
				cells = append(cells, domain.Instant(at))
			default:
				t.Fatalf("unknown cell %q", cell.Kind)
			}
		}
		err := writer.Row(cells...)
		if refused && err == nil {
			t.Errorf("%+v: a row was taken after a refusal", c)
		}
		refused = refused || err != nil
	}
	if err := writer.Close(); (err != nil) != refused {
		t.Errorf("%+v: the file closed with %v", c, err)
	}
	if refused {
		return none
	}
	made, err := sink.Result()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(made.Bytes), int64(len(made.Bytes)))
	if err != nil || len(archive.File) != 2 {
		t.Fatalf("package: %v", err)
	}
	content := map[string][]byte{}
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		if content[entry.Name], err = io.ReadAll(reader); err != nil {
			t.Fatal(err)
		}
	}
	var manifest domain.ListManifest
	if err := json.Unmarshal(content[domain.ListManifestName], &manifest); err != nil {
		t.Fatal(err)
	}
	table, marked := strings.CutPrefix(string(content[spec.File]), domain.ByteOrderMark)
	if !marked || manifest.RowCount != made.Rows || manifest.Files[0].Rows != made.Rows {
		t.Errorf("%+v: the manifest counts %d rows of %d", c, manifest.RowCount, made.Rows)
	}
	out := leanListFile{OK: true, Table: table, Count: manifest.RowCount, Omitted: []leanListOmission{}}
	for _, o := range manifest.OmittedColumns {
		out.Omitted = append(out.Omitted, leanListOmission{o.Column, o.Reason})
	}
	return out
}

func TestLeanReportsListTable(t *testing.T) {
	leancontract.Replay(t, "reports/list-table", func(c leanListCase) leanListFile { return leanList(t, c) })
}

func TestLeanReportsListSpec(t *testing.T) {
	leancontract.Replay(t, "reports/list-spec", func(c leanListCase) leanListFile { return leanList(t, c) })
}

func TestLeanReportsRetention(t *testing.T) {
	leancontract.Replay(t, "reports/retention", func(milliseconds int64) bool {
		return domain.ValidRetention(time.Duration(milliseconds) * time.Millisecond)
	})
}
