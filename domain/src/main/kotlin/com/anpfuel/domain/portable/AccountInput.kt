package com.anpfuel.domain.portable

/**
 * Checks what a person typed before it is sent (B-BR-FORM-01). They only
 * spare a round trip and explain the mistake: the server still decides.
 */
object AccountInput {
    /** The server's key alphabet leaves out i, l, o, 0 and 1. */
    private const val KEY_ALPHABET = "abcdefghjkmnpqrstuvwxyz23456789"
    const val KEY_LENGTH: Int = 32
    private const val EMAIL_MAX = 254
    private const val EMAIL_LOCAL_MAX = 64
    private const val EMAIL_FORBIDDEN = ",;:<>()[]\\\""

    /** A key as the server reads it: case, spaces, dashes and underscores do not matter. */
    fun isAccountKey(raw: String): Boolean {
        val key = raw.filterNot { it.isWhitespace() || it == '-' || it == '_' }.lowercase()
        return key.length == KEY_LENGTH && key.all { it in KEY_ALPHABET }
    }

    fun isEmail(raw: String): Boolean {
        val address = raw.trim()
        if (address.length > EMAIL_MAX || address.count { it == '@' } != 1) return false
        if (address.any { it.isWhitespace() || it.isISOControl() || it in EMAIL_FORBIDDEN }) return false
        val local = address.substringBefore('@')
        val labels = address.substringAfter('@').split('.')
        return local.length in 1..EMAIL_LOCAL_MAX && local.split('.').none { it.isEmpty() } &&
            labels.size >= 2 && labels.none { it.isEmpty() || it.startsWith('-') || it.endsWith('-') } &&
            labels.last().length >= 2
    }
}
