package com.anpfuel.data.local.importing

import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.catalog.MunicipalityAnpAliasMerger
import com.anpfuel.data.local.catalog.MunicipalityCatalogSeeder
import com.anpfuel.data.local.dao.AveragePriceDao
import com.anpfuel.data.local.dao.StationPriceDao
import com.anpfuel.data.local.dao.SurveyWeekDao
import com.anpfuel.data.local.entity.SurveyWeekEntity
import com.anpfuel.data.parser.SampleXlsxFiles
import com.anpfuel.data.parser.StationDetailSheetParser
import com.anpfuel.data.parser.WeeklySummarySheetParser
import com.anpfuel.data.parser.dto.AveragePriceRow
import com.anpfuel.data.remote.AnpFileDownloader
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
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import java.io.File
import java.time.LocalDate
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

class PriceTableImportValidationTest {
    // Keep one identifiable instance across coroutine stack trace recovery.
    private class WriteBarrier(val stage: String) : IllegalStateException(stage)

    private val file = File("fixture.xlsx")
    private val audit = mockk<ImportAuditLogger>(relaxed = true)
    private val weeks = mockk<SurveyWeekDao>(relaxed = true)
    private val summaries = mockk<WeeklySummarySheetParser>()
    private val stations = mockk<StationDetailSheetParser>()
    private val stationWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val stationWeekId = DomainId.forSurveyWeek(stationWeek).value
    private val savedWeek = SurveyWeekEntity(stationWeekId, "2026-06-07", "2026-06-13", 1L, null)
    private val importer = PriceTableBatchImporter(
        mockk<AnpFuelDatabase>(), weeks, mockk<AveragePriceDao>(), mockk<StationPriceDao>(), audit,
        mockk<MunicipalityCatalogSeeder>(relaxed = true), mockk<MunicipalityAnpAliasMerger>(), summaries, stations,
    )

