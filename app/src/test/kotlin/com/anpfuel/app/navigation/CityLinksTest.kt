package com.anpfuel.app.navigation

import java.nio.file.Path
import kotlin.io.path.readText
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CityLinksTest {
    @Test fun eachCityAndFuelCityPatternHasOneRouteWithOrWithoutTrailingSlash() {
        val prefixes = listOf("", "gasolina-comum/", "gasolina-aditivada/", "gasolina-premium/", "etanol/",
            "diesel-s10/", "diesel-s500/", "gnv/", "glp/")
        val manifest = Path.of(System.getProperty("user.dir"), "src/main/AndroidManifest.xml").readText()
        for (prefix in prefixes) {
            val pattern = "/precos/$prefix../..*"
            assertTrue(manifest.contains("android:pathPattern=\"$pattern\""), pattern)
        }
        val expected = prefixes.flatMap { prefix ->
            val url = "https://abastevo.com.br/precos/$prefix{uf}/{slug}"
            listOf(url, "$url/")
        }
        assertEquals(expected.sorted(), cityLinkPatterns.sorted())
    }
}
