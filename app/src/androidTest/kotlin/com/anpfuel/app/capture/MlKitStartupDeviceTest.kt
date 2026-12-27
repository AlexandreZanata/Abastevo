package com.anpfuel.app.capture

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.ocr.MlKitLiveBoardLocator
import java.util.concurrent.Callable
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** No image, camera, account or model download. Exercises real client creation in the product process. */
@RunWith(AndroidJUnit4::class)
class MlKitStartupDeviceTest {
    @Test fun recognizersOpenTogetherWithoutTheStartupProvider() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val pm = context.packageManager
        assertNull(pm.resolveContentProvider(context.packageName + ".mlkitinitprovider", 0))
        val service = ComponentName(context, "com.google.mlkit.common.internal.MlKitComponentDiscoveryService")
        val metadata = pm.getServiceInfo(service, PackageManager.GET_META_DATA).metaData
        for (component in listOf("common.internal.CommonComponentRegistrar", "vision.common.internal.VisionCommonRegistrar",
                "vision.text.internal.TextRegistrar")) {
            assertTrue(metadata.containsKey("com.google.firebase.components:com.google.mlkit.$component"))
        }

        val pool = Executors.newFixedThreadPool(3)
        try {
            val jobs = List(3) { Callable { MlKitLiveBoardLocator.open(context).use { true } } }
            pool.invokeAll(jobs, 30, TimeUnit.SECONDS).forEach { assertTrue(it.get()) }
        } finally {
            pool.shutdownNow()
        }
    }
}
