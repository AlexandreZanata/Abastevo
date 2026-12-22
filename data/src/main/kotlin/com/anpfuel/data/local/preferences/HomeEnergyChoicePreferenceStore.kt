package com.anpfuel.data.local.preferences

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.domain.energy.HomeEnergyChoice
import com.anpfuel.domain.energy.HomeEnergyChoiceStore
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

/** B-BR-ROAD-10 distributor picked and bill value typed on this device; never sent anywhere. */
@Singleton
class HomeEnergyChoicePreferenceStore internal constructor(
    private val read: (String) -> String?,
    private val write: (Map<String, String?>) -> Unit,
) : HomeEnergyChoiceStore {

    private constructor(prefs: SharedPreferences) : this(
        read = { prefs.getString(it, null) },
        write = { values -> prefs.edit().apply { values.forEach { (key, value) -> putString(key, value) } }.apply() },
    )

    @Inject constructor(@ApplicationContext context: Context) :
        this(context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE))

    override fun load() = HomeEnergyChoice(
        distributorId = read(KEY_DISTRIBUTOR),
        billE4 = read(KEY_BILL)?.toIntOrNull()?.takeIf { it > 0 },
    )

    override fun save(choice: HomeEnergyChoice) {
        write(mapOf(KEY_DISTRIBUTOR to choice.distributorId, KEY_BILL to choice.billE4?.toString()))
    }

    private companion object {
        const val PREFS_NAME = "home_energy"
        const val KEY_DISTRIBUTOR = "distributor_id"
        const val KEY_BILL = "bill_e4"
    }
}
