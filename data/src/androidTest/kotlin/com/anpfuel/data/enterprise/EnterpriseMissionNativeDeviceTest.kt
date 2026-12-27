package com.anpfuel.data.enterprise

import android.content.Context
import android.os.Process
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.application.enterprise.*
import com.anpfuel.application.enterprise.attachment.EnterpriseAttachmentService
import com.anpfuel.application.enterprise.attachment.EnterpriseReceipts
import com.anpfuel.application.enterprise.attachment.ReceiptDraft
import com.anpfuel.application.enterprise.checklist.EnterpriseChecklistProducers
import com.anpfuel.application.enterprise.checklist.EnterpriseChecklistService
import com.anpfuel.application.enterprise.expense.EnterpriseExpenseProducer
import com.anpfuel.application.enterprise.expense.EnterpriseExpenseService
import com.anpfuel.application.enterprise.expense.ExpenseFlow
import com.anpfuel.application.enterprise.expense.ExpenseForm
import com.anpfuel.application.enterprise.expense.ExpensePayer
import com.anpfuel.application.enterprise.fleet.EnterpriseReferenceService
import com.anpfuel.application.enterprise.fueling.EnterpriseFuelingAuthorProducer
import com.anpfuel.application.enterprise.fueling.EnterpriseFuelingProducer
import com.anpfuel.application.enterprise.fueling.EnterpriseFuelingService
import com.anpfuel.application.enterprise.fueling.FuelingAuthorForm
import com.anpfuel.application.enterprise.fueling.FuelingFlow
import com.anpfuel.application.enterprise.fueling.FuelingForm
import com.anpfuel.application.enterprise.queue.EnterpriseQueueRegistry
import com.anpfuel.application.enterprise.queue.EnterpriseQueueService
import com.anpfuel.application.enterprise.trip.EnterpriseMissionProducers
import com.anpfuel.application.enterprise.trip.EnterpriseMissionService
import com.anpfuel.application.enterprise.trip.EnterpriseIncidentProducer
import com.anpfuel.application.enterprise.trip.EnterpriseTripProducers
import com.anpfuel.application.enterprise.trip.EnterpriseTripService
import com.anpfuel.application.enterprise.trip.EnterpriseTripStartHints
import com.anpfuel.application.enterprise.trip.MissionUnreachable
import com.anpfuel.application.enterprise.trip.TripCapture
import com.anpfuel.application.enterprise.trip.TripFlow
import com.anpfuel.application.enterprise.trip.TripMeterChoice
import com.anpfuel.application.portable.*
import com.anpfuel.data.di.EnterpriseModule
import com.anpfuel.data.enterprise.attachment.AndroidReceiptOriginals
import com.anpfuel.data.enterprise.attachment.EnterpriseAttachmentHttpClient
import com.anpfuel.data.enterprise.attachment.ProtectedAttachmentStore
import com.anpfuel.data.enterprise.checklist.EnterpriseChecklistHttpGateway
import com.anpfuel.data.enterprise.checklist.ProtectedChecklistStore
import com.anpfuel.data.enterprise.expense.EnterpriseExpenseHttpGateway
import com.anpfuel.data.enterprise.expense.ProtectedExpenseStore
import com.anpfuel.domain.enterprise.expense.ExpenseReviewState
import com.anpfuel.domain.enterprise.expense.ExpenseReviewValues
import com.anpfuel.data.enterprise.fleet.EnterpriseReferenceHttpClient
import com.anpfuel.data.enterprise.fleet.ProtectedReferenceCacheStore
import com.anpfuel.data.enterprise.fueling.EnterpriseFuelingHttpGateway
import com.anpfuel.data.enterprise.fueling.ProtectedFuelingStore
import com.anpfuel.domain.enterprise.fueling.FuelingAuthorReview
import com.anpfuel.domain.enterprise.fueling.FuelingReviewLine
import com.anpfuel.domain.enterprise.fueling.FuelingReviewState
import com.anpfuel.domain.enterprise.fueling.FuelingRevisionValues
import com.anpfuel.data.enterprise.protectedqueue.ProtectedEnterpriseQueue
import com.anpfuel.data.enterprise.trip.EnterpriseMissionHttpGateway
import com.anpfuel.data.enterprise.trip.ProtectedMissionStore
import com.anpfuel.data.enterprise.trip.ProtectedIncidentStore
import com.anpfuel.data.enterprise.trip.ProtectedTripStore
import com.anpfuel.data.local.auth.AccountHttpApi
import com.anpfuel.data.local.auth.AndroidAnonymousDeviceKeys
import com.anpfuel.data.local.auth.AndroidKeystoreKeys
import com.anpfuel.data.local.auth.KeystoreAccountKey
import com.anpfuel.data.local.auth.KeystoreSessionStore
import com.anpfuel.data.remote.AnonymousProofHttpClient
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.attachment.AttachmentLabel
import com.anpfuel.domain.enterprise.attachment.AttachmentPolicy
import com.anpfuel.domain.enterprise.attachment.AttachmentTarget
import com.anpfuel.domain.enterprise.document.DocumentTargetKind
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentReport
import com.anpfuel.domain.enterprise.attachment.ReceiptInspection
import com.anpfuel.domain.enterprise.attachment.ReceiptIntake
import com.anpfuel.domain.enterprise.attachment.ReceiptLegibility
import com.anpfuel.domain.enterprise.attachment.ReceiptSource
import com.anpfuel.domain.enterprise.fleet.MyAssets
import com.anpfuel.domain.enterprise.fueling.FillLevel
import com.anpfuel.domain.enterprise.fueling.FuelProduct
import com.anpfuel.domain.enterprise.fueling.Payer
import com.anpfuel.domain.enterprise.fueling.PaymentMethod
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistAnswer
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistContext
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistOutcome
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistPresentation
import com.anpfuel.domain.enterprise.meter.MeterEntryForm
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.sync.QueueRetryPolicy
import com.anpfuel.domain.enterprise.sync.SyncLimits
import com.anpfuel.domain.enterprise.trip.MissionAction
import com.anpfuel.domain.enterprise.trip.MissionAnswerState
import com.anpfuel.domain.enterprise.trip.MissionInboxView
import com.anpfuel.domain.enterprise.trip.MissionLocalFailure
import com.anpfuel.domain.enterprise.trip.TripAssetLabel
import com.anpfuel.domain.enterprise.trip.TripCommand
import com.anpfuel.domain.enterprise.trip.TripLocalState
import com.anpfuel.domain.enterprise.trip.TripMissionOperations
import com.anpfuel.domain.enterprise.trip.TripMissionResponse
import com.anpfuel.domain.enterprise.trip.TripMissionState
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripReviewState
import com.anpfuel.domain.enterprise.trip.TripView
import com.anpfuel.domain.portable.PortableAuth
import java.io.Closeable
import java.io.File
import java.net.InetAddress
import java.security.KeyStore
import java.security.cert.CertificateFactory
import java.time.Instant
import java.time.ZoneId
import java.util.UUID
import java.util.concurrent.atomic.AtomicInteger
import javax.net.ssl.SSLContext
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager
import kotlinx.coroutines.runBlocking
import okhttp3.Dns
import okhttp3.OkHttpClient
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Opt-in five-process EMP-TRIP-021 acceptance against the private ordinary PostGIS/HTTPS mission fixture
 * (orgsync_mission_native_fixture_test.go), with the product's real protected store, queue, producers, signer, company cookie
 * client and own-list gateway. Stage 1 is online (custody of both organizations, the reference pull and the missions copy);
 * the driver removes the route; stage 2 answers both missions offline; the owner reassigns the second mission; stage 3 keeps
 * both answers across a process death; the route returns for stage 4 (one answer confirmed, the reassigned one denied alone,
 * the planned trip started, paused and resumed) and stage 5 (the finish completes the mission).
 * Optional enterpriseReview=1 extends stage 5 with a submission. After a manager returns that trip on the web,
 * stage 6 reads the driver's own reason and resubmits. A subsequent web approval is checked in stage 7.
 * Optional enterpriseField=1 adds a cached departure checklist and a second offline interval (4b) for two
 * vehicle costs, each with a different synthetic JPEG. Both are reopened and delivered during stage 5.
 * Optional enterpriseIncident=1 reports one damage offline and adds a third, synthetic image after the report.
 * Optional enterpriseTripCosts=1 names the selected trip on both cost envelopes, including after a restart.
 * Optional enterpriseFuelingReview=1 types the purchase a second time by mistake, then signs the correction the
 * company asked for and cancels the repeated entry (B-BR-EMP-635) in stage 6 and checks both answers in stage 7.
 * Optional enterpriseExpenseReview=1 also checks the returned toll and its correction during stages 6 and 7.
 */
