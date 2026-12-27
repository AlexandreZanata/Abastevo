package com.anpfuel.app.ui.forum

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.forum.EditForumTopicUseCase
import com.anpfuel.application.usecase.forum.GetOwnerTopicUseCase
import com.anpfuel.application.usecase.forum.RemoveForumTopicUseCase
import com.anpfuel.application.usecase.forum.SubmitForumTopicUseCase
import com.anpfuel.domain.forum.ForumCategory
import com.anpfuel.domain.forum.ForumException
import com.anpfuel.domain.forum.ForumRegion
import com.anpfuel.domain.forum.ForumTopicReceipt
import dagger.hilt.android.lifecycle.HiltViewModel
import java.util.UUID
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

enum class ForumTopicValidationError {
    TITLE_EMPTY,
    TITLE_TOO_LONG,
    BODY_EMPTY,
    BODY_TOO_LONG,
    CATEGORY_REQUIRED,
    REGION_INVALID,
}

data class ForumTopicFormUiState(
    val isEditMode: Boolean = false,
    val topicId: String? = null,
    val isLoading: Boolean = false,
    val title: String = "",
    val bodyText: String = "",
    val selectedCategory: ForumCategory? = null,
    val selectedUf: String? = null,
    val municipalityIbge: String = "",
    val selectedFuelProduct: String? = null,
    val publicAlias: String = "",
    val expectedRevision: Long = 0L,
    val isSubmitting: Boolean = false,
    val isRemoving: Boolean = false,
    val isDirty: Boolean = false,
    val showDiscardDialog: Boolean = false,
    val showDeleteDialog: Boolean = false,
    val submissionReceipt: ForumTopicReceipt? = null,
    val isRemoved: Boolean = false,
    val actionError: ForumActionError? = null,
    val validationError: ForumTopicValidationError? = null,
    val isAuthenticated: Boolean = false,
    val requireAuthPrompt: Boolean = false,
    val notFoundError: Boolean = false,
) {
    val canEdit: Boolean
        get() = !isLoading && !isSubmitting && !isRemoving && !isRemoved && !notFoundError &&
            submissionReceipt == null && (!isEditMode || expectedRevision > 0)
}

