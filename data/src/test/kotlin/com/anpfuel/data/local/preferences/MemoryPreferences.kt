package com.anpfuel.data.local.preferences

import android.content.SharedPreferences
import io.mockk.every
import io.mockk.mockk

/** Preferences in memory. [writable] false is a device that refuses to store a change. */
internal class MemoryPreferences {
    val stored = mutableMapOf<String, Any?>()
    var writable = true

    val prefs = mockk<SharedPreferences> {
        every { all } answers { stored.toMap() }
        every { getString(any(), any()) } answers { stored[firstArg()] as String? ?: secondArg() }
        every { getStringSet(any(), any()) } answers {
            @Suppress("UNCHECKED_CAST")
            stored[firstArg()] as Set<String>? ?: secondArg()
        }
        every { edit() } answers { editor() }
    }

    private fun editor() = mockk<SharedPreferences.Editor> {
        val editor = this
        val changes = mutableListOf<() -> Unit>()
        every { putString(any(), any()) } answers { change(changes, firstArg(), secondArg<String?>()); editor }
        every { putStringSet(any(), any()) } answers { change(changes, firstArg(), secondArg<Set<String>?>()?.toSet()); editor }
        every { remove(any()) } answers { change(changes, firstArg(), null); editor }
        every { commit() } answers { if (writable) changes.forEach { it() }; writable }
    }

    private fun change(changes: MutableList<() -> Unit>, key: String, value: Any?) {
        changes += { if (value == null) stored.remove(key) else stored[key] = value }
    }
}
