package com.anpfuel.data.roadcost

import android.content.Context

/**
 * JSON catalogs shipped with the app for the first run without network. The
 * map engine needs its own `.json` files stored without compression, so these
 * use another extension and stay about nine times smaller in the APK.
 */
internal object ShippedRoadCosts {
    fun asset(name: String) = "road-costs/$name.seed"

    fun read(context: Context, name: String): String =
        context.assets.open(asset(name)).bufferedReader().use { it.readText() }
}
