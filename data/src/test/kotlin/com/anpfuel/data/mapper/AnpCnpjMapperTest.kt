package com.anpfuel.data.mapper

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** Synthetic CNPJs of contracts/testdata/anp only. */
class AnpCnpjMapperTest {

    @Test
    fun `a number that lost its zeros gets them back`() {
        for (raw in listOf("4218406000104", "04218406000104", "04.218.406/0001-04", "4.218406000104E12", " 4218406000104 ")) {
            assertEquals("04218406000104", AnpCnpjMapper.normalizeDigits(raw), raw)
            assertEquals("04218406000104", AnpCnpjMapper.provenOrNull(raw), raw)
        }
    }

    @Test
    fun `letters stay, also the E that a number could have`() {
        for (raw in listOf("12ABC34501DE35", "12.abc.345/01de-35")) {
            assertEquals("12ABC34501DE35", AnpCnpjMapper.normalizeDigits(raw))
            assertEquals("12ABC34501DE35", AnpCnpjMapper.provenOrNull(raw))
            assertEquals("12ABC34501DE35", AnpCnpjMapper.parse(raw).digits)
        }
    }

    @Test
    fun `check digits that do not fit prove nothing`() {
        for (raw in listOf("4218406000105", "12ABC34501DE36", "994218406000104", "CENTRO", "0", "")) assertNull(AnpCnpjMapper.provenOrNull(raw), raw)
    }
}
