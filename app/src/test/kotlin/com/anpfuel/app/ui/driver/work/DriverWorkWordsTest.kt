package com.anpfuel.app.ui.driver.work

import com.anpfuel.domain.driver.DriverDistanceBasis
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** The driver chooses and reads words; the stored codes stay the ones the rules know. */
class DriverWorkWordsTest {

    private val choices = with(DriverWorkWords) { listOf(platforms, ownerships, bases, periods, services) }
    private val brands = setOf("Uber", "99", "inDrive")

    @Test
    fun noChoiceShowsACode() {
        choices.flatten().filterNot { it.second in brands }.forEach { (code, word) ->
            assertFalse("$code is shown as a code", word.equals(code, true) || '_' in word || word == word.uppercase())
        }
        choices.forEach { list ->
            assertEquals(list.size, list.map { it.first }.toSet().size)
            assertEquals(list.size, list.map { it.second }.toSet().size)
        }
    }

    @Test
    fun theStoredCodesAreTheOnesOfTheRules() {
        assertEquals(setOf("OWNED", "LEASED", "FINANCED"), DriverWorkWords.ownerships.map { it.first }.toSet())
        DriverWorkWords.bases.forEach { DriverDistanceBasis.valueOf(it.first) }
        assertEquals("OWNED", DriverWorkWords.choice(DriverWorkWords.ownerships, null))
    }

    @Test
    fun everyPauseTheClockCanRecordHasWords() {
        val rule = File("../domain/src/main/kotlin/com/anpfuel/domain/driver/DriverShift.kt").readText()
        val reasons = Regex("""gap\("([a-z-]+)"\)""").findAll(rule).map { it.groupValues[1] }.toSet()
        assertTrue(reasons.size >= 4)
        reasons.forEach { assertTrue("$it has no words", ' ' in DriverWorkWords.gap(it)) }
    }

    @Test
    fun whatADriverTypedBeforeIsKept() {
        val owned = DriverWorkWords.ownerships
        assertEquals("LEASED", DriverWorkWords.choice(owned, "leased"))
        assertEquals("LEASED", DriverWorkWords.choice(owned, " alugado "))
        assertEquals("OWNED", DriverWorkWords.choice(owned, "do meu pai"))
        assertEquals("Correia", DriverWorkWords.read(DriverWorkWords.services, "Correia "))
        assertEquals("Óleo", DriverWorkWords.read(DriverWorkWords.services, "oil"))
    }

    @Test
    fun aNameIsStoredOnlyForSomethingOutsideTheList() {
        assertEquals("Correia", DriverWorkWords.chosen(DriverWorkWords.OTHER, " Correia "))
        assertEquals(DriverWorkWords.OTHER, DriverWorkWords.chosen(DriverWorkWords.OTHER, "  "))
        assertEquals("UBER", DriverWorkWords.chosen("UBER", "a name left from another choice"))
    }
}
