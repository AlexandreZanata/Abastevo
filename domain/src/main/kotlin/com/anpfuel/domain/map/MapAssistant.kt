package com.anpfuel.domain.map

import java.text.Normalizer
import java.util.Locale

/** Only known, selectable map pins enter the local matcher. */
data class AssistantPin(
    val uuid: String,
    val name: String,
    val legalName: String?,
    val fuel: Boolean,
    val charging: Boolean,
)

/** B-BR-MAP-ASSIST-01. Never interpret an assistant reply as a location or action. */
object MapAssistant {
    const val MAX_REPLY_LENGTH = 96
    private const val LIMIT = 5
    private val cityLabel = Regex("""\p{L}[\p{L} '’\-]*\p{L}(?: ?/ ?[A-Z]{2})?""")
    /** The signs that names in the public station register use, plus accents typed as separate marks. */
    private val placeLabel = Regex("""[\p{L}\p{M}0-9 '’`´&.,/()ºª+\-]{2,80}""")
    /** Shapes of a web address. No name in the public station register has one. */
    private val link = Regex("""(?i)\bwww\.\p{L}|\.(?:com|net|org|gov)\.br\b|\p{L}\.\p{L}{2,}/""")
    private val marks = Regex("""\p{M}+""")
    private val separators = Regex("""[^\p{L}0-9]+""")

    fun city(label: String, consent: Boolean): String? =
        label.takeIf { consent && it.length in 2..65 && cityLabel.matches(it) }

    /** The place name in a reply, without the full stop of a sentence, or null for malformed input. */
    fun placeName(raw: String): String? {
        if (raw.length > MAX_REPLY_LENGTH) return null
        val text = raw.trim(' ').removePrefix("ABAST:").trimStart(' ').trimEnd(' ', '.', ',')
        // The city search compares characters, so an accent typed as a separate mark is joined to its letter.
        val name = Normalizer.normalize(text, Normalizer.Form.NFC)
        return name.takeIf { placeLabel.matches(it) && it.count(Char::isLetter) >= 2 && !link.containsMatchIn(it) }
    }

    /** The same name as most of the public station register writes it. */
    fun withoutAccents(name: String): String = Normalizer.normalize(name, Normalizer.Form.NFD).replace(marks, "")

    /** Null means malformed input. Empty means no matching pin on the loaded map. */
    fun lookup(raw: String, service: MapService, pins: Sequence<AssistantPin>): List<String>? {
        val key = normalize(placeName(raw) ?: return null)
        val exact = mutableListOf<String>()
        val partial = mutableListOf<String>()
        for (pin in pins) {
            val eligible = when (service) {
                MapService.FUEL -> pin.fuel
                MapService.CHARGING -> pin.charging
            }
            if (!eligible) continue
            val title = normalize(pin.name)
            val legal = pin.legalName?.let(::normalize).orEmpty()
            when {
                key == title || key == legal -> exact.add(pin.uuid)
                partial.size < LIMIT && (" $key " in " $title " || " $key " in " $legal ") ->
                    partial.add(pin.uuid)
            }
            if (exact.size == LIMIT) break
        }
        return (exact + partial).take(LIMIT)
    }

    private fun normalize(value: String): String =
        withoutAccents(value)
            .lowercase(Locale.ROOT)
            .replace(separators, " ")
            .trim()
}
