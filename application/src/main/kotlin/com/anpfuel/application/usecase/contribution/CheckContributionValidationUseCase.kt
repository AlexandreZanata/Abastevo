package com.anpfuel.application.usecase.contribution

import com.anpfuel.domain.repository.ContributionOutboxRepository
import com.anpfuel.domain.repository.ContributionRemoteStatus
import com.anpfuel.domain.repository.ContributionSubmissionGateway
import kotlinx.coroutines.CancellationException

/**
 * Asks the server once whether it validated a price that it already took
 * (B-BR-COIN-08: the first validated price makes the visit). It only reads: the
 * worker keeps the queue, its receipts and their rhythm.
 */
class CheckContributionValidationUseCase(
    private val outbox: ContributionOutboxRepository,
    private val gateway: ContributionSubmissionGateway,
) {
    /** True when one of [commandIds] is valid; a price that did not arrive, a refusal and a failure are not. */
    suspend operator fun invoke(commandIds: List<String>): Boolean {
        for (id in commandIds) {
            val status = try {
                status(id)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                return false
            }
            when (status) {
                ContributionRemoteStatus.VALIDATED -> return true
                // One question at a time: the prices of one photo are decided together.
                ContributionRemoteStatus.RECEIVED, ContributionRemoteStatus.VALIDATING -> return false
                else -> Unit
            }
        }
        return false
    }

    private suspend fun status(commandId: String): ContributionRemoteStatus? {
        val receipt = outbox.receipt(commandId) ?: return null
        if (receipt.status != ContributionRemoteStatus.RECEIVED && receipt.status != ContributionRemoteStatus.VALIDATING) return receipt.status
        return gateway.refresh(receipt, outbox.loadPayload(commandId) ?: return null).status
    }
}