@RunWith(AndroidJUnit4::class)
class EnterpriseMissionNativeDeviceTest {
    private val context: Context get() = InstrumentationRegistry.getInstrumentation().targetContext

    @Test
    fun stage1OnlineCustodyReferencesAndMissionsCopy(): Unit = runBlocking {
        val fixture = readFixture(fixtureFile())
        val graph = Graph(context, fixture, seed = true)
        try {
            assertEquals("Unexpected previous native mission stage", 0, graph.preferences.getInt(STAGE_NUMBER, 0))
            graph.establishCustody()
            val (a, b) = fixture.organizations
            assertNotNull(graph.references.refresh(graph.source.deliveryAccount(), a.partition(fixture)).cache)
            val inbox = graph.missions.refresh(graph.source.account(), a.context(fixture))
            assertTrue(inbox.refreshed); assertFalse(inbox.stale); assertEquals(0L, inbox.ageMillis!! / 60_000)
            assertEquals(fixture.missions.toSet(), inbox.missions.map { it.missionId }.toSet())
            for (mission in inbox.missions) {
                assertEquals(TripMissionState.ASSIGNED, mission.state)
                assertEquals(3L, mission.item!!.revision)
                assertEquals(a.asset, mission.item!!.assetId)
                assertEquals(setOf(MissionAction.ACCEPT, MissionAction.DECLINE), mission.actions)
            }
            assertEquals("Cliente Norte, doca 3", inbox.missions.single { it.missionId == fixture.missions[0] }.item!!.plan!!.destinationText)
            // Organization B's own list is its own: empty, with its own age.
            val other = graph.missions.refresh(graph.source.account(), b.context(fixture))
            assertTrue(other.refreshed && other.missions.isEmpty())
            assertEquals(2, graph.ownLists.get())
            if (withField) graph.fetchChecklist(a)
            graph.mark(1)
        } finally { graph.close() }
    }

    @Test
    fun stage2OfflineAnswersAreDurableAndOnlineOnlyRefreshSaysSo(): Unit = runBlocking {
        val fixture = readFixture(fixtureFile())
        val graph = Graph(context, fixture, seed = false)
        try {
            graph.requireStage(1)
            val (a, b) = fixture.organizations
            for (mission in fixture.missions) graph.missions.respond(graph.source.account(), a.context(fixture), mission, TripMissionResponse.ACCEPT, null)
            val inbox = graph.inbox(a)
            for (mission in inbox.missions) {
                assertEquals("An offline answer is only saved", MissionAnswerState.SAVED, mission.answer)
                assertEquals(TripMissionState.ASSIGNED, mission.state)
                assertEquals("No planned start before the company confirms", MissionLocalFailure.NOT_CONFIRMED, mission.startBlocked)
                assertTrue(mission.actions.isEmpty())
            }
            if (withField) graph.recordChecklist(a)
            // Online only: the refresh reaches nothing, keeps the copy and its age (BR-OFFL-016/017).
            val failure = try { graph.missions.refresh(graph.source.account(), a.context(fixture)); null } catch (unreachable: MissionUnreachable) { unreachable.error }
            assertNotNull("An offline refresh is never reported done", failure)
            assertEquals(2, graph.inbox(a).missions.size)
            // A delivery attempt without a route sends nothing; organization B shows and queues nothing of A.
            graph.delivery.dispatch(graph.source.account(), a.partition(fixture))
            assertEquals(0, graph.operationsSent.get())
            assertTrue(graph.inbox(b).missions.isEmpty())
            assertTrue(graph.answers(b).isEmpty())
            graph.mark(2)
        } finally { graph.close() }
    }

    @Test
    fun stage3OfflineAfterProcessDeathAndReassignmentKeepsBothAnswers(): Unit = runBlocking {
        val fixture = readFixture(fixtureFile())
        val graph = Graph(context, fixture, seed = false)
        try {
            graph.requireStage(2)
            assertTrue("The owner's reassignment must precede this stage", File(context.noBackupFilesDir, "enterprise-native-mission-reassigned").exists())
            val (a, _) = fixture.organizations
            val inbox = graph.inbox(a)
            assertEquals(listOf(MissionAnswerState.SAVED, MissionAnswerState.SAVED), inbox.missions.map { it.answer })
            val answers = graph.answers(a)
            assertEquals(2, answers.size)
            for (entry in answers.values) {
                // Sealed to the creation partition: organization, membership and enrollment of A (BR-OFFL-003).
                assertEquals(a.id, entry.operation.binding.organizationId)
                assertEquals(a.member, entry.operation.membershipId)
                assertEquals(3L, TripMissionOperations.read(entry.operation).revision)
                assertNull(entry.acknowledgement)
            }
            graph.assertProtectedSurfaces(fixture.missions + listOf("Cliente Norte", "Cliente Sul", "mission-inbox", TripMissionOperations.RESPOND))
            if (withField) graph.departure(a, EnterpriseSyncStatus.SAVED_ON_DEVICE)
            graph.mark(3)
        } finally { graph.close() }
    }

