package com.anpfuel.data.local.preferences

import com.anpfuel.domain.energy.HomeEnergyChoice
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class HomeEnergyChoicePreferenceStoreTest {

    @Test
    fun `keeps the distributor and the bill value and drops a corrupt one`() {
        val values = mutableMapOf<String, String?>()
        val store = HomeEnergyChoicePreferenceStore(values::get, values::putAll)

        assertEquals(HomeEnergyChoice(null, null), store.load())
        store.save(HomeEnergyChoice("copel", 9_500))
        assertEquals(HomeEnergyChoice("copel", 9_500), store.load())
        store.save(HomeEnergyChoice("copel", null))
        assertEquals(HomeEnergyChoice("copel", null), store.load())
        values["bill_e4"] = "abc"
        assertEquals(HomeEnergyChoice("copel", null), store.load())
    }
}
