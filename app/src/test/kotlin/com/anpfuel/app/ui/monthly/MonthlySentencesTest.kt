package com.anpfuel.app.ui.monthly

import com.anpfuel.app.R
import com.anpfuel.application.usecase.ledger.MonthlyVehicleIndicators
import com.anpfuel.application.usecase.ledger.MonthlyWindowNote
import com.anpfuel.domain.premium.ExpenseCategory
import com.anpfuel.domain.premium.PremiumConsumptionResult
import com.anpfuel.domain.premium.PremiumEnergyComparison
import com.anpfuel.domain.premium.PremiumEnergyResult
import com.anpfuel.domain.valueobject.DomainId
import java.io.File
import java.time.YearMonth
import java.util.Locale
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-PR26: the shared report is written for the driver; the expected texts come from the rule, line by line. */
class MonthlySentencesTest {
    private val names = R.string::class.java.fields.associate { it.getInt(null) to it.name }

    private fun sentences(folder: String, tag: String): MonthlySentences {
        val texts = File("src/main/res/$folder").listFiles().orEmpty().filter { it.extension == "xml" }.flatMap { file ->
            val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file).getElementsByTagName("string")
            (0 until nodes.length).map { nodes.item(it) }
                .map { it.attributes.getNamedItem("name").nodeValue to it.textContent.replace("\\'", "'") }
        }.toMap()
        val locale = Locale.forLanguageTag(tag)
        return MonthlySentences(locale) { id, values ->
            val text = texts.getValue(names.getValue(id))
            if (values.isEmpty()) text else String.format(locale, text, *values)
        }
    }

    private val portuguese = sentences("values-pt-rBR", "pt-BR")

    private fun String.plain() = replace('\u00a0', ' ')

    private fun row(name: String, records: Int) = MonthlyVehicleIndicators(
        vehicleId = DomainId.generate(), vehicleName = name, year = 2026, month = 3, timezone = "America/Cuiaba",
        purchaseCentavos = 0, expenseCentavos = 0, chargeCostCentavos = 0, chargeEnergyWh = 0, chargeFeesCentavos = 0,
        byCategory = emptyMap(), recordCount = records,
        measured = PremiumConsumptionResult(unknown = "full-anchors-required"),
        costPerKm = "", costPerKmMethod = "", combinedCentavosPerKm = "", combinedMethod = "",
        combinedUnknown = "full-anchors-required", estimatedKmPerL = null, comparisonChangePercent = "",
        comparisonUnknown = "baseline-incomplete: no-records",
        windowNote = MonthlyWindowNote(records, 0, hasMissingOdometer = false, distanceMetres = 0, hasMixedCarrier = false),
    )

    private val fuelled = row("Gol\nprata", 5).copy(
        purchaseCentavos = 24_800, expenseCentavos = 8_050,
        byCategory = mapOf(ExpenseCategory.TOLLS to 3_050L, ExpenseCategory.MAINTENANCE to 5_000L),
        measured = PremiumConsumptionResult(eligibleCostCentavos = 12_400, kmPerUnit = "25/2", centavosPerKm = "115/2"),
        costPerKm = "115/2", combinedCentavosPerKm = "2391/20", combinedUnknown = "",
        comparisonChangePercent = "-25/3", comparisonUnknown = "",
        windowNote = MonthlyWindowNote(5, 2, hasMissingOdometer = false, distanceMetres = 512_300, hasMixedCarrier = false),
    )

    private val electric = row("Dolphin", 2).copy(
        chargeCostCentavos = 4_590, chargeEnergyWh = 54_000,
        energyMeasured = PremiumEnergyResult(purchasedWh = 54_000, whPerKm = "800/3"),
        energyReference = PremiumEnergyResult(unknown = "energy-unmeasured"),
        energyComparison = PremiumEnergyComparison(changePercent = "200/3"),
    )

    @Test
    fun `the report of every vehicle reads like a message`() {
        val expected = """
            Relatório mensal de todos os veículos
            março 2026

            Gol prata
            Combustível: R$ 248,00
            Despesas: R$ 80,50
            Medido: 12,5 km/L (R$ 124,00)
            Compras de combustível/km: R$ 0,58
            Compras combinadas/km: R$ 1,20
            vs mês anterior: -8,3%
            Registros: 5 · Abastecimentos: 2 · Distância: 512,3 km
            Manutenção: R$ 50,00
            Pedágios: R$ 30,50

            Moto
            Combustível: R$ 0,00
            Despesas: R$ 0,00
            Sem lançamentos neste mês.
        """.trimIndent()
        assertEquals(expected, portuguese.report(2026, 3, listOf(fuelled, row("Moto", 0))).plain())
    }

    @Test
    fun `charges are rounded, never shown as a fraction`() {
        val lines = portuguese.of(electric).map { it.text.plain() }
        assertEquals("Recargas: R$ 45,90", lines[2])
        assertEquals("Comprado: 54.000 Wh", lines[3])
        assertEquals("Medido: 266,7 Wh/km", lines[4])
        assertTrue(lines[5].startsWith("Referência indisponível: "))
        assertEquals("vs referência: 66,7%", lines[6])
    }

    @Test
    fun `the driver's own estimate follows the language like every other number`() {
        val row = row("Uno", 1).copy(estimatedKmPerL = "12.5")
        val written = mapOf("values" to "en", "values-pt-rBR" to "pt-BR", "values-de" to "de", "values-ru" to "ru")
            .map { (folder, tag) -> tag to sentences(folder, tag).of(row)[2].text }.toMap()
        assertEquals("Eficiência estimada: 12,5 km/L", written["pt-BR"])
        assertTrue("12.5" in written.getValue("en"))
        for (tag in listOf("de", "ru")) assertTrue("12,5" in written.getValue(tag), written.getValue(tag))
    }

    @Test
    fun `an odometer to review hides the numbers that depend on it`() {
        val unverified = fuelled.copy(windowNote = fuelled.windowNote.copy(hasUnverifiedOdometer = true))
        val texts = portuguese.of(unverified).map { it.text }
        assertFalse(texts.any { it.startsWith("Medido") || it.startsWith("Registros") })
    }

    @Test
    fun `no language shares a code, a fraction or a value in centavos`() {
        val languages = mapOf(
            "values" to "en", "values-de" to "de", "values-es" to "es", "values-fr" to "fr", "values-ja" to "ja",
            "values-pt-rBR" to "pt-BR", "values-ru" to "ru", "values-zh-rCN" to "zh-CN",
        )
        val reasons = listOf("no-records", "odometer-missing", "phev-shared-distance", "current-incomplete: distance-nonpositive")
        val rows = listOf(fuelled, electric, row("Moto", 0)) + reasons.map {
            row("Uno", 1).copy(measured = PremiumConsumptionResult(unknown = it), comparisonUnknown = it)
        }
        languages.forEach { (folder, tag) ->
            val report = sentences(folder, tag).report(2026, 3, rows)
            assertFalse(Regex("\\d/\\d|_|\\w-incomplete|centavos|%\\d").containsMatchIn(report), "$tag:\n$report")
            reasons.forEach { assertFalse(it in report, "$tag shows $it") }
        }
    }

    @Test
    fun `the spreadsheet keeps the codes and the exact values`() {
        val sheet = garageSheet(YearMonth.of(2026, 3), listOf(fuelled, electric)).lines()
        assertEquals("period,vehicle,metric,value", sheet.first())
        assertTrue("2026-03,Gol prata,purchase_centavos,24800" in sheet)
        assertTrue("2026-03,Gol prata,expense:tolls,3050" in sheet)
        assertTrue("2026-03,Dolphin,energy_measured_wh_per_km,800/3" in sheet)
        assertEquals(1, sheet.count { it.startsWith("period,") })
    }
}
