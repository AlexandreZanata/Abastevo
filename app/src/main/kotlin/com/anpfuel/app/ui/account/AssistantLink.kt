package com.anpfuel.app.ui.account

import java.util.Locale

/** Public destinations only. The app never supplies identity, key, session or consent. */
internal enum class AssistantLink(private val page: String, private val translations: Map<String, String> = emptyMap()) {
    GUIDE(
        "https://abastevo.com.br/ia/",
        mapOf("en" to "https://abastevo.com.br/en/ai/", "es" to "https://abastevo.com.br/es/ia/"),
    ),
    CONNECTIONS("https://www.abastevo.com.br/conectar/"),
    ;

    /** The page in the language of the app, or in Portuguese when the site has no translation. */
    fun url(locale: Locale): String = translations[locale.language] ?: page

    fun open(locale: Locale, launch: (String) -> Unit): Boolean = try {
        launch(url(locale))
        true
    } catch (_: RuntimeException) {
        // Missing or restricted browser. Never expose the platform error or its details.
        false
    }
}
