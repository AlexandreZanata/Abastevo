package com.anpfuel.application.sync

import com.anpfuel.domain.repository.SyncJobRepository
import com.anpfuel.domain.rule.SyncJobConcurrencyRule
import com.anpfuel.domain.state.SyncJobState
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/**
 * Serializes UC-001 and UC-007 runs so concurrent callers cannot corrupt [SyncJobState] (BR-015).
 */
class SyncExecutionLock {

    private val mutex = Mutex()

    /** A caller cancelled in the queue never touches the active owner's persisted state. */
    internal suspend fun <T> withJob(repository: SyncJobRepository, run: suspend () -> T): T = withLock {
        restoreIdle(repository)
        SyncJobConcurrencyRule.validateCanStartSync(repository.getCurrentState())
        try {
            run()
        } catch (failure: Exception) {
            // Keep the lock until the interrupted job has been cleared, even on cancellation.
            // A failed write must not replace the original failure or turn it into a success.
            try {
                withContext(NonCancellable) { restoreIdle(repository) }
            } catch (cleanup: Exception) {
                failure.addSuppressed(cleanup)
            }
            throw failure
        }
    }

    private suspend fun restoreIdle(repository: SyncJobRepository) {
        val current = repository.getCurrentState()
        val recovered = if (current.isTerminal) {
            current.transitionTo(SyncJobState.IDLE)
        } else {
            SyncJobConcurrencyRule.recoverOrphanedActiveState(current)
        }
        if (current != recovered) repository.saveState(recovered)
    }

    suspend fun <T> withLock(block: suspend () -> T): T = mutex.withLock { block() }
}
