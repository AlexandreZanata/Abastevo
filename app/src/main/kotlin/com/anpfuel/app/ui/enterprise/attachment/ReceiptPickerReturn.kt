package com.anpfuel.app.ui.enterprise.attachment

import com.anpfuel.application.enterprise.EnterpriseContextSummary

/** A form and its target, without a session, a queue lease or the selected image. */
internal interface ReceiptEditor {
    enum class Area { FUELING, EXPENSE, TRIP, CHECKLIST }
    val area: Area
}

/**
 * A full-screen platform picker stops MainActivity. Keep only its unsaved editor in this composition.
 * The regular background fence still invalidates every handle. An unrelated epoch invalidates the editor
 * as well. On return the screen must open its protected data again before it can display or save the draft.
 */
internal class ReceiptPickerReturn {
    private class Selection(val editor: ReceiptEditor, val company: EnterpriseContextSummary, val epoch: Long, val background: Long)
    private var launched: Selection? = null
    private var stopped: Selection? = null
    private var returned: Selection? = null

    fun begin(editor: ReceiptEditor, company: EnterpriseContextSummary, epoch: Long, background: Long) {
        clear()
        if (company.offersNewWork) launched = Selection(editor, company, epoch, background)
    }

    fun stop(pickerPending: Boolean): Boolean {
        val request = launched
        clear()
        if (pickerPending) stopped = request
        return stopped != null
    }

    val waiting: Boolean get() = stopped != null

    fun resume(company: EnterpriseContextSummary?, epoch: Long, background: Long): ReceiptEditor? {
        val request = stopped ?: return null
        clear()
        if (company != request.company || epoch != request.epoch + 1 || background != request.background + 1) return null
        returned = Selection(request.editor, company, epoch, background)
        return request.editor
    }

    fun restored(company: EnterpriseContextSummary?, epoch: Long): ReceiptEditor? =
        returned?.takeIf { it.company == company && it.epoch == epoch }?.editor

    fun clear() {
        launched = null
        stopped = null
        returned = null
    }
}
