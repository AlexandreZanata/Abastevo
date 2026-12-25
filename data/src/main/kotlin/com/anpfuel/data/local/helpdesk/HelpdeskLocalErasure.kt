package com.anpfuel.data.local.helpdesk

/**
 * Privacy cleanup seam called by [com.anpfuel.data.repository.OwnerLocalErasure] on logout/erasure.
 * The app binds it: drafts and screen recordings live there, besides the files of this module.
 */
fun interface HelpdeskLocalErasure {
    suspend fun clear()
}
