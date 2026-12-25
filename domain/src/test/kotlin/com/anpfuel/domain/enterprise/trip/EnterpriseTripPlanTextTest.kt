package com.anpfuel.domain.enterprise.trip

import java.io.File
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class EnterpriseTripPlanTextTest {
    @Test fun `B-BR-017 a plan text refuses the CPF shapes that the server refuses and keeps every other number`() {
        val examples = File("../contracts/testdata/privacy/cpf-shape-v1.psv").readLines().drop(1).map { it.split('|') }
        assertTrue(examples.size >= 25)
        for ((text, without, why) in examples) {
            val refused = try { TripMissionPlanText.validate(text); false } catch (_: TripMissionException) { true }
            assertEquals(text != without, refused, why)
        }
    }
}
