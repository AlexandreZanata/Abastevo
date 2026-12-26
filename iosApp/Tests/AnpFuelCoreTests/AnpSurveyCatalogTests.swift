import XCTest
@testable import AnpFuelCore

final class AnpSurveyCatalogTests: XCTestCase {
    private func repoFile(_ relative: String) -> URL {
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent(relative)
    }

    func testPatternsCompile() {
        XCTAssertTrue(AnpPriceTableUrl.patternsCompile)
        XCTAssertTrue(AnpListingParser.patternsCompile)
    }

    func testApprovedOriginsAreHttpsGovBrAnpHierarchyOnly() {
        let base = "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/"
        XCTAssertTrue(AnpEndpoints.isApprovedUrl(AnpEndpoints.listingPageUrl))
        XCTAssertTrue(AnpEndpoints.isApprovedUrl(base + "arquivos-lpc/2026/resumo_semanal_lpc_2026-11-09_2026-11-15.xlsx"))
        XCTAssertFalse(AnpEndpoints.isApprovedUrl("http://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/x.xlsx"))
        XCTAssertFalse(AnpEndpoints.isApprovedUrl("https://evil.example/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/x.xlsx"))
        XCTAssertFalse(AnpEndpoints.isApprovedUrl("https://user:pass@www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/x.xlsx"))
        XCTAssertFalse(AnpEndpoints.isApprovedUrl("https://www.gov.br/outro/arquivos-lpc/2026/x.xlsx"))
        XCTAssertFalse(AnpEndpoints.isApprovedUrl(base + "../../../../../outro/x.xlsx"))
        XCTAssertFalse(AnpEndpoints.isApprovedUrl("https://www.gov.br:8443/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/x.xlsx"))
    }

    func testPriceTableFileNamesCoverCanonicalAndLegacyVariants() throws {
        let root = "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/2026/"
        let canonical = try XCTUnwrap(AnpPriceTableUrl.parse(root + "resumo_semanal_lpc_2026-11-09_2026-11-15.xlsx"))
        XCTAssertEqual(canonical.kind, .weeklySummary)
        XCTAssertEqual(canonical.week.id, "2026-11-09_2026-11-15")
        let revision = try XCTUnwrap(AnpPriceTableUrl.parse(root + "revendas_lpc_2026-11-09_2026-11-15-2.xlsx"))
        XCTAssertEqual(revision.kind, .stationDetail)
        let dotted = try XCTUnwrap(AnpPriceTableUrl.parse(root + "revendas_lpc_2026.11.09_2026.11.15.xlsx"))
        XCTAssertEqual(dotted.week.startIso, "2026-11-09")
        let compact = try XCTUnwrap(AnpPriceTableUrl.parse(root + "resumo_semanal_lpc_09112026-a-15112026.xlsx"))
        XCTAssertEqual(compact.week.endIso, "2026-11-15")
        XCTAssertNil(AnpPriceTableUrl.parse(root + "resumo_semanal_lpc_2026-11-01_2026-11-15.xlsx"), "more than seven days")
        XCTAssertTrue(AnpPriceTableUrl.isPriceTableUrl(root + "planilha-sem-padrao.xlsx"))
        XCTAssertFalse(AnpPriceTableUrl.isPriceTableUrl(root + "planilha.pdf"))
        XCTAssertEqual(AnpPriceTableUrl.inferKind(linkText: "Preços médios semanais: Brasil, regiões"), .weeklySummary)
        XCTAssertEqual(AnpPriceTableUrl.inferKind(linkText: "Preços por posto revendedor"), .stationDetail)
        XCTAssertEqual(AnpPriceTableUrl.safeFileName(root + "revendas.xlsx?download=1"), "revendas.xlsx")
        XCTAssertNil(AnpPriceTableUrl.safeFileName(root))
    }

