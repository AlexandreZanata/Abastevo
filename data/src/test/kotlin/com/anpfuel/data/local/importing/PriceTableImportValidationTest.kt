package com.anpfuel.data.local.importing

import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.catalog.MunicipalityAnpAliasMerger
import com.anpfuel.data.local.catalog.MunicipalityCatalogSeeder
import com.anpfuel.data.local.dao.AveragePriceDao
import com.anpfuel.data.local.dao.StationPriceDao
import com.anpfuel.data.local.dao.SurveyWeekDao
import com.anpfuel.data.parser.SampleXlsxFiles
import com.anpfuel.data.parser.StationDetailSheetParser
import com.anpfuel.data.parser.SurveyFileRefusedException
import com.anpfuel.data.parser.WeeklySummarySheetParser
import com.anpfuel.data.parser.dto.AveragePriceRow
import com.anpfuel.data.parser.dto.StationPriceRow
import com.anpfuel.data.remote.AnpFileDownloader
import com.anpfuel.data.remote.AnpFixtureFiles
import com.anpfuel.data.remote.AnpListingScraper
import com.anpfuel.data.repository.PriceTableSyncGatewayImpl
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.Called
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import java.io.File
import java.math.BigDecimal
import java.time.LocalDate
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertInstanceOf
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

/** B-BR-ANP-LOCAL-01: a file is judged for the week that was asked for before any write starts. */
class PriceTableImportValidationTest {
    // Keep one identifiable instance across coroutine stack trace recovery.
    private class WriteBarrier(val stage: String) : IllegalStateException(stage)

    private val file = File("fixture.xlsx")
    private val audit = mockk<ImportAuditLogger>(relaxed = true)
    private val weeks = mockk<SurveyWeekDao>(relaxed = true)
    private val averagePrices = mockk<AveragePriceDao> { coEvery { countByFuelInLastWeekBeside(any()) } returns emptyList() }
    private val stationPrices = mockk<StationPriceDao> { coEvery { countByFuelInLastWeekBeside(any()) } returns emptyList() }
    private val summaries = mockk<WeeklySummarySheetParser>()
    private val stations = mockk<StationDetailSheetParser>()
    private val stationWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val stationWeekId = DomainId.forSurveyWeek(stationWeek).value
    private val importer = importerOf(mockk(), mockk(relaxed = true), SurveyFileReader(summaries, stations))

    private fun importerOf(
        database: AnpFuelDatabase,
        seeder: MunicipalityCatalogSeeder,
        reader: SurveyFileReader = SurveyFileReader(),
    ) = PriceTableBatchImporter(
        database, weeks, averagePrices, stationPrices, audit, seeder, mockk<MunicipalityAnpAliasMerger>(), reader,
    )

    private fun gatewayOf(batch: PriceTableBatchImporter, table: PriceTable, workbook: File): PriceTableSyncGatewayImpl {
        val downloader = mockk<AnpFileDownloader>()
        every { downloader.resolveDownloadedFile(table.sourceUrl) } returns workbook
        return PriceTableSyncGatewayImpl(mockk(), downloader, batch)
    }

    private fun refused(reason: String, block: suspend () -> Unit) {
        val refusal = assertThrows(SurveyFileRefusedException::class.java) { runBlocking { block() } }
        assertEquals(reason, refusal.reason)
    }

