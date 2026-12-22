package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.EnterpriseLocalDenied
import com.anpfuel.application.enterprise.EnterpriseLocalIdentity
import com.anpfuel.application.enterprise.queue.EnterpriseDeviceWork
import com.anpfuel.application.portable.AuthAccountApi
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.data.enterprise.ProtectedQueueFixture.id
import com.anpfuel.data.enterprise.VaultFixture.Companion.A
import com.anpfuel.data.enterprise.VaultFixture.Companion.B
import com.anpfuel.data.enterprise.VaultFixture.Companion.C
import com.anpfuel.data.enterprise.VaultFixture.Companion.ORIGIN
import com.anpfuel.data.enterprise.VaultFixture.Companion.partition
import com.anpfuel.data.enterprise.attachment.ProtectedAttachmentStore
import com.anpfuel.domain.enterprise.EnterpriseLocalRecord
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.SyncBinding
import com.anpfuel.domain.enterprise.sync.SyncResult
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.trip.TripCommand
import com.anpfuel.domain.enterprise.trip.TripEnvelope
import com.anpfuel.domain.enterprise.trip.TripOperations
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import java.nio.file.Files
import java.nio.file.Path
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

/**
 * EMP-OFFL-010 and B-BR-EMP-783..785 (BUC-EMP-403): two accounts and two companies on one phone, with the real vault, typed
 * queue, session source and signed client. The ledger stands for the server at the network edge.
 */
class EnterpriseSharedPhoneTest {
    @TempDir lateinit var root: Path
    private val a1 = partition()
    private val a2 = partition(org = B)
    /** The other account belongs to the same first company. */
    private val b1 = partition(owner = B)
    private val devices = mutableListOf<ResilienceDevice>()
    @AfterEach fun close() = devices.forEach { it.close() }

    private fun device() = ResilienceDevice(root.resolve("vault"), root.resolve("keys"), ResilienceLedger(root.resolve("ledger"))).also { devices += it }
    private fun ResilienceDevice.work(deliver: suspend () -> Boolean = { true }) = ProtectedDeviceWork(source, f.store, deliver)
    private fun EnterpriseDeviceWork.counts() = companies.associate { it.partition to it.records }
    private suspend fun ResilienceDevice.keep(p: EnterprisePartition, op: Int): EnterpriseOperation =
        FieldDay.expense(p, op, op + 100).also { assertTrue(service().save(p, it)) }
    private fun ResilienceDevice.signOut() { session = null; f.identity = null; fence.lock() }
    private fun ResilienceDevice.signIn(account: String, family: String) {
        session = PortableAuth.Session(family, account, "synthetic-access-$family", "synthetic-refresh-$family", 4000, 8000)
        f.identity = EnterpriseLocalIdentity(account, ORIGIN, family)
        fence.lock()
        ledger.signer = account
        f.server++
    }

    @Test fun `two accounts and two companies share a phone and each record leaves once in its own name`(): Unit = runBlocking {
        val device = device()
        device.f.confirm(a1); device.f.confirm(a2)
        val first = device.keep(a1, 2001); val second = device.keep(a1, 2002); val other = device.keep(a2, 2003)
        val before = device.work().read()
        assertEquals(mapOf(a1 to 2, a2 to 1), before.counts())
        assertFalse(before.unchecked); assertTrue(before.bytes > 0); assertTrue(before.unsent)
        assertFalse(before.toString().contains(A) || before.companies.first().toString().contains(A))

        device.signOut()
        assertFalse(device.work().read().unsent)
        assertThrows(EnterpriseLocalDenied::class.java) { runBlocking { device.drain(a1) } }

        // Bruno, on the same phone and in the same first company.
        device.signIn(B, B)
        val foreign = device.work().read()
        assertTrue(foreign.companies.isEmpty()); assertFalse(foreign.unchecked, "nothing says that another person has work here")
        for (p in listOf(a1, a2)) assertThrows(EnterpriseLocalDenied::class.java) { runBlocking { device.attempt(p) } }
        device.f.confirm(b1)
        val own = device.keep(b1, 2004)
        assertEquals(mapOf(b1 to 1), device.work().read().counts())
        device.drain(b1)
        assertEquals(listOf(a1.organizationId to listOf(own.operationId)), device.ledger.requests.toList())
        assertNull(device.queue.entry(device.attempt(b1), first.operationId))
        device.signOut()

        // Ana again: a new login opens nothing until she opens each company, and the phone says it could not check.
        device.signIn(A, C)
        val returned = device.work().read()
        assertTrue(returned.companies.isEmpty()); assertTrue(returned.unchecked)
        assertThrows(EnterpriseLocalDenied::class.java) { runBlocking { device.drain(a1) } }
        assertEquals(1, device.ledger.requests.size)
        device.f.confirm(a1)
        val half = device.work().read()
        assertEquals(mapOf(a1 to 2), half.counts()); assertTrue(half.unchecked, "the second company was not opened yet")
        device.f.confirm(a2)
        device.drain(a1); device.drain(a2)
        val done = device.work().read()
        assertFalse(done.unsent); assertFalse(done.unchecked)
        for ((p, op) in listOf(a1 to first, a1 to second, a2 to other)) {
            assertEquals(SyncResult.ACCEPTED, device.queue.entry(device.attempt(p), op.operationId)!!.acknowledgement!!.result)
            assertNotNull(device.ledger.stored(p.organizationId, op.operationId))
        }
        assertEquals(4, device.ledger.commits.get(), "four records, four effects")
        assertEquals(3, device.ledger.records(a1.organizationId)); assertEquals(1, device.ledger.records(a2.organizationId))
    }

