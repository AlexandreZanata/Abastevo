package com.anpfuel.maps.engine

import android.content.Context

interface MapCameraStore {
    fun load(): MapCamera?
    fun save(camera: MapCamera)
}

class SharedPreferencesMapCameraStore(context: Context) : MapCameraStore {
    // Earlier versions could store the engine's view from before its first frame,
    // also after a swipe had moved it to a point that looks ordinary. What they
    // stored is therefore not read (B-BR-MAP-OPEN-01).
    private val prefs = context.applicationContext.getSharedPreferences("abastevo_map_view", Context.MODE_PRIVATE)
    override fun load(): MapCamera? {
        if (!prefs.contains("lat") || !prefs.contains("lon") || !prefs.contains("zoom")) return null
        val lat = prefs.getFloat("lat", Float.NaN).toDouble()
        val lon = prefs.getFloat("lon", Float.NaN).toDouble()
        val zoom = prefs.getInt("zoom", -1)
        if (zoom !in 0..22) return null
        return MapCamera(lat, lon, zoom).takeIf { it.isOnMap }
    }
    override fun save(camera: MapCamera) {
        if (!camera.isOnMap) return
        prefs.edit().putFloat("lat", camera.latitude.toFloat())
            .putFloat("lon", camera.longitude.toFloat())
            .putInt("zoom", camera.zoom).apply()
    }
}
