package com.anpfuel.domain.repository

import com.anpfuel.domain.premium.AdRewardRead
import com.anpfuel.domain.premium.AdTicketIssue

/**
 * Rewarded-ad tickets and the ad offer (B-BR-ADS-02/04). Both calls prove the
 * live session of [owner]; a ticket request is also signed by the device key
 * bound to that account, and [operationId] makes its retry return the same
 * ticket. Nothing here grants Premium: only the server's SSV credit does.
 */
interface AdRewardGateway {
    suspend fun offer(owner: String, ticketId: String? = null): AdRewardRead

    suspend fun issueTicket(owner: String, operationId: String): AdTicketIssue
}
