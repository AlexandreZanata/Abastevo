package com.anpfuel.data.local.preferences

import android.content.Context
import dagger.hilt.android.qualifiers.ApplicationContext
import java.time.LocalDate
import javax.inject.Inject
import javax.inject.Singleton

/** B-BR-UPDATE-01: the last day the update notice was shown. Stays on the device. */
@Singleton
class UpdateNoticeStore @Inject constructor(@ApplicationContext context: Context) {

    private val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    fun lastShown(): LocalDate? =
        if (prefs.contains(KEY_LAST_SHOWN)) LocalDate.ofEpochDay(prefs.getLong(KEY_LAST_SHOWN, 0)) else null

    fun recordShown(today: LocalDate) {
        prefs.edit().putLong(KEY_LAST_SHOWN, today.toEpochDay()).apply()
    }

    private companion object {
        const val PREFS_NAME = "update_notice"
        const val KEY_LAST_SHOWN = "last_shown"
    }
}
