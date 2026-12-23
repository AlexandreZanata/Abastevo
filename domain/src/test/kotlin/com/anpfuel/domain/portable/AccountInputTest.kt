package com.anpfuel.domain.portable

import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class AccountInputTest {
    @Test
    fun `accepts the addresses people really use`() {
        for (address in listOf(
            "case-01@example.invalid", " case@example.com.br ", "first.last+fuel@sub.example.com",
            "a@b.co", "o'neil@example.com", "1234@example.com",
        )) assertTrue(AccountInput.isEmail(address), address)
    }

    @Test
    fun `refuses incomplete or mistyped addresses`() {
        for (address in listOf(
            "", "case", "case@", "@example.com", "case@example", "case@@example.com", "a@b@example.com",
            "case@example..com", "case@.example.com", "case@example.com.", ".case@example.com", "case.@example.com",
            "ca..se@example.com", "case @example.com", "case@exam ple.com", "case@example,com", "<case@example.com>",
            "case@example.com;b", "case@-example.com", "case@example.c", "case@\nexample.com", "a".repeat(65) + "@example.com",
            "case@" + "a".repeat(250) + ".com",
        )) assertFalse(AccountInput.isEmail(address), address)
    }

    @Test
    fun `reads a key however it was copied`() {
        val key = "abcdefgh".repeat(4)
        for (typed in listOf(key, key.uppercase(), key.chunked(4).joinToString("-"), " " + key.chunked(8).joinToString(" ") + "\n", key.chunked(4).joinToString("_"))) {
            assertTrue(AccountInput.isAccountKey(typed), typed)
        }
    }

    @Test
    fun `refuses short, long and impossible keys`() {
        val key = "abcdefgh".repeat(4)
        for (typed in listOf("", key.dropLast(1), key + "a", "nome@exemplo.com") + "ilo01".map { key.dropLast(1) + it } + (key.dropLast(1) + "é")) {
            assertFalse(AccountInput.isAccountKey(typed), typed)
        }
    }
}
