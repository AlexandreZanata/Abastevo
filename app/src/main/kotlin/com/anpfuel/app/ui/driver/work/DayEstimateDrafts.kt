package com.anpfuel.app.ui.driver.work

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.anpfuel.data.local.preferences.DriverDayStore
import com.anpfuel.domain.driver.DayInput
import java.time.LocalDate
import javax.inject.Inject
import javax.inject.Singleton

/** The estimate form of one vehicle: the chosen date and the text as it was typed. Main thread only. */
internal class DayEstimateDraft(day: LocalDate = LocalDate.now()) {
    var day by mutableStateOf(day)
        private set
    private var typed by mutableStateOf<DayInput?>(null)
    private var typedMark = '.'

    /** Something was typed since the last save, so leaving the page must not lose it. */
    var unsaved = false
        private set

    /** Another decimal mark would read the same digits as another amount, so that text is not shown again. */
    fun input(mark: Char): DayInput? = typed.takeIf { mark == typedMark }

    /** A date starts empty, or with the calculation saved for it. */
    fun choose(next: LocalDate) {
        if (next == day) return
        day = next
        typed = null
        unsaved = false
    }

    /** What is stored for this date, or an empty form. */
    fun show(stored: DayInput, mark: Char) {
        typed = stored
        typedMark = mark
        unsaved = false
    }

    fun type(next: DayInput) {
        typed = next
        unsaved = true
    }

    fun saved() {
        unsaved = false
    }
}

internal class DayEstimate(val store: DriverDayStore, val draft: DayEstimateDraft)

/**
 * Keeps unsaved estimates while the app is open, one form per vehicle. Nothing is written to the device,
 * and a question about another account drops all of them.
 */
@Singleton
class DayEstimateDrafts @Inject constructor() {
    private var account: String? = null
    private val byVehicle = mutableMapOf<String, DayEstimateDraft>()

    internal fun unsaved(account: String, vehicleId: String): DayEstimateDraft? {
        if (account != this.account) byVehicle.clear()
        this.account = account
        return byVehicle[vehicleId]?.takeIf { it.unsaved }
    }

    internal fun open(account: String, vehicleId: String): DayEstimateDraft =
        unsaved(account, vehicleId) ?: DayEstimateDraft().also { byVehicle[vehicleId] = it }
}
