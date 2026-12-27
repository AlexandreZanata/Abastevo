package com.anpfuel.app.ui.stations

import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.anpfuel.domain.rule.DiscountPayment
import com.anpfuel.domain.valueobject.FuelProduct

/**
 * What the driver typed in the personal discount sheet, for one account ("" while nobody is signed in).
 * It lives in memory with the station list and is never written to the device. Main thread only.
 */
internal class DiscountDraft(val account: String = "") {
    private val forms = mutableMapOf<FuelProduct, DiscountForm>()

    fun of(fuel: FuelProduct): DiscountForm = forms.getOrPut(fuel) { DiscountForm() }
}

internal class DiscountForm {
    var open by mutableStateOf(false)
    var payment by mutableStateOf(DiscountPayment.CASH)
        private set
    var near by mutableStateOf("")
    var litres by mutableStateOf("")
    var efficiency by mutableStateOf("")
    var distances by mutableStateOf(emptyMap<String, String>())
    var editing by mutableStateOf<String?>(null)
    private val offers = mutableMapOf<Pair<String, DiscountPayment>, OfferForm>()
    private val detours = mutableMapOf<String, MutableState<String>>()

    /** The price near the driver belongs to one payment condition. */
    fun choose(next: DiscountPayment) {
        if (next == payment) return
        payment = next
        near = ""
    }

    /** The discount belongs to one payment condition; the distance to the station does not. */
    fun offer(station: String): OfferForm = offers.getOrPut(station to payment) {
        OfferForm(detours.getOrPut(station) { mutableStateOf("") })
    }

    /** Closes the sheet and keeps what was typed. */
    fun close() {
        open = false
        editing = null
    }
}

/** The offer being typed for one station and payment condition. */
internal class OfferForm(detour: MutableState<String>) {
    var byBrand by mutableStateOf(false)
    var percent by mutableStateOf(false)
        private set
    var amount by mutableStateOf("")
    var expiry by mutableStateOf("")
    var extra by detour

    /** Centavos and percent are different numbers. */
    fun choosePercent(next: Boolean) {
        if (next == percent) return
        percent = next
        amount = ""
    }
}
