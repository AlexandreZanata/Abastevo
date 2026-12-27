package com.anpfuel.data.local.saved

import android.content.Context
import android.content.SharedPreferences
import org.json.JSONObject

/** Where the app keeps the plan of an interrupted trip: the points of the route and the account that asked for it. */
object InterruptedRoutePlan {
    const val PREFS = "guidance_recovery"
    const val KEY = "owner_bound_request"

    /** Removes the plan of [account] and of nobody else. False when the device kept it. */
    fun erase(context: Context, account: String): Boolean =
        erase(context.getSharedPreferences(PREFS, Context.MODE_PRIVATE), account)

    internal fun erase(prefs: SharedPreferences, account: String): Boolean {
        val plan = prefs.getString(KEY, null) ?: return true
        val owner = runCatching { JSONObject(plan).getString("owner") }.getOrNull()
        return owner != null && owner != account || prefs.edit().remove(KEY).commit()
    }
}
