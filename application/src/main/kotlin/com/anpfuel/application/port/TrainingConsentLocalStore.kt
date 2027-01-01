package com.anpfuel.application.port

import com.anpfuel.domain.model.ContributionScope
import com.anpfuel.domain.repository.TrainingConsentLocalState

/** Atomic, synchronous durable journal, scoped by account+key and exact origin. */
interface TrainingConsentLocalStore {
    fun load(scope: ContributionScope): TrainingConsentLocalState
    fun update(scope: ContributionScope, change: (TrainingConsentLocalState) -> TrainingConsentLocalState): TrainingConsentLocalState
}

/** A failure to read consent suppresses the optional evaluation without affecting photo submission. */
fun TrainingConsentLocalStore.permitsPhotoEvaluation(scope: ContributionScope, revision: Long): Boolean =
    runCatching { load(scope).permitsPhotoEvaluation(revision) }.getOrDefault(false)
