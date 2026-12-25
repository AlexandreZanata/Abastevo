package source

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The names are the ones ANP gave its files in the last twenty-four months.
func TestStationWorkbooksReadsEveryNameOfThePage(t *testing.T) {
	root := ANPFilesBase
	page := `<ul>
	<li><a class="external-link" href="` + root + `2026/revendas_lpc_2026_12_13-2026_12_19.xlsx">Preços por posto</a></li>
	<li><a href="` + root + `2026/resumo_semanal_lpc_2026_12_13-2026_12_19.xlsx">Preços médios</a></li>
	<li><a href='arquivos-lpc/2025/revendas_lpc-17112025-a-23112025.xlsx'>Preços por posto</a></li>
	<li><a href="arquivos-lpc/2025/revendas_lpc-4.xlsx">x</a> <a href="arquivos-lpc/2025/revendas_lpc-4.xlsx">y</a></li>
	<li><a href="arquivos-lpc/2025/revendas_lpc.xlsx">Preços por posto</a></li>
	<li><a href="arquivos-lpc/2024/Revendas_LPC_2024.12.22_2024.12.28.xlsx">Preços por posto</a></li>
	<li><a href="arquivos-lpc/2022/revendas-lpc-14-20082022.xlsx">Preços por posto</a></li>
	<li><a href="arquivos-lpc/2025/revendas_lpc_2025.zip">Outro</a></li>
	<li><a href="https://example.com/revendas_lpc_2026-06-07_2026-06-13.xlsx">Outro lugar</a></li>
	<li><a href="arquivos-lpc/../../revendas_lpc_2026-06-07_2026-06-13.xlsx">Outra pasta</a></li>
	<li><a href="arquivos-lpc/2025/revendas_lpc_x.xlsx?download=1">Com consulta</a></li>
	</ul>`
	got, err := StationWorkbooks(DefaultAllowlist(), ANPListingURL, []byte(page))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		root + "2026/revendas_lpc_2026_12_13-2026_12_19.xlsx",
		root + "2025/revendas_lpc-17112025-a-23112025.xlsx",
		root + "2025/revendas_lpc-4.xlsx",
		root + "2025/revendas_lpc.xlsx",
		root + "2024/Revendas_LPC_2024.12.22_2024.12.28.xlsx",
		root + "2022/revendas-lpc-14-20082022.xlsx",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func weeksOf(t *testing.T, page string) []WeekLinks {
	t.Helper()
	weeks, err := Weeks(DefaultAllowlist(), ANPListingURL, []byte(page))
	if err != nil {
		t.Fatal(err)
	}
	return weeks
}

func period(w WeekLinks) string {
	return w.Start.Format(time.DateOnly) + ".." + w.End.Format(time.DateOnly)
}

// The page that ANP published in June 2026 with every survey since August 2022.
func TestWeeksReadsTheWholePublishedPage(t *testing.T) {
	page, err := os.ReadFile("../../../../../../data/fixtures/anp-listing-full.html")
	if err != nil {
		t.Fatal(err)
	}
	byPeriod := map[string]WeekLinks{}
	without := []string{}
	for _, week := range weeksOf(t, string(page)) {
		if _, twice := byPeriod[period(week)]; twice {
			t.Errorf("%s returned twice", period(week))
		}
		byPeriod[period(week)] = week
		switch {
		case len(week.Stations) == 0:
			without = append(without, period(week))
		case len(week.Stations) > 1:
			t.Errorf("%s has %v", period(week), week.Stations)
		}
	}
	// ANP links only the summary of that week.
	if len(byPeriod) != 202 || !reflect.DeepEqual(without, []string{"2022-09-18..2022-09-24"}) {
		t.Fatalf("%d weeks, without a station file: %v", len(byPeriod), without)
	}
	for week, file := range map[string]string{
		"2026-06-07..2026-06-13": "2026/revendas_lpc_2026-06-07_2026-06-13.xlsx",
		// The three turns of the year.
		"2025-12-28..2026-01-03": "2026/revendas_lpc_2025-12-28_2026-01-03.xlsx",
		"2024-12-29..2025-01-04": "2025/revendas_lpc_2024-12-29_2025-01-04.xlsx",
		"2023-12-31..2024-01-06": "2023/Revendas_LPC_2023.12.31_2024.01.06.xlsx",
		// ANP typed Monday to Sunday above these two.
		"2025-11-24..2025-11-30": "2025/revendas_lpc-4.xlsx",
		"2025-11-17..2025-11-23": "2025/revendas_lpc-17112025-a-23112025.xlsx",
		// The oldest headers name the year once.
		"2022-07-31..2022-08-06": "2022/revendas-lpc-3107-06082022.xlsx",
	} {
		if got := byPeriod[week].Stations; !reflect.DeepEqual(got, []string{ANPFilesBase + file}) {
			t.Errorf("%s = %v, want %s", week, got, file)
		}
	}
}

func TestWeeksReadsEveryKnownHeader(t *testing.T) {
	for header, want := range map[string]string{
		`<p><strong>27/12/2026 a 02/01/2027</strong></p>`:                   "2026-12-27..2027-01-02",
		`<h3>Semana de 27/12 a 02/01/2027</h3>`:                             "2026-12-27..2027-01-02",
		`<p><b>27/12</b>/2026&nbsp;&agrave;&nbsp;<span>2/1/2027</span></p>`: "2026-12-27..2027-01-02",
		`<div>27/12/2026 – 02/01/2027:</div>`:                               "2026-12-27..2027-01-02",
		`<p>21/12/2026 a 27/12/2026</p>`:                                    "2026-12-21..2026-12-27",
	} {
		weeks := weeksOf(t, header+`<ul><li><a href="arquivos-lpc/2027/x.xlsx">Preços por posto revendedor</a></li></ul>`)
		if len(weeks) != 1 || period(weeks[0]) != want || !reflect.DeepEqual(weeks[0].Stations, []string{ANPFilesBase + "2027/x.xlsx"}) {
			t.Errorf("%s = %+v, want %s", header, weeks, want)
		}
	}
	for _, text := range []string{
		`<p>A coleta de 27/12/2026 a 02/01/2027 foi publicada com atraso por causa do feriado.</p>`,
		`<!-- <p>27/12/2026 a 02/01/2027</p> -->`,
		`<script>var t = "<p>27/12/2026 a 02/01/2027</p>";</script>`,
		`<p>31/02/2026 a 06/03/2026</p>`,
		`<p>27/12/2026</p>`,
	} {
		if weeks := weeksOf(t, text+`<a href="arquivos-lpc/2027/x.xlsx">Preços por posto revendedor</a>`); len(weeks) != 0 {
			t.Errorf("%s = %+v, want no week", text, weeks)
		}
	}
}

// A header whose dates cannot be read ends the week before it.
func TestWeeksGivesNoLinkToTheWrongWeek(t *testing.T) {
	weeks := weeksOf(t, `<p>27/12/2026 a 02/01/2027</p><a href="arquivos-lpc/2027/a.xlsx">Postos</a>
		<p>31/12/2026 a 32/12/2026</p><a href="arquivos-lpc/2026/b.xlsx">Postos</a>`)
	if len(weeks) != 1 || !reflect.DeepEqual(weeks[0].Stations, []string{ANPFilesBase + "2027/a.xlsx"}) {
		t.Errorf("%+v", weeks)
	}
}

func TestWeeksSortsTheFilesOfAWeek(t *testing.T) {
	link := func(href, label string) string { return fmt.Sprintf(`<li><a href="%s">%s</a></li>`, href, label) }
	weeks := weeksOf(t, `<p><strong>20/12/2026 a 26/12/2026</strong></p><ul>`+strings.Join([]string{
		link("arquivos-lpc/2026/resumo_semanal_lpc_2026_12_20-2026_12_26.xlsx", "Resumo"),
		link("arquivos-lpc/2026/medias_semana_52.xlsx", "Preços <b>médios</b> semanais"),
		link("arquivos-lpc/2026/medias_s52.xlsx", "Pre&ccedil;os m&eacute;dios semanais"),
		link("arquivos-lpc/2026/nota.pdf", "Nota sobre os preços por posto"),
		link("#topo", "Voltar"),
		link("arquivos-lpc/2026/metodologia.xlsx", "Metodologia da pesquisa"),
		link("arquivos-lpc/2026/precos_postos_semana_52.xlsx", "Preços por posto"),
		link(ANPFilesBase+"2026/precos_postos_semana_52.xlsx", "Preços por posto (de novo)"),
		link("https://dados.example/lpc/postos.xlsx", "Preços por posto"),
		link("../arquivos-precos/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx", "Preços por posto"),
		link("arquivos-lpc/2026/postos.csv", "Preços por posto"),
	}, "")+`</ul>`)
	if len(weeks) != 1 {
		t.Fatalf("%+v", weeks)
	}
	if want := []string{ANPFilesBase + "2026/precos_postos_semana_52.xlsx"}; !reflect.DeepEqual(weeks[0].Stations, want) {
		t.Errorf("stations = %v, want %v", weeks[0].Stations, want)
	}
	if want := []string{
		"https://dados.example/lpc/postos.xlsx",
		"https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/arquivos-precos/arquivos-lpc/2026/revendas_lpc_2026_12_20-2026_12_26.xlsx",
		ANPFilesBase + "2026/postos.csv",
	}; !reflect.DeepEqual(weeks[0].Refused, want) {
		t.Errorf("refused = %v, want %v", weeks[0].Refused, want)
	}
}

// The name of a file may say nothing: its content decides later.
func TestWeeksTakesAFileThatSaysNothingWhenItIsAlone(t *testing.T) {
	weeks := weeksOf(t, `<p>20/12/2026 a 26/12/2026</p><a href="arquivos-lpc/2026/semana_52.xlsx">Baixar</a>`)
	if len(weeks) != 1 || !reflect.DeepEqual(weeks[0].Stations, []string{ANPFilesBase + "2026/semana_52.xlsx"}) {
		t.Errorf("%+v", weeks)
	}
}

// A week can be split over two lists.
func TestWeeksJoinsRepeatedHeaders(t *testing.T) {
	weeks := weeksOf(t, `<p>20/12/2026 a 26/12/2026</p><a href="arquivos-lpc/2026/a.xlsx">Postos</a>
		<p>13/12/2026 a 19/12/2026</p><a href="arquivos-lpc/2026/b.xlsx">Postos</a>
		<p>20/12/2026 a 26/12/2026</p><a href="arquivos-lpc/2026/c.xlsx">Postos</a>`)
	if len(weeks) != 2 || len(weeks[0].Stations) != 2 || len(weeks[1].Stations) != 1 {
		t.Errorf("%+v", weeks)
	}
}

// What a browser hides is hidden here too, also when it has no end.
func TestWeeksSkipsWhatTheBrowserHides(t *testing.T) {
	const week = `<p>20/12/2026 a 26/12/2026</p><a href="arquivos-lpc/2026/a.xlsx">Postos</a>`
	const old = `<p>13/12/2026 a 19/12/2026</p><a href="arquivos-lpc/2026/b.xlsx">Postos</a>`
	for page, want := range map[string]int{
		week + `<!-- it's "old" > -->` + old:               2,
		week + `<!-->` + old:                               2,
		week + `<!-- ` + old + ` --!>`:                     1,
		week + `<!-- ` + old:                               1,
		week + `<script>if (a < b) { x = "</p>" }` + old:   1,
		week + `<STYLE type="a>b">` + old + `</style >`:    1,
		week + `<script src="a.js"></script>` + old:        2,
		week + `<p title="<!-- <script>">nota</p>` + old:   2,
		week + `<p>13/12/2026 <!-- x --> a 19/12/2026`:     1,
		strings.Replace(week, "<p>", `<p class='a"b'>`, 1): 1,
	} {
		if weeks := weeksOf(t, page); len(weeks) != want {
			t.Errorf("%s = %+v, want %d weeks", page, weeks, want)
		}
	}
}

// Every other job of the worker waits while one page is read.
func TestWeeksReadsAHostilePageInBoundedTime(t *testing.T) {
	const size = 256 << 10
	var periods, links strings.Builder
	links.WriteString("<p>20/12/2026 a 26/12/2026")
	for day := time.Date(1000, 1, 1, 0, 0, 0, 0, time.UTC); periods.Len() < size; day = day.AddDate(0, 0, 1) {
		fmt.Fprintf(&periods, "<p>%s a %s", day.Format("02/01/2006"), day.Format("02/01/2006"))
		fmt.Fprintf(&links, `<a href="arquivos-lpc/%d.xlsx">Postos</a>`, day.Unix())
	}
	for name, page := range map[string]string{
		"comments without end": strings.Repeat("<!-- >", size/6),
		"scripts without end":  strings.Repeat("<script>", size/8),
		"styles without end":   strings.Repeat("<style>", size/7),
		"quotes without end":   strings.Repeat(`<a "><b>`, size/8),
		"tags without end":     strings.Repeat("<a ", size/3),
		"periods":              periods.String(),
		"links of one week":    links.String(),
	} {
		done := make(chan []WeekLinks, 1)
		go func() {
			weeks, _ := Weeks(DefaultAllowlist(), ANPListingURL, []byte(page))
			done <- weeks
		}()
		select {
		case weeks := <-done:
			if len(weeks) > 0 && len(weeks[0].Stations) > maxWeekLinks {
				t.Errorf("%s: kept %d links of one week", name, len(weeks[0].Stations))
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s: still reading after 20 seconds", name)
		}
	}
}
