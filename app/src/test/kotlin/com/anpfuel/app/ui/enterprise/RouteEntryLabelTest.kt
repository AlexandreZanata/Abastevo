package com.anpfuel.app.ui.enterprise

import com.anpfuel.app.R
import com.anpfuel.app.ui.enterprise.trip.RouteEntryLabel
import com.anpfuel.app.ui.enterprise.trip.routeEntryLabel
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class RouteEntryLabelTest {
    @Test fun `the diary identifies each manual arrival skip and confirmation and preserves free text`() {
        val prefix = "ROUTE/11111111-1111-4111-8111-111111111111/5/"
        assertEquals(RouteEntryLabel(R.string.enterprise_work_journal_ack, 5, null),
            routeEntryLabel(TripLogbookType.NOTE, prefix + "ACK"))
        assertEquals(RouteEntryLabel(R.string.enterprise_work_journal_arrival, 5, 3),
            routeEntryLabel(TripLogbookType.ARRIVAL, prefix + "ARRIVAL/3/MANUAL"))
        assertEquals(RouteEntryLabel(R.string.enterprise_work_journal_skip, 5, 2),
            routeEntryLabel(TripLogbookType.STOP, prefix + "SKIP/2/MANUAL"))
        assertNull(routeEntryLabel(TripLogbookType.NOTE, "Gate number two"))
        assertNull(routeEntryLabel(TripLogbookType.NOTE, prefix + "ACK/2/MANUAL"))
        assertNull(routeEntryLabel(TripLogbookType.ARRIVAL, prefix + "SKIP/2/MANUAL"))
        assertNull(routeEntryLabel(TripLogbookType.ARRIVAL, prefix + "ARRIVAL/1/MANUAL"))
        assertNull(routeEntryLabel(TripLogbookType.ARRIVAL, prefix + "ARRIVAL/3/AUTO"))
    }
}
