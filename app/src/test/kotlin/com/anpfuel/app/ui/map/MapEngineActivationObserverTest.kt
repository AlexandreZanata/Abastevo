package com.anpfuel.app.ui.map

import com.anpfuel.maps.engine.MapEngine
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-MAP-NATIVE-SYNC-01. Only the engine knows the difference between cold and still constructing. */
@OptIn(ExperimentalCoroutinesApi::class)
class MapEngineActivationObserverTest {
    @Test fun aColdOrBusyEngineStillOwnsThePublicationDecision() = runTest {
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val engine = mockk<MapEngine>()
            every { engine.isInitialized() } returns false
            every { engine.beginMapPublication() } returnsMany listOf(false, true)
            every { engine.finishMapPublication() } returnsMany listOf(true, false)
            val observer = MapEngineActivationObserver(engine)
            val first = runCatching { observer.beforeActivation() }
            assertTrue(first.exceptionOrNull() is java.io.IOException)
            assertEquals("native-map-readers-busy", first.exceptionOrNull()?.message)
            observer.afterActivation()
            observer.beforeActivation()
            val second = runCatching { observer.afterActivation() }
            assertTrue(second.exceptionOrNull() is java.io.IOException)
            assertEquals("native-map-reload-failed", second.exceptionOrNull()?.message)
            verify(exactly = 2) { engine.beginMapPublication() }
            verify(exactly = 2) { engine.finishMapPublication() }
            verify(exactly = 0) { engine.isInitialized() }
        } finally {
            Dispatchers.resetMain()
        }
    }
}
