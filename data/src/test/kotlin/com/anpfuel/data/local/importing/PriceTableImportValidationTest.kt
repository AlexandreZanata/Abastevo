package com.anpfuel.data.local.importing

import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.catalog.MunicipalityAnpAliasMerger
import com.anpfuel.data.local.catalog.MunicipalityCatalogSeeder
import com.anpfuel.data.local.dao.AveragePriceDao
import com.anpfuel.data.local.dao.StationPriceDao
import com.anpfuel.data.local.dao.SurveyWeekDao
import com.anpfuel.data.parser.StationDetailSheetParser
import com.anpfuel.data.parser.WeeklySummarySheetParser
import com.anpfuel.data.parser.dto.AveragePriceRow
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import java.io.File
import java.time.LocalDate

class PriceTableImportValidationTest {
    private val file = File("fixture.xlsx")
    private val audit = mockk<ImportAuditLogger>(relaxed = true)
    private val weeks = mockk<SurveyWeekDao>(relaxed = true)
    private val summaries = mockk<WeeklySummarySheetParser>()
    private val stations = mockk<StationDetailSheetParser>()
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

    @Test fun emptyDetailNeverMarksAWeekAsAvailable() {
        every { stations.parse(file, any()) } returns Unit
        assertThrows(IllegalArgumentException::class.java) { runBlocking { importer.importStationDetail(file, "week") } }
        coVerify(exactly = 0) { weeks.updateStationImportedAt(any(), any()) }
        coVerify(exactly = 0) { audit.append(ImportAuditAction.IMPORTED, any(), any(), any()) }
    }

    @Test fun failureOfTheAuditCannotReplaceTheOriginalError() {
        val failure = IllegalStateException("fixture parse failed")
        every { stations.parse(file, any()) } throws failure
        coEvery { audit.append(ImportAuditAction.FAILED, any(), any(), any()) } throws IllegalStateException("audit unavailable")
        val thrown = assertThrows(IllegalStateException::class.java) {
            runBlocking { importer.importStationDetail(file, "week") }
        }
        assertSame(failure, thrown)
    }
}
