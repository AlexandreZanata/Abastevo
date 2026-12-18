package com.anpfuel.data.local.preferences

import android.content.Context
import android.content.SharedPreferences
import io.mockk.every
import io.mockk.mockk
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-STORE-15: Premium offer days survive a restart and stay on the device. */
class DriverEngagementStoreTest {

    private val prefs = MemoryPrefs()
    private val context = mockk<Context>().also {
        every { it.getSharedPreferences("driver_engagement", Context.MODE_PRIVATE) } returns prefs
    }
    private val day = LocalDate.of(2026, 12, 18)

    @Test
    fun `offer days and the closed day are kept`() {
        val store = DriverEngagementStore(context)
        assertEquals(0, store.get().premiumOfferDays)
        assertNull(store.get().premiumOfferLastDay)

        store.recordPremiumOfferShown(day)
        store.recordPremiumOfferShown(day)
        store.closePremiumOffer(day)
        store.recordPremiumOfferShown(day.plusDays(30))

        val restarted = DriverEngagementStore(context).get()
        assertEquals(2, restarted.premiumOfferDays)
        assertEquals(day.plusDays(30), restarted.premiumOfferLastDay)
        assertEquals(day, restarted.premiumOfferClosedOn)
        assertEquals(setOf("premium_offer_days", "premium_offer_last", "premium_offer_closed"), prefs.map.keys)
    }

    @Test
    fun `older installs read as never offered`() {
        prefs.map["visit_days"] = 9
        val engagement = DriverEngagementStore(context).get()
        assertEquals(9, engagement.visitDays)
        assertEquals(0, engagement.premiumOfferDays)
        assertNull(engagement.premiumOfferClosedOn)
    }

    private class MemoryPrefs : SharedPreferences {
        val map = mutableMapOf<String, Any?>()
        override fun getAll(): MutableMap<String, *> = map
        override fun getString(key: String?, defValue: String?) = map[key] as String? ?: defValue
        override fun getStringSet(key: String?, defValues: MutableSet<String>?) = defValues
        override fun getInt(key: String?, defValue: Int) = map[key] as Int? ?: defValue
        override fun getLong(key: String?, defValue: Long) = map[key] as Long? ?: defValue
        override fun getFloat(key: String?, defValue: Float) = map[key] as Float? ?: defValue
        override fun getBoolean(key: String?, defValue: Boolean) = map[key] as Boolean? ?: defValue
        override fun contains(key: String?) = map.containsKey(key)
        override fun edit(): SharedPreferences.Editor = Editor()
        override fun registerOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
        override fun unregisterOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit

        inner class Editor : SharedPreferences.Editor {
            private val pending = mutableMapOf<String, Any?>()
            override fun putString(key: String, value: String?) = apply { pending[key] = value }
            override fun putStringSet(key: String, values: MutableSet<String>?) = apply { pending[key] = values }
            override fun putInt(key: String, value: Int) = apply { pending[key] = value }
            override fun putLong(key: String, value: Long) = apply { pending[key] = value }
            override fun putFloat(key: String, value: Float) = apply { pending[key] = value }
            override fun putBoolean(key: String, value: Boolean) = apply { pending[key] = value }
            override fun remove(key: String) = apply { pending[key] = null }
            override fun clear() = apply { map.clear() }
            override fun commit(): Boolean { apply(); return true }
            override fun apply() {
                pending.forEach { (k, v) -> if (v == null) map.remove(k) else map[k] = v }
                pending.clear()
            }
        }
    }
}
