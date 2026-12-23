package source

import (
	"reflect"
	"testing"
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