    @Test
    fun stage4ReconnectionConfirmsOneDeniesTheOtherAloneAndStartsThePlannedTrip(): Unit = runBlocking {
        val fixture = readFixture(fixtureFile())
        val graph = Graph(context, fixture, seed = false)
        try {
            graph.requireStage(3)
            val (a, _) = fixture.organizations
            val (first, reassigned) = fixture.missions
            // Ordinary work (including the departure checklist) precedes the two independently batched
            // mission answers. A receipt for the first answer does not prove the other one was attempted.
            graph.deliverUntil(a) { inbox ->
                inbox.missions.first { it.missionId == first }.answer == MissionAnswerState.ACCEPTED &&
                    graph.deniedBatchesAlone() && graph.answers(a).values.single {
                        TripMissionOperations.read(it.operation).missionId == reassigned
                    }.retry.attempts >= 1
            }
            val answers = graph.answers(a)
            val denied = answers.values.single { TripMissionOperations.read(it.operation).missionId == reassigned }
            assertNull("The denied answer is never shown accepted", denied.acknowledgement)
            assertTrue("The denied answer stays saved and retried", denied.retry.attempts >= 1)
            assertTrue("A denial is answered only to a batch of one answer", graph.deniedBatchesAlone())
            // The answer's own receipt proves the acceptance; a refresh shows the company's list.
            val refreshed = graph.missions.refresh(graph.source.account(), a.context(fixture))
            assertEquals(TripMissionState.ACCEPTED, refreshed.missions.single { it.missionId == first }.state)
            assertEquals(MissionAnswerState.NOT_CONFIRMED_REMOVED, refreshed.missions.single { it.missionId == reassigned }.answer)
            assertEquals(setOf(MissionAction.START_TRIP), refreshed.missions.single { it.missionId == first }.actions)
            // The planned trip on the mission's vehicle, with the mission reference, then pause and resume.
            val cached = requireNotNull(graph.references.cached(graph.source.account(), a.partition(fixture)))
            val snapshot = MyAssets.present(cached, graph.clock.read())
            val choice = requireNotNull(MyAssets.choose(a.id, snapshot, a.asset, warningAccepted = true))
            val asset = snapshot.assets.single { it.asset.id == a.asset }.asset
            val meter = choice.meters.single()
            val departure = TripCapture.Reading(TripMeterChoice(meter.id, meter.segmentId, MeterKind.ODOMETER, meter.modulus), MeterEntryForm.KM, "184320")
            graph.trips.start(graph.source.account(), a.context(fixture), choice, TripAssetLabel(asset.name, asset.fleetNumber, asset.plate), departure,
                departureRunId = if (withField) graph.departure(a, EnterpriseSyncStatus.ACCEPTED) else null, missionId = first)
            val trip = graph.trip(a)
            assertEquals(first, trip.missionId)
            graph.trips.lifecycle(graph.source.account(), a.partition(fixture), trip.trip.tripId, TripCommand.PAUSE, "Almoço")
            graph.trips.lifecycle(graph.source.account(), a.partition(fixture), trip.trip.tripId, TripCommand.RESUME, null)
            assertEquals(MissionLocalFailure.ALREADY_STARTED, graph.inbox(a).missions.single { it.missionId == first }.startBlocked)
            graph.deliverUntil(a) { graph.trip(a).let { view -> (listOf(view.start) + view.lifecycle).all { it.sync == EnterpriseSyncStatus.ACCEPTED } } }
            assertEquals(TripMissionState.IN_PROGRESS, graph.missions.refresh(graph.source.account(), a.context(fixture))
                .missions.single { it.missionId == first }.state)
            assertTrue(graph.preferences.edit().putString(TRIP, trip.trip.tripId).commit())
            graph.mark(4)
        } finally { graph.close() }
    }

    private val withField: Boolean get() = InstrumentationRegistry.getArguments().getString("enterpriseField") == "1"

    @Test
    fun stage4bOfflineFuelingExpenseAndReceipts(): Unit = runBlocking {
        check(withField)
        val fixture = readFixture(fixtureFile())
        val graph = Graph(context, fixture, seed = false)
        try {
            graph.requireStage(4)
            val (a, b) = fixture.organizations
            graph.recordCosts(a)
            graph.checkCosts(a, b, stored = false)
            graph.delivery.dispatch(graph.source.account(), a.partition(fixture))
            assertEquals(0, graph.operationsSent.get())
            graph.mark(STAGE_FIELD)
        } finally { graph.close() }
    }

    private val withExpenseReview: Boolean get() = InstrumentationRegistry.getArguments().getString("enterpriseExpenseReview") == "1"
    private val withWebReview: Boolean get() = InstrumentationRegistry.getArguments().getString("enterpriseReview") == "1"

    @Test
    fun stage5TheFinishCompletesTheMission(): Unit = runBlocking {
        val fixture = readFixture(fixtureFile())
        val graph = Graph(context, fixture, seed = false)
        try {
            graph.requireStage(if (withField) STAGE_FIELD else 4)
            val (a, b) = fixture.organizations
            if (withField) {
                graph.checkCosts(a, b, stored = false)
                graph.deliverCosts(a)
                graph.checkCosts(a, b, stored = true)
            }
            val tripId = requireNotNull(graph.preferences.getString(TRIP, null))
            val view = graph.trip(a)
            assertEquals(tripId, view.trip.tripId)
            assertEquals(TripLocalState.IN_PROGRESS, view.trip.state)
            val meter = graph.departureMeter(view)
            graph.trips.finish(graph.source.account(), a.partition(fixture), tripId, TripCapture.Reading(meter, MeterEntryForm.KM, "184610"))
            graph.deliverUntil(a) { graph.trip(a).finish?.sync == EnterpriseSyncStatus.ACCEPTED }
            val inbox = graph.missions.refresh(graph.source.account(), a.context(fixture))
            assertEquals(TripMissionState.COMPLETED, inbox.missions.single { it.missionId == fixture.missions[0] }.state)
            assertEquals(setOf(MissionAction.OPEN_TRIP), inbox.missions.single { it.missionId == fixture.missions[0] }.actions)
            if (withWebReview) {
                graph.trips.markReady(graph.source.account(), a.partition(fixture), tripId)
                graph.deliverUntil(a) { graph.trip(a).submission?.sync == EnterpriseSyncStatus.ACCEPTED }
                graph.mark(5)
            }
        } finally {
            if (!withWebReview) graph.cleanup()
            graph.close()
        }
    }

