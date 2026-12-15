package com.anpfuel.data.worker

import com.anpfuel.domain.event.DomainEvent
import com.anpfuel.domain.event.SyncJobCompleted
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.repository.DomainEventPublisher

/**
 * Bind only to weekly sync. Standalone station imports also emit SyncJobCompleted
 * but must not trigger the weekly or vehicle alerts.
 */
internal class WeeklyImportEventPublisher(
    private val delegate: DomainEventPublisher,
    private val scheduler: SyncWorkScheduler,
) : DomainEventPublisher {
    override suspend fun publish(event: DomainEvent) {
        delegate.publish(event)
        if (event !is SyncJobCompleted) return
        when (event.payload.outcome) {
            SyncJobOutcome.SUCCESS, SyncJobOutcome.PARTIAL -> scheduler.tryEnqueuePriceDropEvaluation()
            SyncJobOutcome.FAILED, SyncJobOutcome.NO_NEW_DATA -> Unit
        }
    }
}