@HiltViewModel
class ForumTopicFormViewModel @Inject constructor(
    private val submitForumTopic: SubmitForumTopicUseCase,
    private val editForumTopic: EditForumTopicUseCase,
    private val removeForumTopic: RemoveForumTopicUseCase,
    private val getOwnerTopic: GetOwnerTopicUseCase,
    private val sessionStore: AuthSessionStore? = null,
    savedStateHandle: SavedStateHandle,
    private val authFlow: AuthFlow? = null,
) : ViewModel() {

    private val topicIdArg: String? = savedStateHandle.get<String>("topicId")?.trim()?.takeIf { it.isNotEmpty() }
    private var lastKnownAccountId: String? = sessionStore?.load()?.accountId
    private var currentOperationId = UUID.randomUUID().toString()
    private var removeOperationId = UUID.randomUUID().toString()

    private val _state = MutableStateFlow(
        ForumTopicFormUiState(
            isEditMode = topicIdArg != null,
            topicId = topicIdArg,
            isLoading = topicIdArg != null,
            isAuthenticated = lastKnownAccountId != null,
        )
    )
    val state: StateFlow<ForumTopicFormUiState> = _state.asStateFlow()

    private var publicAliasEdited = false
    private var prefillJob: Job? = null
    private var loadJob: Job? = null
    private var submitJob: Job? = null
    private var removeJob: Job? = null

    init {
        if (topicIdArg != null) {
            loadTopic(topicIdArg)
        } else {
            prefillPublicAlias(lastKnownAccountId)
        }
    }

    private fun prefillPublicAlias(accountId: String?) {
        prefillJob?.cancel()
        if (topicIdArg != null || accountId == null || authFlow == null || publicAliasEdited) return
        prefillJob = viewModelScope.launch {
            val result = withContext(Dispatchers.IO) { authFlow.profile() }
            if (result is AuthApiResult.Ok && !publicAliasEdited && lastKnownAccountId == accountId &&
                result.value.accountId == accountId
            ) {
                _state.update { it.copy(publicAlias = result.value.publicName) }
            }
        }
    }

    fun checkSessionConsistency() {
        val current = sessionStore?.load()?.accountId
        val previous = lastKnownAccountId
        if (current == previous) return
        lastKnownAccountId = current
        if (previous != null) {
            loadJob?.cancel()
            submitJob?.cancel()
            removeJob?.cancel()
            publicAliasEdited = false
            currentOperationId = UUID.randomUUID().toString()
            removeOperationId = UUID.randomUUID().toString()
            _state.value = ForumTopicFormUiState(
                isAuthenticated = current != null,
                isEditMode = topicIdArg != null,
                topicId = topicIdArg,
                notFoundError = topicIdArg != null,
            )
        } else {
            // A guest may complete a draft after signing in, but must explicitly submit it.
            _state.update { it.copy(isAuthenticated = current != null, requireAuthPrompt = false) }
        }
        prefillPublicAlias(current)
    }

    fun loadTopic(id: String) {
        loadJob?.cancel()
        _state.update { it.copy(isLoading = true, notFoundError = false, actionError = null) }
        loadJob = viewModelScope.launch {
            try {
                val topic = getOwnerTopic(id)
                ensureActive()
                if (_state.value.expectedRevision != topic.revision) {
                    removeOperationId = UUID.randomUUID().toString()
                    currentOperationId = UUID.randomUUID().toString()
                }
                _state.update {
                    it.copy(
                        isLoading = false,
                        title = topic.title,
                        bodyText = topic.bodyText,
                        selectedCategory = topic.category,
                        selectedUf = topic.region?.uf,
                        municipalityIbge = topic.region?.municipalityIbge?.toString().orEmpty(),
                        selectedFuelProduct = topic.fuelProduct,
                        publicAlias = topic.publicAlias.orEmpty(),
                        expectedRevision = topic.revision,
                        isDirty = false,
                    )
                }
            } catch (e: ForumException.NotFound) {
                ensureActive()
                _state.update { it.copy(isLoading = false, notFoundError = true) }
            } catch (e: ForumException.Offline) {
                ensureActive()
                _state.update { it.copy(isLoading = false, actionError = ForumActionError.Offline) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                ensureActive()
                _state.update { it.copy(isLoading = false, actionError = ForumActionError.Generic(e.message)) }
            }
        }
    }

    private fun edit(state: ForumTopicFormUiState, vararg corrected: ForumTopicValidationError) {
        val previous = _state.value
        if (!previous.canEdit || state == previous) return
        currentOperationId = UUID.randomUUID().toString()
        _state.value = state.copy(
            isDirty = true,
            validationError = state.validationError?.takeUnless { it in corrected },
        )
    }

    fun updateTitle(newTitle: String) = edit(
        _state.value.copy(title = newTitle),
        ForumTopicValidationError.TITLE_EMPTY,
        ForumTopicValidationError.TITLE_TOO_LONG,
    )

    fun updateBodyText(newBody: String) = edit(
        _state.value.copy(bodyText = newBody),
        ForumTopicValidationError.BODY_EMPTY,
        ForumTopicValidationError.BODY_TOO_LONG,
    )

    fun updateCategory(category: ForumCategory?) = edit(
        _state.value.copy(selectedCategory = category),
        ForumTopicValidationError.CATEGORY_REQUIRED,
    )

    fun updateUf(uf: String?) = edit(
        _state.value.copy(selectedUf = uf?.trim()?.uppercase()?.takeIf(String::isNotEmpty)),
        ForumTopicValidationError.REGION_INVALID,
    )

    fun updateMunicipalityIbge(ibge: String) = edit(
        _state.value.copy(municipalityIbge = ibge.trim()),
        ForumTopicValidationError.REGION_INVALID,
    )

    fun updateFuelProduct(fuelProduct: String?) = edit(_state.value.copy(selectedFuelProduct = fuelProduct))

    fun updatePublicAlias(alias: String) {
        publicAliasEdited = true
        edit(_state.value.copy(publicAlias = alias))
    }

    fun onBackPressed(onNavigateBack: () -> Unit) {
        if (_state.value.isDirty) {
            _state.update { it.copy(showDiscardDialog = true) }
        } else {
            onNavigateBack()
        }
    }

    fun confirmDiscard(onNavigateBack: () -> Unit) {
        if (!_state.value.showDiscardDialog) return
        prefillJob?.cancel()
        submitJob?.cancel()
        removeJob?.cancel()
        _state.update {
            it.copy(
                showDiscardDialog = false,
                isDirty = false,
                title = "",
                bodyText = "",
                selectedCategory = null,
                selectedUf = null,
                municipalityIbge = "",
                selectedFuelProduct = null,
                publicAlias = "",
            )
        }
        onNavigateBack()
    }

    fun dismissDiscardDialog() {
        _state.update { it.copy(showDiscardDialog = false) }
    }

    fun dismissActionError() {
        _state.update { it.copy(actionError = null) }
    }

    fun dismissAuthPrompt() {
        _state.update { it.copy(requireAuthPrompt = false) }
    }

    fun dismissSubmissionReceipt() {
        _state.update { it.copy(submissionReceipt = null) }
    }

    fun confirmRemove() {
        val state = _state.value
        if (!state.canEdit || !state.isEditMode || !state.isAuthenticated) return
        _state.update { it.copy(showDeleteDialog = true) }
    }

    fun dismissDeleteDialog() {
        _state.update { it.copy(showDeleteDialog = false) }
    }

    fun submit() {
        checkSessionConsistency()
        val s = _state.value
        if (!s.canEdit || s.showDeleteDialog || s.showDiscardDialog) return
        val trimmedTitle = s.title.trim()
        val trimmedBody = s.bodyText.trim()

        if (trimmedTitle.isEmpty()) {
            _state.update { it.copy(validationError = ForumTopicValidationError.TITLE_EMPTY) }
            return
        }
        if (trimmedTitle.length > 120) {
            _state.update { it.copy(validationError = ForumTopicValidationError.TITLE_TOO_LONG) }
            return
        }
        if (trimmedBody.isEmpty()) {
            _state.update { it.copy(validationError = ForumTopicValidationError.BODY_EMPTY) }
            return
        }
        if (trimmedBody.length > 4000) {
            _state.update { it.copy(validationError = ForumTopicValidationError.BODY_TOO_LONG) }
            return
        }
        val cat = s.selectedCategory
        if (cat == null || cat == ForumCategory.UNKNOWN) {
            _state.update { it.copy(validationError = ForumTopicValidationError.CATEGORY_REQUIRED) }
            return
        }

        val code = s.municipalityIbge
        if (code.isNotEmpty() && (code.length != 7 || code.any { it !in '0'..'9' })) {
            _state.update { it.copy(validationError = ForumTopicValidationError.REGION_INVALID) }
            return
        }
        val region = try {
            SubmitForumTopicUseCase.validateRegion(ForumRegion(s.selectedUf, code.toIntOrNull()))
        } catch (_: ForumException.Invalid) {
            _state.update { it.copy(validationError = ForumTopicValidationError.REGION_INVALID) }
            return
        }

        if (!s.isAuthenticated) {
            _state.update { it.copy(requireAuthPrompt = true) }
            return
        }

        prefillJob?.cancel()
        val operationId = currentOperationId
        _state.update { it.copy(isSubmitting = true, actionError = null, validationError = null) }
        submitJob = viewModelScope.launch {
            try {
                val receipt = if (s.isEditMode && !s.topicId.isNullOrBlank()) {
                    editForumTopic(
                        topicId = s.topicId,
                        expectedRevision = s.expectedRevision,
                        title = trimmedTitle,
                        bodyText = trimmedBody,
                        category = cat,
                        operationId = operationId,
                        region = region,
                        fuelProduct = s.selectedFuelProduct,
                        publicAlias = s.publicAlias.trim().takeIf { it.isNotEmpty() },
                    )
                } else {
                    submitForumTopic(
                        title = trimmedTitle,
                        bodyText = trimmedBody,
                        category = cat,
                        operationId = operationId,
                        region = region,
                        fuelProduct = s.selectedFuelProduct,
                        publicAlias = s.publicAlias.trim().takeIf { it.isNotEmpty() },
                    )
                }
                ensureActive()
                if (receipt.revision != s.expectedRevision) removeOperationId = UUID.randomUUID().toString()
                _state.update {
                    it.copy(
                        isSubmitting = false,
                        submissionReceipt = receipt,
                        expectedRevision = receipt.revision,
                        isDirty = false,
                    )
                }
            } catch (e: ForumException.Conflict) {
                ensureActive()
                _state.update { it.copy(isSubmitting = false, actionError = ForumActionError.Conflict) }
            } catch (e: ForumException.RateLimited) {
                ensureActive()
                _state.update { it.copy(isSubmitting = false, actionError = ForumActionError.RateLimited(e.retryAfterSeconds)) }
            } catch (e: ForumException.Offline) {
                ensureActive()
                _state.update { it.copy(isSubmitting = false, actionError = ForumActionError.Offline) }
            } catch (e: ForumException.AuthRequired) {
                ensureActive()
                _state.update { it.copy(isSubmitting = false, requireAuthPrompt = true) }
            } catch (e: ForumException.Invalid) {
                ensureActive()
                _state.update { it.copy(isSubmitting = false, actionError = ForumActionError.Generic(e.code)) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                ensureActive()
                _state.update { it.copy(isSubmitting = false, actionError = ForumActionError.Generic(e.message)) }
            }
        }
    }

    fun executeRemove() {
        checkSessionConsistency()
        val state = _state.value
        val topicId = state.topicId ?: return
        if (!state.showDeleteDialog || !state.canEdit || !state.isAuthenticated) return
        val operationId = removeOperationId
        _state.update { it.copy(isRemoving = true, actionError = null, showDeleteDialog = false) }
        removeJob = viewModelScope.launch {
            try {
                removeForumTopic(topicId, state.expectedRevision, operationId)
                ensureActive()
                _state.update {
                    it.copy(
                        isRemoving = false,
                        showDeleteDialog = false,
                        isRemoved = true,
                        isDirty = false,
                    )
                }
            } catch (e: ForumException.Conflict) {
                ensureActive()
                _state.update { it.copy(isRemoving = false, showDeleteDialog = false, actionError = ForumActionError.Conflict) }
            } catch (e: ForumException.RateLimited) {
                ensureActive()
                _state.update { it.copy(isRemoving = false, showDeleteDialog = false, actionError = ForumActionError.RateLimited(e.retryAfterSeconds)) }
            } catch (e: ForumException.Offline) {
                ensureActive()
                _state.update { it.copy(isRemoving = false, showDeleteDialog = false, actionError = ForumActionError.Offline) }
            } catch (e: ForumException.NotFound) {
                ensureActive()
                _state.update { it.copy(isRemoving = false, showDeleteDialog = false, actionError = ForumActionError.TargetMissing) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                ensureActive()
                _state.update { it.copy(isRemoving = false, showDeleteDialog = false, actionError = ForumActionError.Generic(e.message)) }
            }
        }
    }
}
