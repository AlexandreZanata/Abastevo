package com.anpfuel.app.ui.enterprise

import com.anpfuel.app.ui.enterprise.attachment.ReceiptEditor
import com.anpfuel.app.ui.enterprise.attachment.ReceiptPickerReturn
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.domain.enterprise.EnterprisePartition
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class ReceiptPickerReturnTest {
    private fun id(i: Int) = "7b0e2a54-0000-4000-8000-" + i.toString().padStart(12, '0')
    private val company = EnterpriseContextSummary(EnterprisePartition.of(id(1), "https://example.invalid", id(2)), id(3), "Synthetic", id(4))
    private val editor = object : ReceiptEditor { override val area = ReceiptEditor.Area.FUELING }
    private fun request() = ReceiptPickerReturn().apply { begin(editor, company, 10, 3) }

    @Test fun `full screen camera may reopen only its editor after one background and no other fence change`() {
        val pending = request()
        assertTrue(pending.stop(pickerPending = true))
        assertNull(pending.restored(company, 10))
        assertSame(editor, pending.resume(company, 11, 4))
        assertSame(editor, pending.restored(company, 11))
        assertNull(pending.restored(company, 12))
        assertNull(pending.restored(company.copy(membershipId = id(6)), 11))
        pending.clear()
        assertNull(pending.restored(company, 11))
    }

    @Test fun `a later session a different membership or a different company cannot receive the photo`() {
        val b = company.copy(partition = EnterprisePartition.of(id(1), "https://example.invalid", id(9)))
        for (current in listOf(null, b, company.copy(membershipId = id(7)), company.copy(employeeId = id(8)))) {
            val pending = request()
            assertTrue(pending.stop(true))
            assertNull(pending.resume(current, 11, 4))
            assertNull(pending.resume(company, 11, 4))
        }
        for ((epoch, background) in listOf(11L to 3L, 12L to 4L, 12L to 5L, 10L to 3L)) {
            val pending = request()
            assertTrue(pending.stop(true))
            assertNull(pending.resume(company, epoch, background))
        }
    }

    @Test fun `ordinary background explicit close and process recreation never restore an unsaved photo`() {
        val pending = request()
        assertFalse(pending.stop(false))
        assertNull(pending.resume(company, 11, 4))
        val cancelled = request()
        cancelled.clear()
        assertFalse(cancelled.stop(true))
        assertNull(cancelled.resume(company, 11, 4))
        assertNull(ReceiptPickerReturn().resume(company, 11, 4))
    }
}
