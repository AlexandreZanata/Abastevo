package com.anpfuel.domain.enterprise.maintenance.checklist

import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class ReturnInspectionTest {
    @Test
    fun `only exact departure faults are previously reported and ambiguous labels stay unknown`() {
        with(ChecklistBookFixture) {
            fun run(n: Int, context: ChecklistContext, answers: List<String>) =
                LocalChecklistRun(id(n), asset, context, template(), policy(), t0.plusSeconds(n.toLong()),
                    answers.map { ChecklistSavedAnswer(it, null) }, id(n+20), t0.plusSeconds(n + 1L), ChecklistOutcome.COMPLETED_WITH_ISSUES)
            val from = run(1, ChecklistContext.DEPARTURE, listOf("NOT_OK", "OK", "NOT_OK"))
            val to = run(11, ChecklistContext.RETURN, listOf("NOT_OK", "NOT_OK", "OK"))
            val changes = ReturnInspection.compare(from, to)
            assertEquals(listOf(ReturnCondition.PREVIOUS, ReturnCondition.NEW, ReturnCondition.CLEARED), changes.map { it.condition })
            assertTrue(ReturnInspection.compare(null, to).all { it.condition == ReturnCondition.UNKNOWN })
            assertThrows(IllegalArgumentException::class.java) { ReturnInspection.compare(to, from) }
        }
    }
}