    /// The same words as Android `FormatStyle.MEDIUM` and `SurveyWeekFormatter.formatRange`.
    func testDatesAreWrittenInTheMediumFormatOfTheLanguage() {
        let pt = Locale(identifier: "pt_BR"), en = Locale(identifier: "en_US")
        XCTAssertEqual(AnpCalendar.mediumDay("2026-11-08", locale: pt), "8 de nov. de 2026")
        XCTAssertEqual(AnpCalendar.mediumDay("2026-11-08", locale: en), "Nov 8, 2026")
        XCTAssertEqual(AnpCalendar.mediumDay("2026-11-08", locale: Locale(identifier: "de_DE")), "08.11.2026")
        XCTAssertNil(AnpCalendar.mediumDay("2026-02-31", locale: pt))
        func range(_ start: String, _ end: String, _ locale: Locale) -> String? {
            AnpCalendar.mediumRange(startIso: start, endIso: end, locale: locale)
        }
        XCTAssertEqual(range("2026-11-08", "2026-11-14", pt), "8 de nov. de 2026 a 14 de nov. de 2026")
        XCTAssertEqual(range("2026-12-27", "2027-01-02", en), "Dec 27, 2026 – Jan 2, 2027")
        XCTAssertEqual(range("2026-11-08", "2026-11-08", pt), "8 de nov. de 2026")
        XCTAssertNil(range("2026-11-14", "2026-11-08", pt))
        XCTAssertNil(range("2026-11-08", "", pt))
    }

    /// Android `retrySync`: the week that failed again, and in the same way, never the newest one instead.
    func testARetryRepeatsTheWeekThatWasAskedFor() throws {
        func entry(_ start: String, _ end: String, _ url: String = "") throws -> AnpSurveyCatalogEntry {
            AnpSurveyCatalogEntry(week: try XCTUnwrap(AnpSurveyWeekRef(startIso: start, endIso: end)), summaryUrl: url, stationUrl: "")
        }
        let newest = try entry("2026-06-07", "2026-06-13"), older = try entry("2026-05-31", "2026-06-06")
        let list = [newest, older]
        var asked = SurveyWeekRequest()
        XCTAssertEqual(asked.retry(in: list), .checkLatest, "Nothing was asked for in this list")

        asked.ask(older, downloadOnly: true)
        asked.finished(failed: true)
        XCTAssertEqual(asked.retry(in: list), .download(older))
        asked.ask(older, downloadOnly: false)
        XCTAssertEqual(asked.retry(in: list), .select(older))

        // The list may have been read again meanwhile: its own entry is the one to download.
        let moved = try entry("2026-05-31", "2026-06-06", "corrected")
        XCTAssertEqual(asked.retry(in: [newest, moved]), .select(moved))
        XCTAssertEqual(asked.retry(in: [newest]), .checkLatest)

        asked.finished(failed: false)
        XCTAssertEqual(asked.retry(in: list), .checkLatest)
        asked.ask(older, downloadOnly: true)
        asked.ask(nil, downloadOnly: false)
        XCTAssertEqual(asked.retry(in: list), .checkLatest, "A kept week that ANP no longer lists cannot be downloaded")
    }

