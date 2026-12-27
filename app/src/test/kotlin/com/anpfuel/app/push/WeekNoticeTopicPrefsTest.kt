package com.anpfuel.app.push

import android.content.Context
import android.content.SharedPreferences
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class WeekNoticeTopicPrefsTest {

    /** Minimal in-memory preferences; only what the store uses. */
    private class MemoryPrefs : SharedPreferences {
        val values = mutableMapOf<String, Any?>()
        override fun contains(key: String) = key in values
        override fun getLong(key: String, defValue: Long) = values[key]?.let { it as Long } ?: defValue
        override fun edit(): SharedPreferences.Editor = object : SharedPreferences.Editor {
            val pending = mutableMapOf<String, Any?>()
            val removed = mutableSetOf<String>()
            override fun putLong(key: String, value: Long) = apply { pending[key] = value }
            override fun remove(key: String) = apply { removed += key }
            override fun apply() { removed.forEach(values::remove); values.putAll(pending) }
            override fun commit() = true.also { apply() }
            override fun putString(key: String, value: String?) = this
            override fun putStringSet(key: String, values: MutableSet<String>?) = this
            override fun putInt(key: String, value: Int) = this
            override fun putFloat(key: String, value: Float) = this
            override fun putBoolean(key: String, value: Boolean) = this
            override fun clear() = this
        }
        override fun getAll(): MutableMap<String, *> = values
        override fun getString(key: String, defValue: String?) = defValue
        override fun getStringSet(key: String, defValues: MutableSet<String>?) = defValues
        override fun getInt(key: String, defValue: Int) = defValue
        override fun getFloat(key: String, defValue: Float) = defValue
        override fun getBoolean(key: String, defValue: Boolean) = defValue
        override fun registerOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
        override fun unregisterOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
    }

    @Test
    fun `a malformed marker cannot prevent leaving when permission was revoked`() = runTest {
        val prefs = MemoryPrefs()
        prefs.values["joined_at_millis"] = "legacy"
        val context = mockk<Context>()
        every { context.getSharedPreferences("anp_week_push", Context.MODE_PRIVATE) } returns prefs
        val store = WeekNoticeTopicPrefs(context)
        var joins = 0
        var leaves = 0
        val client = object : WeekNoticeTopicClient {
            override suspend fun join() { joins++ }
            override suspend fun leave() { leaves++ }
        }
        val topic = WeekNoticeTopic(true, { false }, client, store)
        assertEquals(0L, store.joinedAtMillis())
        assertEquals("legacy", prefs.values["joined_at_millis"])
        topic.reconcile()
        assertEquals(0, joins)
        assertEquals(1, leaves)
        assertNull(store.joinedAtMillis())
    }

    @Test
    fun `keeps the join time in private preferences and clears it on leave`() {
        val prefs = MemoryPrefs()
        val context = mockk<Context>()
        every { context.getSharedPreferences("anp_week_push", Context.MODE_PRIVATE) } returns prefs
        val store = WeekNoticeTopicPrefs(context)

        assertNull(store.joinedAtMillis())
        store.setJoinedAtMillis(0L)
        assertEquals(0L, store.joinedAtMillis(), "zero means a token change asked to rejoin, not 'never joined'")
        store.setJoinedAtMillis(1_734_000_000_000L)
        assertEquals(1_734_000_000_000L, WeekNoticeTopicPrefs(context).joinedAtMillis())
        store.setJoinedAtMillis(null)
        assertNull(store.joinedAtMillis())
        assertEquals(emptyMap<String, Any?>(), prefs.values)
    }
}