    @Test fun `a change of company while a send is on its way leaves the answer in the company that sent it`(): Unit = runBlocking {
        val device = device()
        device.f.confirm(a1); device.f.confirm(a2)
        val sent = device.keep(a1, 2001); val waiting = device.keep(a2, 2002)
        var switched = false
        device.ledger.afterCommit = {
            if (!switched) runBlocking {
                switched = true
                device.f.local.select(a2)
                device.keep(a2, 2003)
            }
        }
        device.service().dispatch(device.source.deliveryAccount(), a1)
        assertTrue(switched)
        assertEquals(listOf(a1.organizationId), device.ledger.requests.map { it.first })
        assertNotNull(device.queue.entry(device.attempt(a1), sent.operationId)!!.acknowledgement)
        assertNull(device.queue.entry(device.attempt(a2), waiting.operationId)!!.acknowledgement)
        assertNull(device.queue.entry(device.attempt(a2), sent.operationId))
        assertEquals(mapOf(a1 to 0, a2 to 2), device.work().read().counts())
    }

    @Test fun `an answer that arrives after a sign out or another sign in is stored for nobody and the record is sent again once`(): Unit = runBlocking {
        val device = device()
        device.f.confirm(a1)
        val operation = device.keep(a1, 2001)
        for (leave in listOf<() -> Unit>({ device.signOut() }, { device.signIn(B, B) })) {
            device.ledger.afterCommit = leave
            assertTrue(runCatching { device.service().dispatch(device.source.deliveryAccount(), a1) }.isFailure)
            device.ledger.afterCommit = {}
            if (device.f.identity != null) {
                device.f.confirm(b1)
                assertNull(device.queue.entry(device.attempt(b1), operation.operationId))
            }
            device.signIn(A, if (device.f.identity == null) C else A)
            device.f.confirm(a1)
            assertNull(device.queue.entry(device.attempt(a1), operation.operationId)!!.acknowledgement, "the late answer changed nothing")
            assertEquals(1, device.work().read().records)
        }
        device.drain(a1)
        assertEquals(1, device.ledger.commits.get(), "the resend repeats the stored answer")
        assertArrayEquals(device.ledger.stored(a1.organizationId, operation.operationId),
            device.queue.entry(device.attempt(a1), operation.operationId)!!.acknowledgement!!.canonicalBytes)
    }

    @Test fun `a running trip is reported until it is paused and photos count apart from records`(): Unit = runBlocking {
        val device = device()
        device.f.confirm(a1); device.f.confirm(a2)
        val service = device.service()
        FieldDay.prepareChecklist(device)
        assertTrue(service.save(a1, FieldDay.start()))
        assertTrue(device.work().read().tripInProgress)
        val bytes = AttachmentStoreFixture.jpeg()
        ProtectedAttachmentStore(device.f.store).capture(device.attempt(), AttachmentStoreFixture.item(100, owner = FieldDay.START), bytes)
        val counted = device.work().read().companies.single { it.partition == a1 }
        assertEquals(1, counted.records); assertEquals(1, counted.photos); assertEquals(2, counted.items)
        assertTrue(counted.bytes > bytes.size)
        val at = TimeDeclaration(ChecklistStoreFixture.t0.plusSeconds(1200), "America/Cuiaba", -14_400)
        assertTrue(service.save(a1, TripOperations.lifecycle(TripEnvelope(SyncBinding.of(A, ORIGIN, A), B, C, id(2010), at), TripCommand.PAUSE,
            FieldDay.trip, 1, null, id(FieldDay.START))))
        val paused = device.work().read()
        assertFalse(paused.tripInProgress); assertEquals(2, paused.records)
    }