    func testListingGroupsWeekBlocksNewestFirstAlsoWithOneFile() throws {
        let html = """
        <html><body><h3>Levantamento</h3>
        <p><strong>02/11/2026 a 08/11/2026</strong></p>
        <ul>
          <li><a href="arquivos-lpc/2026/resumo_semanal_lpc_2026-11-02_2026-11-08.xlsx">Preços m&eacute;dios semanais</a> (Atualizado em 10/11/2026)</li>
          <li><a href='arquivos-lpc/2026/revendas_lpc_2026-11-02_2026-11-08.xlsx'>Preços por posto revendedor</a></li>
        </ul>
        <p>09/11/2026 a 15/11/2026</p>
        <ul>
          <li><a href="https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/2026/resumo_semanal_lpc_2026-11-09_2026-11-15.xlsx">Médios semanais</a> (Atualizado em 17/11/2026)</li>
          <li><a href="arquivos-lpc/2026/revendas_lpc_2026-11-09_2026-11-15.xlsx">Posto revendedor</a> (Atualizado em 18/11/2026)</li>
        </ul>
        <p>NOTA: Coleta parcial em um estado.</p>
        <p>16/11/2026 a 22/11/2026</p>
        <ul><li><a href="arquivos-lpc/2026/resumo_semanal_lpc_2026-11-16_2026-11-22.xlsx">Médios semanais</a></li></ul>
        </body></html>
        """
        let catalog = AnpListingParser.parseCatalog(html: html)
        XCTAssertEqual(catalog.map(\.week.id), ["2026-11-16_2026-11-22", "2026-11-09_2026-11-15", "2026-11-02_2026-11-08"])
        XCTAssertNotNil(catalog.first?.summaryUrl)
        XCTAssertNil(catalog.first?.stationUrl, "ANP may publish the stations later")
        let newest = try XCTUnwrap(catalog.dropFirst().first)
        XCTAssertEqual(newest.publishedOnIso, "2026-11-18")
        XCTAssertEqual(newest.operationalNote, "Coleta parcial em um estado.")
        XCTAssertTrue(try XCTUnwrap(newest.stationUrl).hasPrefix("https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/2026/revendas"))
        XCTAssertTrue(AnpEndpoints.isApprovedUrl(try XCTUnwrap(newest.summaryUrl)))
        XCTAssertEqual(catalog.last?.publishedOnIso, "2026-11-10")
        XCTAssertNil(catalog.last?.operationalNote)
        XCTAssertTrue(AnpListingParser.parseCatalog(html: "<html><body>sem semanas</body></html>").isEmpty)
    }

    func testBrazilianDatesAndExcelSerialsAreStrict() throws {
        XCTAssertEqual(AnpCalendar.parseBrazilianDay("7/6/2026"), "2026-06-07")
        XCTAssertNil(AnpCalendar.parseBrazilianDay("31/02/2026"))
        XCTAssertNil(AnpCalendar.parseBrazilianDay("07/06/26"))
        XCTAssertNil(AnpSurveyWeekRef(startIso: "2026-11-15", endIso: "2026-11-09"))
        XCTAssertEqual(AnpSurveyWeekRef(id: "2026-11-09_2026-11-15")?.endYear, 2026)
        XCTAssertEqual(AnpCalendar.daysBetween("2026-11-15", "2026-11-23"), 8)

        let fixtures = try JSONSerialization.jsonObject(with: Data(contentsOf: repoFile("contracts/testdata/anp/anp-016.json"))) as? [String: Any]
        let input = try XCTUnwrap(fixtures?["input"] as? [String: Any])
        let expected = try XCTUnwrap(fixtures?["expected_legacy"] as? [String: Any])
        let serial = try XCTUnwrap(input["excel_serial"] as? Int)
        XCTAssertEqual(AnpCalendar.excelSerialToIso(String(serial)), expected["iso_date"] as? String)
        XCTAssertEqual(AnpCalendar.excelSerialToIso("45351"), "2024-02-29")
        XCTAssertEqual(AnpCalendar.excelSerialToIso("46335.75"), "2026-11-09")
        XCTAssertNil(AnpCalendar.excelSerialToIso("abc"))
    }

    /// Replays the shared ANP label and price fixtures (`contracts/testdata/anp`).
    func testAnpLabelAndPriceFixturesReplay() throws {
        for index in 1...15 {
            let id = String(format: "anp-%03ld", index)
            let data = try Data(contentsOf: repoFile("contracts/testdata/anp/\(id).json"))
            let fixture = try XCTUnwrap(try JSONSerialization.jsonObject(with: data) as? [String: Any], id)
            let input = try XCTUnwrap(fixture["input"] as? [String: Any], id)
            let label = try XCTUnwrap(input["label"] as? String, id)
            let priceText = try XCTUnwrap(input["price_text"] as? String, id)
            if let expected = fixture["expected_legacy"] as? [String: Any] {
                let product = AnpTextNormalizer.fuelProduct(anpLabel: label)
                XCTAssertEqual(product?.rawValue, expected["product"] as? String, id)
                XCTAssertEqual(product?.unitWire, expected["unit"] as? String, id)
                XCTAssertEqual(try PortableMoney.parse(priceText), (expected["amount_milli_brl"] as? NSNumber)?.int64Value, id)
            } else {
                let refused = AnpTextNormalizer.fuelProduct(anpLabel: label) == nil || PortableMoney.code(of: priceText) != "ok"
                XCTAssertTrue(refused, "\(id) must stay quarantined")
            }
        }
    }

