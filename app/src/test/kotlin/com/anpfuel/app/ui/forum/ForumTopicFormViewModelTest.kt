package com.anpfuel.app.ui.forum

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.forum.EditForumTopicUseCase
import com.anpfuel.application.usecase.forum.GetOwnerTopicUseCase
import com.anpfuel.application.usecase.forum.RemoveForumTopicUseCase
import com.anpfuel.application.usecase.forum.SubmitForumTopicUseCase
import com.anpfuel.domain.forum.ForumCategory
import com.anpfuel.domain.forum.ForumException
import com.anpfuel.domain.forum.ForumRegion
import com.anpfuel.domain.forum.ForumTopicReceipt
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.withContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ForumTopicFormViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val submitForumTopic = mockk<SubmitForumTopicUseCase>()
    private val editForumTopic = mockk<EditForumTopicUseCase>()
    private val removeForumTopic = mockk<RemoveForumTopicUseCase>()
    private val getOwnerTopic = mockk<GetOwnerTopicUseCase>()
    private val sessionStore = mockk<AuthSessionStore>()

    private val sampleSession = PortableAuth.Session(
        familyId = "fam-1",
        accountId = "user-123",
        accessToken = "tok-access",
        refreshToken = "tok-refresh",
        accessExpiresAt = Long.MAX_VALUE,
        absoluteExpiresAt = Long.MAX_VALUE,
    )

    private val sampleTopicId = "11111111-1111-1111-1111-111111111111"

    private val sampleReceipt = ForumTopicReceipt(
        id = sampleTopicId,
        category = ForumCategory.FUELS,
        rawCategory = "FUELS",
        title = "Preços na Rodovia",
        bodyText = "Relato sobre os preços cobrados nos postos da rodovia principal.",
        revision = 1L,
        publicationState = "PUBLISHED",
        visibility = "PUBLIC",
        region = ForumRegion(uf = "SP", municipalityIbge = 3550308),
        fuelProduct = "GASOLINE_REGULAR",
        stationId = null,
        publicAlias = "Motorista da Estrada",
        createdAt = "2026-11-06T10:00:00Z",
        updatedAt = "2026-11-06T10:00:00Z",
        publishedAt = "2026-11-06T10:00:00Z",
        replayed = false,
    )

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        every { sessionStore.load() } returns sampleSession
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    private fun createViewModel(
        topicId: String? = null,
        store: AuthSessionStore? = sessionStore,
    ): ForumTopicFormViewModel {
        val savedStateHandle = if (topicId != null) {
            SavedStateHandle(mapOf("topicId" to topicId))
        } else {
            SavedStateHandle()
        }
        return ForumTopicFormViewModel(
            submitForumTopic = submitForumTopic,
            editForumTopic = editForumTopic,
            removeForumTopic = removeForumTopic,
            getOwnerTopic = getOwnerTopic,
            sessionStore = store,
            savedStateHandle = savedStateHandle,
        )
    }

    private fun newDraft() = createViewModel().also {
        it.updateTitle("New topic")
        it.updateBodyText("Sample message")
        it.updateCategory(ForumCategory.FUELS)
    }

    @Test
    fun aDraftStartedByAVisitorSurvivesTheFirstSignInAndRetiresOnSignOut() = runTest(dispatcher) {
        every { sessionStore.load() } returns null
        val vm = newDraft()
        vm.submit()
        assertTrue(vm.state.value.requireAuthPrompt)
        every { sessionStore.load() } returns sampleSession
        vm.checkSessionConsistency()
        assertEquals("Sample message", vm.state.value.bodyText)
        assertFalse(vm.state.value.isSubmitting)
        vm.updatePublicAlias("Driver")
        every { sessionStore.load() } returns null
        vm.checkSessionConsistency()
        assertTrue(vm.state.value.bodyText.isEmpty())
        assertTrue(vm.state.value.publicAlias.isEmpty())
        every { sessionStore.load() } returns sampleSession.copy(accountId = "other")
        vm.checkSessionConsistency()
        assertFalse(vm.state.value.isDirty)
        assertTrue(vm.state.value.title.isEmpty())
    }

    @Test
    fun theOwnerReadAndTheDeleteConfirmationBelongToTheDisplayedAccount() = runTest(dispatcher) {
        val delayed = CompletableDeferred<ForumTopicReceipt>()
        coEvery { getOwnerTopic(sampleTopicId) } coAnswers { withContext(NonCancellable) { delayed.await() } }
        val vm = createViewModel(sampleTopicId)
        runCurrent()
        every { sessionStore.load() } returns sampleSession.copy(accountId = "other")
        vm.checkSessionConsistency()
        delayed.complete(sampleReceipt)
        advanceUntilIdle()
        assertTrue(vm.state.value.title.isEmpty())
        assertFalse(vm.state.value.isLoading)
        assertTrue(vm.state.value.notFoundError)

        every { sessionStore.load() } returns sampleSession
        coEvery { getOwnerTopic(sampleTopicId) } returns sampleReceipt
        coEvery { removeForumTopic(any(), any(), any()) } returns sampleReceipt
        val editor = createViewModel(sampleTopicId)
        advanceUntilIdle()
        editor.confirmRemove()
        every { sessionStore.load() } returns sampleSession.copy(accountId = "other")
        editor.executeRemove()
        advanceUntilIdle()
        coVerify(exactly = 0) { removeForumTopic(any(), any(), any()) }
        assertFalse(editor.state.value.showDeleteDialog)
        assertFalse(editor.state.value.isRemoved)
    }

    @Test
    fun removalNeedsOneLiveConfirmationAndReusesTheOperationForAnUnchangedRetry() = runTest(dispatcher) {
        coEvery { getOwnerTopic(sampleTopicId) } returns sampleReceipt
        val operations = mutableListOf<String>()
        coEvery { removeForumTopic(any(), any(), capture(operations)) } throws ForumException.Offline("offline") andThen sampleReceipt
        val vm = createViewModel(sampleTopicId)
        advanceUntilIdle()
        vm.confirmRemove()
        vm.dismissDeleteDialog()
        vm.executeRemove()
        advanceUntilIdle()
        assertTrue(operations.isEmpty())
        vm.confirmRemove()
        vm.executeRemove()
        advanceUntilIdle()
        assertEquals(ForumActionError.Offline, vm.state.value.actionError)
        vm.confirmRemove()
        vm.executeRemove()
        vm.executeRemove()
        advanceUntilIdle()
        assertEquals(2, operations.size)
        assertEquals(operations.first(), operations.last())
        assertTrue(vm.state.value.isRemoved)
    }

    @Test
    fun theFormChecksTheWholeIbgeCodeAndStateBeforeSending() = runTest(dispatcher) {
        val vm = newDraft()
        vm.updateUf("SP")
        for (code in listOf("35503", "35503080", "35503x08", "4106902")) {
            vm.updateMunicipalityIbge(code)
            vm.submit()
            advanceUntilIdle()
            assertEquals(ForumTopicValidationError.REGION_INVALID, vm.state.value.validationError)
            assertEquals(code, vm.state.value.municipalityIbge)
            assertEquals("Sample message", vm.state.value.bodyText)
        }
        coVerify(exactly = 0) { submitForumTopic(any(), any(), any(), any(), any(), any(), any(), any()) }
        vm.updateMunicipalityIbge("3550308")
        assertNull(vm.state.value.validationError)
        coEvery { submitForumTopic(any(), any(), any(), any(), any(), any(), any(), any()) } returns sampleReceipt
        vm.submit()
        advanceUntilIdle()
        assertEquals(sampleReceipt, vm.state.value.submissionReceipt)
    }

    @Test
    fun retriesReuseTheIntentUntilAnOptionalFieldChanges() = runTest(dispatcher) {
        val operations = mutableListOf<String>()
        coEvery {
            submitForumTopic(any(), any(), any(), capture(operations), any(), any(), any(), any())
        } throws ForumException.Offline("offline")
        val vm = newDraft()
        fun attempt() { vm.submit(); runCurrent() }
        attempt()
        attempt()
        assertEquals(2, operations.size)
        assertEquals(operations[0], operations[1])
        vm.updateUf("SP")
        attempt()
        vm.updateMunicipalityIbge("3550308")
        attempt()
        vm.updateFuelProduct("ETHANOL")
        attempt()
        vm.updatePublicAlias("Driver")
        attempt()
        assertEquals(5, operations.toSet().size)
    }

    @Test
    fun aSingleSubmissionCompletesOnlyForTheOwnerOfTheDraft() = runTest(dispatcher) {
        val delayed = CompletableDeferred<ForumTopicReceipt>()
        coEvery { submitForumTopic(any(), any(), any(), any(), any(), any(), any(), any()) } coAnswers {
            withContext(NonCancellable) { delayed.await() }
        }
        val vm = newDraft()
        vm.submit()
        runCurrent()
        vm.submit()
        runCurrent()
        every { sessionStore.load() } returns sampleSession.copy(accountId = "other")
        vm.checkSessionConsistency()
        delayed.complete(sampleReceipt)
        advanceUntilIdle()
        coVerify(exactly = 1) { submitForumTopic(any(), any(), any(), any(), any(), any(), any(), any()) }
        assertNull(vm.state.value.submissionReceipt)
        assertFalse(vm.state.value.isSubmitting)
        assertTrue(vm.state.value.title.isEmpty())
    }

    @Test
    fun `initial state create mode - empty fields, not dirty, submit validates empty title`() = runTest {
        val vm = createViewModel()

        assertFalse(vm.state.value.isEditMode)
        assertNull(vm.state.value.topicId)
        assertFalse(vm.state.value.isDirty)
        assertTrue(vm.state.value.isAuthenticated)
        assertEquals("", vm.state.value.title)
        assertEquals("", vm.state.value.bodyText)
        assertNull(vm.state.value.selectedCategory)

        vm.submit()
        advanceUntilIdle()

        assertEquals(ForumTopicValidationError.TITLE_EMPTY, vm.state.value.validationError)
        assertFalse(vm.state.value.isSubmitting)
    }

    @Test
    fun `title validation bounds - too long`() = runTest {
        val vm = createViewModel()
        vm.updateTitle("A".repeat(121))
        vm.updateBodyText("Corpo válido do tópico com detalhes suficientes.")
        vm.updateCategory(ForumCategory.FUELS)

        vm.submit()
        advanceUntilIdle()

        assertEquals(ForumTopicValidationError.TITLE_TOO_LONG, vm.state.value.validationError)
    }

    @Test
    fun `body validation bounds - empty and too long`() = runTest {
        val vm = createViewModel()
        vm.updateTitle("Título Válido")
        vm.updateCategory(ForumCategory.FUELS)

        vm.submit()
        advanceUntilIdle()
        assertEquals(ForumTopicValidationError.BODY_EMPTY, vm.state.value.validationError)

        vm.updateBodyText("B".repeat(4001))
        vm.submit()
        advanceUntilIdle()
        assertEquals(ForumTopicValidationError.BODY_TOO_LONG, vm.state.value.validationError)
    }

    @Test
    fun `category validation - required`() = runTest {
        val vm = createViewModel()
        vm.updateTitle("Título Válido")
        vm.updateBodyText("Corpo válido do tópico.")

        vm.submit()
        advanceUntilIdle()

        assertEquals(ForumTopicValidationError.CATEGORY_REQUIRED, vm.state.value.validationError)
    }

    @Test
    fun `unauthenticated submission prompts auth while preserving in-memory draft`() = runTest {
        val emptySessionStore = mockk<AuthSessionStore>()
        every { emptySessionStore.load() } returns null

        val vm = createViewModel(store = emptySessionStore)
        assertFalse(vm.state.value.isAuthenticated)

        vm.updateTitle("Título do Rascunho")
        vm.updateBodyText("Conteúdo importante digitado pelo usuário anônimo.")
        vm.updateCategory(ForumCategory.ELECTRIC)
        assertTrue(vm.state.value.isDirty)

        vm.submit()
        advanceUntilIdle()

        assertTrue(vm.state.value.requireAuthPrompt)
        assertFalse(vm.state.value.isSubmitting)
        // Draft stays intact in memory
        assertEquals("Título do Rascunho", vm.state.value.title)
        assertEquals("Conteúdo importante digitado pelo usuário anônimo.", vm.state.value.bodyText)
        assertEquals(ForumCategory.ELECTRIC, vm.state.value.selectedCategory)

        vm.dismissAuthPrompt()
        assertFalse(vm.state.value.requireAuthPrompt)
        assertEquals("Título do Rascunho", vm.state.value.title)
    }

    @Test
    fun `account change intent safety resets draft`() = runTest {
        val dynamicSessionStore = mockk<AuthSessionStore>()
        var currentSession: PortableAuth.Session? = sampleSession
        every { dynamicSessionStore.load() } answers { currentSession }

        val vm = createViewModel(store = dynamicSessionStore)
        vm.updateTitle("Privado do Usuário A")
        vm.updateBodyText("Texto particular.")
        vm.updateCategory(ForumCategory.FUELS)
        assertTrue(vm.state.value.isDirty)

        // Switch to User B
        currentSession = sampleSession.copy(accountId = "user-456")
        vm.checkSessionConsistency()

        // Draft is wiped for intent safety
        assertEquals("", vm.state.value.title)
        assertEquals("", vm.state.value.bodyText)
        assertNull(vm.state.value.selectedCategory)
        assertFalse(vm.state.value.isDirty)
    }

    @Test
    fun `back navigation discard dialog handling`() = runTest {
        val vm = createViewModel()
        var popped = false

        // When clean: pops immediately
        vm.onBackPressed { popped = true }
        assertTrue(popped)
        assertFalse(vm.state.value.showDiscardDialog)

        // When dirty: shows discard dialog
        popped = false
        vm.updateTitle("Modificado")
        assertTrue(vm.state.value.isDirty)

        vm.onBackPressed { popped = true }
        assertFalse(popped)
        assertTrue(vm.state.value.showDiscardDialog)

        // Dismiss keeps draft
        vm.dismissDiscardDialog()
        assertFalse(vm.state.value.showDiscardDialog)
        assertEquals("Modificado", vm.state.value.title)

        // A dismissed confirmation is spent. Open a new one before discarding.
        vm.confirmDiscard { popped = true }
        assertFalse(popped)
        vm.onBackPressed { popped = true }
        vm.confirmDiscard { popped = true }
        assertTrue(popped)
        assertFalse(vm.state.value.showDiscardDialog)
        assertFalse(vm.state.value.isDirty)
        assertEquals("", vm.state.value.title)
    }

    @Test
    fun `valid create topic submission receives receipt and resets dirty`() = runTest {
        coEvery {
            submitForumTopic(
                title = "Novo Tópico",
                bodyText = "Discussão importante sobre preços.",
                category = ForumCategory.FUELS,
                operationId = any(),
                region = ForumRegion(uf = "SP", municipalityIbge = 3550308),
                fuelProduct = "GASOLINE_REGULAR",
                stationId = null,
                publicAlias = "Alias Teste",
            )
        } returns sampleReceipt

        val vm = createViewModel()
        vm.updateTitle("Novo Tópico")
        vm.updateBodyText("Discussão importante sobre preços.")
        vm.updateCategory(ForumCategory.FUELS)
        vm.updateUf("SP")
        vm.updateMunicipalityIbge("3550308")
        vm.updateFuelProduct("GASOLINE_REGULAR")
        vm.updatePublicAlias("Alias Teste")

        vm.submit()
        advanceUntilIdle()

        assertFalse(vm.state.value.isSubmitting)
        assertFalse(vm.state.value.isDirty)
        assertNotNull(vm.state.value.submissionReceipt)
        assertEquals(sampleReceipt, vm.state.value.submissionReceipt)
    }

    @Test
    fun `stale conflict 409 maps to ForumActionError Conflict`() = runTest {
        coEvery {
            submitForumTopic(
                title = any(),
                bodyText = any(),
                category = any(),
                operationId = any(),
                region = any(),
                fuelProduct = any(),
                stationId = any(),
                publicAlias = any(),
            )
        } throws ForumException.Conflict("conflict")

        val vm = createViewModel()
        vm.updateTitle("Tópico com Conflito")
        vm.updateBodyText("Texto do tópico")
        vm.updateCategory(ForumCategory.ELECTRIC)

        vm.submit()
        advanceUntilIdle()

        assertFalse(vm.state.value.isSubmitting)
        val error = vm.state.value.actionError
        assertTrue(error is ForumActionError.Conflict)
    }

    @Test
    fun `rate limited 429 maps to ForumActionError RateLimited`() = runTest {
        coEvery {
            submitForumTopic(
                title = any(),
                bodyText = any(),
                category = any(),
                operationId = any(),
                region = any(),
                fuelProduct = any(),
                stationId = any(),
                publicAlias = any(),
            )
        } throws ForumException.RateLimited(code = "rate_limited", retryAfterSeconds = 120L)

        val vm = createViewModel()
        vm.updateTitle("Tópico Rápido Demais")
        vm.updateBodyText("Texto do tópico")
        vm.updateCategory(ForumCategory.TRAFFIC_RULES)

        vm.submit()
        advanceUntilIdle()

        assertFalse(vm.state.value.isSubmitting)
        val error = vm.state.value.actionError
        assertTrue(error is ForumActionError.RateLimited)
        assertEquals(120L, (error as ForumActionError.RateLimited).retryAfterSeconds)
    }

    @Test
    fun `edit mode initialization loads owner topic and populates state`() = runTest {
        coEvery { getOwnerTopic(sampleTopicId) } returns sampleReceipt

        val vm = createViewModel(topicId = sampleTopicId)
        advanceUntilIdle()

        assertTrue(vm.state.value.isEditMode)
        assertEquals(sampleTopicId, vm.state.value.topicId)
        assertFalse(vm.state.value.isLoading)
        assertEquals("Preços na Rodovia", vm.state.value.title)
        assertEquals("Relato sobre os preços cobrados nos postos da rodovia principal.", vm.state.value.bodyText)
        assertEquals(ForumCategory.FUELS, vm.state.value.selectedCategory)
        assertEquals("SP", vm.state.value.selectedUf)
        assertEquals("3550308", vm.state.value.municipalityIbge)
        assertEquals("GASOLINE_REGULAR", vm.state.value.selectedFuelProduct)
        assertEquals(1L, vm.state.value.expectedRevision)
        assertFalse(vm.state.value.isDirty)
    }

    @Test
    fun `edit mode submit calls EditForumTopicUseCase with expectedRevision`() = runTest {
        coEvery { getOwnerTopic(sampleTopicId) } returns sampleReceipt
        val updatedReceipt = sampleReceipt.copy(
            bodyText = "Texto revisado pelo autor com mais dados.",
            revision = 2L,
        )
        coEvery {
            editForumTopic(
                topicId = sampleTopicId,
                expectedRevision = 1L,
                title = "Preços na Rodovia",
                bodyText = "Texto revisado pelo autor com mais dados.",
                category = ForumCategory.FUELS,
                operationId = any(),
                region = ForumRegion(uf = "SP", municipalityIbge = 3550308),
                fuelProduct = "GASOLINE_REGULAR",
                stationId = null,
                publicAlias = "Motorista da Estrada",
            )
        } returns updatedReceipt

        val vm = createViewModel(topicId = sampleTopicId)
        advanceUntilIdle()

        vm.updateBodyText("Texto revisado pelo autor com mais dados.")
        assertTrue(vm.state.value.isDirty)

        vm.submit()
        advanceUntilIdle()

        assertFalse(vm.state.value.isSubmitting)
        assertFalse(vm.state.value.isDirty)
        assertEquals(updatedReceipt, vm.state.value.submissionReceipt)
        assertEquals(2L, vm.state.value.expectedRevision)
    }

    @Test
    fun `edit mode remove topic prompts confirmation and executes deletion`() = runTest {
        coEvery { getOwnerTopic(sampleTopicId) } returns sampleReceipt.copy(revision = 3L)
        coEvery { removeForumTopic(topicId = sampleTopicId, expectedRevision = 3L, operationId = any()) } returns sampleReceipt

        val vm = createViewModel(topicId = sampleTopicId)
        advanceUntilIdle()

        assertFalse(vm.state.value.showDeleteDialog)
        vm.confirmRemove()
        assertTrue(vm.state.value.showDeleteDialog)

        vm.dismissDeleteDialog()
        assertFalse(vm.state.value.showDeleteDialog)

        vm.confirmRemove()
        vm.executeRemove()
        advanceUntilIdle()

        assertFalse(vm.state.value.isRemoving)
        assertFalse(vm.state.value.showDeleteDialog)
        assertTrue(vm.state.value.isRemoved)

        // The backend refuses a removal without the revision the author last saw.
        coVerify { removeForumTopic(topicId = sampleTopicId, expectedRevision = 3L, operationId = any()) }
    }
}