    @Test fun mixedWeeksNeverReachTheDatabase() {
        val start = LocalDate.of(2026, 10, 25)
        val row = averageRow(start)
        every { summaries.parse(file, any()) } answers {
            val emit = secondArg<(AveragePriceRow) -> Unit>()
            emit(row)
            emit(row.copy(startDate = start.plusWeeks(1), endDate = start.plusDays(13)))
        }
        refused("quarantine-share") { importer.importWeeklySummary(file, SurveyWeek(start, start.plusDays(6))) }
        coVerify(exactly = 0) { weeks.insert(any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }
    }

    @Test fun catalogPeriodIsCheckedBeforeOpeningAWriteTransaction(@TempDir dir: File) {
        val start = LocalDate.of(2026, 10, 25)
        val week = SurveyWeek(start, start.plusDays(6))
        val otherWeek = SurveyWeek(start.plusWeeks(1), start.plusDays(13))
        val workbook = summaryWorkbook(dir, start)
        assertEquals(start, WeeklySummarySheetParser().parseToList(workbook).single().startDate)
        val seeder = mockk<MunicipalityCatalogSeeder>()
        val beforeWrite = WriteBarrier("Stop before real persistence")
        coEvery { seeder.seedIfEmpty() } throws beforeWrite
        val catalog = PriceTable.create(otherWeek, PriceTableType.WEEKLY_SUMMARY, "https://example.invalid/summary.xlsx")
        val gateway = gatewayOf(importerOf(mockk(), seeder), catalog, workbook)

        refused("other-week") { gateway.importWeeklySummary(catalog) }
        coVerify(exactly = 0) { seeder.seedIfEmpty() }
        coVerify(exactly = 0) { weeks.insert(any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }

        // The same workbook for its actual period reaches the first database operation.
        assertSame(beforeWrite, assertThrows(WriteBarrier::class.java) {
            runBlocking { gateway.importWeeklySummary(catalog.copy(surveyWeek = week)) }
        })
    }

    /** B-BR-ANP-DATE-01: the saved page has the two headings that ANP typed from Monday to Sunday in November 2025. */
    @Test fun aWeekUnderAMistypedHeadingImportsItsOwnWorkbooks(@TempDir dir: File) {
        val catalog = AnpListingScraper(OkHttpClient()).parseSurveyWeekCatalogFromHtml(AnpFixtureFiles.readFullListingHtml())
        for (sunday in listOf(LocalDate.of(2025, 11, 16), LocalDate.of(2025, 11, 23))) {
            val entry = catalog.single { sunday in it.surveyWeek.startDate..it.surveyWeek.endDate }
            val summary = PriceTable.create(entry.surveyWeek, PriceTableType.WEEKLY_SUMMARY, checkNotNull(entry.summaryUrl))
            val seeder = mockk<MunicipalityCatalogSeeder>()
            val beforeWrite = WriteBarrier("Stop before real persistence")
            coEvery { seeder.seedIfEmpty() } throws beforeWrite
            fun gateway(week: LocalDate) = gatewayOf(importerOf(mockk(), seeder), summary, summaryWorkbook(dir, week))

            assertSame(beforeWrite, assertThrows(WriteBarrier::class.java) {
                runBlocking { gateway(sunday).importWeeklySummary(summary) }
            })
            refused("other-week") { gateway(sunday.minusWeeks(1)).importWeeklySummary(summary) }

            val inside = stationWorkbook(dir, null, "$sunday", "${sunday.plusDays(6)}")
            assertEquals(2, SurveyFileReader().stations(inside, entry.surveyWeek, stored = emptyMap()).size)
            refused("other-week") {
                SurveyFileReader().stations(stationWorkbook(dir, null, "${sunday.minusDays(1)}"), entry.surveyWeek, stored = emptyMap())
            }
        }
    }

    @Test fun stationRowsWithoutCollectionDatesCannotPublishAWeek(@TempDir dir: File) {
        val workbook = stationWorkbook(dir, "PERÍODO: 14/06/2026 A 20/06/2026", null)
        assertEquals(null, StationDetailSheetParser().parseToList(workbook).single().collectedAt)
        assertStationImportRejected(workbook, "quarantine-share")
    }

    @Test fun stationRowsOutsideBothEndsCannotPublishAnUndeclaredWeek(@TempDir dir: File) {
        val workbook = stationWorkbook(dir, null, "46179", "46187")
        assertEquals(
            listOf(LocalDate.parse("2026-06-06"), LocalDate.parse("2026-06-14")),
            StationDetailSheetParser().parseToList(workbook).map { it.collectedAt },
        )
        assertStationImportRejected(workbook, "other-week")
    }

    @Test fun stationTextDatesOutsideTheDeclaredWeekCannotPublishPrices(@TempDir dir: File) {
        val workbook = stationWorkbook(dir, "PERÍODO: 07/06/2026 A 13/06/2026", "2026-06-14", "15/06/2026")
        assertStationImportRejected(workbook, "other-week")
    }

    @Test fun stationDatesThatCannotBeReadRefuseTheFile(@TempDir dir: File) {
        val workbook = stationWorkbook(dir, null, "46180", null, "N/D", "31/02/2026", "2026-02-30")
        assertEquals(
            listOf(stationWeek.startDate, null, null, null, null),
            StationDetailSheetParser().parseToList(workbook).map { it.collectedAt },
        )
        assertStationImportRejected(workbook, "quarantine-share")
    }

    @Test fun stationWeekIncludesBothEndpointsAndOnlyLeavesOutFewOutliers(@TempDir dir: File) {
        val inside = listOf("46180", "2026-06-09", "13/06/2026")
        val dates = List(297) { inside[it % inside.size] } + listOf("46179", null, "46187")
        val workbook = stationWorkbook(dir, "Periodo: 7/6/2026 a 13/6/2026", *dates.toTypedArray())
        val kept = SurveyFileReader().stations(workbook, stationWeek, stored = emptyMap())
        assertEquals(297, kept.size)
        assertEquals(setOf("2026-06-07", "2026-06-09", "2026-06-13"), kept.map { it.collectedAt }.toSet())
        assertStationGate(workbook, refusal = null)

        val oneMore = stationWorkbook(dir, null, *(dates + "46187").toTypedArray())
        assertStationImportRejected(oneMore, "quarantine-share")
    }

    @Test fun stationWeekAcrossYearsIgnoresUnrelatedMetadata(@TempDir dir: File) {
        val week = SurveyWeek.fromIsoDates("2025-12-28", "2026-01-03")
        val heading = "Notes 07/06/2026 A 13/06/2026"
        val workbook = stationWorkbook(dir, heading, "28/12/2025", "2026-01-03")
        val kept = SurveyFileReader().stations(workbook, week, stored = emptyMap())
        assertEquals(listOf("2025-12-28", "2026-01-03"), kept.map { it.collectedAt })
        refused("other-week") {
            SurveyFileReader().stations(stationWorkbook(dir, heading, "2025-12-27", "2026-01-04"), week, stored = emptyMap())
        }
    }

    @Test fun stationOfficialSampleMatchesItsWeekAndKeepsEveryObservation() {
        val sample = SampleXlsxFiles.resolve(SampleXlsxFiles.STATION_SAMPLE)
        val dates = SurveyFileReader().stations(sample, stationWeek, stored = emptyMap()).mapNotNull { it.collectedAt }
        assertEquals(19_676, dates.size)
        assertEquals("2026-06-08", dates.minOrNull())
        assertEquals("2026-06-12", dates.maxOrNull())
        refused("other-week") {
            SurveyFileReader().stations(sample, SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20"), stored = emptyMap())
        }
    }

    private fun assertStationImportRejected(workbook: File, reason: String) = assertStationGate(workbook, reason)

    private fun assertStationGate(workbook: File, refusal: String?) {
        val database = mockk<AnpFuelDatabase>()
        val beforeWrite = WriteBarrier("Stop at Room transaction executor")
        every { database.transactionExecutor } throws beforeWrite
        val catalog = PriceTable.create(stationWeek, PriceTableType.STATION_DETAIL, "https://example.invalid/stations.xlsx")
        val gateway = gatewayOf(importerOf(database, mockk()), catalog, workbook)

        if (refusal == null) {
            assertSame(beforeWrite, assertThrows(WriteBarrier::class.java) {
                runBlocking { gateway.importStationDetail(catalog) }
            })
            verify(exactly = 1) { database.transactionExecutor }
        } else {
            refused(refusal) { gateway.importStationDetail(catalog) }
            verify { database wasNot Called }
        }
        coVerify(exactly = 0) { weeks.insert(any()) }
        coVerify(exactly = 0) { weeks.updateStationImportedAt(any(), any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }
        coVerify(atLeast = 1) { audit.append(ImportAuditAction.FAILED, stationWeekId, any(), any()) }
    }

    /** The averages of one city in the week that starts on [start]. */
    private fun summaryWorkbook(dir: File, start: LocalDate): File {
        val serial = start.toEpochDay() - LocalDate.of(1899, 12, 30).toEpochDay()
        val header = row(
            10, "DATA INICIAL", "DATA FINAL", "ESTADO", "MUNICÍPIO", "PRODUTO", "NÚMERO DE POSTOS PESQUISADOS",
            "UNIDADE DE MEDIDA", "PREÇO MÉDIO REVENDA", "PREÇO MÍNIMO REVENDA", "PREÇO MÁXIMO REVENDA",
        )
        val city = row(11, "$serial", "${serial + 6}", "SP", "Synthetic", "GASOLINA COMUM", "1", "R$/l", "5.50", "5.40", "5.60")
        return File(dir, "summary.xlsx").also { writeSheet(it, "MUNICIPIOS", header + city) }
    }

    private fun stationWorkbook(dir: File, heading: String?, vararg dates: String?): File {
        val rows = buildString {
            if (heading != null) append(row(6, heading))
            append(row(10, "CNPJ", "MUNICÍPIO", "ESTADO", "PRODUTO", "UNIDADE DE MEDIDA", "PREÇO DE REVENDA", "DATA DA COLETA"))
            dates.forEachIndexed { index, date ->
                append(row(11 + index, SYNTHETIC_CNPJ, "Synthetic", "SP", "GASOLINA COMUM", "R$/l", "5.50", date))
            }
        }
        return File(dir, "station.xlsx").also { writeSheet(it, "POSTOS REVENDEDORES", rows) }
    }

    private fun row(number: Int, vararg cells: String?): String =
        cells.withIndex().filter { it.value != null }.joinToString("", """<row r="$number">""", "</row>") { (index, text) ->
            """<c r="${'A' + index}$number" t="str"><v>$text</v></c>"""
        }

    private fun writeSheet(workbook: File, sheet: String, rows: String) {
        val parts = mapOf(
            "xl/workbook.xml" to """<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
                <sheets><sheet name="$sheet" r:id="r1"/></sheets></workbook>""",
            "xl/_rels/workbook.xml.rels" to """<Relationships><Relationship Id="r1" Target="worksheets/sheet1.xml"/></Relationships>""",
            "xl/worksheets/sheet1.xml" to """<worksheet><sheetData>$rows</sheetData></worksheet>""",
        )
        ZipOutputStream(workbook.outputStream()).use { zip ->
            for ((name, xml) in parts) {
                zip.putNextEntry(ZipEntry(name))
                zip.write(xml.toByteArray())
                zip.closeEntry()
            }
        }
    }

    /** Sheets of ANP carry hundreds of rows with only borders, also between prices. They say nothing about the file. */
    @Test fun rowsWithoutValuesAreNotPrices(@TempDir dir: File) {
        val header = row(10, "CNPJ", "MUNICÍPIO", "ESTADO", "PRODUTO", "UNIDADE DE MEDIDA", "PREÇO DE REVENDA", "DATA DA COLETA")
        fun price(number: Int, price: String?) =
            row(number, SYNTHETIC_CNPJ, "Synthetic", "SP", "GASOLINA COMUM", "R$/l", price, "2026-06-08")
        fun blanks(numbers: IntRange) = numbers.joinToString("") {
            """<row r="$it" s="1" customFormat="1"><c r="A$it" s="1"/><c r="F$it" t="str"><v>   </v></c></row>"""
        }
        fun prices(rows: String) = SurveyFileReader()
            .stations(File(dir, "blank.xlsx").also { writeSheet(it, "POSTOS REVENDEDORES", header + rows) }, stationWeek, emptyMap())
            .map { it.price }

        assertEquals(listOf(5.5, 5.999), prices(price(11, "5.50") + blanks(12..160) + price(161, "5.999") + blanks(162..467)))
        // A row with any value is judged: without its price it is a mistake of the file.
        refused("quarantine-share") { prices(price(11, "5.50") + price(12, null)) }
    }

    @Test fun emptyDetailNeverMarksAWeekAsAvailable() {
        every { stations.parse(file, any()) } returns Unit
        refused("empty") { importer.importStationDetail(file, stationWeek) }
        coVerify(exactly = 0) { weeks.updateStationImportedAt(any(), any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }
    }

    @Test fun failureOfTheAuditCannotReplaceTheOriginalError() {
        val failure = IllegalStateException("fixture parse failed")
        every { stations.parse(file, any()) } throws failure
        coEvery { audit.append(ImportAuditAction.FAILED, any(), any(), any()) } throws IllegalStateException("audit unavailable")
        val thrown = assertThrows(IllegalStateException::class.java) {
            runBlocking { importer.importStationDetail(file, stationWeek) }
        }
        assertSame(failure, thrown)
    }

    @Test fun cancellationStopsAFileBetweenTwoRows() {
        var rowsRead = 0
        fun <T> readUntilCancelled(row: T, emit: (T) -> Unit, cancel: () -> Unit) = repeat(3) {
            rowsRead++
            if (rowsRead == 2) cancel()
            emit(row)
        }
        for (table in PriceTableType.entries) {
            rowsRead = 0
            runBlocking {
                val import = async(start = CoroutineStart.LAZY) {
                    val stop = { cancel() }
                    every { summaries.parse(file, any()) } answers {
                        readUntilCancelled(averageRow(stationWeek.startDate), secondArg(), stop)
                    }
                    every { stations.parse(file, any()) } answers {
                        readUntilCancelled(stationRow(stationWeek.startDate), secondArg(), stop)
                    }
                    when (table) {
                        PriceTableType.WEEKLY_SUMMARY -> importer.importWeeklySummary(file, stationWeek)
                        PriceTableType.STATION_DETAIL -> importer.importStationDetail(file, stationWeek)
                    }
                }
                assertInstanceOf(CancellationException::class.java, runCatching { import.await() }.exceptionOrNull())
            }
            assertEquals(2, rowsRead, table.name)
        }
        coVerify(exactly = 0) { weeks.insert(any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.FAILED, any(), any(), any()) }
    }

    private fun averageRow(start: LocalDate) = AveragePriceRow(
        start, start.plusDays(6), "SP", "Synthetic", "GASOLINA COMUM",
        1, "R$/l", BigDecimal("5.50"), null, BigDecimal("5.40"), BigDecimal("5.60"), null,
    )

    private fun stationRow(day: LocalDate) = StationPriceRow(
        cnpj = SYNTHETIC_CNPJ, legalName = null, tradeName = null, address = "", number = null, complement = null,
        neighborhood = null, zipCode = null, municipality = "Synthetic", stateName = "SP", brand = null,
        productLabel = "GASOLINA COMUM", unit = "R$/l", price = BigDecimal("5.50"), collectedAt = day,
    )

    private companion object {
        /** A made-up number whose check digits are valid. */
        const val SYNTHETIC_CNPJ = "11222333000181"
    }
}
