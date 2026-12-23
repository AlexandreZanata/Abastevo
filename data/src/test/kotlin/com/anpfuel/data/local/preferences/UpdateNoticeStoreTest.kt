package com.anpfuel.data.local.preferences

import android.content.Context
import android.content.SharedPreferences
import io.mockk.every
import io.mockk.mockk
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class UpdateNoticeStoreTest {

    @Test
    fun `the day survives a restart`() {
        val saved = mutableMapOf<String, Long>()
        val editor = mockk<SharedPreferences.Editor>(relaxed = true)
        every { editor.putLong(any(), any()) } answers { saved[firstArg()] = secondArg(); editor }
        val prefs = mockk<SharedPreferences>()
        every { prefs.edit() } returns editor
        every { prefs.contains(any()) } answers { firstArg<String>() in saved }
        every { prefs.getLong(any(), any()) } answers { saved.getValue(firstArg()) }
        val context = mockk<Context>()
        every { context.getSharedPreferences("update_notice", Context.MODE_PRIVATE) } returns prefs
        val day = LocalDate.of(2026, 12, 22)

        assertNull(UpdateNoticeStore(context).lastShown())
        UpdateNoticeStore(context).recordShown(day)
        assertEquals(day, UpdateNoticeStore(context).lastShown())
    }
}
