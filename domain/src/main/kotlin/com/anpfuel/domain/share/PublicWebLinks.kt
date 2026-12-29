package com.anpfuel.domain.share

import com.anpfuel.domain.valueobject.BrazilianState
import java.text.Normalizer
import java.util.Locale

/**
 * B-BR-SHARE-01: the only web URLs the app shares. They carry no query string,
 * account, location or tracking parameter.
 */
object PublicWebLinks {
    const val ORIGIN = "https://abastevo.com.br"

    private val canonicalId = Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")

    /** `/postos/{id}/` for a canonical station UUID, or null for any other identity. */
    fun station(stationId: String): String? =
        stationId.takeIf { canonicalId.matches(it) }?.let { "$ORIGIN/postos/${it.lowercase(Locale.ROOT)}/" }

    /** B-BR-SHARE-07. A browser destination, separate from the shared canonical link. */
    fun stationHistory(stationId: String, language: String): String? {
        val id = stationId.takeIf { canonicalId.matches(it) }?.lowercase(Locale.ROOT) ?: return null
        val route = when (language) {
            "en" -> "en/stations"
            "es" -> "es/estaciones"
            else -> "postos"
        }
        return "$ORIGIN/$route/$id/#anp-history"
    }

    /** `/precos/{uf}/{slug}/`, or null without a known state or a name that yields a slug. */
    fun city(uf: String?, municipality: String?): String? {
        val state = uf?.trim()?.uppercase(Locale.ROOT)?.let(BrazilianState::fromAbbreviation) ?: return null
        val slug = slug(municipality.orEmpty()).ifEmpty { return null }
        return "$ORIGIN/precos/${state.abbreviation.lowercase(Locale.ROOT)}/$slug/"
    }

    /**
     * D-SEO-01, as the portal generator's `slugify`: NFD, drop combining marks and
     * apostrophes, lowercase, every run outside `[a-z0-9]` becomes one `-`, trimmed.
     */
    fun slug(value: String): String {
        val out = StringBuilder()
        var dash = false
        Normalizer.normalize(value, Normalizer.Form.NFD).codePoints().forEach { raw ->
            if (Character.getType(raw) == Character.NON_SPACING_MARK.toInt() || raw == '\''.code || raw == '\u2019'.code) {
                return@forEach
            }
            val c = Character.toLowerCase(raw)
            if (c in 'a'.code..'z'.code || c in '0'.code..'9'.code) {
                if (dash && out.isNotEmpty()) out.append('-')
                dash = false
                out.appendCodePoint(c)
            } else {
                dash = true
            }
        }
        return out.toString()
    }
}
