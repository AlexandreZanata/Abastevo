package com.anpfuel.app.ui.forum

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class ForumShareTest {
    private val site = "https://abastevo.com.br/"

    @Test
    fun `share keeps public text and adds only the forum and homepage`() {
        assertEquals(
            "Etanol ou gasolina?\n\nCompare o custo por km.\n\nFórum Abastevo · $site",
            forumShareText("Etanol ou gasolina?", "Compare o custo por km.", "Fórum Abastevo", site),
        )
    }

    @Test
    fun `empty excerpt leaves a single separator before the localized source`() {
        assertEquals(
            "Fuel prices\n\nAbastevo Forum · $site",
            forumShareText("Fuel prices", "  \n", "Abastevo Forum", site),
        )
    }

    @Test
    fun `a homepage in the post is not appended twice`() {
        assertEquals(
            "Precios\n\nConsulta $site\n\nForo Abastevo",
            forumShareText("Precios", "Consulta $site", "Foro Abastevo", site),
        )
    }
}
