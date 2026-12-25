package com.anpfuel.maps.engine

import android.content.Context
import android.content.SharedPreferences
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/**
 * B-BR-MAP-OPEN-01: opening the map shows the asked city without any tap.
 *
 * Until it has drawn a frame, the native engine answers with the view of an
 * empty screen: latitude 88.26, longitude 320. The app once believed that
 * answer, sent the map there and stored it, and the map stayed blank until the
 * person tapped "my location".
 */
class MapOpensWhereAskedTest {
    private val city = MapCamera(-12.54, -55.71, 13)

    /** What versions before this rule could read, and then store. */
    private val emptyView = doubleArrayOf(88.26, 320.0)
    private val storedByOldVersions = MapCamera(85.05113, 320.0, 13)

    @Test fun `an engine answer that is not a place is no answer`() {
        for (answer in listOf(
            emptyView,
            doubleArrayOf(storedByOldVersions.latitude, storedByOldVersions.longitude),
            doubleArrayOf(0.0, 0.0),
            doubleArrayOf(Double.NaN, -55.71),
            doubleArrayOf(-12.54, -180.1),
            doubleArrayOf(-12.54),
            null,
        )) {
            assertNull(readableCenter(answer), answer?.joinToString().orEmpty())
        }
        assertEquals(MapCenter(-12.54, -55.71), readableCenter(doubleArrayOf(-12.54, -55.71)))
    }

    @Test fun `the city asked for is never replaced by the empty view`() {
        val engine = mockk<MapEngine>(relaxed = true)
        val store = Store(city)
        val vm = MapViewModel(engine, store)
        vm.onEngineReady()
        every { engine.currentCamera() } returns MapCamera(emptyView[0], emptyView[1], 13)
        every { engine.currentCenter() } returns MapCenter(emptyView[0], emptyView[1])

        assertEquals(city, vm.syncCameraFromEngine())
        vm.onHostStop()

        assertEquals(city, vm.state.value.camera)
        assertEquals(city, store.saved)
    }

    @Test fun `a camera stored by an earlier version is not read`() {
        val context = mockk<Context>(relaxed = true) { every { applicationContext } returns this }

        SharedPreferencesMapCameraStore(context)

        // A swipe over the blank map left points such as 85.04, 179.9 or the
        // middle of the Atlantic, which no range check can tell from a real one.
        verify(exactly = 0) { context.getSharedPreferences("abastevo_map_camera", any()) }
    }

    @Test fun `a camera outside the map is neither loaded nor stored`() {
        val values = mutableMapOf("lat" to 85.05113f, "lon" to 320f)
        val prefs = mockk<SharedPreferences>(relaxed = true) {
            every { contains(any()) } returns true
            every { getFloat(any(), any()) } answers { values.getValue(firstArg()) }
            every { getInt("zoom", any()) } returns 13
        }
        val context = mockk<Context> {
            every { applicationContext } returns this
            every { getSharedPreferences(any(), any()) } returns prefs
        }
        val store = SharedPreferencesMapCameraStore(context)

        assertNull(store.load())
        store.save(storedByOldVersions)
        verify(exactly = 0) { prefs.edit() }

        val engine = mockk<MapEngine>(relaxed = true)
        MapViewModel(engine, store).onEngineReady()
        verify(exactly = 0) { engine.setViewport(any(), eq(320.0), any()) }
    }

    private class Store(var saved: MapCamera) : MapCameraStore {
        override fun load(): MapCamera = saved
        override fun save(camera: MapCamera) { saved = camera }
    }
}