    @Test
    fun stage6DriverReadsReturnAndResubmitsOnce(): Unit = runBlocking {
        check(withWebReview)
        val fixture = readFixture(fixtureFile())
        val graph = Graph(context, fixture, seed = false)
        try {
            graph.requireStage(5)
            val a = fixture.organizations.first()
            if (withExpenseReview) {
                check(withField)
                graph.verifyExpense(a, correct = true)
            }
            if (graph.withFuelingReview) graph.correctFueling(a, fixture.organizations.last())
            val original = graph.trip(a).trip
            val flow = graph.openReview(a, original.tripId)
            try {
                val decision = requireNotNull(flow.state.value.authorReview)
                assertEquals(TripReviewState.RETURNED, decision.state)
                assertEquals(1L, decision.revision)
                assertEquals(3L, decision.sequence)
                assertTrue("The manager's reason must reach its author", decision.reason == "Conferir o encerramento da viagem")
                val generation = flow.state.value.generation
                val epoch = requireNotNull(flow.state.value.epoch)
                flow.review(original.tripId, decision.revision, epoch, generation)
                flow.review(original.tripId, decision.revision, epoch, generation)
                val saved = graph.trip(a)
                assertEquals(1, saved.trip.resubmissions.size)
                assertTrue(saved.trip.submitOperationId == original.submitOperationId && saved.trip.lastSubmitId != original.lastSubmitId)
                assertEquals(decision.revision, (saved.submission!!.fact as TripOperationFact.Submit).revision)
                assertEquals(EnterpriseSyncStatus.SAVED_ON_DEVICE, saved.submission!!.sync)
                graph.deliverUntil(a) { graph.trip(a).submission?.sync == EnterpriseSyncStatus.ACCEPTED }
                graph.mark(6)
            } finally { flow.close() }
        } finally { graph.close() }
    }

    @Test
    fun stage7DriverReadsApprovalAndCleansUp(): Unit = runBlocking {
        check(withWebReview)
        val fixture = readFixture(fixtureFile())
        val graph = Graph(context, fixture, seed = false)
        try {
            graph.requireStage(6)
            val a = fixture.organizations.first()
            val trip = graph.trip(a).trip
            if (withField) graph.checkCosts(a, fixture.organizations.last(), stored = true)
            if (withExpenseReview) {
                check(withField)
                graph.verifyExpense(a, correct = false)
                graph.verifyFueling(a)
            }
            assertEquals(1, trip.resubmissions.size)
            val flow = graph.openReview(a, trip.tripId)
            try {
                val decision = requireNotNull(flow.state.value.authorReview)
                assertEquals(TripReviewState.APPROVED, decision.state)
                assertEquals(2L, decision.revision)
                assertEquals(6L, decision.sequence)
                assertTrue(decision.revision == trip.reviewRevision && decision.reason.isEmpty())
            } finally { flow.close() }
        } finally {
            graph.cleanup()
            graph.close()
        }
    }

    private fun fixtureFile() = File(context.noBackupFilesDir, "enterprise-native-mission-fixture.json")

    private class Organization(val id: String, val member: String, val employee: String, val asset: String) {
        fun partition(fixture: SourceFixture) = EnterprisePartition.of(fixture.session.accountId, fixture.origin, id)
        fun context(fixture: SourceFixture) = EnterpriseContextSummary(partition(fixture), member, "Synthetic missions", employee)
        override fun toString(): String = "MissionFixtureOrganization(redacted)"
    }
    private class SourceFixture(val origin: String, val certificate: String, val session: PortableAuth.Session, val organizations: List<Organization>,
        val missions: List<String>) {
        override fun toString(): String = "MissionSourceFixture(redacted)"
    }

    private class Graph(private val context: Context, private val fixture: SourceFixture, seed: Boolean) : Closeable {
        val preferences = context.getSharedPreferences("enterprise-native-mission", Context.MODE_PRIVATE)
        private val fence = EnterpriseSessionFence()
        private val platformKeys = AndroidKeystoreKeys()
        private val sessions = EnterpriseFencedSessionStore(KeystoreSessionStore(preferences, platformKeys, SESSION_ALIAS), fence)
        private val accountKeys = KeystoreAccountKey(preferences, platformKeys, BACKUP_ALIAS)
        init {
            if (seed) {
                assertNull("Unexpected existing native mission session", sessions.load())
                sessions.save(fixture.session)
            }
            val current = sessions.load() ?: throw AssertionError("Retained native mission session is unavailable")
            assertTrue("Retained source changed ownership", current.accountId == fixture.session.accountId && current.familyId == fixture.session.familyId)
        }
        /** Intake answers actually received from the source (a refused connection is never counted), with each batch's size. */
        val operationsSent = AtomicInteger()
        val ownLists = AtomicInteger()
        private val batches: MutableList<Pair<Int, Int>> = java.util.Collections.synchronizedList(mutableListOf())
        private val http = fixtureHttp(fixture.certificate).newBuilder().addInterceptor { chain ->
            val request = chain.request()
            val size = if (request.url.encodedPath.endsWith("/sync/operations")) request.body?.let { body ->
                val buffer = okio.Buffer().also { body.writeTo(it) }
                JSONObject(buffer.readUtf8()).getJSONArray("operations").length()
            } ?: 0 else 0
            chain.proceed(request).also {
                val path = request.url.encodedPath
                if (path.endsWith("/sync/operations")) { operationsSent.incrementAndGet(); batches += it.code to size }
                if (path.endsWith("/missions/mine/list")) ownLists.incrementAndGet()
            }
        }.build()
        private val auth = AuthFlow(AuthPorts(sessions, accountKeys, AuthWallClock { System.currentTimeMillis() / 1000 },
            PortableNonceSource { UUID.randomUUID().toString() }, AccountHttpApi(http, fixture.origin)))
        private val deviceKeys = AndroidAnonymousDeviceKeys(auth, ApiEnvironment.PREVIEW)
        private val proof = PhotoProofTransport(deviceKeys, AnonymousProofHttpClient(http, fixture.origin), auth, fixture.origin, http)
        private val signer = EnterpriseIdentityV1ContactSigner(proof)
        private val contact = EnterpriseDeviceContactClient(http, fixture.origin, sessions, auth, fence, signer)
        private val files = EnterpriseModule.vaultFiles(context)
        private val keys = EnterpriseModule.vaultKeys()
        private val erasure = EnterpriseVaultErasure(files, keys, fence)
        val clock = AndroidEnterpriseDeviceClock(context)
        private val persistence = ProtectedEnterprisePersistence(files, keys, fence, erasure,
            { sessions.load()?.let { EnterpriseLocalIdentity(it.accountId, fixture.origin, it.familyId) } }, clock::read, contact)
        val source = EnterpriseOperationSessionSource(fixture.origin, sessions, auth, fence, persistence::protectedEnrollment)
        val references = EnterpriseReferenceService(source, ProtectedReferenceCacheStore(persistence),
            EnterpriseReferenceHttpClient(http, source, signer), clock::read)
        private val queue = ProtectedEnterpriseQueue(persistence)
        private val hints = EnterpriseTripStartHints()
        val delivery = EnterpriseQueueService(source, queue, EnterpriseOperationHttpClient(http, source, signer, SyncLimits.DEFAULT),
            EnterpriseQueueRegistry(*EnterpriseTripProducers.all(hints), *EnterpriseMissionProducers.all(),
                *EnterpriseChecklistProducers.all(), EnterpriseFuelingProducer(), *EnterpriseFuelingAuthorProducer.all(), EnterpriseExpenseProducer(), EnterpriseIncidentProducer()), clock::read,
            entropy = { 0L }, retryPolicy = QueueRetryPolicy(2_000, 8_000))
        private val tripStore = ProtectedTripStore(persistence)
        private val missionStore = ProtectedMissionStore(persistence)
        private val company = CompanyAccessClient(http, fixture.origin, sessions, auth, fence)
        val trips = EnterpriseTripService(source, delivery::save, tripStore, hints, clock::read, { ZoneId.systemDefault() }, missions = missionStore, incidentStore = ProtectedIncidentStore(persistence))
        val missions = EnterpriseMissionService(source, delivery::save, missionStore, EnterpriseMissionHttpGateway(company), tripStore, clock::read,
            { ZoneId.systemDefault() })