    func testCentavoRoundingMatchesAndroidPriceAmount() {
        XCTAssertEqual(AnpPriceRounding.milli(fromCell: "6.385"), 6_390)
        XCTAssertEqual(AnpPriceRounding.milli(fromCell: "6.3849999999999998"), 6_390)
        XCTAssertEqual(AnpPriceRounding.milli(fromCell: "6.3849"), 6_380)
        XCTAssertEqual(AnpPriceRounding.milli(fromCell: "6.39"), 6_390)
        XCTAssertEqual(AnpPriceRounding.milli(fromCell: "109.9"), 109_900)
        XCTAssertEqual(AnpPriceRounding.milli(fromCell: "5,999"), 6_000)
        XCTAssertNil(AnpPriceRounding.milli(fromCell: "0"))
        XCTAssertNil(AnpPriceRounding.milli(fromCell: "-1.0"))
        XCTAssertNil(AnpPriceRounding.milli(fromCell: ""))
        XCTAssertNil(AnpPriceRounding.milli(fromCell: "abc"))
        XCTAssertEqual(AnpPriceRounding.formatBrl(milli: 6_390), "R$ 6,39")
        XCTAssertEqual(AnpPriceRounding.formatBrl(milli: 1_109_900), "R$ 1.109,90")
    }

    /// The CNPJs of Android's `AnpCnpjMapperTest`, all synthetic.
    func testACnpjKeepsItsLettersAndGetsBackTheZerosThatExcelDrops() {
        for raw in ["4218406000104", "04218406000104", "04.218.406/0001-04", "4.218406000104E12", " 4218406000104 "] {
            XCTAssertEqual(AnpTextNormalizer.cnpj(raw), "04218406000104", raw)
        }
        for raw in ["12ABC34501DE35", "12.abc.345/01de-35"] {
            XCTAssertEqual(AnpTextNormalizer.cnpj(raw), "12ABC34501DE35", raw)
        }
        for raw in ["4218406000105", "12ABC34501DE36", "994218406000104", "CENTRO", "0", ""] {
            XCTAssertNil(AnpTextNormalizer.cnpj(raw), "the check digits of \(raw) prove nothing")
        }
    }

    func testMunicipalityAndStateNormalizersMatchTheCatalog() throws {
        XCTAssertEqual(AnpTextNormalizer.municipality("  São João  d'Aliança "), "SAO JOAO DALIANCA")
        XCTAssertEqual(AnpTextNormalizer.municipality("Embu-Guaçu"), "EMBU GUACU")
        XCTAssertEqual(AnpTextNormalizer.state(anpLabel: "SÃO PAULO"), .SP)
        XCTAssertEqual(AnpTextNormalizer.state(anpLabel: "mt"), .MT)
        XCTAssertNil(AnpTextNormalizer.state(anpLabel: "Atlântida"))

        let catalogData = try Data(contentsOf: repoFile("data/src/main/assets/ibge_municipalities.json"))
        let rows = try XCTUnwrap(try JSONSerialization.jsonObject(with: catalogData) as? [[String: String]])
        for row in rows.prefix(800) {
            XCTAssertEqual(AnpTextNormalizer.municipality(row["municipality"] ?? ""), row["normalizedName"], row["ibgeCode"] ?? "")
        }
    }
}
