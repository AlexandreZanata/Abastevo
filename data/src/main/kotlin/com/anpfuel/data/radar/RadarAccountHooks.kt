package com.anpfuel.data.radar

import com.anpfuel.application.portable.AuthAccountApi
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.portable.PortableAuth

/** B-BR-NOTIF-11: the background check belongs to the signed-in account, so it starts and stops with it. */
class RadarSessionStore(
    private val delegate: AuthSessionStore,
    private val onAccountChange: () -> Unit,
) : AuthSessionStore by delegate {

    override fun save(session: PortableAuth.Session) {
        val before = delegate.load()?.accountId
        delegate.save(session)
        if (before != session.accountId) accountChanged()
    }

    override fun clear() {
        delegate.clear()
        accountChanged()
    }

    private fun accountChanged() {
        // The radar never blocks signing in or out. A check left behind finds no radar and asks nothing.
        runCatching(onAccountChange)
    }
}

/** B-BR-NOTIF-11: signing out keeps the radars hidden on the device; erasing the account removes them. */
class RadarErasingAccountApi(
    private val delegate: AuthAccountApi,
    private val erase: (accountId: String) -> Unit,
) : AuthAccountApi by delegate {

    override fun deleteAccount(session: PortableAuth.Session): AuthApiResult<Unit> {
        val result = delegate.deleteAccount(session)
        if (result is AuthApiResult.Ok) runCatching { erase(session.accountId) }
        return result
    }
}
