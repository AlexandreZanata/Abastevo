package com.anpfuel.app.ui.monthly

import com.anpfuel.app.mapper.LedgerValueFormatter
import java.util.Locale
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** B-BR-MEX-04: a number that cannot be calculated says what is missing, never an internal code. */
class MonthlyMissingBasisTest {

    @Test
    fun `every reason of the calculation has its own guidance`() {
        val expected = mapOf(
            "odometer-unit-unverified" to MonthlyMissingBasis.REVIEW,
            "no-records" to MonthlyMissingBasis.RECORDS,
            "full-anchors-required" to MonthlyMissingBasis.FULL_TANK,
            "odometer-missing" to MonthlyMissingBasis.ODOMETER,
            "distance-nonpositive" to MonthlyMissingBasis.DISTANCE,
            "declared-fill-gap" to MonthlyMissingBasis.FILL_GAP,
            "odometer-segment-boundary" to MonthlyMissingBasis.ODOMETER_RESET,
            "phev-shared-distance" to MonthlyMissingBasis.MIXED,
            "unsupported-mixed-method" to MonthlyMissingBasis.MIXED,
            "incompatible-unit" to MonthlyMissingBasis.MIXED,
            "unsupported-gnv-method" to MonthlyMissingBasis.CNG,
            "energy-unmeasured" to MonthlyMissingBasis.CHARGE_ENERGY,
            "partial-measurement" to MonthlyMissingBasis.CHARGE_ENERGY,
            "soc-inconsistent" to MonthlyMissingBasis.BATTERY_LEVEL,
            "input-out-of-bounds" to MonthlyMissingBasis.VALUES,
        )
        expected.forEach { (code, basis) -> assertEquals(basis, MonthlyMissingBasis.of(code), code) }
    }

    @Test
    fun `a comparison says which side is missing`() {
        assertEquals(MonthlyMissingBasis.EARLIER, MonthlyMissingBasis.of("baseline-incomplete: no-records"))
        assertEquals(MonthlyMissingBasis.EARLIER, MonthlyMissingBasis.of("comparison-baseline-zero"))
        assertEquals(MonthlyMissingBasis.CURRENT, MonthlyMissingBasis.of("current-incomplete: full-anchors-required"))
    }

    @Test
    fun `an unreviewed odometer wins over the side of the comparison`() {
        assertEquals(MonthlyMissingBasis.REVIEW, MonthlyMissingBasis.of("baseline-incomplete: odometer-unit-unverified"))
        assertEquals(MonthlyMissingBasis.REVIEW, MonthlyMissingBasis.of("current-incomplete: odometer-unit-unverified"))
    }

    @Test
    fun `a reason added later still reads as guidance`() {
        assertEquals(MonthlyMissingBasis.VALUES, MonthlyMissingBasis.of("some-new-code"))
    }

    @Test
    fun `distance is shown in kilometres`() {
        assertEquals("500", LedgerValueFormatter.kilometres(500_000, Locale.forLanguageTag("pt-BR")))
        assertEquals("1.234,6", LedgerValueFormatter.kilometres(1_234_567, Locale.forLanguageTag("pt-BR")))
        assertEquals("0", LedgerValueFormatter.kilometres(0, Locale.US))
    }
}