        private val checklists = EnterpriseChecklistService(source, delivery::save, ProtectedChecklistStore(persistence),
            EnterpriseChecklistHttpGateway(company), { ZoneId.systemDefault() })
        private val fueling = EnterpriseFuelingService(source, delivery::save, ProtectedFuelingStore(persistence), { ZoneId.systemDefault() }, tripStore = tripStore)
        private val expense = EnterpriseExpenseService(source, delivery::save, ProtectedExpenseStore(persistence), { ZoneId.systemDefault() }, tripStore = tripStore)
        private val attachmentStore = ProtectedAttachmentStore(persistence)
        private val attachments = EnterpriseAttachmentService(source, attachmentStore, EnterpriseAttachmentHttpClient(http, source, signer),
            clock::read, Instant::now, entropy = { 0L }, newId = { UUID.randomUUID().toString() }, enabled = true,
            retryPolicy = QueueRetryPolicy(2_000, 8_000))
        private val receipts = EnterpriseReceipts(attachments, enabled = true)

        suspend fun fetchChecklist(a: Organization) {
            val cached = checklists.fetch(source.account(), a.context(fixture), a.asset, ChecklistContext.DEPARTURE)
            assertTrue(cached.required)
            val template = requireNotNull(cached.template)
            assertEquals(listOf("Luzes", "Freios", "Pneus"), template.items.map { it.label })
            assertEquals(listOf(false, true, false), template.items.map { it.critical })
            assertEquals(listOf(true, false, false), template.items.map { it.optional })
        }

        suspend fun recordChecklist(a: Organization) {
            val partition = a.partition(fixture)
            val run = checklists.start(source.account(), partition, a.asset, ChecklistContext.DEPARTURE)
            for (position in 1..3) checklists.answer(source.account(), partition, run, position, ChecklistAnswer.OK, null)
            checklists.complete(source.account(), partition, run, acknowledged = false)
            assertTrue(run == departure(a, EnterpriseSyncStatus.SAVED_ON_DEVICE))
        }

        suspend fun departure(a: Organization, expected: EnterpriseSyncStatus): String {
            val snapshot = checklists.snapshot(source.account(), a.partition(fixture))
            val run = requireNotNull(snapshot.book).runs.single()
            val view = ChecklistPresentation.view(run, snapshot.entries, checklists.now())
            assertEquals(ChecklistOutcome.COMPLETED_OK, view.outcome)
            assertEquals(expected, view.sync)
            return run.runId
        }

        private suspend fun receipt(seed: Int): ReceiptDraft {
            val bytes = EnterpriseSyncResilienceNativeDeviceTest.receiptJpeg(seed)
            val accepted = ReceiptIntake.inspect(bytes, ReceiptSource.CAMERA) as ReceiptInspection.Accepted
            val sample = AndroidReceiptOriginals(context).sample(accepted.original.bytes())
            return ReceiptDraft(accepted.original, ReceiptLegibility.assess(sample))
        }

        val withFuelingReview = InstrumentationRegistry.getArguments().getString("enterpriseFuelingReview") == "1"
        private val withIncident = InstrumentationRegistry.getArguments().getString("enterpriseIncident") == "1"
        private val fileCount = if (withIncident) 3 else 2

        private fun selectedCostTrip(): String? =
            if (InstrumentationRegistry.getArguments().getString("enterpriseTripCosts") == "1")
                requireNotNull(preferences.getString(TRIP, null)) else null

        suspend fun recordCosts(a: Organization) {
            val cache = requireNotNull(references.cached(source.account(), a.partition(fixture)))
            val choice = requireNotNull(MyAssets.choose(a.id, MyAssets.present(cache, clock.read()), a.asset, warningAccepted = true))
            val meter = choice.meters.single()
            val reading = TripCapture.Reading(TripMeterChoice(meter.id, meter.segmentId, MeterKind.ODOMETER, meter.modulus), MeterEntryForm.KM, "184532")
            val fuels = FuelingFlow(source, fueling, fence, receipts) { account, partition -> delivery.dispatch(account, partition) }
            val expenses = ExpenseFlow(source, expense, fence, receipts) { account, partition -> delivery.dispatch(account, partition) }
            try {
                val selectedTrip = selectedCostTrip()
                fuels.open(a.context(fixture), fence.epoch)
                if (selectedTrip != null) assertTrue(fuels.state.value.tripOptions.single { it.assetId == a.asset }.tripId == selectedTrip)
                fuels.record(choice, FuelingForm(FuelProduct.DIESEL_S10, "50", "324,50", null, "6,490", FillLevel.PARTIAL,
                    Payer.COMPANY, PaymentMethod.FUEL_CARD, reading, "Posto sintético", linkedTripId = selectedTrip), receipt(1), fence.epoch, fuels.state.value.generation)
                assertNotNull("The fueling was not saved", fuels.state.value.lastSaved)
                if (withFuelingReview) {
                    val first = fuels.state.value.lastSaved
                    fuels.record(choice, FuelingForm(FuelProduct.DIESEL_S10, "50", "342,50", null, null, FillLevel.PARTIAL,
                        Payer.COMPANY, PaymentMethod.FUEL_CARD, reading, "Posto sintético"), null, fence.epoch, fuels.state.value.generation)
                    assertTrue("The repeated entry was not saved", fuels.state.value.lastSaved != first)
                }
                expenses.open(a.context(fixture), fence.epoch)
                if (selectedTrip != null) assertTrue(expenses.state.value.tripOptions.single { it.assetId == a.asset }.tripId == selectedTrip)
                expenses.record(choice, ExpenseForm("TOLL", "12,50", "12,50", ExpensePayer.EMPLOYEE, linkedTripId = selectedTrip),
                    receipt(2), fence.epoch, expenses.state.value.generation)
                assertNotNull("The expense was not saved", expenses.state.value.lastSaved)
            } finally { fuels.close(); expenses.close() }
            if (withIncident) {
                val trip = requireNotNull(preferences.getString(TRIP, null))
                val report = IncidentReport.draft("DAMAGE", null, "Risco superficial na porta", "Porta direita", false)
                val owner = trips.reportIncident(source.account(), a.context(fixture), trip, report)
                val saved = trips.incidents(source.account(), a.partition(fixture)).single()
                assertTrue(saved.fact.operationId == owner && saved.fact.tripId == trip && saved.fact.assetId == a.asset)
                receipts.save(a.partition(fixture), owner, AttachmentTarget(DocumentTargetKind.INCIDENT, saved.fact.reportId), receipt(3))
                assertProtectedSurfaces(listOf(report.description, requireNotNull(report.location), saved.fact.reportId))
            }
        }

