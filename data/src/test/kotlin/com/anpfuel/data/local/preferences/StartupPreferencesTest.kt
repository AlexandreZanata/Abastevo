package com.anpfuel.data.local.preferences

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.intPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.File
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

class StartupPreferencesTest {
    @TempDir lateinit var directory: File

    private val file get() = File(directory, "startup.preferences_pb")
    private val selected = booleanPreferencesKey("locale_user_selected")
    private val locale = stringPreferencesKey("locale_tag")
    private val week = SurveyWeek.fromIsoDates("2026-10-25", "2026-10-31")

    private fun TestScope.preferences() = PreferenceDataStoreFactory.create(scope = backgroundScope) { file }

    @Test fun staleTypesDoNotInvalidateTheOtherChoices() = runTest {
        val data = preferences()
        data.edit {
            it[locale] = "fr"
            it[selected] = true
            it[intPreferencesKey("preferred_state")] = 7
            it[stringPreferencesKey("allow_map_downloads_on_mobile_data")] = "true"
            it[stringPreferencesKey("sync_public_city_catalog")] = "true"
            it[booleanPreferencesKey("onboarding_completed")] = true
        }
        val store = UserPreferencesDataStore(data)
        val current = store.read()
        assertEquals("fr", current.localeTag)
        assertTrue(current.localeUserSelected)
        assertTrue(current.onboardingCompleted)
        assertNull(current.preferredState)
        assertFalse(current.allowMapDownloadsOnMobileData)
        assertFalse(current.syncPublicCityCatalog)
        assertEquals(current, store.observe().first())
        assertEquals(7, data.data.first()[intPreferencesKey("preferred_state")])
    }

    @Test fun malformedDownloadFlagsAreNotTheDefaultsOfANewInstallation() = runTest {
        val data = preferences()
        val store = UserPreferencesDataStore(data)
        val initial = store.read()
        assertTrue(initial.autoDownloadLatestWeek)
        assertTrue(initial.syncStationDetail)
        data.edit {
            it[stringPreferencesKey("auto_download_latest_week")] = "false"
            it[intPreferencesKey("sync_station_detail")] = 0
        }
        val recovered = store.read()
        assertFalse(recovered.autoDownloadLatestWeek)
        assertFalse(recovered.syncStationDetail)
        assertTrue(recovered.autoSyncOnWifi)
    }

    @Test fun invalidDatesDiscardOnlyTheActiveWeek() = runTest {
        val data = preferences()
        val store = UserPreferencesDataStore(data)
        store.write(UserPreferences(localeTag = "ja", localeUserSelected = true, activeSurveyWeek = week))
        for (end in listOf("invalid", "2026-10-24", "2026-11-01")) {
            data.edit { it[stringPreferencesKey("active_survey_week_end")] = end }
            assertNull(store.read().activeSurveyWeek)
            assertEquals("ja", store.read().localeTag)
        }
        assertEquals(week, store.selectSurveyWeek(week).activeSurveyWeek)
    }

    @Test fun unreadableBytesDoNotTriggerBackgroundDownloadsOrResetTheFile() = runTest {
        val broken = byteArrayOf(10, 127, 1)
        file.writeBytes(broken)
        val store = UserPreferencesDataStore(preferences())
        val snapshot = store.read()
        assertFalse(snapshot.syncPublicCityCatalog)
        assertFalse(snapshot.syncStationDetail)
        assertFalse(snapshot.autoDownloadLatestWeek)
        assertFalse(snapshot.allowMapDownloadsOnMobileData)
        assertTrue(snapshot.autoSyncOnWifi)
        assertTrue(store.observe().toList().isEmpty())
        assertEquals("es", store.startupLocale { "es" })
        assertArrayEquals(broken, file.readBytes())
    }

    @Test fun transientReadFailureDoesNotPublishAFakeCityPolicyAndCanRecover() = runTest {
        val data = preferences()
        val stable = UserPreferences(localeTag = "fr", localeUserSelected = true, syncPublicCityCatalog = true)
        UserPreferencesDataStore(data).write(stable)
        var unreadable = true
        val source = object : DataStore<Preferences> by data {
            override val data = flow {
                if (unreadable) throw IOException("offline fixture")
                emit(data.data.first())
            }
        }
        val store = UserPreferencesDataStore(source)
        assertFalse(store.read().autoDownloadLatestWeek)
        assertTrue(store.observe().toList().isEmpty())
        unreadable = false
        assertTrue(store.read().syncPublicCityCatalog)
        assertEquals("fr", store.read().localeTag)
    }

    @Test fun initialLocaleWritesOnlyTheTwoLocaleKeysAndHonorsLaterManualSelection() = runTest {
        val data = preferences()
        val store = UserPreferencesDataStore(data)
        assertEquals("de", store.startupLocale { "de" })
        assertEquals(setOf(locale, selected), data.data.first().asMap().keys)
        data.edit { it[locale] = "fr" }
        assertEquals("fr", store.startupLocale { error("manual locale must win") })
    }

    @Test fun aConcurrentLanguageAndWeekChoiceWinsAtCommit() = runTest {
        val data = preferences()
        val current = UserPreferencesDataStore(data)
        val racing = object : DataStore<Preferences> by data {
            override suspend fun updateData(transform: suspend (t: Preferences) -> Preferences): Preferences {
                current.write(UserPreferences(localeTag = "ja", localeUserSelected = true, activeSurveyWeek = week))
                return data.updateData(transform)
            }
        }
        assertEquals("ja", UserPreferencesDataStore(racing).startupLocale { "fr" })
        assertEquals(week, current.read().activeSurveyWeek)
        assertEquals("ja", current.read().localeTag)
    }

    @Test fun aFailedInitialWriteUsesDeviceLanguageOnlyInMemory() = runTest {
        val source = preferences()
        val full = object : DataStore<Preferences> by source {
            override suspend fun updateData(transform: suspend (t: Preferences) -> Preferences): Preferences {
                throw IOException("fixture full")
            }
        }
        val store = UserPreferencesDataStore(full)
        assertEquals("de", store.startupLocale { "de" })
        assertTrue(source.data.first().asMap().isEmpty())
        assertTrue(runCatching { store.write(UserPreferences()) }.exceptionOrNull() is IOException)
        assertEquals("ja", UserPreferencesDataStore(source).startupLocale { "ja" })
    }

    @Test fun cancellingTheReadNeverReturnsDefaults() = runTest {
        val source = object : DataStore<Preferences> by preferences() {
            override val data = flow<Preferences> { throw CancellationException("cancelled") }
        }
        val store = UserPreferencesDataStore(source)
        assertTrue(runCatching { store.read() }.exceptionOrNull() is CancellationException)
        assertTrue(runCatching { store.startupLocale { "de" } }.exceptionOrNull() is CancellationException)
    }
}
