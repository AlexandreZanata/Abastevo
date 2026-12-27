package com.anpfuel.application.port

import kotlinx.coroutines.flow.Flow

/** A signal for each local notice that arrives, so an open list shows it at once (B-BR-NOTIF-01). */
interface InboxArrivals {
    val arrivals: Flow<Unit>
    val accountChanges: Flow<Unit> get() = kotlinx.coroutines.flow.emptyFlow()
}
