package com.anpfuel.data.local.preferences

import com.anpfuel.application.usecase.legal.TermsAcceptanceUseCase
import com.anpfuel.application.usecase.legal.TermsStatus
import com.anpfuel.domain.legal.LegalDocuments
import com.anpfuel.domain.model.ContributionScope
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class TermsConsentIsolationTest {
    @Test fun termsDoNotGrantOptionalConsentOrCancelAnOfflineRevocation() {
        val files = mutableMapOf<String, String>()
        fun training() = TrainingConsentStateStore(
            { files[TrainingConsentStateStore.PREFS_NAME] },
            { files[TrainingConsentStateStore.PREFS_NAME] = it; true },
        )
        fun gate() = TermsAcceptanceUseCase(
            TermsAcceptancePrefsStore(
                { files[TermsAcceptancePrefsStore.PREFS_NAME] },
                { raw ->
                    if (raw == null) files.remove(TermsAcceptancePrefsStore.PREFS_NAME)
                    else files[TermsAcceptancePrefsStore.PREFS_NAME] = raw
                    true
                },
            ),
            LegalDocuments("2026-10", "1.0"),
        ) { 1_800_000_000_000L }
        val owner = ContributionScope("account:a:key", "https://test.invalid")
        assertFalse(gate().accept(false))
        assertTrue(files.isEmpty())
        assertTrue(gate().accept(true))
        assertTrue(gate().status.value is TermsStatus.Accepted)
        assertEquals(setOf(TermsAcceptancePrefsStore.PREFS_NAME), files.keys)
        assertNull(training().load(owner).pending)
        assertFalse(training().load(owner).granted)

        val pending = training().update(owner) { it.revoke("synthetic-off") }
        val journal = files.getValue(TrainingConsentStateStore.PREFS_NAME)
        assertTrue(gate().revoke())
        assertTrue(gate().status.value is TermsStatus.Required)
        assertEquals(pending, training().load(owner))
        assertTrue(gate().accept(true))
        assertEquals(journal, files[TrainingConsentStateStore.PREFS_NAME])
        assertEquals(pending, training().load(owner))
    }
}