    @Test fun mixedWeeksNeverReachTheDatabase() {
        val start = LocalDate.of(2026, 10, 25)
        val row = AveragePriceRow(start, start.plusDays(6), "SP", "Synthetic", "GASOLINA COMUM",
            1, "R$/l", null, null, null, null, null)
        every { summaries.parse(file, any()) } answers {
            val emit = secondArg<(AveragePriceRow) -> Unit>()
            emit(row)
            emit(row.copy(startDate = start.plusWeeks(1), endDate = start.plusDays(13)))
        }
        assertThrows(IllegalArgumentException::class.java) { runBlocking { importer.importWeeklySummary(file) } }
        coVerify(exactly = 0) { weeks.insert(any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }
    }

    @Test fun catalogPeriodIsCheckedBeforeOpeningAWriteTransaction(@TempDir dir: File) {
        val start = LocalDate.of(2026, 10, 25)
        val week = SurveyWeek(start, start.plusDays(6))
        val otherWeek = SurveyWeek(start.plusWeeks(1), start.plusDays(13))
        val workbook = File(dir, "summary.xlsx")
        val serial = start.toEpochDay() - LocalDate.of(1899, 12, 30).toEpochDay()
        writeSheet(
            workbook, "MUNICIPIOS",
            """<row r="11">
                <c r="A11"><v>$serial</v></c><c r="B11"><v>${serial + 6}</v></c>
                <c r="C11" t="str"><v>SP</v></c><c r="D11" t="str"><v>Synthetic</v></c>
                <c r="E11" t="str"><v>GASOLINA COMUM</v></c></row>""",
        )
        assertEquals(start, WeeklySummarySheetParser().parseToList(workbook).single().startDate)
        val seeder = mockk<MunicipalityCatalogSeeder>()
        val beforeWrite = WriteBarrier("Stop before real persistence")
        coEvery { seeder.seedIfEmpty() } throws beforeWrite
        val batch = PriceTableBatchImporter(
            mockk<AnpFuelDatabase>(), weeks, mockk<AveragePriceDao>(), mockk<StationPriceDao>(), audit,
            seeder, mockk<MunicipalityAnpAliasMerger>(),
        )
        val catalog = PriceTable.create(otherWeek, PriceTableType.WEEKLY_SUMMARY, "https://example.invalid/summary.xlsx")
        val downloader = mockk<AnpFileDownloader>()
        every { downloader.resolveDownloadedFile(catalog.sourceUrl) } returns workbook
        val gateway = PriceTableSyncGatewayImpl(mockk(), downloader, batch)

        assertThrows(IllegalArgumentException::class.java) { runBlocking { gateway.importWeeklySummary(catalog) } }
        coVerify(exactly = 0) { seeder.seedIfEmpty() }
        coVerify(exactly = 0) { weeks.insert(any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }

        // The same workbook for its actual period reaches the first database operation.
        assertSame(beforeWrite, assertThrows(WriteBarrier::class.java) {
            runBlocking { gateway.importWeeklySummary(catalog.copy(surveyWeek = week)) }
        })
    }

    @Test fun stationPeriodFromAnotherWeekIsRejectedEvenWithoutCollectionDates(@TempDir dir: File) {
        val workbook = stationWorkbook(dir, "PERÍODO: 14/06/2026 A 20/06/2026", null)
        assertEquals(null, StationDetailSheetParser().parseToList(workbook).single().collectedAt)
        assertStationImportRejected(workbook)
    }

    @Test fun stationRowsOutsideBothEndsCannotPublishAnUndeclaredWeek(@TempDir dir: File) {
        val workbook = stationWorkbook(dir, null, "46179", "46187")
        assertEquals(
            listOf(LocalDate.parse("2026-06-06"), LocalDate.parse("2026-06-14")),
            StationDetailSheetParser().parseToList(workbook).map { it.collectedAt },
        )
        assertStationImportRejected(workbook)
    }

    @Test fun stationTextDatesOutsideTheDeclaredWeekCannotPublishPrices(@TempDir dir: File) {
        val workbook = stationWorkbook(dir, "PERÍODO: 07/06/2026 A 13/06/2026", "2026-06-14", "15/06/2026")
        assertStationImportRejected(workbook)
    }

    @Test fun stationHistoricalLayoutWithoutKnownDatesCanStillReachRoom(@TempDir dir: File) {
        val workbook = stationWorkbook(dir, null, null, "N/D", "31/02/2026", "2026-02-30")
        assertEquals(listOf(null, null, null, null), collectedDates(workbook, stationWeek))
        assertStationGate(workbook, reachesRoom = true)
    }

    @Test fun stationPeriodIncludesBothEndpointsAndOnlySkipsKnownOutliers(@TempDir dir: File) {
        val workbook = stationWorkbook(
            dir, "Periodo: 7/6/2026 a 13/6/2026", "46179", "46180", "2026-06-09", null, "13/06/2026", "46187",
        )
        assertEquals(
            listOf(stationWeek.startDate, LocalDate.parse("2026-06-09"), null, stationWeek.endDate),
            collectedDates(workbook, stationWeek),
        )
        assertStationGate(workbook, reachesRoom = true)
    }

    @Test fun stationPeriodAcrossYearsIgnoresUnrelatedMetadata(@TempDir dir: File) {
        val week = SurveyWeek.fromIsoDates("2025-12-28", "2026-01-03")
        val workbook = stationWorkbook(
            dir, "Notes 07/06/2026 A 13/06/2026", "2025-12-27", "28/12/2025", "2026-01-03", "2026-01-04",
        )
        assertEquals(listOf(week.startDate, week.endDate), collectedDates(workbook, week))
    }

    @Test fun stationOfficialSampleMatchesItsFullPeriodAndKeepsEveryObservation() {
        val sample = SampleXlsxFiles.resolve(SampleXlsxFiles.STATION_SAMPLE)
        val dates = collectedDates(sample, stationWeek)
        assertEquals(19_676, dates.size)
        assertEquals(0, dates.count { it == null })
        assertEquals(LocalDate.parse("2026-06-08"), dates.filterNotNull().minOrNull())
        assertEquals(LocalDate.parse("2026-06-12"), dates.filterNotNull().maxOrNull())
        // This shorter window still includes all observed dates. The heading must also match.
        assertThrows(IllegalArgumentException::class.java) {
            collectedDates(sample, SurveyWeek.fromIsoDates("2026-06-08", "2026-06-12"))
        }
    }

    private fun collectedDates(file: File, week: SurveyWeek): List<LocalDate?> = buildList {
        StationDetailSheetParser().parse(file, week) { add(it.collectedAt) }
    }

    private fun assertStationImportRejected(workbook: File) = assertStationGate(workbook, reachesRoom = false)

    private fun assertStationGate(workbook: File, reachesRoom: Boolean) {
        val id = stationWeekId
        coEvery { weeks.findById(id) } returns savedWeek
        val database = mockk<AnpFuelDatabase>()
        val beforeWrite = WriteBarrier("Stop at Room transaction executor")
        every { database.transactionExecutor } throws beforeWrite
        val batch = PriceTableBatchImporter(
            database, weeks, mockk<AveragePriceDao>(), mockk<StationPriceDao>(), audit,
            mockk<MunicipalityCatalogSeeder>(), mockk<MunicipalityAnpAliasMerger>(),
        )
        val catalog = PriceTable.create(stationWeek, PriceTableType.STATION_DETAIL, "https://example.invalid/stations.xlsx")
        val downloader = mockk<AnpFileDownloader>()
        every { downloader.resolveDownloadedFile(catalog.sourceUrl) } returns workbook
        val gateway = PriceTableSyncGatewayImpl(mockk(), downloader, batch)

        if (reachesRoom) {
            assertSame(beforeWrite, assertThrows(WriteBarrier::class.java) {
                runBlocking { gateway.importStationDetail(catalog) }
            })
            verify(exactly = 1) { database.transactionExecutor }
        } else {
            assertThrows(IllegalArgumentException::class.java) { runBlocking { gateway.importStationDetail(catalog) } }
            verify { database wasNot Called }
        }
        coVerify(exactly = 0) { weeks.updateStationImportedAt(any(), any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }
        coVerify(exactly = 1) { audit.append(ImportAuditAction.FAILED, id, any(), any()) }
    }

    private fun stationWorkbook(dir: File, heading: String?, vararg dates: String?): File {
        val rows = buildString {
            if (heading != null) append("""<row r="6"><c r="A6" t="str"><v>$heading</v></c></row>""")
            dates.forEachIndexed { index, date ->
                val n = 11 + index
                append("""<row r="$n"><c r="A$n"><v>$n</v></c><c r="I$n" t="str"><v>Synthetic</v></c>
                    <c r="J$n" t="str"><v>SP</v></c><c r="L$n" t="str"><v>GASOLINA COMUM</v></c>
                    <c r="N$n"><v>5.50</v></c>""")
                if (date != null) append("""<c r="O$n" t="str"><v>$date</v></c>""")
                append("</row>")
            }
        }
        return File(dir, "station.xlsx").also { writeSheet(it, StationDetailSheetParser.SHEET_NAME, rows) }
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

    @Test fun emptyDetailNeverMarksAWeekAsAvailable() {
        coEvery { weeks.findById(stationWeekId) } returns savedWeek
        every { stations.parse(file, stationWeek, any()) } returns Unit
        assertThrows(IllegalArgumentException::class.java) { runBlocking { importer.importStationDetail(file, stationWeekId) } }
        coVerify(exactly = 0) { weeks.updateStationImportedAt(any(), any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }
    }

    @Test fun failureOfTheAuditCannotReplaceTheOriginalError() {
        val failure = IllegalStateException("fixture parse failed")
        coEvery { weeks.findById(stationWeekId) } returns savedWeek
        every { stations.parse(file, stationWeek, any()) } throws failure
        coEvery { audit.append(ImportAuditAction.FAILED, any(), any(), any()) } throws IllegalStateException("audit unavailable")
        val thrown = assertThrows(IllegalStateException::class.java) {
            runBlocking { importer.importStationDetail(file, stationWeekId) }
        }
        assertSame(failure, thrown)
    }
}
