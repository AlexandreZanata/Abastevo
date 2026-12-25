package com.anpfuel.data.local.helpdesk

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.domain.helpdesk.HelpdeskView
import com.anpfuel.domain.helpdesk.HelpdeskViewStore
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

/**
 * The helpdesk view chosen on this device. A display preference that holds nothing of an account, so
 * sign-out leaves it.
 */
@Singleton
class HelpdeskViewPreferences internal constructor(
    private val preferences: SharedPreferences,
) : HelpdeskViewStore {

    @Inject constructor(@ApplicationContext context: Context) :
        this(context.getSharedPreferences(NAME, Context.MODE_PRIVATE))

    override fun load(): HelpdeskView {
        val stored = preferences.getString(KEY, null)
        return HelpdeskView.entries.firstOrNull { it.name == stored } ?: HelpdeskView.CONVERSA
    }

    override fun save(view: HelpdeskView) = preferences.edit().putString(KEY, view.name).apply()

    private companion object {
        const val NAME = "helpdesk"
        const val KEY = "view"
    }
}
