package com.anpfuel.app.capture

import android.content.Context
import androidx.lifecycle.SavedStateHandle
import com.anpfuel.application.port.CaptureFix
import com.anpfuel.application.port.CaptureLocationSource
import com.anpfuel.application.port.PhotoCaptureGate
import com.anpfuel.application.port.PhotoCapturePermission
import com.anpfuel.application.port.ImagePriceOcr
import com.anpfuel.domain.portable.FuelBoardOcr
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.first
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.port.CaptureOcrFlagProvider
import com.anpfuel.application.port.OcrPort
import com.anpfuel.application.portable.PhotoFlow
import com.anpfuel.application.usecase.capture.ConfirmPriceCaptureUseCase
import com.anpfuel.application.usecase.contribution.EnqueueContributionUseCase
import com.anpfuel.application.usecase.contribution.EnqueueReviewOutcome
import com.anpfuel.application.usecase.privacy.TrainingConsentOutcome
import com.anpfuel.application.usecase.privacy.TrainingConsentUseCase
import com.anpfuel.data.local.preferences.TrainingTermsSource
import com.anpfuel.domain.repository.TrainingConsentPurpose
import com.anpfuel.domain.repository.TrainingConsentStatus
import com.anpfuel.domain.repository.TrainingTermsDocument
import java.time.Instant
import kotlinx.coroutines.launch
import com.anpfuel.application.usecase.contribution.GetOwnedContributionsUseCase
import com.anpfuel.application.usecase.directory.GetNearbyServerStationsUseCase
import com.anpfuel.application.usecase.directory.NearbyServerStationsOutcome
import com.anpfuel.domain.discovery.NearbyServerStation
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.portable.PortablePriceOcr
import com.anpfuel.domain.valueobject.FuelProduct
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/**
 * P10-T04: ViewModel gates on flag/permission/cancel and never
 * auto-confirms or uploads.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class CaptureOcrViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val enqueue = mockk<EnqueueContributionUseCase>()

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    private fun viewModel(
        enabled: Boolean,
        hasPermission: Boolean,
        ocrText: (String) -> List<PortablePriceOcr.OcrCandidate> =
            PortablePriceOcr::parseCandidates,
        location: com.anpfuel.domain.valueobject.DeviceLocation? = null,
        nearby: NearbyServerStationsOutcome =
            NearbyServerStationsOutcome.Fresh(emptyList()),
        photo: PhotoFlow.PhotoResult = PhotoFlow.PhotoResult.Ready("photo-1", 120_000, 1),
        locationSource: CaptureLocationSource = CaptureLocationSource { null },
        gate: PhotoCaptureGate = mockk(relaxed = true),
        pixels: ImagePriceOcr = object : ImagePriceOcr {
            override suspend fun recognize(bytes: ByteArray) = FuelBoardOcr.Result(emptyList(), false, false)
        },
        saved: SavedStateHandle = SavedStateHandle(),
        owned: GetOwnedContributionsUseCase = mockk(relaxed = true),
        nearbyDeferred: CompletableDeferred<NearbyServerStationsOutcome>? = null,
        directorySearch: (suspend (String,String,Int) -> com.anpfuel.domain.discovery.ServerStationPage)? = null,
        trainingConsent: TrainingConsentUseCase? = null,
        trainingTerms: TrainingTermsSource? = null,
    ): CaptureOcrViewModel {
        val flags = object : CaptureOcrFlagProvider {
            override fun isEnabled(): Boolean = enabled
        }
        val ocr = object : OcrPort {
            override fun candidatesFromText(text: String) = ocrText(text)
        }
        val useCase = ConfirmPriceCaptureUseCase(flags, ocr)
        val context = mockk<Context>(relaxed = true)
        val permissions = CameraPermissionHandler(context)
        val handler = mockk<CameraPermissionHandler>()
        every { handler.hasCameraPermission() } returns hasPermission
        val locations = mockk<LocationPermissionHandler>()
        every { locations.getLastKnownLocation() } returns location
        val nearbyUseCase = mockk<GetNearbyServerStationsUseCase>()
        io.mockk.coEvery { nearbyUseCase.invoke(any(), any(), any(), any()) } coAnswers { nearbyDeferred?.await() ?: nearby }
        val photos = mockk<PhotoFlow>()
        every { photos.prepareAt(any(), any(), any()) } returns photo
        every { photos.discard(any()) } returns Unit
        val city = mockk<com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase>()
        io.mockk.coEvery { city.city() } returns com.anpfuel.domain.community.FeedCity("5103403", com.anpfuel.domain.valueobject.BrazilianState.MATO_GROSSO, "Test City")
        val stationGateway = mockk<com.anpfuel.domain.repository.ServerStationGateway>()
        io.mockk.coEvery { stationGateway.search(any(), any(), any()) } coAnswers {
            directorySearch?.invoke(firstArg(),secondArg(),thirdArg()) ?: com.anpfuel.domain.discovery.ServerStationPage(listOf(
                ServerStation.create("123e4567-e89b-12d3-a456-426614174000", "Test Station", StationLocationQuality.UNKNOWN, null, null, null, "5103403", "MT", null)), null)
        }
        return CaptureOcrViewModel(useCase, handler, flags, enqueue, locations, nearbyUseCase, photos, locationSource,
            gate, pixels, saved, city, stationGateway, owned, trainingConsent = trainingConsent, trainingTerms = trainingTerms)
    }

    @Test
    fun `restored preview draft cannot use normal submission or forged receipt`() = runTest(dispatcher) {
        val saved = SavedStateHandle(mapOf("previewPhoto" to true, "photoId" to "local-photo",
            "capturedAt" to System.currentTimeMillis(), "amount.GASOLINE_REGULAR" to "5,899"))
        val vm = viewModel(enabled = true, hasPermission = true, saved = saved)
        vm.bindTarget("123e4567-e89b-12d3-a456-426614174000", "GASOLINE_REGULAR")
        vm.submitContributions(); vm.submitConfirmed()
        io.mockk.coVerify(exactly = 0) { enqueue.invokeReview(any()) }
        io.mockk.coVerify(exactly = 0) { enqueue.invoke(any()) }
    }

    @Test
    fun `denied permission surfaces PermissionDenied`() {
        val vm = viewModel(enabled = true, hasPermission = false)
        vm.onCaptureResult(cancelled = false, ocrText = "R$ 5,89")
        assertTrue(vm.state.value is CaptureOcrUiState.PermissionDenied)
    }

    @Test
    fun `cancelled capture surfaces Cancelled`() {
        val vm = viewModel(enabled = true, hasPermission = true)
        vm.onCaptureResult(cancelled = true, ocrText = "R$ 5,89")
        assertTrue(vm.state.value is CaptureOcrUiState.Cancelled)
    }

    @Test
    fun `multi-price capture needs human choice and confirms explicitly`() {
        val vm = viewModel(enabled = true, hasPermission = true)
        vm.onCaptureResult(cancelled = false, ocrText = "R$ 6,19\nR$ 5,89")
        val pending = vm.state.value
        assertTrue(pending is CaptureOcrUiState.NeedsConfirmation)
        assertTrue((pending as CaptureOcrUiState.NeedsConfirmation).candidates.size == 2)

        vm.onConfirm(pending.candidates.first(), null, "STANDARD", true)
        assertTrue(vm.state.value is CaptureOcrUiState.NeedsConfirmation)

        vm.onConfirm(pending.candidates[1], FuelProduct.GASOLINE_REGULAR, null, true)
        assertTrue(vm.state.value is CaptureOcrUiState.NeedsConfirmation)

        vm.onConfirm(pending.candidates[1], FuelProduct.GASOLINE_REGULAR, "STANDARD", true)
        val done = vm.state.value
        assertTrue(done is CaptureOcrUiState.Confirmed)
        assertTrue((done as CaptureOcrUiState.Confirmed).candidate.priceMilli == 5890L)
        assertTrue(done.conditionKind == "STANDARD")
    }

    @Test
    fun `manual price confirms and invalid input keeps candidates`() {
        val vm = viewModel(enabled = true, hasPermission = true)
        vm.onCaptureResult(cancelled = false, ocrText = "5,89")
        val pending = vm.state.value
        assertTrue(pending is CaptureOcrUiState.NeedsConfirmation)

        vm.onConfirmManual("nove", FuelProduct.ETHANOL, "APP", true)
        val kept = vm.state.value
        assertTrue(kept is CaptureOcrUiState.NeedsConfirmation)
        assertTrue((kept as CaptureOcrUiState.NeedsConfirmation).candidates.size == 1)

        vm.onConfirmManual("5,89", FuelProduct.ETHANOL, "APP", true)
        val done = vm.state.value
        assertTrue(done is CaptureOcrUiState.Confirmed)
        val confirmed = done as CaptureOcrUiState.Confirmed
        assertTrue(confirmed.candidate.priceMilli == 5890L)
        assertTrue(confirmed.candidate.manualEntry)
        assertTrue(confirmed.product == FuelProduct.ETHANOL)
        assertTrue(confirmed.conditionKind == "APP")
    }

    @Test
    fun `valid target binds and legacy cnpj is invalid`() {
        val vm = viewModel(enabled = true, hasPermission = true)
        vm.bindTarget("d6c74c23-63db-4c24-a2e5-408cb23bad26", "GASOLINE_REGULAR")
        assertTrue(vm.target.value?.stationId == "d6c74c23-63db-4c24-a2e5-408cb23bad26")
        assertTrue(!vm.targetInvalid.value)

        vm.bindTarget("04218406000104", "GASOLINE_REGULAR")
        assertTrue(vm.target.value == null)
        assertTrue(vm.targetInvalid.value)

        vm.bindTarget(null, null)
        assertTrue(vm.target.value == null)
        assertTrue(!vm.targetInvalid.value)
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `submit without target or confirm stays NoTarget`() = runTest(dispatcher) {
        val vm = viewModel(enabled = true, hasPermission = true)
        vm.submitConfirmed()
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.NoTarget)

        vm.onCaptureResult(cancelled = false, ocrText = "R$ 5,89")
        vm.submitConfirmed()
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.NoTarget)
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `submit enqueues matching target and rejects fuel mismatch`() = runTest(dispatcher) {
        val vm = viewModel(enabled = true, hasPermission = true)
        vm.onCaptureResult(cancelled = false, ocrText = "R$ 5,89")
        val pending = vm.state.value as CaptureOcrUiState.NeedsConfirmation
        vm.onConfirm(pending.candidates.first(), FuelProduct.GASOLINE_REGULAR, "STANDARD", true)
        assertTrue(vm.state.value is CaptureOcrUiState.Confirmed)

        vm.bindTarget("d6c74c23-63db-4c24-a2e5-408cb23bad26", "ETHANOL")
        vm.submitConfirmed()
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.FuelMismatch)

        io.mockk.coEvery { enqueue.invoke(any()) } returns
            com.anpfuel.application.usecase.contribution.EnqueueContributionOutcome.Queued(
                command = mockk(relaxed = true),
                historical = false,
            )
        vm.bindTarget("d6c74c23-63db-4c24-a2e5-408cb23bad26", "GASOLINE_REGULAR")
        vm.submitConfirmed()
        advanceUntilIdle()
        val submitted = vm.submit.value
        assertTrue(submitted is CaptureOcrViewModel.SubmitState.Queued)
        assertTrue(!(submitted as CaptureOcrViewModel.SubmitState.Queued).historical)
    }

    private fun nearbyStation(id: String, name: String, meters: Double) =
        NearbyServerStation(
            station = ServerStation.create(
                stationId = id,
                displayName = name,
                locationQuality = StationLocationQuality.UNKNOWN,
                latitude = null,
                longitude = null,
                cnpjNormalized = null,
                municipalityCode = null,
                state = null,
                currentRevisionId = null,
            ),
            distanceMeters = meters,
        )

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `entry with location loads nearby stations for picking`() = runTest(dispatcher) {
        val rows = listOf(
            nearbyStation("d6c74c23-63db-4c24-a2e5-408cb23bad26", "Posto A", 120.0),
            nearbyStation("e7d85d34-74ec-5d35-b3f6-519dc44ce370", "Posto B", 340.0),
        )
        val vm = viewModel(
            enabled = true,
            hasPermission = true,
            location = com.anpfuel.domain.valueobject.DeviceLocation.of(-12.55, -55.72),
            nearby = NearbyServerStationsOutcome.Fresh(rows),
        )
        vm.onEntryPermissions(cameraGranted = true, locationGranted = true)
        advanceUntilIdle()
        org.junit.jupiter.api.Assertions.assertEquals(2, vm.nearby.value.size)
        vm.pickStation("d6c74c23-63db-4c24-a2e5-408cb23bad26")
        org.junit.jupiter.api.Assertions.assertEquals(
            "d6c74c23-63db-4c24-a2e5-408cb23bad26", vm.pickedStationId.value)
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `entry without location marks picker denied`() = runTest(dispatcher) {
        val vm = viewModel(enabled = true, hasPermission = true, location = null)
        vm.onEntryPermissions(cameraGranted = true, locationGranted = false)
        advanceUntilIdle()
        assertTrue(vm.locationDenied.value)
        assertTrue(vm.nearby.value.isEmpty())
    }

    @Test
    fun `entry without camera stays PermissionDenied`() {
        val vm = viewModel(enabled = true, hasPermission = false)
        vm.onEntryPermissions(cameraGranted = false, locationGranted = true)
        assertTrue(vm.state.value is CaptureOcrUiState.PermissionDenied)
    }

    @Test
    fun `ready photo attaches id and refused photo keeps code with review`() = runTest(dispatcher) {
        val ready = viewModel(enabled = true, hasPermission = true)
        ready.preparePhoto(byteArrayOf(1, 2, 3), "image/jpeg")
        ready.processing.first { !it }
        org.junit.jupiter.api.Assertions.assertEquals("photo-1", ready.photoId.value)
        assertTrue(ready.state.value is CaptureOcrUiState.NeedsConfirmation)

        val refused = viewModel(
            enabled = true,
            hasPermission = true,
            photo = PhotoFlow.PhotoResult.Refused("OVER_BUDGET"),
        )
        refused.preparePhoto(byteArrayOf(1, 2, 3), "image/jpeg")
        refused.processing.first { !it }
        org.junit.jupiter.api.Assertions.assertEquals("OVER_BUDGET", refused.photoRefused.value)
        assertTrue(refused.photoId.value == null)
        assertTrue(refused.state.value is CaptureOcrUiState.NeedsConfirmation)
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `picked nearby station plus photo submit to outbox`() = runTest(dispatcher) {
        val vm = viewModel(
            enabled = true,
            hasPermission = true,
            location = com.anpfuel.domain.valueobject.DeviceLocation.of(-12.55, -55.72),
            nearby = NearbyServerStationsOutcome.Fresh(
                listOf(nearbyStation("d6c74c23-63db-4c24-a2e5-408cb23bad26", "Posto A", 120.0))),
        )
        vm.onEntryPermissions(cameraGranted = true, locationGranted = true)
        advanceUntilIdle()
        vm.pickStation("d6c74c23-63db-4c24-a2e5-408cb23bad26")
        vm.onConfirmManual("5,89", FuelProduct.GASOLINE_REGULAR, "STANDARD", true)
        assertTrue(vm.state.value is CaptureOcrUiState.Confirmed)
        val slot = io.mockk.slot<EnqueueContributionUseCase.Request>()
        io.mockk.coEvery { enqueue.invoke(capture(slot)) } returns
            com.anpfuel.application.usecase.contribution.EnqueueContributionOutcome.Queued(
                command = mockk(relaxed = true),
                historical = false,
            )
        vm.submitConfirmed()
        advanceUntilIdle()
        val submitted = vm.submit.value
        assertTrue(submitted is CaptureOcrViewModel.SubmitState.Queued)
        org.junit.jupiter.api.Assertions.assertEquals(
            "d6c74c23-63db-4c24-a2e5-408cb23bad26", slot.captured.stationId)
        org.junit.jupiter.api.Assertions.assertEquals(
            FuelProduct.GASOLINE_REGULAR, slot.captured.fuelProduct)
    }

    @Test
    fun `geofence admits only the minimum station area`() {
        org.junit.jupiter.api.Assertions.assertTrue(
            CaptureOcrViewModel.isInsideStationArea(0.0))
        org.junit.jupiter.api.Assertions.assertTrue(
            CaptureOcrViewModel.isInsideStationArea(
                CaptureOcrViewModel.MIN_STATION_AREA_METERS))
        org.junit.jupiter.api.Assertions.assertFalse(
            CaptureOcrViewModel.isInsideStationArea(
                CaptureOcrViewModel.MIN_STATION_AREA_METERS + 0.5))
        org.junit.jupiter.api.Assertions.assertFalse(
            CaptureOcrViewModel.isInsideStationArea(null))
        listOf(-1.0, Double.NaN, Double.NEGATIVE_INFINITY, Double.POSITIVE_INFINITY).forEach {
            assertFalse(CaptureOcrViewModel.isInsideStationArea(it))
        }
    }

    @Test
    fun `fuel rows remove restore and blank means unsent`() {
        val vm = viewModel(enabled = true, hasPermission = true)
        vm.setFuelAmount(FuelProduct.GASOLINE_REGULAR, "6,59")
        vm.setFuelAmount(FuelProduct.ETHANOL, "")
        org.junit.jupiter.api.Assertions.assertEquals(
            "6,59", vm.fuelAmounts.value[FuelProduct.GASOLINE_REGULAR])
        vm.removeFuel(FuelProduct.ETHANOL)
        org.junit.jupiter.api.Assertions.assertTrue(
            FuelProduct.ETHANOL in vm.removedFuels.value)
        vm.restoreFuels()
        org.junit.jupiter.api.Assertions.assertTrue(vm.removedFuels.value.isEmpty())
    }

    private fun reviewedState(): SavedStateHandle {
        val permission = validReceipt()
        return SavedStateHandle(mapOf("receipt" to arrayListOf(permission.captureId, permission.stationId,
            permission.issuedAtMillis.toString(), permission.cameraExpiresAtMillis.toString(), permission.expiresAtMillis.toString(),
            permission.ownerScope, permission.origin), "capturedAt" to (permission.issuedAtMillis + 500), "photoId" to "photo-1"))
    }

    private fun evaluationFixture(
        consent: TrainingConsentUseCase,
        gate: PhotoCaptureGate,
    ): Pair<CaptureOcrViewModel, TrainingConsentOutcome.Status> {
        val saved = reviewedState()
        val receipt = saved.get<ArrayList<String>>("receipt")!!
        receipt[5] = "account:synthetic:key"
        saved["receipt"] = receipt
        saved["reviewUri"] = "private-review"
        saved["amount.ETHANOL"] = "4,32"
        val terms = TrainingTermsDocument("training-terms-v2", "synthetic-digest", "Synthetic terms")
        val source = mockk<TrainingTermsSource>()
        every { source.read() } returns terms
        val vm = viewModel(
            true, true, gate = gate, saved = saved,
            photo = PhotoFlow.PhotoResult.Ready("photo-2", 120_000, 1),
            trainingConsent = consent, trainingTerms = source,
        )
        vm.bindTarget(stationId, "ETHANOL")
        val status = TrainingConsentStatus(
            true, "GRANTED", terms.version, terms.digest, 12, false,
            Instant.ofEpochMilli(receipt[2].toLong() - 1).toString(),
            TrainingConsentPurpose.OCR_EVALUATION,
        )
        return vm to TrainingConsentOutcome.Status(status, false)
    }

    @Test fun evaluationIsUncheckedAndASelectedPhotoKeepsOnlyItsCurrentRevision() = runTest(dispatcher) {
        for ((select, canQueue) in listOf(false to true, true to false, true to true)) {
            val consent = mockk<TrainingConsentUseCase>()
            val gate = mockk<PhotoCaptureGate>()
            every { gate.isCurrent(any()) } returns true
            val (vm, status) = evaluationFixture(consent, gate)
            runCurrent()
            io.mockk.coEvery { consent.status(any()) } returns status
            io.mockk.coEvery { consent.canQueuePhotoEvaluation(any(), 12) } returns canQueue
            val request = CompletableDeferred<EnqueueContributionUseCase.Request>()
            io.mockk.coEvery { enqueue.invokeReview(any()) } coAnswers {
                request.complete(firstArg<List<EnqueueContributionUseCase.Request>>().single())
                EnqueueReviewOutcome.Disabled
            }
            vm.loadPhotoEvaluation()
            assertEquals(false, vm.photoEvaluation.value?.selected)
            if (select) vm.setPhotoEvaluation(true)
            vm.submitContributions()
            val context = request.await().photoContext!!
            assertEquals(if (select && canQueue) 12L else null, context.ocrEvaluationConsentRevision)
        }
    }

    @Test fun replacingThePhotoRequiresASeparateUncheckedChoice() = runTest(dispatcher) {
        val consent = mockk<TrainingConsentUseCase>()
        val gate = mockk<PhotoCaptureGate>()
        every { gate.isCurrent(any()) } returns true
        val (vm, status) = evaluationFixture(consent, gate)
        runCurrent()
        io.mockk.coEvery { consent.status(any()) } returns status
        vm.loadPhotoEvaluation()
        vm.setPhotoEvaluation(true)
        assertEquals(true, vm.photoEvaluation.value?.selected)
        vm.replacePhoto(byteArrayOf(1, 2, 3), "image/jpeg")
        assertNull(vm.photoEvaluation.value)
        vm.photoId.first { it == "photo-2" }
        vm.loadPhotoEvaluation()
        assertEquals("photo-2", vm.photoEvaluation.value?.photoId)
        assertEquals(false, vm.photoEvaluation.value?.selected)
    }

    @Test fun delayedStatusCannotAuthorizeAnotherAccountOrAReplacedReview() = runTest(dispatcher) {
        for (changeAccount in listOf(true, false)) {
            val consent = mockk<TrainingConsentUseCase>()
            val gate = mockk<PhotoCaptureGate>()
            every { gate.isCurrent(any()) } returns true
            val (vm, status) = evaluationFixture(consent, gate)
            runCurrent()
            val started = CompletableDeferred<Unit>()
            val response = CompletableDeferred<TrainingConsentOutcome>()
            io.mockk.coEvery { consent.status(any()) } coAnswers { started.complete(Unit); response.await() }
            val read = launch { vm.loadPhotoEvaluation() }
            started.await()
            if (changeAccount) every { gate.isCurrent(any()) } returns false
            else assertTrue(vm.discardReviewForStationChange())
            response.complete(status)
            read.join()
            assertNull(vm.photoEvaluation.value)
            if (!changeAccount) {
                // The discard reopens the station picker. Let its real IO coroutine finish before resetting Main.
                vm.stationResults.first { it.isNotEmpty() }
                vm.stationSearchBusy.first { !it }
            }
        }
    }

    @Test
    fun restoresTheFrozenReviewBeforeOfferingAnotherChoice() = runTest(dispatcher) {
        val commandId = validReceipt().captureId + ":ETHANOL"
        for (phase in listOf(
            com.anpfuel.domain.repository.OwnedContributionPhase.IN_FLIGHT,
            com.anpfuel.domain.repository.OwnedContributionPhase.ACKNOWLEDGED,
        )) {
            val local = mockk<com.anpfuel.domain.repository.ContributionOutboxRepository>()
            val scope = com.anpfuel.domain.model.ContributionScope("synthetic-owner", "https://example.invalid")
            val remote = com.anpfuel.domain.repository.ContributionRemoteStatus.RECEIVED.takeIf {
                phase == com.anpfuel.domain.repository.OwnedContributionPhase.ACKNOWLEDGED
            }
            val frozen = com.anpfuel.domain.repository.OwnedContribution(
                commandId, 1, 1, phase, scope = scope, remoteStatus = remote,
            )
            io.mockk.coEvery { local.findOwned(any()) } coAnswers {
                frozen.takeIf { it.commandId == firstArg<String>() }
            }
            val owned = GetOwnedContributionsUseCase(local) { scope }
            val gate = mockk<PhotoCaptureGate>()
            every { gate.isCurrent(any()) } returns true
            val saved = reviewedState().apply {
                this["reviewUri"] = "private-review"
                this["amount.ETHANOL"] = "4,32"
            }
            val vm = viewModel(true, true, gate = gate, saved = saved, owned = owned)
            vm.bindTarget(stationId, "ETHANOL")
            vm.submitContributions()
            runCurrent()
            assertEquals(listOf(commandId), vm.submittedIds)
            assertEquals(arrayListOf(commandId), saved.get<ArrayList<String>>("submittedIds"))
            assertTrue(if (remote == null) vm.submit.value is CaptureOcrViewModel.SubmitState.Queued
                else vm.submit.value is CaptureOcrViewModel.SubmitState.Sent)
            assertNull(vm.photoEvaluation.value)
            vm.submitContributions()
            io.mockk.coVerify(exactly = 0) { enqueue.invokeReview(any()) }
        }
    }

    @Test
    fun failedRecoveryStaysLockedAndRetryReadsTheAlreadyCommittedReview() = runTest(dispatcher) {
        val id = validReceipt().captureId + ":ETHANOL"
        val status = com.anpfuel.application.usecase.contribution.OwnedContributionStatus(
            id, 1, 1, com.anpfuel.domain.contribution.ContributionState.Pending,
        )
        val owner = mockk<GetOwnedContributionsUseCase>()
        io.mockk.coEvery { owner.byCommands(any(), any()) } throws java.io.IOException("synthetic read failure") andThen listOf(status)
        val gate = mockk<PhotoCaptureGate>()
        every { gate.isCurrent(any()) } returns true
        val saved = reviewedState().apply {
            this["reviewUri"] = "private-review"
            this["conditional"] = true
        }
        val vm = viewModel(true, true, gate = gate, saved = saved, owned = owner)
        runCurrent()
        assertTrue(vm.restoringReview.value)
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.Failed)
        vm.submitContributions()
        runCurrent()
        assertFalse(vm.restoringReview.value)
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.Sent)
        io.mockk.coVerify(exactly = 0) { enqueue.invokeReview(any()) }
    }

    private fun queuedState() = SavedStateHandle(mapOf(
        "queuedCount" to 1, "submittedIds" to arrayListOf("mine"), "reviewUri" to "private-review"))

    @Test fun `restored server received review confirms sent immediately without waiting for validation`() = runTest(dispatcher) {
        val owned = mockk<GetOwnedContributionsUseCase>()
        io.mockk.coEvery { owned.byCommands(any(), any()) } returns listOf(
            com.anpfuel.application.usecase.contribution.OwnedContributionStatus("mine",1,1,
                com.anpfuel.domain.contribution.ContributionState.Pending))
        val vm = viewModel(true,true,saved=queuedState(),owned=owned)
        runCurrent()
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.Sent)
        assertEquals(1,(vm.submit.value as CaptureOcrViewModel.SubmitState.Sent).count)
        io.mockk.coVerify(exactly=0) { enqueue.invokeReview(any()) }
    }

    @Test fun `retrying and missing owner receipts never confirm sent or enqueue again`() = runTest(dispatcher) {
        for (statuses in listOf(emptyList(),listOf(
            com.anpfuel.application.usecase.contribution.OwnedContributionStatus("mine",1,3,
                com.anpfuel.domain.contribution.ContributionState.Queued(true))),listOf(
            com.anpfuel.application.usecase.contribution.OwnedContributionStatus("foreign",1,1,
                com.anpfuel.domain.contribution.ContributionState.Accepted)))) {
            val owned = mockk<GetOwnedContributionsUseCase>()
            io.mockk.coEvery { owned.byCommands(any(), any()) } returns statuses
            val vm = viewModel(true,true,saved=queuedState(),owned=owned)
            advanceUntilIdle()
            assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.Queued)
        }
        io.mockk.coVerify(exactly=0) { enqueue.invokeReview(any()) }
    }
    @Test fun `review queues one atomic subset with stable IDs and original time even on double tap`() = runTest(dispatcher) {
        val saved = reviewedState()
        val gate = mockk<PhotoCaptureGate>()
        every { gate.isCurrent(any()) } returns true
        val vm = viewModel(true,true,gate=gate,saved=saved)
        vm.bindTarget(stationId,"ETHANOL")
        vm.setFuelAmount(FuelProduct.GASOLINE_REGULAR,"6,59")
        vm.setFuelAmount(FuelProduct.ETHANOL,"4,32")
        vm.setFuelAmount(FuelProduct.DIESEL_S10,"")
        vm.setFuelAmount(FuelProduct.DIESEL_S500,"5,99")
        vm.removeFuel(FuelProduct.DIESEL_S500)
        val requests = io.mockk.slot<List<EnqueueContributionUseCase.Request>>()
        io.mockk.coEvery { enqueue.invokeReview(capture(requests)) } answers {
            com.anpfuel.application.usecase.contribution.EnqueueReviewOutcome.Queued(firstArg<List<EnqueueContributionUseCase.Request>>().map {
                com.anpfuel.domain.repository.QueuedContribution(it.clientSubmissionId,1,"synthetic",false)
            },false)
        }
        vm.submitContributions(); vm.submitContributions()
        advanceUntilIdle()
        assertEquals(2,(vm.submit.value as CaptureOcrViewModel.SubmitState.Queued).count)
        assertEquals(setOf(FuelProduct.GASOLINE_REGULAR,FuelProduct.ETHANOL),requests.captured.map { it.fuelProduct }.toSet())
        assertTrue(requests.captured.all { it.capturedAtMillis == saved.get<Long>("capturedAt") && it.photoId == "photo-1" && it.unit == "L" })
        assertTrue(requests.captured.all { it.clientSubmissionId.startsWith(validReceipt().captureId+":") })
        vm.submitContributions()
        val restored = viewModel(true,true,gate=gate,saved=saved)
        restored.bindTarget(stationId,"ETHANOL"); restored.submitContributions()
        assertEquals(2,(restored.submit.value as CaptureOcrViewModel.SubmitState.Queued).count)
        io.mockk.coVerify(exactly=1) { enqueue.invokeReview(any()) }
        io.mockk.coVerify(exactly=0) { enqueue.invoke(any()) }
    }
    @Test fun `disabled and failed review do not claim queued and invalid sibling queues nothing`() = runTest(dispatcher) {
        val gate=mockk<PhotoCaptureGate>(); every { gate.isCurrent(any()) } returns true
        val vm=viewModel(true,true,gate=gate,saved=reviewedState()); vm.bindTarget(stationId,"ETHANOL")
        vm.setFuelAmount(FuelProduct.ETHANOL,"4,32"); vm.setFuelAmount(FuelProduct.GASOLINE_REGULAR,"invalid")
        vm.submitContributions(); advanceUntilIdle()
        io.mockk.coVerify(exactly=0) { enqueue.invokeReview(any()) }
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.InvalidAmount)
        vm.setFuelAmount(FuelProduct.GASOLINE_REGULAR,"")
        io.mockk.coEvery { enqueue.invokeReview(any()) } returns com.anpfuel.application.usecase.contribution.EnqueueReviewOutcome.Disabled
        vm.submitContributions(); advanceUntilIdle()
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.Disabled)
        io.mockk.coEvery { enqueue.invokeReview(any()) } throws java.io.IOException("synthetic")
        vm.submitContributions(); advanceUntilIdle()
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.Failed)
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `submit marks invalid rows without sending`() = runTest(dispatcher) {
        val vm = viewModel(enabled = true, hasPermission = true)
        vm.setFuelAmount(FuelProduct.GASOLINE_REGULAR, "nove")
        vm.submitContributions()
        advanceUntilIdle()
        assertTrue(vm.submit.value is CaptureOcrViewModel.SubmitState.InvalidAmount)
        org.junit.jupiter.api.Assertions.assertTrue(
            FuelProduct.GASOLINE_REGULAR in vm.fuelErrors.value)
        io.mockk.coVerify(exactly = 0) { enqueue.invoke(any()) }
        // The warning by the send button leaves together with the last marked row.
        vm.setFuelAmount(FuelProduct.GASOLINE_REGULAR, "5,89")
        assertNull(vm.submit.value)
        assertTrue(vm.fuelErrors.value.isEmpty())
    }
    private val stationId = "d6c74c23-63db-4c24-a2e5-408cb23bad26"
    private fun validReceipt() = System.currentTimeMillis().let { now ->
        PhotoCapturePermission("589a13ba-1f78-41dc-a4ab-d63a511c73da", stationId, now - 1000, now + 119000,
            now + 86399000, "synthetic-owner", "https://example.invalid")
    }

    @Test fun `normal camera admits denied GPS but still respects server refusal`() = runTest(dispatcher) {
        val gate=mockk<PhotoCaptureGate>()
        io.mockk.coEvery { gate.authorizeCommunity(any(),any()) } returns validReceipt()
        every { gate.isCurrent(any()) } returns true
        val vm=viewModel(true,true,gate=gate,locationSource=CaptureLocationSource { error("GPS must not be requested") })
        vm.bindTarget(stationId,"ETHANOL")
        var launches=0
        vm.authorizeCamera { launches++ }
        advanceUntilIdle()
        assertEquals(1,launches)
        io.mockk.coEvery { gate.authorizeCommunity(any(),any()) } throws java.io.IOException("refused")
        vm.authorizeCamera { launches++ }
        advanceUntilIdle()
        assertEquals(1,launches)
        assertFalse(vm.gateBusy.value)
        assertEquals("photo.authorization-unavailable",vm.gateFailure.value)
    }

    @Test fun `duplicate taps and changed station cannot launch stale camera`() = runTest(dispatcher) {
        val result = CompletableDeferred<PhotoCapturePermission>()
        val gate = mockk<PhotoCaptureGate>()
        io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } coAnswers { result.await() }
        every { gate.isCurrent(any()) } returns true
        val fix = CaptureFix(-12.5, -55.7, 10.0, System.currentTimeMillis(), true, true, false)
        val vm = viewModel(true, true, gate = gate, locationSource = CaptureLocationSource { fix })
        vm.bindTarget(stationId, "ETHANOL")
        var launches = 0
        vm.authorizeCamera { launches++ }
        vm.authorizeCamera { launches++ }
        runCurrent()
        vm.bindTarget("e7d85d34-74ec-5d35-b3f6-519dc44ce370", "ETHANOL")
        result.complete(validReceipt())
        advanceUntilIdle()
        assertEquals(0, launches)
        io.mockk.coVerify(exactly = 1) { gate.authorizeCommunity(any(), any()) }
    }

    @Test fun `receipt is checked again after camera permission and survives saved state`() = runTest(dispatcher) {
        val saved = SavedStateHandle()
        val gate = mockk<PhotoCaptureGate>()
        val receipt = validReceipt()
        io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } returns receipt
        every { gate.isCurrent(any()) } returns true
        val fix = CaptureFix(-12.5, -55.7, 10.0, System.currentTimeMillis(), true, true, false)
        val vm = viewModel(true, true, gate = gate, locationSource = CaptureLocationSource { fix }, saved = saved)
        vm.bindTarget(stationId, "ETHANOL")
        var launches = 0
        vm.authorizeCamera { launches++ }
        advanceUntilIdle()
        assertEquals(1, launches)
        val recovered = viewModel(true, true, gate = gate, saved = saved)
        recovered.bindTarget(stationId, "ETHANOL")
        assertTrue(recovered.beginCamera())
        every { gate.isCurrent(any()) } returns false
        assertFalse(recovered.beginCamera())
        assertFalse(saved.keys().any { it.contains("latitude") || it.contains("longitude") })
    }

    @Test
    fun `renew before a shot after five minutes and keep its time across a delayed callback`() = runTest(dispatcher) {
        val gate = mockk<PhotoCaptureGate>()
        val original = validReceipt()
        var now = original.issuedAtMillis + 1_000
        val fresh = original.copy(
            captureId = "589a13ba-1f78-41dc-a4ab-d63a511c73db",
            issuedAtMillis = now + 300_000, cameraExpiresAtMillis = now + 420_000,
        )
        io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } returnsMany listOf(original, fresh)
        every { gate.isCurrent(any()) } returns true
        val saved = SavedStateHandle()
        val vm = viewModel(true, true, gate = gate, saved = saved)
        vm.captureClock = { now }
        vm.pickStation(stationId)
        vm.authorizeCamera { assertTrue(vm.beginCamera()) }
        advanceUntilIdle()
        vm.rememberPendingUri("pending")
        now += 301_000
        assertTrue(vm.prepareShutter())
        val shot = now
        now += 300_000
        val recovered = viewModel(true, true, gate = gate, saved = saved)
        recovered.captureClock = { now }
        recovered.bindEntryTarget(null, null)
        assertTrue(recovered.acceptCameraPhoto(byteArrayOf(1), "image/jpeg", "private"))
        assertEquals(shot, recovered.originalCapturedAtMillis)
        assertEquals(stationId, recovered.pickedStationId.value)
        assertEquals(fresh.captureId, saved.get<ArrayList<String>>("receipt")?.first())
        io.mockk.coVerify(exactly = 2) { gate.authorizeCommunity(stationId, any()) }
        recovered.processing.first { !it }
    }

    @Test
    fun `B-BR-LOC-05 a position found while the camera is open goes with a new receipt and never costs the photo`() = runTest(dispatcher) {
        val original = validReceipt().copy(locationSent = false)
        val located = original.copy(captureId = "223e4567-e89b-12d3-a456-426614174000", locationSent = true)
        suspend fun shot(ready: Boolean, again: suspend () -> PhotoCapturePermission): Pair<Boolean, Int> {
            var asked = 0
            val gate = mockk<PhotoCaptureGate>()
            io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } coAnswers { if (++asked == 1) original else again() }
            io.mockk.coEvery { gate.locationReady() } returns ready
            every { gate.isCurrent(any()) } returns true
            val saved = SavedStateHandle()
            val vm = viewModel(true, true, gate = gate, saved = saved)
            vm.captureClock = { original.issuedAtMillis + 1_000 }
            vm.pickStation(stationId)
            vm.authorizeCamera { assertTrue(vm.beginCamera()) }
            advanceUntilIdle()
            vm.rememberPendingUri("pending")
            assertTrue(vm.prepareShutter())
            return (saved.get<ArrayList<String>>("pendingReceipt")?.last() == "true") to asked
        }
        assertEquals(true to 2, shot(ready = true) { located })
        assertEquals(false to 1, shot(ready = false) { located })
        assertEquals(false to 2, shot(ready = true) { throw java.io.IOException() })
        assertEquals(false to 2, shot(ready = true) { kotlinx.coroutines.awaitCancellation() })
    }

    @Test
    fun `failed renewal keeps the preview retryable but refuses an owner switch`() = runTest(dispatcher) {
        val gate = mockk<PhotoCaptureGate>()
        val original = validReceipt()
        var now = original.issuedAtMillis + 1_000
        var attempt = 0
        io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } coAnswers {
            when (++attempt) {
                1 -> original
                2 -> throw java.io.IOException()
                else -> original.copy(captureId = "other", ownerScope = "changed", issuedAtMillis = now,
                    cameraExpiresAtMillis = now + 120_000)
            }
        }
        every { gate.isCurrent(any()) } returns true
        val vm = viewModel(true, true, gate = gate)
        vm.captureClock = { now }
        vm.bindTarget(stationId, "ETHANOL")
        vm.authorizeCamera { assertTrue(vm.beginCamera()) }
        advanceUntilIdle()
        vm.rememberPendingUri("pending")
        assertTrue(vm.prepareShutter())
        now += 301_000
        assertFalse(vm.prepareShutter())
        assertEquals("pending", vm.pendingUri())
        assertFalse(vm.prepareShutter())
        assertFalse(vm.acceptCameraPhoto(byteArrayOf(1), "image/jpeg", "private"))
        assertNull(vm.reviewUri.value)
    }

    @Test
    fun `manual replacement B survives recreation of entry A without retargeting the draft`() {
        val saved = reviewedState()
        val original = "123e4567-e89b-12d3-a456-426614174000"
        saved["entryStation"] = original
        saved["manualStation"] = stationId
        saved["reviewUri"] = "private"
        val vm = viewModel(true, true, saved = saved)
        vm.bindEntryTarget(original, "ETHANOL")
        assertNull(vm.target.value)
        assertEquals(stationId, vm.pickedStationId.value)
        assertEquals(stationId, saved.get<ArrayList<String>>("receipt")?.get(1))
    }

    @Test
    fun `a failed replacement never attaches a previous photo to an edited price`() = runTest(dispatcher) {
        val saved = reviewedState()
        val vm = viewModel(true, true, photo = PhotoFlow.PhotoResult.Refused("photo.invalid"), saved = saved)
        vm.replacePhoto(byteArrayOf(1), "image/jpeg")
        assertNull(vm.photoId.value)
        assertNull(saved.get<String>("photoId"))
        vm.processing.first { !it }
        assertNull(vm.photoId.value)
        assertEquals("photo.invalid", vm.photoRefused.value)
    }

    @Test
    fun `revoking camera permission during a retake leaves the original evidence and edits together`() = runTest(dispatcher) {
        val saved = reviewedState()
        saved["reviewUri"] = "original"
        val gate = mockk<PhotoCaptureGate>()
        io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } returns validReceipt().copy(captureId = "retake")
        every { gate.isCurrent(any()) } returns true
        val vm = viewModel(true, true, gate = gate, saved = saved)
        vm.bindTarget(stationId, "ETHANOL")
        runCurrent()
        assertFalse(vm.restoringReview.value)
        vm.setFuelAmount(FuelProduct.ETHANOL, "4,999")
        vm.startCameraSession()
        advanceUntilIdle()
        assertEquals(CameraPhase.OPENING, vm.cameraPhase.value)
        vm.cameraOpened("new")
        vm.photoWritten()
        val recovered = viewModel(true, false, gate = gate, saved = saved)
        recovered.bindEntryTarget(stationId, "ETHANOL")
        runCurrent()
        assertFalse(recovered.restoringReview.value)
        assertEquals("new", recovered.pendingUri())
        assertFalse(recovered.acceptCameraPhoto(byteArrayOf(1), "image/jpeg", "new"))
        recovered.cameraCancelled()
        assertEquals("original", recovered.reviewUri.value)
        assertEquals("photo-1", recovered.photoId.value)
        assertEquals("4,999", recovered.fuelAmounts.value[FuelProduct.ETHANOL])
        assertEquals(validReceipt().captureId, saved.get<ArrayList<String>>("receipt")?.first())
    }

    @Test
    fun `system camera accepts a five minute shot on late return after recreation`() = runTest(dispatcher) {
        val gate = mockk<PhotoCaptureGate>()
        val initial = validReceipt()
        val extended = initial.copy(captureId = "external", cameraExpiresAtMillis = initial.issuedAtMillis + 600_000, locationSent = true)
        io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } returns initial
        io.mockk.coEvery { gate.authorizeSystemCamera(stationId, any()) } returns extended
        every { gate.isCurrent(any()) } returns true
        val saved = SavedStateHandle()
        val vm = viewModel(true, true, gate = gate, saved = saved)
        vm.bindTarget(stationId, "ETHANOL")
        vm.startCameraSession()
        advanceUntilIdle()
        assertEquals(CameraPhase.OPENING, vm.cameraPhase.value)
        vm.cameraOpened("private")
        vm.fallbackRequested()
        assertTrue(vm.prepareSystemCamera())
        vm.externalLaunched()
        val result = viewModel(true, true, gate = gate, saved = saved)
        result.bindEntryTarget(stationId, "ETHANOL")
        assertEquals(CameraPhase.EXTERNAL, result.cameraPhase.value)
        result.photoWritten()
        val recovered = viewModel(true, true, gate = gate, saved = saved)
        recovered.bindEntryTarget(stationId, "ETHANOL")
        assertEquals(CameraPhase.READING, recovered.cameraPhase.value)
        recovered.captureClock = { initial.issuedAtMillis + 700_000 }
        val written = initial.issuedAtMillis + 301_000
        assertTrue(recovered.acceptCameraPhoto(byteArrayOf(1), "image/jpeg", "private", written))
        assertEquals(CameraPhase.IDLE, recovered.cameraPhase.value)
        assertEquals(written, recovered.originalCapturedAtMillis)
        recovered.processing.first { !it }
        assertTrue(recovered.photoCarriesLocation && recovered.photoFromSystemCamera)
        val reviewed = viewModel(true, true, gate = gate, saved = saved)
        assertTrue(reviewed.photoCarriesLocation && reviewed.photoFromSystemCamera)
    }

    @Test
    fun `retake on a slow network blocks sending and reprocessing the previous draft`() = runTest(dispatcher) {
        val auth = CompletableDeferred<PhotoCapturePermission>()
        val gate = mockk<PhotoCaptureGate>()
        every { gate.isCurrent(any()) } returns true
        io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } coAnswers { auth.await() }
        val vm = viewModel(true, true, gate = gate, saved = reviewedState())
        vm.bindTarget(stationId, "ETHANOL")
        vm.setFuelAmount(FuelProduct.ETHANOL, "4,999")
        vm.startCameraSession()
        runCurrent()
        vm.submitContributions()
        vm.reanalyzeOriginal(byteArrayOf(1), "image/jpeg")
        assertFalse(vm.processing.value)
        auth.complete(validReceipt())
        advanceUntilIdle()
        assertFalse(vm.gateBusy.value)
        vm.submitContributions()
        io.mockk.coVerify(exactly = 0) { enqueue.invokeReview(any()) }
        vm.cameraCancelled()
        assertEquals("4,999", vm.fuelAmounts.value[FuelProduct.ETHANOL])
    }

    @Test
    fun `assigning an orphan to a removed fuel restores a visible row and requires new confirmation`() {
        val saved = SavedStateHandle(mapOf("unassigned" to arrayListOf("4,799"), "conditional" to true))
        val vm = viewModel(true, true, saved = saved)
        vm.removeFuel(FuelProduct.ETHANOL)
        vm.confirmDefaultPrice(true)
        vm.assignUnassigned(0, FuelProduct.ETHANOL)
        assertTrue(vm.unassignedAmounts.value.isEmpty())
        assertFalse(vm.defaultPriceConfirmed.value)
        val restored = viewModel(true, true, saved = saved)
        assertFalse(FuelProduct.ETHANOL in restored.removedFuels.value)
        assertEquals("4,799", restored.fuelAmounts.value[FuelProduct.ETHANOL])
    }

    @Test fun `a photo arriving after the receipt camera window closed is refused whatever camera took it`() = runTest(dispatcher) {
        val gate = mockk<PhotoCaptureGate>()
        var cameraExpiresAt = 0L
        io.mockk.coEvery { gate.authorizeCommunity(any(), any()) } coAnswers {
            val now = System.currentTimeMillis()
            cameraExpiresAt = now + 800
            PhotoCapturePermission("589a13ba-1f78-41dc-a4ab-d63a511c73da", stationId, now - 1000, cameraExpiresAt,
                now + 86399000, "synthetic-owner", "https://example.invalid")
        }
        every { gate.isCurrent(any()) } returns true
        val vm = viewModel(true, true, gate = gate)
        vm.bindTarget(stationId, "ETHANOL")
        var began = false
        vm.authorizeCamera { began = vm.beginCamera() }
        advanceUntilIdle()
        assertTrue(began)
        // The in-app camera stays open past the window: the shot must not be admitted.
        Thread.sleep((cameraExpiresAt - System.currentTimeMillis() + 50).coerceAtLeast(0))
        assertFalse(vm.acceptCameraPhoto(byteArrayOf(1, 2, 3), "image/jpeg", "content://com.anpfuel.app.fileprovider/capture/price_1.jpg"))
        assertEquals("photo.permission-expired", vm.gateFailure.value)
        assertNull(vm.reviewUri.value)
        assertFalse(vm.beginCamera())
    }

    @Test fun `pixel OCR edits removals crop conditions and draft survive recovery`() = runTest(dispatcher) {
        val saved = SavedStateHandle()
        var calls = 0
        val delayed = CompletableDeferred<FuelBoardOcr.Result>()
        val pixels = object : ImagePriceOcr {
            override suspend fun recognize(bytes: ByteArray): FuelBoardOcr.Result {
                calls++
                return if (calls == 1) delayed.await() else FuelBoardOcr.Result(
                    listOf(FuelBoardOcr.Row(FuelProduct.ETHANOL, 4390), FuelBoardOcr.Row(FuelProduct.GASOLINE_REGULAR, 6990)), false, false)
            }
        }
        val vm = viewModel(true, true, pixels = pixels, saved = saved)
        vm.preparePhoto(byteArrayOf(1), "image/jpeg")
        vm.setFuelAmount(FuelProduct.GASOLINE_REGULAR, "6,70")
        vm.removeFuel(FuelProduct.ETHANOL)
        delayed.complete(FuelBoardOcr.Result(listOf(FuelBoardOcr.Row(FuelProduct.GASOLINE_REGULAR, 6590), FuelBoardOcr.Row(FuelProduct.ETHANOL, 4320)), true, false))
        vm.processing.first { !it }
        assertEquals(mapOf(FuelProduct.GASOLINE_REGULAR to "6,70"), vm.fuelAmounts.value)
        assertTrue(vm.conditional.value)
        vm.replacePhoto(byteArrayOf(2), "image/jpeg")
        vm.processing.first { !it }
        assertEquals(mapOf(FuelProduct.GASOLINE_REGULAR to "6,70"), vm.fuelAmounts.value)
        assertTrue(vm.conditional.value, "cropping must not erase original payment ambiguity")
        val recovered = viewModel(true, true, saved = saved)
        assertEquals(vm.fuelAmounts.value, recovered.fuelAmounts.value)
        assertEquals(vm.removedFuels.value, recovered.removedFuels.value)
        assertEquals(vm.originalCapturedAtMillis, recovered.originalCapturedAtMillis)
    }

    @Test fun `board frame follows the uncropped capture and a crop or a failed reading never moves it`() = runTest(dispatcher) {
        val first = ImagePriceOcr.BoardFrame(0.2f, 0.3f, 0.6f, 0.7f)
        val second = ImagePriceOcr.BoardFrame(0.1f, 0.1f, 0.5f, 0.5f)
        var calls = 0
        val pixels = object : ImagePriceOcr {
            override suspend fun recognize(bytes: ByteArray) = FuelBoardOcr.Result(emptyList(), false, false)
            override suspend fun recognizeFramed(bytes: ByteArray): ImagePriceOcr.Recognition {
                calls++
                if (calls == 4) error("ocr.unavailable")
                return ImagePriceOcr.Recognition(recognize(bytes), when (calls) { 1 -> first; 2 -> ImagePriceOcr.BoardFrame(0f, 0f, 1f, 1f); else -> second })
            }
        }
        val saved = SavedStateHandle()
        val vm = viewModel(true, true, pixels = pixels, saved = saved)
        assertNull(vm.boardFrame.value)
        vm.preparePhoto(byteArrayOf(1), "image/jpeg")
        vm.processing.first { !it }
        assertEquals(first, vm.boardFrame.value)
        vm.replacePhoto(byteArrayOf(2), "image/jpeg")
        vm.processing.first { !it }
        assertEquals(first, vm.boardFrame.value, "a crop is framed relative to itself, not to the shown photo")
        vm.reanalyzeOriginal(byteArrayOf(1), "image/jpeg")
        vm.processing.first { !it }
        assertEquals(second, vm.boardFrame.value)
        vm.reanalyzeOriginal(byteArrayOf(1), "image/jpeg")
        vm.processing.first { !it }
        assertEquals(second, vm.boardFrame.value)
        assertEquals("ocr.unavailable", vm.photoRefused.value)
        assertFalse(saved.keys().any { it.contains("frame", ignoreCase = true) }, "geometry is never persisted")
    }

    @Test fun `expired crop cannot reuse original automatic prices or confirmation`() = runTest(dispatcher) {
        val saved = SavedStateHandle()
        val pixels = object : ImagePriceOcr {
            override suspend fun recognize(bytes: ByteArray): FuelBoardOcr.Result {
                if (bytes[0].toInt() == 2) kotlinx.coroutines.awaitCancellation()
                return FuelBoardOcr.Result(
                    listOf(FuelBoardOcr.Row(FuelProduct.DIESEL_S10, 6190)),
                    conditional = true, unresolved = true, orphans = listOf(4390L),
                )
            }
        }
        val vm = viewModel(true, true, pixels = pixels, saved = saved)
        vm.preparePhoto(byteArrayOf(1), "image/jpeg")
        vm.processing.first { !it }
        vm.setFuelAmount(FuelProduct.GASOLINE_REGULAR, "6,70")
        vm.removeFuel(FuelProduct.ETHANOL)
        vm.confirmDefaultPrice(true)
        assertTrue(vm.defaultPriceConfirmed.value)
        assertEquals("6,190", vm.fuelAmounts.value[FuelProduct.DIESEL_S10])
        assertEquals(listOf("4,390"), vm.unassignedAmounts.value)
        vm.replacePhoto(byteArrayOf(2), "image/jpeg")
        vm.processing.first { !it }
        assertEquals("ocr.unavailable", vm.photoRefused.value)
        assertFalse(vm.defaultPriceConfirmed.value)
        for (draft in listOf(vm, viewModel(true, true, saved = saved))) {
            assertEquals(mapOf(FuelProduct.GASOLINE_REGULAR to "6,70"), draft.fuelAmounts.value)
            assertTrue(draft.unassignedAmounts.value.isEmpty())
            assertTrue(draft.conditional.value)
            assertTrue(FuelProduct.ETHANOL in draft.removedFuels.value)
        }
        vm.reanalyzeOriginal(byteArrayOf(1), "image/jpeg")
        vm.processing.first { !it }
        assertNull(vm.photoRefused.value)
        assertEquals("6,190", vm.fuelAmounts.value[FuelProduct.DIESEL_S10])
        assertFalse(vm.defaultPriceConfirmed.value)
    }

    @Test fun `failed reanalysis never restores old suggestions from a saved draft`() = runTest(dispatcher) {
        val saved = SavedStateHandle(mapOf(
            "conditional" to true,
            "amount.ETHANOL" to "4,190",
            "unassigned" to arrayListOf("5,790"),
        ))
        val pixels = object : ImagePriceOcr {
            override suspend fun recognize(bytes: ByteArray): FuelBoardOcr.Result = error("unavailable")
        }
        val vm = viewModel(true, true, pixels = pixels, saved = saved)
        vm.reanalyzeOriginal(byteArrayOf(1), "image/jpeg")
        val during = viewModel(true, true, saved = saved)
        assertTrue(during.fuelAmounts.value.isEmpty())
        assertTrue(during.unassignedAmounts.value.isEmpty())
        vm.confirmDefaultPrice(true)
        vm.processing.first { !it }
        assertEquals("ocr.unavailable", vm.photoRefused.value)
        assertTrue(vm.conditional.value)
        assertFalse(vm.defaultPriceConfirmed.value)
        assertTrue(vm.fuelAmounts.value.isEmpty())
        assertTrue(vm.unassignedAmounts.value.isEmpty())
    }

    @Test fun `unreadable original invalidates the old attachment before disk access`() = runTest(dispatcher) {
        for (missing in listOf(true, false)) {
            val saved = SavedStateHandle(mapOf(
                "conditional" to true, "reviewUri" to "original", "photoId" to "old",
                "amount.ETHANOL" to "4,190", "capturedAt" to 9876L,
            ))
            val vm = viewModel(true, true, saved = saved)
            vm.confirmDefaultPrice(true)
            var reads = 0
            vm.rereadOriginal("stale") { reads++; null }
            assertTrue(vm.defaultPriceConfirmed.value)
            assertEquals("old", vm.photoId.value)
            vm.rereadOriginal("original") { capturedAt ->
                assertEquals(9876L, capturedAt)
                reads++
                if (missing) null else throw java.io.IOException("unavailable")
            }
            assertTrue(vm.processing.value)
            assertFalse(vm.defaultPriceConfirmed.value)
            assertTrue(vm.fuelAmounts.value.isEmpty())
            assertNull(vm.photoId.value)
            vm.processing.first { !it }
            assertEquals(1, reads)
            assertEquals("ocr.unavailable", vm.photoRefused.value)
            assertNull(vm.photoId.value)
            assertTrue(vm.conditional.value)
        }
    }

    @Test fun `a late original file never replaces another review`() = runTest(dispatcher) {
        val vm = viewModel(true, true)
        vm.rememberReviewUri("original")
        val loading = CompletableDeferred<Unit>()
        val bytes = CompletableDeferred<ByteArray>()
        vm.rereadOriginal("original") {
            loading.complete(Unit)
            bytes.await()
        }
        loading.await()
        vm.rememberReviewUri("replacement")
        bytes.complete(byteArrayOf(1))
        vm.processing.first { !it }
        assertNull(vm.photoId.value)
        assertNull(vm.photoRefused.value)
        vm.rereadOriginal("replacement") { byteArrayOf(2) }
        vm.processing.first { !it }
        assertEquals("photo-1", vm.photoId.value)
    }

    @Test fun `cancelled late OCR cannot restore rows or enqueue`() = runTest(dispatcher) {
        val delayed = CompletableDeferred<FuelBoardOcr.Result>()
        val pixels = object : ImagePriceOcr { override suspend fun recognize(bytes: ByteArray) = delayed.await() }
        val vm = viewModel(true, true, pixels = pixels)
        vm.preparePhoto(byteArrayOf(1), "image/jpeg")
        vm.cameraCancelled()
        delayed.complete(FuelBoardOcr.Result(listOf(FuelBoardOcr.Row(FuelProduct.ETHANOL, 4320)), false, false))
        advanceUntilIdle()
        assertTrue(vm.fuelAmounts.value.isEmpty())
        assertTrue(vm.state.value is CaptureOcrUiState.Cancelled)
        io.mockk.coVerify(exactly = 0) { enqueue.invoke(any()) }
    }

    @Test fun `normal nominal lookup selects an address-only station without developer mode`() = runTest(dispatcher) {
        val vm=viewModel(true,true)
        vm.loadStationSearch()
        advanceUntilIdle()
        kotlinx.coroutines.withContext(Dispatchers.Default) { kotlinx.coroutines.withTimeout(5000) { vm.stationResults.first { it.isNotEmpty() } } }
        vm.selectStation("123e4567-e89b-12d3-a456-426614174000")
        assertEquals("123e4567-e89b-12d3-a456-426614174000",vm.pickedStationId.value)
        assertNull(vm.selectedNominalStation.value!!.latitude)
        vm.searchStations("x")
        advanceUntilIdle()
        assertNull(vm.pickedStationId.value)
        assertTrue(vm.stationResults.value.isEmpty())
    }

    @Test fun `old uncancellable query cannot release the new search guard`()=runTest(dispatcher) {
        val oldStarted=CompletableDeferred<Unit>();val newStarted=CompletableDeferred<Unit>()
        val oldResult=CompletableDeferred<com.anpfuel.domain.discovery.ServerStationPage>()
        val newResult=CompletableDeferred<com.anpfuel.domain.discovery.ServerStationPage>()
        val vm=viewModel(true,true,directorySearch={_,query,_ ->
            when(query) {
                "old" -> {oldStarted.complete(Unit);kotlinx.coroutines.withContext(kotlinx.coroutines.NonCancellable){oldResult.await()}}
                "new" -> {newStarted.complete(Unit);newResult.await()}
                else -> com.anpfuel.domain.discovery.ServerStationPage(emptyList(),null)
            }
        })
        vm.loadStationSearch();advanceUntilIdle()
        vm.searchStations("old");advanceUntilIdle()
        kotlinx.coroutines.withContext(Dispatchers.Default){kotlinx.coroutines.withTimeout(5000){oldStarted.await()}}
        vm.searchStations("new");advanceUntilIdle()
        kotlinx.coroutines.withContext(Dispatchers.Default){kotlinx.coroutines.withTimeout(5000){newStarted.await()}}
        oldResult.complete(com.anpfuel.domain.discovery.ServerStationPage(emptyList(),null))
        advanceUntilIdle()
        assertTrue(vm.stationSearchBusy.value)
        val station=ServerStation.create("123e4567-e89b-12d3-a456-426614174000","New station",StationLocationQuality.UNKNOWN,null,null,null,"5103403","MT",null)
        newResult.complete(com.anpfuel.domain.discovery.ServerStationPage(listOf(station),null))
        kotlinx.coroutines.withContext(Dispatchers.Default){kotlinx.coroutines.withTimeout(5000){vm.stationResults.first{it.isNotEmpty()}}}
        advanceUntilIdle()
        assertFalse(vm.stationSearchBusy.value)
        vm.selectStation(station.stationId)
        assertEquals(station.stationId,vm.pickedStationId.value)
    }

    @Test fun `old server policy gives service recovery without asking for GPS`()=runTest(dispatcher) {
        val gate=mockk<PhotoCaptureGate>()
        io.mockk.coEvery {gate.authorizeCommunity(any(),any())} throws com.anpfuel.data.remote.PhotoCapturePolicyUnavailable()
        val vm=viewModel(true,true,gate=gate,locationSource=CaptureLocationSource{error("GPS requested")})
        vm.bindTarget(stationId,"ETHANOL")
        vm.authorizeCamera {error("incompatible policy launched camera")};advanceUntilIdle()
        assertEquals("photo.policy-unavailable",vm.gateFailure.value)
    }

}