    @Test fun `an ended membership still counts its last records and never holds the driver to a trip`(): Unit = runBlocking {
        val device = device()
        device.f.confirm(a1)
        FieldDay.prepareChecklist(device)
        assertTrue(device.service().save(a1, FieldDay.start()))
        device.f.keys.create(EnterpriseVaultGenerationNames.ended(EnterpriseVaultCodec.token(a1)), null)
        val work = device.work().read()
        assertEquals(1, work.records); assertFalse(work.tripInProgress); assertFalse(work.unchecked)
    }

    @Test fun `what cannot be read is announced, a personal account sees nothing and a count changes nothing`(): Unit = runBlocking {
        val device = device()
        val personal = device.work().read()
        assertFalse(personal.unsent || personal.unchecked || personal.tripInProgress)
        assertFalse(Files.exists(root.resolve("vault")), "a personal account leaves no trace")
        device.f.confirm(a1); device.f.confirm(a2); device.keep(a1, 2001); device.keep(a2, 2002)
        fun stored() = Files.walk(root.resolve("vault")).use { all -> all.filter(Files::isRegularFile).map { it.fileName.toString() }.sorted().toList() }
        val files = stored()
        device.work().read()
        assertEquals(files, stored(), "a count writes no generation")
        Files.write(device.f.file(root.resolve("vault"), a2), byteArrayOf(1, 2, 3))
        val partial = device.work().read()
        assertEquals(mapOf(a1 to 1), partial.counts()); assertTrue(partial.unchecked)
        // A restart of the phone asks for contact with the company before anything opens.
        device.f.now = device.f.now.copy(boot = "boot-8")
        val restarted = device.work().read()
        assertTrue(restarted.companies.isEmpty()); assertTrue(restarted.unchecked)
        assertNotNull(EnterpriseVaultGenerations(device.f.files, device.f.keys).descriptor(EnterpriseVaultCodec.token(a1)), "nothing was erased")
    }

    @Test fun `sending before the exit uses the session that still exists and reports only what remains`(): Unit = runBlocking {
        val device = device()
        device.f.confirm(a1); device.keep(a1, 2001); device.keep(a1, 2002)
        var turns = 0
        // The first turn finds the background run still sending.
        val work = device.work { if (turns++ == 0) false else { device.service().dispatch(device.source.deliveryAccount(), a1); true } }
        work.send()
        assertEquals(2, turns)
        assertFalse(work.read().unsent)
        assertEquals(2, device.ledger.commits.get())
    }

    @Test fun `a revoked session erases only its own account and server`(): Unit = runBlocking {
        val f = VaultFixture(root.resolve("vault"))
        val elsewhere = "https://other.example.invalid"
        f.confirm(a1); f.store.put(EnterpriseLocalRecord(a1, A, byteArrayOf(1)))
        f.identity = EnterpriseLocalIdentity(A, elsewhere, A)
        val kept = partition(origin = elsewhere)
        f.confirm(kept); f.store.put(EnterpriseLocalRecord(kept, A, byteArrayOf(2)))
        f.identity = EnterpriseLocalIdentity(A, ORIGIN, A)
        val session = PortableAuth.Session(A, A, "synthetic-access", "synthetic-refresh", 100, 200)
        val sessions = mockk<AuthSessionStore>(); every { sessions.load() } returns session
        val api = mockk<AuthAccountApi>()
        every { api.refresh(A, "synthetic-refresh") } returns AuthApiResult.Err(PortableAuth.Verdict.SESSION_REVOKED)
        EnterpriseRevokingAccountApi(api, sessions, ORIGIN, f.erasure).refresh(A, "synthetic-refresh")
        assertThrows(EnterpriseLocalDenied::class.java) { runBlocking { f.store.record(a1, A) } }
        f.identity = EnterpriseLocalIdentity(A, elsewhere, A)
        assertArrayEquals(byteArrayOf(2), f.store.record(kept, A)!!.envelope)
    }
}
