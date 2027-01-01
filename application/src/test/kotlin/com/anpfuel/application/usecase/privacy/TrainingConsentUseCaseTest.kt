package com.anpfuel.application.usecase.privacy

import com.anpfuel.application.port.ContributionScopeProvider
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.application.port.TrainingConsentLocalStore
import com.anpfuel.domain.model.ContributionScope
import com.anpfuel.domain.repository.*
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class TrainingConsentUseCaseTest {
    private val owner = ContributionScope("account:account-1:key-a", "https://test.invalid")
    private class Journal : TrainingConsentLocalStore {
        val values = mutableMapOf<ContributionScope, TrainingConsentLocalState>()
        var fail = false
        override fun load(scope: ContributionScope) = values[scope] ?: TrainingConsentLocalState()
        override fun update(scope: ContributionScope, change: (TrainingConsentLocalState) -> TrainingConsentLocalState): TrainingConsentLocalState {
            if (fail) throw TrainingConsentException(TrainingConsentRejectKind.TRANSPORT, "storage unavailable")
            return change(load(scope)).also { values[scope] = it }
        }
    }
    private class Gateway : TrainingConsentGateway {
        data class Sent(val scope: ContributionScope, val revision: Long, val id: String)
        val grants = mutableListOf<Sent>()
        val revokes = mutableListOf<Sent>()
        var reads = 0
        var revision = 0L
        var failure: TrainingConsentException? = null
        var grantPause: CompletableDeferred<Unit>? = null
        var statusPause: CompletableDeferred<Unit>? = null
        var response: TrainingConsentStatus? = null
        var conflicts = 0
        override suspend fun consentStatus(scope: ContributionScope): TrainingConsentStatus {
            reads++
            statusPause?.await()
            return response ?: TrainingConsentStatus(false, null, null, null, revision, false)
        }
        override suspend fun grantConsent(scope: ContributionScope, termsVersion: String, termsDigest: String, revision: Long, commandId: String): TrainingConsentReceipt {
            grants += Sent(scope, revision, commandId)
            grantPause?.await()
            failure?.let { throw it }
            this.revision = revision
            return TrainingConsentReceipt("GRANTED", revision, termsVersion, false)
        }
        override suspend fun revokeConsent(scope: ContributionScope, revision: Long, commandId: String): TrainingConsentReceipt {
            revokes += Sent(scope, revision, commandId)
            if (conflicts-- > 0) { this.revision = 100; throw TrainingConsentException(TrainingConsentRejectKind.STALE_REVISION, "stale") }
            failure?.let { throw it }
            this.revision = revision
            return TrainingConsentReceipt("REVOKED", revision, "v1", false, true)
        }
    }
    private inner class Fixture {
        val local = Journal()
        val gateway = Gateway()
        val connected = MutableStateFlow(true)
        var scope = owner
        var now = 1000L
        var ids = 0
        fun useCase() = TrainingConsentUseCase(local, gateway, object : NetworkConnectivityGateway {
            override fun observeIsConnected() = connected
        }, ContributionScopeProvider { scope }, { now }, { "command-${++ids}" })
        val caller = TrainingConsentCaller("account-1")
    }

    @Test fun `guest performs no io`() = runTest {
        val f = Fixture(); val use = f.useCase()
        assertEquals(TrainingConsentOutcome.Guest, use.status(null))
        assertEquals(TrainingConsentOutcome.Guest, use.grant(null, "v1", "hash"))
        assertEquals(TrainingConsentOutcome.Guest, use.revoke(null))
        assertEquals(0, f.gateway.reads); assertTrue(f.local.values.isEmpty())
    }
    @Test fun `offline withdrawal supersedes an in-flight owner status`() = runTest {
        val fixture = Fixture()
        val useCase = fixture.useCase()
        val pause = CompletableDeferred<Unit>()
        fixture.gateway.statusPause = pause
        fixture.gateway.response = TrainingConsentStatus(
            true, "GRANTED", "training-terms-v2", "digest", 1, false, "2026-12-28T20:00:00Z",
        )
        var outcome: TrainingConsentOutcome? = null
        val request = launch { outcome = useCase.status(fixture.caller) }
        testScheduler.runCurrent()
        assertEquals(1, fixture.gateway.reads)
        fixture.connected.value = false
        assertEquals(TrainingConsentOutcome.RevocationPending, useCase.revoke(fixture.caller))
        pause.complete(Unit)
        request.join()
        assertEquals(TrainingConsentOutcome.RevocationPending, outcome)
    }

    @Test
    fun bindingChangeDisablesThePreviousRevisionBeforeAnotherPhotoCanBeQueued() = runTest {
        val fixture = Fixture()
        val useCase = fixture.useCase()
        fixture.local.values[owner] = TrainingConsentLocalState(revisionFloor = 12, granted = true)
        assertTrue(useCase.canQueuePhotoEvaluation(owner, 12))
        fixture.gateway.response = TrainingConsentStatus(
            false, "GRANTED", "training-terms-v2", "digest", 12, true, purpose = TrainingConsentPurpose.OCR_EVALUATION,
        )
        val result = useCase.status(fixture.caller) as TrainingConsentOutcome.Status
        assertTrue(result.status.needsRegrant)
        assertEquals(12L, fixture.local.load(owner).revisionFloor)
        assertFalse(fixture.local.load(owner).granted)
        assertFalse(useCase.canQueuePhotoEvaluation(owner, 12))
    }

    @Test
    fun queuedEvaluationChecksCurrentAccountConnectivityAndDurableWithdrawal() = runTest {
        val fixture = Fixture()
        val useCase = fixture.useCase()
        assertTrue(useCase.canQueuePhotoEvaluation(owner, 1))
        fixture.scope = owner.copy(ownerScope = "account:account-2:key")
        assertFalse(useCase.canQueuePhotoEvaluation(owner, 1))
        fixture.scope = owner
        fixture.connected.value = false
        assertFalse(useCase.canQueuePhotoEvaluation(owner, 1))
        assertEquals(TrainingConsentOutcome.RevocationPending, useCase.revoke(fixture.caller))
        fixture.connected.value = true
        assertFalse(useCase.canQueuePhotoEvaluation(owner, 1))
        assertEquals(0, fixture.gateway.reads)
    }

    @Test fun `grant records server seeded revision and enables toggle`() = runTest {
        val f=Fixture();f.gateway.revision=100
        assertTrue(f.useCase().grant(f.caller,"v1","hash") is TrainingConsentOutcome.Granted)
        assertEquals(101,f.gateway.grants.single().revision)
        assertTrue(f.local.load(owner).granted)
    }
    @Test fun `revisions increase per decision`() = runTest {
        val f=Fixture();val use=f.useCase()
        use.grant(f.caller,"v1","hash");use.revoke(f.caller)
        assertEquals(listOf(1L),f.gateway.grants.map{it.revision})
        assertEquals(listOf(2L),f.gateway.revokes.map{it.revision})
    }
    @Test fun `grant refuses offline without queueing`() = runTest {
        val f=Fixture();f.connected.value=false
        assertEquals(TrainingConsentOutcome.Offline,f.useCase().grant(f.caller,"v1","hash"))
        assertTrue(f.local.values.isEmpty());assertTrue(f.gateway.grants.isEmpty())
    }
    @Test fun `revoke queues offline as pending`() = runTest {
        val f=Fixture();f.connected.value=false
        assertEquals(TrainingConsentOutcome.RevocationPending,f.useCase().revoke(f.caller))
        assertFalse(f.local.load(owner).granted);assertEquals(false,f.local.load(owner).pending?.grant)
        assertTrue(f.gateway.revokes.isEmpty())
    }
    @Test fun `sync uploads pending and clears`() = runTest {
        val f=Fixture();f.connected.value=false;f.useCase().revoke(f.caller)
        val id=f.local.load(owner).pending!!.id
        f.connected.value=true
        assertTrue(f.useCase().syncPending(f.caller) is TrainingConsentOutcome.Revoked)
        assertEquals(id,f.gateway.revokes.single().id);assertNull(f.local.load(owner).pending)
    }
    @Test fun `rejections carry fixed kinds`() = runTest {
        val f=Fixture();f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.STALE_REVISION,"stale")
        val result=f.useCase().grant(f.caller,"v1","hash") as TrainingConsentOutcome.Rejected
        assertEquals(TrainingConsentRejectKind.STALE_REVISION,result.kind)
        assertFalse(f.local.load(owner).granted)
    }
    @Test fun `blank terms refuse before io`() = runTest {
        val f=Fixture()
        assertTrue(f.useCase().grant(f.caller,"","hash") is TrainingConsentOutcome.Rejected)
        assertEquals(0,f.gateway.reads);assertTrue(f.gateway.grants.isEmpty())
    }
    @Test fun `online revoke failure keeps durable local off and pending intent`() = runTest {
        val f=Fixture();f.local.values[owner]=TrainingConsentLocalState(1,true)
        f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.TRANSPORT,"transport")
        assertEquals(TrainingConsentOutcome.RevocationPending,f.useCase().revoke(f.caller))
        assertFalse(f.local.load(owner).granted);assertNotNull(f.local.load(owner).pending)
        val sent=f.gateway.revokes.single()
        f.gateway.failure=null;f.now+=60000
        f.useCase().syncPending(f.caller)
        assertEquals(sent,f.gateway.revokes.last());assertNull(f.local.load(owner).pending)
    }
    @Test fun `another account cannot consume pending revocation`() = runTest {
        val f=Fixture();f.connected.value=false;f.useCase().revoke(f.caller)
        f.connected.value=true;f.scope=ContributionScope("account:account-2:key-b",owner.origin)
        f.useCase().syncPending(TrainingConsentCaller("account-2"))
        assertTrue(f.gateway.revokes.isEmpty());assertNotNull(f.local.load(owner).pending)
        assertTrue(f.useCase().syncPending(f.caller) is TrainingConsentOutcome.Rejected)
    }
    @Test fun `key or origin switch quarantines old pending decision`() = runTest {
        for (other in listOf(ContributionScope("account:account-1:key-b",owner.origin),ContributionScope(owner.ownerScope,"https://other.invalid"))) {
            val f=Fixture();f.connected.value=false;f.useCase().revoke(f.caller)
            f.scope=other;f.connected.value=true;f.useCase().syncPending(f.caller)
            assertTrue(f.gateway.revokes.isEmpty());assertNotNull(f.local.load(owner).pending)
        }
    }
    @Test fun `off dominates grant already in flight`() = runTest {
        val f=Fixture();val use=f.useCase();val pause=CompletableDeferred<Unit>();f.gateway.grantPause=pause
        val on=launch{use.grant(f.caller,"v1","hash")}
        testScheduler.runCurrent()
        assertEquals(1,f.gateway.grants.size)
        val off=launch{use.revoke(f.caller)}
        testScheduler.runCurrent()
        assertEquals(false,f.local.load(owner).pending?.grant)
        pause.complete(Unit);on.join();off.join()
        assertFalse(f.local.load(owner).granted);assertNull(f.local.load(owner).pending)
        assertEquals(2,f.gateway.revokes.single().revision)
    }
    @Test fun `confirmed stale off rebinds once but grant never does`() = runTest {
        val f=Fixture();f.gateway.conflicts=1
        assertTrue(f.useCase().revoke(f.caller) is TrainingConsentOutcome.Revoked)
        assertEquals(listOf(1L,101L),f.gateway.revokes.map{it.revision})
        assertEquals(1,f.gateway.revokes.map{it.id}.distinct().size)
    }
    @Test fun `retry after survives use case restart and prevents early io`() = runTest {
        val f=Fixture();f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.TRANSPORT,"limited",3600)
        f.useCase().revoke(f.caller);val count=f.gateway.revokes.size
        f.now+=60000;f.useCase().syncPending(f.caller)
        assertEquals(count,f.gateway.revokes.size)
        f.now+=3600000;f.gateway.failure=null;f.useCase().syncPending(f.caller)
        assertEquals(count+1,f.gateway.revokes.size)
    }
    @Test fun `storage failure prevents network mutation`() = runTest {
        val f=Fixture();f.local.fail=true
        assertTrue(f.useCase().revoke(f.caller) is TrainingConsentOutcome.Rejected)
        assertTrue(f.gateway.revokes.isEmpty());assertEquals(0,f.gateway.reads)
    }
    @Test fun `pending grant never resumes automatically`() = runTest {
        val f=Fixture();f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.TRANSPORT,"lost reply")
        f.useCase().grant(f.caller,"v1","hash")
        f.now+=60000;f.gateway.failure=null;f.useCase().syncPending(f.caller)
        assertEquals(1,f.gateway.grants.size);assertFalse(f.local.load(owner).granted)
    }
    @Test fun `terms refused by the server leave the next text free to be confirmed`() = runTest {
        val f=Fixture();val use=f.useCase()
        f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.TERMS_OUTDATED,"outdated")
        assertEquals(TrainingConsentRejectKind.TERMS_OUTDATED,(use.grant(f.caller,"v1","hash") as TrainingConsentOutcome.Rejected).kind)
        assertNull(f.local.load(owner).pending)
        assertTrue(use.status(f.caller) is TrainingConsentOutcome.Status)
        f.gateway.failure=null
        assertTrue(use.grant(f.caller,"v2","hash-2") is TrainingConsentOutcome.Granted)
    }
    @Test fun `a grant of the older text kept by a previous version does not block the current one`() = runTest {
        // The server may have stored the older grant before its reply was lost, or never received it.
        for (stored in listOf(1L,0L)) {
            val f=Fixture();val use=f.useCase();f.gateway.revision=stored
            f.local.values[owner]=TrainingConsentLocalState().grant("old","v1","hash",0)
            assertTrue(use.status(f.caller) is TrainingConsentOutcome.Status)
            assertTrue(use.grant(f.caller,"v2","hash-2") is TrainingConsentOutcome.Granted)
            assertEquals(stored+1,f.gateway.grants.single().revision)
            assertTrue(use.canQueuePhotoEvaluation(owner,stored+1))
        }
    }
    @Test fun `a server that still has the older text does not block the current one after its update`() = runTest {
        val f=Fixture();val use=f.useCase()
        f.local.values[owner]=TrainingConsentLocalState().grant("old","v1","hash",0)
        f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.TRANSPORT,"no answer")
        use.grant(f.caller,"v2","hash-2")
        assertTrue(use.status(f.caller) is TrainingConsentOutcome.Status)
        f.now+=60000;f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.TERMS_OUTDATED,"older server")
        assertTrue(use.grant(f.caller,"v2","hash-2") is TrainingConsentOutcome.Rejected)
        assertTrue(use.status(f.caller) is TrainingConsentOutcome.Status)
        f.gateway.failure=null
        assertTrue(use.grant(f.caller,"v2","hash-2") is TrainingConsentOutcome.Granted)
    }
    @Test fun `a grant that the server refused waits for a new confirmation and never blocks it`() = runTest {
        for (kind in listOf(TrainingConsentRejectKind.STALE_REVISION,TrainingConsentRejectKind.CONFLICT,TrainingConsentRejectKind.INVALID)) {
            val f=Fixture();val use=f.useCase()
            f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.TRANSPORT,"lost reply")
            use.grant(f.caller,"v2","hash")
            // Another key or a new account binding decided at the same revision.
            f.now+=60000;f.gateway.revision=1;f.gateway.failure=TrainingConsentException(kind,"refused")
            assertEquals(kind,(use.grant(f.caller,"v2","hash") as TrainingConsentOutcome.Rejected).kind)
            assertEquals(listOf(1L,1L),f.gateway.grants.map{it.revision})
            assertNull(f.local.load(owner).pending);assertFalse(f.local.load(owner).granted)
            f.gateway.failure=null
            use.syncPending(f.caller);assertEquals(2,f.gateway.grants.size)
            assertTrue(use.grant(f.caller,"v2","hash") is TrainingConsentOutcome.Granted)
            assertEquals(2L,f.gateway.grants.last().revision)
            assertEquals(2,f.gateway.grants.map{it.id}.distinct().size)
        }
    }
    @Test fun `confirming a text that the server already granted keeps its revision and the photos chosen under it`() = runTest {
        val held=TrainingConsentStatus(true,"GRANTED","v2","hash",3,false,"2026-12-28T20:00:00Z")
        val before=listOf(TrainingConsentLocalState(),TrainingConsentLocalState(3,true),
            TrainingConsentLocalState(3).grant("lost","v2","hash",3),TrainingConsentLocalState(2).grant("old","v1","hash",2))
        for (state in before) {
            val f=Fixture();val use=f.useCase();f.gateway.response=held;f.local.values[owner]=state
            assertEquals(3L,(use.grant(f.caller,"v2","hash") as TrainingConsentOutcome.Granted).receipt.revision)
            assertTrue(f.gateway.grants.isEmpty())
            assertEquals(TrainingConsentLocalState(3,true),f.local.load(owner))
            assertTrue(use.canQueuePhotoEvaluation(owner,3))
        }
        val stale=Fixture();stale.gateway.response=held;stale.local.values[owner]=TrainingConsentLocalState(4)
        assertEquals(TrainingConsentRejectKind.STALE_REVISION,(stale.useCase().grant(stale.caller,"v2","hash") as TrainingConsentOutcome.Rejected).kind)
        val f=Fixture();val use=f.useCase();val pause=CompletableDeferred<Unit>()
        f.gateway.response=held;f.gateway.statusPause=pause
        var outcome:TrainingConsentOutcome?=null
        val on=launch{outcome=use.grant(f.caller,"v2","hash")}
        testScheduler.runCurrent();f.connected.value=false;use.revoke(f.caller);pause.complete(Unit);on.join()
        assertEquals(TrainingConsentOutcome.RevocationPending,outcome)
        assertEquals(false,f.local.load(owner).pending?.grant)
    }
    @Test fun `a grant that an older server hid for a while counts again when the server shows it in force`() = runTest {
        val f=Fixture();val use=f.useCase()
        fun shown(granted: Boolean)=TrainingConsentStatus(granted,"GRANTED","v2","hash",3,!granted,"2026-12-28T20:00:00Z")
        f.local.values[owner]=TrainingConsentLocalState(3,true)
        f.gateway.response=shown(false);use.status(f.caller)
        assertFalse(use.canQueuePhotoEvaluation(owner,3))
        f.gateway.response=shown(true);use.status(f.caller)
        assertTrue(use.canQueuePhotoEvaluation(owner,3))
        // A withdrawal is never undone by an older answer.
        f.gateway.response=null;f.gateway.revision=3
        assertTrue(use.revoke(f.caller) is TrainingConsentOutcome.Revoked)
        f.gateway.response=shown(true)
        assertEquals(TrainingConsentRejectKind.STALE_REVISION,(use.status(f.caller) as TrainingConsentOutcome.Rejected).kind)
        assertEquals(TrainingConsentLocalState(4),f.local.load(owner))
        assertFalse(use.canQueuePhotoEvaluation(owner,3))
    }
    @Test fun `OFF during a refused grant stays the pending decision`() = runTest {
        for (kind in TrainingConsentRejectKind.entries) {
            val f=Fixture();val use=f.useCase();val pause=CompletableDeferred<Unit>();f.gateway.grantPause=pause
            f.gateway.failure=TrainingConsentException(kind,"refused")
            val on=launch{use.grant(f.caller,"v2","hash")}
            testScheduler.runCurrent()
            f.connected.value=false
            assertEquals(TrainingConsentOutcome.RevocationPending,use.revoke(f.caller))
            pause.complete(Unit);on.join()
            assertEquals(false,f.local.load(owner).pending?.grant,kind.name)
            f.connected.value=true;f.gateway.failure=null
            assertTrue(use.syncPending(f.caller) is TrainingConsentOutcome.Revoked)
            assertEquals(2L,f.gateway.revokes.single().revision)
        }
    }
    @Test fun `the status confirms a grant whose reply was lost`() = runTest {
        val f=Fixture();val use=f.useCase()
        f.gateway.failure=TrainingConsentException(TrainingConsentRejectKind.TRANSPORT,"lost reply")
        use.grant(f.caller,"v2","hash")
        fun stored(revision: Long,digest: String)=TrainingConsentStatus(true,"GRANTED","v2",digest,revision,false,"2026-12-28T20:00:00Z")
        for (other in listOf(stored(2,"hash"),stored(1,"other"))) {
            f.gateway.response=other;use.syncPending(f.caller)
            assertNotNull(f.local.load(owner).pending)
        }
        f.gateway.response=stored(1,"hash")
        assertTrue((use.syncPending(f.caller) as TrainingConsentOutcome.Status).status.granted)
        assertEquals(TrainingConsentLocalState(1,true),f.local.load(owner))
        assertTrue(use.canQueuePhotoEvaluation(owner,1))
    }
}
