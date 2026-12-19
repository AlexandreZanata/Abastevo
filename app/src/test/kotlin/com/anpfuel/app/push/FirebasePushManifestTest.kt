package com.anpfuel.app.push

import com.anpfuel.app.BuildConfig
import android.content.Context
import io.mockk.mockk
import java.nio.file.Path
import kotlin.io.path.readText
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Assumptions.assumeTrue
import org.junit.jupiter.api.Test

/** ADR-029: Firebase never starts by itself and no token exists before the device joins. */
class FirebasePushManifestTest {

    private val manifest = Path.of(System.getProperty("user.dir")).resolve("src/main/AndroidManifest.xml").readText()
        .replace(Regex("\\s+"), " ")

    @Test
    fun `the automatic Firebase start is removed`() {
        assertTrue(
            Regex("""<provider android:name="com\.google\.firebase\.provider\.FirebaseInitProvider"[^>]*tools:node="remove"""").containsMatchIn(manifest),
        )
    }

    @Test
    fun `messaging auto-init and BigQuery export stay off`() {
        assertTrue(manifest.contains("""android:name="firebase_messaging_auto_init_enabled" android:value="false""""))
        assertTrue(manifest.contains("""android:name="delivery_metrics_exported_to_big_query_enabled" android:value="false""""))
    }

    @Test
    fun `the messaging service is private and handles only FCM events`() {
        val service = Regex("""<service android:name="\.push\.AnpWeekMessagingService"(.*?)</service>""").find(manifest)?.groupValues?.get(1)
        requireNotNull(service) { "AnpWeekMessagingService is not declared" }
        assertTrue(service.contains("""android:exported="false""""))
        assertTrue(service.contains("com.google.firebase.MESSAGING_EVENT"))
    }

    @Test
    fun `no analytics or crash reporting component is declared`() {
        for (product in listOf("firebase.analytics", "crashlytics")) assertFalse(manifest.contains(product), product)
    }

    @Test
    fun `the advertising ID permissions appear only as removals`() {
        // B-BR-ADS-08: the Mobile Ads SDK declares them; the app removes every one.
        val permissions = Regex("""<uses-permission android:name="([^"]*AD_ID)"([^>]*)>""").findAll(manifest).toList()
        assertTrue(permissions.any { it.groupValues[1] == "com.google.android.gms.permission.AD_ID" })
        for (permission in permissions) {
            assertTrue(permission.groupValues[2].contains("""tools:node="remove""""), permission.groupValues[1])
        }
        assertFalse(Regex("""AD_ID"(?![^>]*tools:node="remove")""").containsMatchIn(manifest))
    }

    @Test
    fun `a build without Firebase values never starts Firebase`() {
        assumeTrue(!BuildConfig.PLAY_STORE_BUILD || BuildConfig.FIREBASE_APP_ID.isEmpty())
        assertNull(FirebaseSetup.options)
        // A strict mock: touching the context would throw.
        assertFalse(FirebaseSetup.ensureStarted(mockk<Context>()))
    }
}
