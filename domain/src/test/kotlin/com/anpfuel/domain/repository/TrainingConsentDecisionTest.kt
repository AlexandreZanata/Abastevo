package com.anpfuel.domain.repository

import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class TrainingConsentDecisionTest {
    @Test fun `OFF dominates a late grant and ambiguous retries keep the body`() {
        val on=TrainingConsentLocalState().grant("on", "v1", "digest",100)
        val off=on.revoke("off")
        assertFalse(off.granted)
        assertEquals(off,off.acknowledge(on.pending!!,TrainingConsentReceipt("GRANTED",101,"v1",false)))
        val bound=off.bindRevocation("off",102)
        assertEquals(103L,bound.pending!!.revision)
        assertEquals(bound,bound.bindRevocation("off",999))
        assertEquals(1000L,bound.bindRevocation("off",999,true).pending!!.revision)
    }
    @Test fun `pending grants never rebase or override OFF`() {
        val pending=TrainingConsentLocalState().grant("on","v1","digest",10)
        assertEquals(pending,pending.grant("new","v1","digest",100))
        for (version in listOf("v1","v2")) {
            assertThrows(TrainingConsentException::class.java) { pending.revoke("off").grant("new",version,"digest",100) }
        }
    }
    @Test fun `a confirmed newer text replaces an unanswered grant at the revision after the server's`() {
        val old=TrainingConsentLocalState().grant("on","v1","digest",10)
        val waiting=old.failed(old.pending!!,1000,null)
        for ((version,digest) in listOf("v2" to "digest","v1" to "other")) {
            for (server in listOf(10L,11L,40L)) {
                val next=waiting.grant("new",version,digest,server)
                assertEquals(TrainingConsentCommand("new",true,server+1,version,digest),next.pending)
                assertEquals(listOf(server+1,0L,0L),listOf(next.revisionFloor,next.retryAtMillis,next.attempts.toLong()))
                assertFalse(next.granted)
                assertEquals(next,next.acknowledge(old.pending!!,TrainingConsentReceipt("GRANTED",11,"v1",false)))
                // The withdrawal still comes after both texts.
                assertEquals(server+2,next.revoke("off").bindRevocation("off",server).pending!!.revision)
            }
            assertThrows(TrainingConsentException::class.java) { waiting.grant("new",version,digest,9) }
        }
    }
    @Test fun `texts that never arrived do not move the revision that the server confirmed`() {
        val first=TrainingConsentLocalState(5).grant("a","v1","digest",7)
        val second=first.grant("b","v2","digest",7)
        val third=second.grant("c","v3","digest",7)
        for (state in listOf(first,second,third)) {
            assertEquals(7L,state.confirmedFloor)
            assertEquals(TrainingConsentLocalState(7),state.discardRefused(state.pending!!))
        }
    }
    @Test fun `a refused grant leaves no pending decision and never touches a withdrawal`() {
        val state=TrainingConsentLocalState(5).grant("on","v1","digest",7)
        assertEquals(TrainingConsentLocalState(7),state.discardRefused(state.pending!!))
        val off=state.revoke("off")
        assertEquals(off,off.discardRefused(state.pending!!))
        assertEquals(off,off.discardRefused(off.pending!!))
    }
    @Test fun `only exact receipts acknowledge and malformed states refuse`() {
        val pending=TrainingConsentLocalState().grant("on","v1","digest",0)
        assertThrows(TrainingConsentException::class.java) { pending.acknowledge(pending.pending!!,TrainingConsentReceipt("REVOKED",1,"v1",false)) }
        assertThrows(TrainingConsentException::class.java) { pending.acknowledge(pending.pending!!,TrainingConsentReceipt("GRANTED",1,"v2",false)) }
        assertEquals(pending,pending.acknowledge(pending.pending!!,TrainingConsentReceipt("GRANTED",2,"v1",false)))
        assertTrue(pending.acknowledge(pending.pending!!,TrainingConsentReceipt("GRANTED",1,"v1",true)).granted)
    }
    @Test fun `retry bounds saturate without overflow and revisions cannot wrap`() {
        var state=TrainingConsentLocalState().revoke("off")
        repeat(50) { state=state.failed(state.pending!!,1000,7200) }
        assertEquals(16,state.attempts);assertEquals(7201000L,state.retryAtMillis)
        assertEquals(Long.MAX_VALUE,state.failed(state.pending!!,Long.MAX_VALUE-1,7200).retryAtMillis)
        assertThrows(TrainingConsentException::class.java) { state.bindRevocation("off",Long.MAX_VALUE) }
        assertThrows(IllegalArgumentException::class.java) { state.failed(state.pending!!,-1,0) }
    }
    @Test fun `server rollback cannot manufacture a higher fresh ON revision`() {
        val state=TrainingConsentLocalState(100,true)
        assertThrows(TrainingConsentException::class.java) { state.grant("on","v1","digest",0) }
        assertEquals(101L,state.grant("on","v1","digest",100).pending!!.revision)
    }


    @Test
    fun photoEvaluationRequiresTheExactGrantAndAStrictlyLaterCapture() {
        val terms = TrainingTermsDocument("training-terms-v2", "current-digest", "Synthetic terms")
        val decided = "2026-12-28T20:00:00.123Z"
        val grantedAt = java.time.Instant.parse(decided).toEpochMilli()
        val grant = TrainingConsentStatus(
            true, "GRANTED", terms.version, terms.digest, 7, false, decided, TrainingConsentPurpose.OCR_EVALUATION,
        )
        val future = grantedAt + 1
        org.junit.jupiter.api.Assertions.assertEquals(7L, grant.photoEvaluationRevision(terms, future, future + 1))
        for (incompatible in listOf(
            grant.copy(purpose = null),
            grant.copy(purpose = TrainingConsentPurpose.TRAINING),
            grant.copy(termsVersion = "training-terms-v1"),
            grant.copy(termsDigest = "other"),
            grant.copy(decidedAt = null),
            grant.copy(needsRegrant = true),
            grant.copy(granted = false),
            grant.copy(revision = 0),
        )) {
            org.junit.jupiter.api.Assertions.assertNull(incompatible.photoEvaluationRevision(terms, future, future + 1))
        }
        org.junit.jupiter.api.Assertions.assertNull(grant.photoEvaluationRevision(terms, grantedAt, future))
        org.junit.jupiter.api.Assertions.assertNull(grant.photoEvaluationRevision(terms, grantedAt - 1, future))
        org.junit.jupiter.api.Assertions.assertNull(grant.photoEvaluationRevision(terms, future, grantedAt))
    }
}
