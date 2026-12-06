package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.File
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * Pins the app to the shared ANP source contract
 * (`contracts/testdata/anp-source/source-v1.json`). The backend worker and the
 * daily source canary read the same file, so an ANP move or rename is fixed in
 * one place and every consumer that still points at the old location fails.
 */
class AnpSourceContractTest {

    private val contract = JSONObject(
        File("../contracts/testdata/anp-source/source-v1.json").readText(),
    )

    @Test
    fun endpointsFollowTheContract() {
        assertEquals(contract.getString("listing_url"), AnpEndpoints.LISTING_PAGE_URL)
        assertEquals(contract.getString("files_base"), AnpEndpoints.DOWNLOAD_BASE_PATH)
        assertEquals(setOf(contract.getString("host")), AnpEndpoints.APPROVED_HOSTS)
        assertEquals(listOf(contract.getString("price_root")), AnpEndpoints.APPROVED_PATH_PREFIXES)
        assertTrue(AnpEndpoints.isApprovedUrl(AnpEndpoints.LISTING_PAGE_URL))
    }

    @Test
    fun retiredRootsAreNoLongerApproved() {
        val retired = contract.getJSONArray("retired_roots")
        for (index in 0 until retired.length()) {
            val root = retired.getJSONObject(index).getString("root")
            val url = "https://${contract.getString("host")}${root}arquivos-lpc/2026/revendas_lpc_2026-10-04_2026-10-10.xlsx"
            assertFalse(AnpEndpoints.isApprovedUrl(url), "retired root still approved: $root")
        }
    }

    @Test
    fun everyObservedFileNameParsesToItsWeekAndKind() {
        val names = contract.getJSONArray("file_names")
        for (index in 0 until names.length()) {
            val vector = names.getJSONObject(index)
            val url = contract.getString("files_base") + vector.getString("year") + "/" + vector.getString("file")
            val id = vector.getString("id")

            assertTrue(AnpEndpoints.isApprovedUrl(url), "$id: not approved")
            assertTrue(AnpPriceTableUrlParser.isPriceTableUrl(url), "$id: not a price table url")
            val table = AnpPriceTableUrlParser.toPriceTable(url)
                ?: throw AssertionError("$id: ${vector.getString("file")} did not parse")
            val expectedType = when (vector.getString("kind")) {
                "station_detail" -> PriceTableType.STATION_DETAIL
                "weekly_summary" -> PriceTableType.WEEKLY_SUMMARY
                else -> throw AssertionError("$id: unknown kind")
            }
            assertEquals(expectedType, table.tableType, id)
            assertEquals(
                SurveyWeek.fromIsoDates(vector.getString("start"), vector.getString("end")),
                table.surveyWeek,
                id,
            )
        }
    }
}
