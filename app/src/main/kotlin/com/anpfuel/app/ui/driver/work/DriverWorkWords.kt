package com.anpfuel.app.ui.driver.work

/**
 * The stored codes of the driver's work page and the words a driver reads for them, the same as on the iPhone.
 * A text that a driver typed before there were choices is shown as it was typed.
 */
internal object DriverWorkWords {
    const val OTHER = "OTHER"

    val platforms = listOf("UBER" to "Uber", "99" to "99", "INDRIVE" to "inDrive", OTHER to "Outra plataforma")
    val ownerships = listOf("OWNED" to "Próprio", "LEASED" to "Alugado", "FINANCED" to "Financiado")
    val bases = listOf("ODOMETER" to "Odômetro", "GPS_ESTIMATE" to "Estimativa por GPS")
    val periods = listOf("DAILY" to "Diária", "WEEKLY" to "Semanal")
    val services = listOf("OIL" to "Óleo", "TIRES" to "Pneus", "BRAKES" to "Freios", "FILTERS" to "Filtros", OTHER to "Outro")
    private val gaps = listOf(
        "process-recovery" to "o app foi fechado",
        "boot-changed" to "o aparelho foi reiniciado",
        "clock-discontinuity" to "o relógio do aparelho mudou",
        "checkpoint-gap" to "o app ficou em segundo plano",
    )

    fun gap(reason: String): String = read(gaps, reason)

    fun read(words: List<Pair<String, String>>, stored: String): String =
        words.firstOrNull { it.first.equals(stored.trim(), ignoreCase = true) }?.second ?: stored.trim()

    /** The choice that a stored text belongs to, by its code or by its word; the first one when it belongs to none. */
    fun choice(words: List<Pair<String, String>>, stored: String?): String =
        (words.firstOrNull { (code, word) -> stored?.trim().let { code.equals(it, true) || word.equals(it, true) } } ?: words.first()).first

    /** What to store: the code, or the name the driver gave to something outside the list. */
    fun chosen(code: String, name: String): String = name.trim().takeIf { code == OTHER && it.isNotEmpty() } ?: code
}
