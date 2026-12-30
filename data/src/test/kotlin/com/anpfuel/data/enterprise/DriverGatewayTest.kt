package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.*
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
import org.json.JSONObject
import java.time.LocalDate

class DriverGatewayTest {
    private val id = "a0000000-0000-4000-8000-000000000003"
    private val foreign = id.dropLast(1) + "4"
    @Test fun `a mismatched order and a foreign employee cannot reach the driver`() {
        val order = JSONObject().put("incident_id", id).put("state", "APPROVED").put("number", 77).put("hold_open", false)
        val task = DriverTask.Workshop(id, false)
        val row = DriverWire.decode(task, id, null, order) as DriverReply.Order
        assertEquals(77L, row.number)
        assertThrows(IllegalArgumentException::class.java) { DriverWire.decode(task, id, null, order.put("incident_id", foreign)) }
        val cost = JSONObject("""{"advance_id":"$id","employee_id":"$foreign","given_on":"2026-10-10",
            "given_centavos":"1500","returned_centavos":"300","settled_centavos":"0","open_centavos":"1200",
            "revision":2,"entries":[],"costs":[],"more_costs":false}""")
        assertThrows(IllegalArgumentException::class.java) { DriverWire.decode(DriverTask.Statement(id), id, null, cost) }
    }
    @Test fun `a free interval cannot be projected beyond the day that was requested`() {
        val task = DriverTask.Schedule(id, LocalDate.parse("2026-10-11"))
        val schedule = JSONObject("""{"asset_id":"$id","free":[{"starts_at":"2026-10-11T09:00:00Z","ends_at":"2026-12-15T11:00:00Z"}],
            "items":[],"evaluated_at":"2026-10-09T01:00:00Z"}""")
        assertThrows(IllegalArgumentException::class.java) { DriverWire.decode(task, id, null, schedule) }
    }
}
