package com.anpfuel.app.ui.map

import com.anpfuel.data.map.MapActivationObserver
import com.anpfuel.maps.engine.MapEngine
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** B-BR-MAP-NATIVE-SYNC-01: detach lazy native readers before publication. */
@Singleton
class MapEngineActivationObserver @Inject constructor(
    private val engine: MapEngine,
) : MapActivationObserver {
    override suspend fun beforeActivation() = withContext(Dispatchers.Main.immediate) {
        // The worker retries transient failures without losing its verified package.
        if (!engine.beginMapPublication()) throw IOException("native-map-readers-busy")
    }

    override suspend fun afterActivation() = withContext(Dispatchers.Main.immediate) {
        if (!engine.finishMapPublication()) throw IOException("native-map-reload-failed")
    }
}
