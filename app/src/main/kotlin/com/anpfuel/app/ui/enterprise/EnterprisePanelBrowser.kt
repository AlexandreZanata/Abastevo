package com.anpfuel.app.ui.enterprise

/** Browser handoff has no way to encode a member, company, invitation or signed session. */
internal object EnterprisePanelBrowser {
    const val URL = "https://abastevo.com.br/empresas/"
    enum class Result { OPENED, UNAVAILABLE, STALE }

    fun open(canOpen: () -> Boolean, launch: (String) -> Unit): Result {
        if (!canOpen()) return Result.STALE
        return try {
            launch(URL)
            Result.OPENED
        } catch (_: RuntimeException) {
            // Missing or restricted browser. Keep exception text out of UI and logs.
            Result.UNAVAILABLE
        }
    }
}
