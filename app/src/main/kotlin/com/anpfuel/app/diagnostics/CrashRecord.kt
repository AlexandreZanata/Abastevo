package com.anpfuel.app.diagnostics

internal const val DAY_MS = 86_400_000L

private val symbol = Regex("[A-Za-z_$][A-Za-z0-9_$.]{0,127}")
private val method = Regex("[A-Za-z_$][A-Za-z0-9_$-]{0,79}|<init>|<clinit>")

internal fun crashFrames(error: Throwable): List<String> =
    error.stackTrace.asSequence().filter {
        symbol.matches(it.className) && method.matches(it.methodName)
    }.take(24).map {
        "${it.className}.${it.methodName}:${it.lineNumber.coerceIn(0, 999999)}"
    }.toList()

internal fun offerCrash(now: Long, exit: Long, lastOffer: Long): Boolean =
    exit > 0 && now - exit in 0 until DAY_MS && exit > lastOffer &&
        (lastOffer == 0L || now - lastOffer >= DAY_MS)

/** Do not associate a previous managed trace with a newer native crash. */
internal fun matchesManagedExit(written: Long, exit: Long?, native: Boolean): Boolean =
    written > 0 && (exit == null || written > exit || (!native && exit - written < 60_000L))

internal fun currentInstallExit(exit: Long, lastUpdate: Long): Boolean =
    lastUpdate > 0 && exit >= lastUpdate

internal fun cleanPending(file: java.io.File, now: Long, enabled: Boolean) {
    if (file.exists() && (!enabled || !offerCrash(now, file.lastModified(), 0L))) file.delete()
}