        suspend fun checkCosts(a: Organization, b: Organization, stored: Boolean) {
            val expected = if (stored) EnterpriseSyncStatus.ACCEPTED else EnterpriseSyncStatus.SAVED_ON_DEVICE
            val partition = a.partition(fixture)
            val purchases = fueling.fuelings(source.account(), partition)
            assertEquals(if (withFuelingReview) 2 else 1, purchases.size)
            assertTrue(purchases.all { it.sync == expected })
            val fuel = purchases.single { it.fact.amounts.paid == PAID }
            val toll = expense.expenses(source.account(), partition).single()
            assertTrue(fuel.fact.linkedTripId == selectedCostTrip() && toll.fact.linkedTripId == selectedCostTrip())
            assertEquals(expected, fuel.sync)
            assertEquals(expected, toll.sync)
            val photos = attachments.attachments(partition)
            val owners = mutableSetOf(fuel.fact.operationId, toll.fact.operationId)
            val reports = trips.incidents(source.account(), partition)
            if (withIncident) {
                val report = reports.single()
                assertEquals(expected, report.sync)
                assertTrue(report.fact.tripId == preferences.getString(TRIP, null) && report.fact.assetId == a.asset)
                assertFalse(report.fact.report.blocksUse)
                val photo = photos.single { it.attachment.ownerOperationId == report.fact.operationId }
                assertEquals(DocumentTargetKind.INCIDENT, photo.attachment.target.kind)
                assertTrue(photo.attachment.target.id == report.fact.reportId)
                owners += report.fact.operationId
            } else assertTrue(reports.isEmpty())
            assertEquals(fileCount, photos.size)
            assertEquals(fileCount, photos.map { it.attachment.sha256 }.distinct().size)
            assertTrue(photos.map { it.attachment.ownerOperationId }.toSet() == owners)
            for (photo in photos) {
                val bytes = attachmentStore.bytes(source.attempt(source.account(), partition), photo.attachment.documentId)
                if (stored) {
                    assertEquals(AttachmentLabel.VERIFIED, photo.label)
                    assertNull(bytes)
                } else {
                    assertTrue(photo.attachment.sha256 == AttachmentPolicy.sha256(requireNotNull(bytes)))
                    bytes.fill(0)
                }
            }
            val other = b.partition(fixture)
            assertTrue(checklists.snapshot(source.account(), other).book?.runs.isNullOrEmpty())
            assertTrue(fueling.fuelings(source.account(), other).isEmpty())
            assertTrue(expense.expenses(source.account(), other).isEmpty())
            assertTrue(trips.incidents(source.account(), other).isEmpty())
            assertTrue(attachments.attachments(other).isEmpty())
            assertTrue(trips.trips(source.account(), other).isEmpty())
        }

        suspend fun deliverCosts(a: Organization) {
            val partition = a.partition(fixture)
            deliverUntil(a) {
                fueling.fuelings(source.account(), partition).all { it.sync == EnterpriseSyncStatus.ACCEPTED } &&
                    expense.expenses(source.account(), partition).single().sync == EnterpriseSyncStatus.ACCEPTED &&
                    (!withIncident || trips.incidents(source.account(), partition).single().sync == EnterpriseSyncStatus.ACCEPTED)
            }
            for (attempt in 1..15) {
                attachments.deliver(source.deliveryAccount(), partition)
                val photos = attachments.attachments(partition)
                if (photos.size == fileCount && photos.all { it.label == AttachmentLabel.VERIFIED }) return
                Thread.sleep(2_000)
            }
            throw AssertionError("The expected synthetic files were not stored")
        }

        private fun fuelingFlow() = FuelingFlow(source, fueling, fence, receipts, EnterpriseFuelingHttpGateway(company)) { account, partition ->
            delivery.dispatch(account, partition)
        }
        private suspend fun FuelingFlow.read(id: String): FuelingAuthorReview {
            openFueling(id, fence.epoch, state.value.generation)
            review(id, fence.epoch, state.value.generation)
            assertNull("The author must be able to read the fueling", state.value.reviewFailed)
            return requireNotNull(state.value.authorReview)
        }

        /** 50 L for R$ 324.50 becomes 48 L for R$ 311.52 and the repeated entry is cancelled, each signed once. */
        suspend fun correctFueling(a: Organization, b: Organization) {
            val partition = a.partition(fixture)
            val flow = fuelingFlow()
            try {
                flow.open(a.context(fixture), fence.epoch)
                val original = flow.state.value.fuelings.single { it.fact.amounts.paid == PAID }.fact
                val repeated = flow.state.value.fuelings.single { it.fact.amounts.paid != PAID }.fact
                val returned = flow.read(original.fuelingId)
                assertEquals(FuelingReviewState.RETURNED, returned.state)
                assertEquals(listOf(1L, 3L), listOf(returned.revision, returned.sequence))
                assertTrue("The fueling return must reach its author", returned.reason == "A bomba mostra 48 litros")
                assertEquals(FuelingRevisionValues(FuelProduct.DIESEL_S10, 50_000, PAID, FillLevel.PARTIAL), returned.values)
                val generation = flow.state.value.generation
                repeat(2) { flow.change(original.fuelingId, FuelingAuthorForm.Correction("48", "311,52", FillLevel.PARTIAL), fence.epoch, generation) }
                val waiting = requireNotNull(flow.state.value.openFueling).changes.single()
                assertEquals(EnterpriseSyncStatus.SAVED_ON_DEVICE, waiting.sync)
                assertProtectedSurfaces(listOf(original.fuelingId, waiting.change.operationId, "311,52"))

                assertEquals(FuelingReviewState.SUBMITTED, flow.read(repeated.fuelingId).state)
                flow.change(repeated.fuelingId, FuelingAuthorForm.Cancellation("Digitado duas vezes"), fence.epoch, flow.state.value.generation)
                assertEquals(1, requireNotNull(flow.state.value.openFueling).changes.size)
                deliverUntil(a) { fueling.fuelings(source.account(), partition).all { it.changes.single().accepted } }
                // Another round after both receipts sends nothing again.
                delivery.dispatch(source.deliveryAccount(), partition)
                val after = fueling.fuelings(source.account(), partition)
                assertEquals(CORRECTED, after.single { it.fact.fuelingId == original.fuelingId }.corrected?.paid)
                assertEquals(PAID, after.single { it.fact.fuelingId == original.fuelingId }.fact.amounts.paid)
                assertEquals(FuelingReviewLine.CANCELLED, after.single { it.fact.fuelingId == repeated.fuelingId }.review)
                assertTrue(fueling.fuelings(source.account(), b.partition(fixture)).isEmpty())
            } finally { flow.close() }
        }

