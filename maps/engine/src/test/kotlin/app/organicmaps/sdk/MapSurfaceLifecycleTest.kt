package app.organicmaps.sdk

import android.app.Activity
import android.content.ContextWrapper
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import app.organicmaps.sdk.location.LocationHelper
import io.mockk.confirmVerified
import io.mockk.every
import io.mockk.mockk
import io.mockk.verifyOrder
import java.lang.reflect.InvocationTargetException
import java.nio.file.Files
import java.nio.file.Path
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * B-BR-MAP-SURFACE-01. The view is built without its Android constructor, so the code of the lifecycle runs here with a
 * false map. What needs the window itself is in `MapHostLifecycleInstrumentedTest`.
 */
class MapSurfaceLifecycleTest {
    private val surface = Class.forName("app.organicmaps.sdk.MapViewHelper\$LifecycleMapView")
    private val map = mockk<Map>(relaxed = true)
    private val owner = object : LifecycleOwner {
        val registry = LifecycleRegistry.createUnsafe(this)
        override val lifecycle: Lifecycle get() = registry
    }
    private val view = Class.forName("sun.misc.Unsafe").getDeclaredField("theUnsafe").apply { isAccessible = true }.get(null).let { unsafe ->
        unsafe.javaClass.getMethod("allocateInstance", Class::class.java).invoke(unsafe, surface)
    }
    private val observer = Class.forName("app.organicmaps.sdk.MapViewHelper\$LifecycleMapView\$1").getDeclaredConstructor(surface)
        .apply { isAccessible = true }.newInstance(view) as DefaultLifecycleObserver

    init {
        for ((type, name, value) in listOf(Triple(MapView::class.java, "mMap", map), Triple(surface, "owner", owner), Triple(surface, "observer", observer))) {
            type.getDeclaredField(name).apply { isAccessible = true }.set(view, value)
        }
    }

    @Test fun `the map follows start resume pause and stop of its screen`() {
        owner.registry.addObserver(observer)
        for (event in listOf(Lifecycle.Event.ON_CREATE, Lifecycle.Event.ON_START, Lifecycle.Event.ON_RESUME, Lifecycle.Event.ON_PAUSE, Lifecycle.Event.ON_STOP)) {
            owner.registry.handleLifecycleEvent(event)
        }
        verifyOrder { map.onStart(); map.onResume(); map.onPause(); map.onStop() }
        confirmVerified(map)
    }

    @Test fun `a detached surface stops drawing before Android takes its buffers and hears no more`() {
        owner.registry.addObserver(observer)
        owner.registry.currentState = Lifecycle.State.RESUMED
        val detach = surface.getDeclaredMethod("onDetachedFromWindow").apply { isAccessible = true }
        // The view of Android refuses to run on the JVM: all that is done was done before the buffers go.
        assertThrows(InvocationTargetException::class.java) { detach.invoke(view) }
        assertEquals(0, owner.registry.observerCount)
        owner.registry.currentState = Lifecycle.State.CREATED
        owner.registry.currentState = Lifecycle.State.RESUMED
        verifyOrder { map.onStart(); map.onResume(); map.onPause(); map.onStop() }
        confirmVerified(map)
    }

    @Test fun `a screen without a lifecycle is refused by name`() {
        val helper = mockk<LocationHelper>()
        val bare = mockk<Activity>()
        every { bare.baseContext } returns null
        val refusal = assertThrows(IllegalArgumentException::class.java) { MapViewHelper.create(bare, helper) }
        assertEquals("Map surface requires an AndroidX lifecycle host", refusal.message)

        // A wrapper of a screen that has one passes this gate and stops only at the view of Android.
        val screen = mockk<Activity>(moreInterfaces = arrayOf(LifecycleOwner::class))
        val wrapper = mockk<ContextWrapper>()
        every { wrapper.baseContext } returns screen
        val later = assertThrows(Throwable::class.java) { MapViewHelper.create(wrapper, helper) }
        assertFalse(later is IllegalArgumentException, later.toString())
    }

    /** The two calls that need a window: read in the source, and run by the test on a device. */
    @Test fun `the map is created with its view and listens from the moment it is on screen`() {
        val root = generateSequence(Path.of("").toAbsolutePath()) { it.parent }.first { Files.exists(it.resolve("settings.gradle.kts")) }
        val source = String(Files.readAllBytes(root.resolve("maps/engine/src/main/java/app/organicmaps/sdk/MapViewHelper.java")))
            .substringAfter("class LifecycleMapView").replace(Regex("\\s+"), " ")
        assertTrue(source.contains("LifecycleMapView(Context context, LifecycleOwner owner) { super(context); this.owner = owner; getMap().onCreate(false); }"))
        assertTrue(source.contains("void onAttachedToWindow() { super.onAttachedToWindow(); owner.getLifecycle().addObserver(observer); }"))
    }
}
