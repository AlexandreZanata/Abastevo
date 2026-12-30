package com.anpfuel.domain.enterprise.maintenance.checklist

import com.anpfuel.domain.enterprise.TimeDeclaration
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class InspectionEvidenceTest {
    @Test
    fun `failed photo remains bound across reopen and only one declaration is produced`() {
        with(ChecklistBookFixture) {
            val check = listOf(ChecklistItem("Tyre", photoOnNotOk = true))
            val draft = answered(book().withApplicable(applicable(items = check)), 10, "NOT_OK" to null)
            val time = t0.plusSeconds(120)
            assertThrows(ChecklistLocalException::class.java) { draft.evaluate(id(10), time) }
            val photo = ChecklistEvidence(id(51), id(52), "a".repeat(64), 240)
            val book = draft.withEvidence(id(10), 1, photo, time)
            val reopened = ChecklistBook.decode(book.canonicalBytes)
            val answers = reopened.run(id(10))!!.answers
            assertEquals(photo, answers.single().evidence)
            assertTrue(inspectAnswers(check, answers).photos.isEmpty())
            assertThrows(ChecklistLocalException::class.java) { reopened.withEvidence(id(10), 1, photo, time) }
            val op = ChecklistRunOperations.complete(
                ChecklistRunEnvelope(binding, MEMBER, ENROLLMENT, id(51), TimeDeclaration(time, "America/Cuiaba", -14_400)),
                id(10), asset, "DEPARTURE", id(30), 1, 1, com.anpfuel.domain.enterprise.EnterpriseTime.formatInstant(t0),
                listOf(ChecklistRunAnswerInput("NOT_OK", null, true, photo)), reopened.evaluate(id(10), time).outcome.name, true)
            assertEquals(id(52), op.attachments.single().id)
            assertEquals(photo, ChecklistRunOperations.read(op).answers.single().evidence)
            assertNull(reopened.withAnswer(id(10), 1, "OK", null, time).run(id(10))!!.answers.single().evidence)
        }
    }
}
