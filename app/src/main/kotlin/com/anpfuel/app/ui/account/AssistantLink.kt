package com.anpfuel.app.ui.account

/** Public destinations only. The app never supplies identity, key, session or consent. */
internal enum class AssistantLink(val url: String) {
    GUIDE("https://abastevo.com.br/ia/"),
    CONNECTIONS("https://www.abastevo.com.br/conectar/"),
    ;

    fun open(launch: (String) -> Unit): Boolean = try {
        launch(url)
        true
    } catch (_: RuntimeException) {
        // Missing or restricted browser. Never expose the platform error or its details.
        false
    }
}
