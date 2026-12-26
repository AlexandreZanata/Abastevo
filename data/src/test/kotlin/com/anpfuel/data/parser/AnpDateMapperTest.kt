package com.anpfuel.data.parser

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.time.LocalDate

class AnpDateMapperTest {

    @Test
    fun mapsExcelSerialDateFromAnpSample() {
        val date = AnpDateMapper.toLocalDate(46180)

        assertEquals(LocalDate.parse("2026-06-07"), date)
    }

    @Test
    fun mapsSecondSampleSerialDate() {
        val date = AnpDateMapper.toLocalDate(46186)

        assertEquals(LocalDate.parse("2026-06-13"), date)
    }

    @Test
    fun readsEveryFormOfADayAndGuessesNone() {
        val day = LocalDate.parse("2026-06-08")
        for (text in listOf("46181", "46181.75", "2026-06-08", "2026-06-08T00:00:00", "08/06/2026", "8/6/2026 10:00")) {
            assertEquals(day, AnpDateMapper.parseCellValue(text), text)
        }
        assertEquals(day, AnpDateMapper.parseCellValue("44719", date1904 = true))
        for (text in listOf(null, "", "06/13/2026", "31/02/2026", "08-06-2026", "segunda", "-46181")) {
            assertNull(AnpDateMapper.parseCellValue(text), text)
        }
        assertEquals(day, AnpDateMapper.monthFirst("06/08/2026"))
        assertNull(AnpDateMapper.monthFirst("46181"))
    }
}