        suspend fun verifyFueling(a: Organization) {
            val flow = fuelingFlow()
            try {
                flow.open(a.context(fixture), fence.epoch)
                if (withFuelingReview) {
                    val repeated = flow.state.value.fuelings.single { it.fact.amounts.paid != PAID }
                    assertEquals(FuelingReviewLine.CANCELLED, repeated.review)
                    // The signed cancellation is final here: nothing is left to ask or change.
                    flow.openFueling(repeated.fact.fuelingId, fence.epoch, flow.state.value.generation)
                    flow.review(repeated.fact.fuelingId, fence.epoch, flow.state.value.generation)
                    assertNull(flow.state.value.authorReview)
                    flow.change(repeated.fact.fuelingId, FuelingAuthorForm.Cancellation("Outra vez"), fence.epoch, flow.state.value.generation)
                    assertEquals(1, requireNotNull(flow.state.value.openFueling).changes.size)
                }
                val fuel = flow.state.value.fuelings.single { it.fact.amounts.paid == PAID }
                assertEquals(EnterpriseSyncStatus.ACCEPTED, fuel.sync)
                val decision = flow.read(fuel.fact.fuelingId)
                assertEquals(FuelingReviewState.APPROVED, decision.state)
                assertEquals(if (withFuelingReview) 2L else 1L, decision.revision)
                assertEquals(if (withFuelingReview) 6L else 3L, decision.sequence)
                assertEquals(if (withFuelingReview) FuelingRevisionValues(FuelProduct.DIESEL_S10, 48_000, CORRECTED, FillLevel.PARTIAL)
                    else FuelingRevisionValues(FuelProduct.DIESEL_S10, 50_000, PAID, FillLevel.PARTIAL), decision.values)
                assertFalse(fuel.canCorrect(decision) || fuel.canCancel(decision))
                assertTrue(decision.reason.isEmpty())
                assertEquals(EnterpriseSyncStatus.ACCEPTED, flow.state.value.openFueling?.sync)
            } finally { flow.close() }
        }

        suspend fun verifyExpense(a: Organization, correct: Boolean) {
            val flow = ExpenseFlow(source, expense, fence, receipts, EnterpriseExpenseHttpGateway(company)) { account, partition ->
                delivery.dispatch(account, partition)
            }
            try {
                flow.open(a.context(fixture), fence.epoch)
                val original = flow.state.value.expenses.single().fact
                assertEquals(1250L, original.companyCentavos)
                flow.openExpense(original.expenseId, fence.epoch, flow.state.value.generation)
                flow.review(original.expenseId, null, fence.epoch, flow.state.value.generation)
                assertNull("The author must be able to read the expense", flow.state.value.reviewFailed)
                val review = requireNotNull(flow.state.value.authorReview)
                val corrected = ExpenseReviewValues("TOLL", "EMPLOYEE", 1250, 1000)
                if (correct) {
                    assertEquals(ExpenseReviewState.RETURNED, review.state)
                    assertEquals(1L, review.revision)
                    assertEquals(3L, review.sequence)
                    assertTrue("The expense return must reach its author", review.reason == "Conferir o valor do pedágio")
                    assertEquals(corrected.copy(company = 1250), review.amounts)
                    val generation = flow.state.value.generation
                    val form = ExpenseForm("TOLL", "12,50", "10,00", ExpensePayer.EMPLOYEE)
                    repeat(2) { flow.review(original.expenseId, form, fence.epoch, generation) }
                    assertNull("The correction must be acknowledged", flow.state.value.reviewFailed)
                    assertEquals(review.afterCorrection(corrected), flow.state.value.authorReview)
                } else {
                    assertEquals(ExpenseReviewState.APPROVED, review.state)
                    assertEquals(2L, review.revision)
                    assertEquals(6L, review.sequence)
                    assertEquals(corrected, review.amounts)
                }
                assertEquals(1250L, flow.state.value.expenses.single().fact.companyCentavos)
            } finally { flow.close() }
        }

        suspend fun openReview(organization: Organization, tripId: String): TripFlow {
            val flow = TripFlow(source, trips, fence, reviews = EnterpriseMissionHttpGateway(company)) { account, partition ->
                delivery.dispatch(account, partition)
            }
            flow.open(organization.context(fixture), fence.epoch)
            flow.openTrip(tripId, fence.epoch, flow.state.value.generation)
            flow.review(tripId, null, fence.epoch, flow.state.value.generation)
            assertNull("An online own review must be readable", flow.state.value.reviewFailed)
            return flow
        }

