package com.anpfuel.data.radar

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.portable.PortableAuth

/** B-BR-NOTIF-11: the background check belongs to the signed-in account, so it starts and stops with it. */
class RadarSessionStore(
    private val delegate: AuthSessionStore,
    private val onInboxChange: () -> Unit = {},
    private val onAccountChange: () -> Unit,
) : AuthSessionStore by delegate {

    override fun save(session: PortableAuth.Session) {
        val before = delegate.load()
        delegate.save(session)
        if (before?.accountId != session.accountId || before.familyId != session.familyId) runCatching(onInboxChange)
        if (before?.accountId != session.accountId) accountChanged()
    }

    override fun clear() {
        delegate.clear()
        runCatching(onInboxChange)
        accountChanged()
    }

    private fun accountChanged() {
        // The radar never blocks signing in or out. A check left behind finds no radar and asks nothing.
        runCatching(onAccountChange)
    }
}
