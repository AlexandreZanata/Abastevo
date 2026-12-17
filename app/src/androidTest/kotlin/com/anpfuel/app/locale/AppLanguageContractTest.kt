package com.anpfuel.app.locale

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith

/**
 * B-BR-LOCALE-01: each Settings flag opens the app in its own language, whatever
 * the system language is. The release bundle side of the contract is checked by
 * scripts/android/locale_contract.py and play_bundle.py.
 */
@RunWith(AndroidJUnit4::class)
class AppLanguageContractTest {
    private val expected = mapOf(
        AppLocales.PORTUGUESE_BRAZIL_TAG to "Idioma",
        AppLocales.ENGLISH_TAG to "Language",
        AppLocales.SPANISH_TAG to "Idioma",
        AppLocales.FRENCH_TAG to "Langue",
        AppLocales.CHINESE_TAG to "语言",
        AppLocales.RUSSIAN_TAG to "Язык",
        AppLocales.GERMAN_TAG to "Sprache",
        AppLocales.JAPANESE_TAG to "言語",
    )

    @Test
    fun everyFlagResolvesItsOwnStrings() {
        assertEquals(expected.keys, AppLocales.supportedLocaleTags.toSet())
        val app = ApplicationProvider.getApplicationContext<Context>()
        val before = Locale.getDefault()
        try {
            AppLocales.supportedLocaleTags.forEach { tag ->
                val wrapped = AppLocaleApplier.wrap(app, tag)
                assertEquals(tag, expected.getValue(tag), wrapped.getString(R.string.settings_language))
                assertEquals(tag, tag, wrapped.resources.configuration.locales[0].toLanguageTag())
            }
        } finally {
            Locale.setDefault(before)
        }
    }
}
