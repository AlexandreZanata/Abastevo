package com.anpfuel.app.push

import android.content.Context

/** SharedPreferences are excluded from OS backup, so a restored device starts off the topic. */
class WeekNoticeTopicPrefs(context: Context) : WeekNoticeTopicState {
    private val prefs = context.getSharedPreferences("anp_week_push", Context.MODE_PRIVATE)

    override fun joinedAtMillis(): Long? = if (prefs.contains(KEY)) prefs.getLong(KEY, 0L) else null

    override fun setJoinedAtMillis(value: Long?) {
        prefs.edit().apply { if (value == null) remove(KEY) else putLong(KEY, value) }.apply()
    }

    private companion object {
        const val KEY = "joined_at_millis"
    }
}
