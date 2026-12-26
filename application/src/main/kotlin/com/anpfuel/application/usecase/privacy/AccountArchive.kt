package com.anpfuel.application.usecase.privacy

import com.anpfuel.domain.portable.PortableAuth
import java.io.IOException
import java.io.OutputStream

/** B-BR-EXP-12. The page holds only status and a reference, never the document or session credentials. */
sealed interface ArchiveState {
    data object Off : ArchiveState
    data object Available : ArchiveState
    data object Pending : ArchiveState
    data object Failed : ArchiveState
    data object Expired : ArchiveState
    data object Limited : ArchiveState
    data object SignIn : ArchiveState
    data object Unavailable : ArchiveState
    data object Saved : ArchiveState
    class Ready(val id: String, val size: Int, val sha256: String) : ArchiveState
}

interface ArchiveGateway {
    fun check(session: PortableAuth.Session, create: Boolean): ArchiveState

    /** Deliver only a verified file, to a newly created user-selected destination. */
    fun download(
        session: PortableAuth.Session,
        file: ArchiveState.Ready,
        open: () -> OutputStream,
        current: () -> Boolean,
    ): ArchiveState
}

/** The gateway and session reader belong to the same immutable API environment. Run on the IO dispatcher. */
class AccountArchive(
    private val gateway: ArchiveGateway,
    private val currentSession: () -> PortableAuth.Session?,
) {
    class Ticket internal constructor(
        internal val account: String,
        internal val family: String,
        val state: ArchiveState,
    ) {
        internal fun matches(session: PortableAuth.Session?) =
            session != null && account == session.accountId && family == session.familyId

        internal fun withState(next: ArchiveState) = Ticket(account, family, next)
    }

    fun status(owner: String): Ticket? {
        val session = currentSession()?.takeIf { it.accountId == owner } ?: return null
        val state = gateway.check(session, create = false)
        return Ticket(owner, session.familyId, state).takeIf { it.matches(currentSession()) }
    }

    fun request(ticket: Ticket): Ticket? {
        if (ticket.state !in setOf(ArchiveState.Available, ArchiveState.Expired, ArchiveState.Failed)) return null
        val session = currentSession()?.takeIf(ticket::matches) ?: return null
        val next = gateway.check(session, create = true)
        return ticket.withState(next).takeIf { it.matches(currentSession()) }
    }

    fun save(ticket: Ticket, open: () -> OutputStream, active: () -> Boolean = { true }): Ticket {
        val file = ticket.state as? ArchiveState.Ready ?: return ticket
        val session = currentSession()?.takeIf(ticket::matches) ?: return ticket.withState(ArchiveState.SignIn)
        if (!active()) return ticket.withState(ArchiveState.SignIn)
        val next = try {
            gateway.download(session, file, open) { active() && ticket.matches(currentSession()) }
        } catch (_: IOException) {
            ArchiveState.Unavailable
        } catch (_: SecurityException) {
            ArchiveState.Unavailable
        }
        return ticket.withState(if (ticket.matches(currentSession())) next else ArchiveState.SignIn)
    }
}
