package com.anpfuel.data.local.helpdesk

/** Privacy cleanup seam called by [com.anpfuel.data.repository.OwnerLocalErasure] on logout/erasure. */
fun interface HelpdeskLocalErasure {
    suspend fun clear()
}