        suspend fun inbox(organization: Organization): MissionInboxView = missions.inbox(source.account(), organization.partition(fixture))
        suspend fun answers(organization: Organization) = missionStore.read(source.attempt(source.account(), organization.partition(fixture))).entries
        suspend fun trip(organization: Organization): TripView = trips.trips(source.account(), organization.partition(fixture)).single()
        fun departureMeter(view: TripView): TripMeterChoice {
            val evidence = (view.start.fact as com.anpfuel.domain.enterprise.trip.TripOperationFact.Start).evidence
                as com.anpfuel.domain.enterprise.trip.TripEvidence.Reading
            return TripMeterChoice(evidence.meterId, evidence.segmentId, evidence.value.kind, null)
        }
        /** Every refused batch held exactly one operation: the denied answer. */
        fun deniedBatchesAlone(): Boolean = synchronized(batches) { batches.any { it.first != 200 } && batches.filter { it.first != 200 }.all { it.second == 1 } }
        suspend fun deliverUntil(organization: Organization, done: suspend (MissionInboxView) -> Boolean) {
            val diagnostics = StringBuilder()
            for (attempt in 1..30) {
                val result = try { delivery.dispatch(source.deliveryAccount(), organization.partition(fixture)) }
                    catch (failure: Exception) { diagnostics.append("dispatch ").append(failure.javaClass.simpleName).append("; "); null }
                result?.let { diagnostics.append("attempted=${it.attempted} completed=${it.completed} retryable=${it.retryable} ") }
                diagnostics.append("batches=${synchronized(batches) { batches.toList() }}; ")
                if (done(inbox(organization))) return
                Thread.sleep(2_000)
            }
            throw AssertionError("The expected receipts did not arrive: $diagnostics")
        }
        fun mark(stage: Int) = assertTrue("Stage marker must be durable before process termination",
            preferences.edit().putInt(STAGE, Process.myPid()).putInt(STAGE_NUMBER, stage).commit())
        fun requireStage(previous: Int) {
            val pid = preferences.getInt(STAGE, 0)
            assertTrue("Stage $previous must run in an earlier process", pid > 0 && pid != Process.myPid() && preferences.getInt(STAGE_NUMBER, 0) == previous)
        }

        suspend fun establishCustody() {
            val local = EnterpriseLocalContext({ sessions.load()?.accountId }, { fixture.origin }, persistence, { fence.epoch })
            fun binding() = sessions.load()?.let { EnterpriseAccessBinding(it.accountId, fixture.origin, it.familyId, fence.epoch) }
            for (organization in fixture.organizations) {
                val before = binding() ?: throw AssertionError("Current native proof is unavailable")
                val owner = local.reserveContact(local.acquireOwner(), before, fence, ::binding)
                val handoff = persistence.confirm(EnterpriseDeviceTarget(organization.partition(fixture), organization.member), before, owner)
                local.select(local.consumeContact(owner, handoff, binding()), organization.partition(fixture))
            }
            assertTrue("Actual identity-v1 signing key was not created", deviceKeys.hasKey())
        }

        /** No mission fact, text or credential appears outside encryption. */
        fun assertProtectedSurfaces(secrets: List<String>) {
            for (organization in fixture.organizations) {
                val token = EnterpriseVaultCodec.token(organization.partition(fixture))
                for (generation in files.generations(token)) for (descriptor in listOf(false, true)) {
                    val text = String(files.readGeneration(token, generation, descriptor) ?: continue, Charsets.ISO_8859_1)
                    for (secret in secrets + fixture.session.accountId + fixture.session.accessToken)
                        assertFalse("A mission value appeared outside encryption", text.contains(secret))
                }
            }
        }

        fun cleanup() {
            fixture.organizations.forEach { assertTrue("Native mission cleanup was incomplete", erasure.partitionRevoked(it.partition(fixture))) }
            val identityAlias = AndroidAnonymousDeviceKeys.aliasFor(AuthFlow.AuthState.Active(fixture.session), fixture.origin)
            KeyStore.getInstance("AndroidKeyStore").apply {
                load(null); deleteEntry(identityAlias); deleteEntry(SESSION_ALIAS); deleteEntry(BACKUP_ALIAS)
            }
            assertTrue(preferences.edit().clear().commit())
            for (name in listOf("enterprise-native-mission-fixture.json", "enterprise-native-mission-reassigned")) {
                val file = File(context.noBackupFilesDir, name)
                assertTrue("Private native proof cleanup failed", !file.exists() || file.delete())
                assertFalse("Private native proof survived cleanup", file.exists())
            }
        }

        override fun close() {
            http.connectionPool.evictAll()
            http.dispatcher.executorService.shutdown()
        }
    }

    companion object {
        private const val STAGE_FIELD = 44
        private const val PAID = 32_450L
        private const val CORRECTED = 31_152L
        private const val STAGE = "mission_stage_process"
        private const val STAGE_NUMBER = "mission_stage_number"
        private const val TRIP = "mission_trip"
        private const val SESSION_ALIAS = "enterprise_native_mission_session"
        private const val BACKUP_ALIAS = "enterprise_native_mission_backup"

        private fun readFixture(file: File): SourceFixture = try {
            require(file.isFile && file.length() in 1..32_768)
            val value = JSONObject(file.readText())
            val origin = value.getString("origin").also { require(it == ApiEnvironment.PREVIEW.origin) }
            val account = EnterprisePartition.requireId(value.getString("account_id"))
            val family = EnterprisePartition.requireId(value.getString("family_id"))
            fun token(name: String) = value.getString(name).also { require(it.length in 1..512 && it.all { c -> c.code in 33..126 }) }
            val session = PortableAuth.Session(family, account, token("access_token"), token("refresh_token"),
                value.getLong("access_expires_at"), value.getLong("refresh_expires_at"))
            val certificate = value.getString("certificate_pem").also { require(it.length in 1..8192) }
            val organizations = value.getJSONArray("organizations").also { require(it.length() == 2) }.let { rows ->
                (0 until rows.length()).map { index -> rows.getJSONObject(index).let {
                    Organization(EnterprisePartition.requireId(it.getString("org_id")), EnterprisePartition.requireId(it.getString("membership_id")),
                        EnterprisePartition.requireId(it.getString("employee_id")), EnterprisePartition.requireId(it.getString("asset_id")))
                } }
            }
            val missions = value.getJSONArray("missions").let { rows -> (0 until rows.length()).map { EnterprisePartition.requireId(rows.getString(it)) } }
            require(organizations.map { it.id }.distinct().size == 2 && missions.size == 2)
            SourceFixture(origin, certificate, session, organizations, missions)
        } catch (_: Exception) { throw AssertionError("Disposable mission fixture is invalid") }

        private fun fixtureHttp(pem: String): OkHttpClient = try {
            val certificate = CertificateFactory.getInstance("X.509").generateCertificate(pem.byteInputStream())
            val anchors = KeyStore.getInstance(KeyStore.getDefaultType()).apply { load(null); setCertificateEntry("disposable-mission", certificate) }
            val trust = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()).apply { init(anchors) }
                .trustManagers.single() as X509TrustManager
            val tls = SSLContext.getInstance("TLS").apply { init(null, arrayOf(trust), null) }
            OkHttpClient.Builder().enterpriseFixtureTransport().sslSocketFactory(tls.socketFactory, trust).dns(object : Dns {
                override fun lookup(hostname: String): List<InetAddress> {
                    check(hostname == "api.anpfuel.example.invalid") { "Native mission test refused an unrelated host" }
                    return listOf(InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1)))
                }
            }).followRedirects(false).followSslRedirects(false).retryOnConnectionFailure(false).build()
        } catch (_: Exception) { throw AssertionError("Disposable mission trust anchor is invalid") }
    }
}
