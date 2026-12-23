package com.anpfuel.app.ui.premium

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.port.StoreBillingPort
import com.anpfuel.application.port.StoreLaunchResult
import com.anpfuel.application.port.StorePurchaseHost
import com.anpfuel.application.port.StorePurchaseUpdate
import com.anpfuel.application.port.StoreQueryResult
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.application.usecase.premium.HandleStorePurchaseUpdateUseCase
import com.anpfuel.application.usecase.premium.LoadPublicStorePlansUseCase
import com.anpfuel.application.usecase.premium.LoadStorePlansUseCase
import com.anpfuel.application.usecase.premium.RecoverStorePurchasesUseCase
import com.anpfuel.application.usecase.premium.RestoreStorePurchasesUseCase
import com.anpfuel.application.usecase.premium.StoreFlowResult
import com.anpfuel.application.usecase.premium.StoreRecoveryResult
import com.anpfuel.application.usecase.premium.StoreRestoreResult
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusException
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import com.anpfuel.domain.premium.PurchaseEligibility
import com.anpfuel.domain.premium.StoreOffer
import com.anpfuel.domain.premium.StorePlan
import com.anpfuel.domain.premium.StorePurchase
import com.anpfuel.domain.premium.StorePurchaseOutcome
import com.anpfuel.domain.premium.StorePurchaseState
import com.anpfuel.domain.premium.StoreVerification
import com.anpfuel.domain.premium.hasPaidSource
import com.anpfuel.domain.premium.purchaseEligibility
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.IOException
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** Honest Premium entry and purchase states; no local entitlement is ever inferred. */
enum class PremiumNotice {
    OFFLINE,
    DENIED,
    ERROR,
    RESTORE_UNAVAILABLE,
    STORE_FAILED,
    PURCHASE_PENDING,
    PURCHASE_CANCELLED,
    PURCHASE_VERIFIED,
    PURCHASE_DENIED,
    PURCHASE_RETRY,
    PURCHASE_STORE_ERROR,
    PURCHASE_ALREADY_OWNED,
    PURCHASE_OWNER_CHANGED,
    RESTORE_DONE,
    RESTORE_NONE,
    RESTORE_RETRY,
    RESTORE_OTHER_ACCOUNT,
}

/** A store or server step is running; purchase and restore actions are disabled meanwhile. */
enum class PremiumPurchasePhase { IDLE, LAUNCHING, VERIFYING, RESTORING }

data class PremiumUiState(
    val signedOut: Boolean = true,
    val loading: Boolean = false,
    val status: PremiumStatus? = null,
    val notice: PremiumNotice? = null,
    val plans: List<StorePlan> = emptyList(),
    val plansLoading: Boolean = false,
    val plansUnavailable: Boolean = false,
    val purchasePhase: PremiumPurchasePhase = PremiumPurchasePhase.IDLE,
    /** Play or the server reported an unresolved payment. It grants nothing. */
    val storePending: Boolean = false,
) {
    /** Server-derived; NO_OFFER keeps the page to status only (B-BR-STORE-10). */
    val eligibility: PurchaseEligibility
        get() = status?.purchaseEligibility() ?: PurchaseEligibility.NO_OFFER

    val purchaseBusy: Boolean
        get() = purchasePhase != PremiumPurchasePhase.IDLE

    val canRestore: Boolean
        get() = status?.playOffer != null

    /** The store's own management page, or the frozen Play page when no offer is listed. */
    val managementUrl: String
        get() = status?.playOffer?.managementUrl ?: PremiumStatus.MANAGEMENT_URL
}

private val purchaseNotices = setOf(
    PremiumNotice.PURCHASE_PENDING,
    PremiumNotice.PURCHASE_CANCELLED,
    PremiumNotice.PURCHASE_VERIFIED,
    PremiumNotice.PURCHASE_DENIED,
    PremiumNotice.PURCHASE_RETRY,
    PremiumNotice.PURCHASE_STORE_ERROR,
    PremiumNotice.PURCHASE_ALREADY_OWNED,
    PremiumNotice.PURCHASE_OWNER_CHANGED,
    PremiumNotice.RESTORE_DONE,
    PremiumNotice.RESTORE_NONE,
    PremiumNotice.RESTORE_RETRY,
    PremiumNotice.RESTORE_OTHER_ACCOUNT,
)

/**
 * MEX-16 verified Premium status with Google Play purchases (BUC-STORE-01/02).
 *
 * The status always comes from the server. A purchase starts only when the
 * server lists a Play offer and the account has no paid access; the store
 * result is handed to the signed verify route and only the server's answer
 * changes the status. Account changes and late responses are fenced by
 * generation and owner comparison: a result for another owner is discarded.
 */
@HiltViewModel
class PremiumViewModel @Inject constructor(
    private val status: GetPremiumStatusUseCase,
    private val sessions: AuthSessionStore,
    private val cache: PremiumStatusCache,
    private val store: StoreBillingPort,
    private val loadPlans: LoadStorePlansUseCase,
    private val publicPlans: LoadPublicStorePlansUseCase,
    private val handleUpdate: HandleStorePurchaseUpdateUseCase,
    private val restorePurchases: RestoreStorePurchasesUseCase,
    private val recoverPurchases: RecoverStorePurchasesUseCase,
) : ViewModel() {
    private val state = MutableStateFlow(PremiumUiState(signedOut = false, loading = true))
    val uiState = state.asStateFlow()
    private var generation = 0L
    private var statusOwner: String? = null
    private var plansGeneration = 0L
    private var plansOffer: StoreOffer? = null
    private var purchaseGeneration = 0L
    private var launch: LaunchContext? = null
    private var pending: PendingPayment? = null

    private class LaunchContext(val owner: String, val offer: StoreOffer, val attempt: Long)

    /** Each pending update supersedes earlier ownership reads. Never keep the purchase token. */
    private class PendingPayment(val offer: StoreOffer?)

    init {
        viewModelScope.launch {
            store.purchaseUpdates.collect { onStoreUpdate(it) }
        }
    }

    fun refresh(force: Boolean = false) {
        val request = ++generation
        val owner = sessions.load()?.accountId
        if (owner == null) {
            cache.clear()
            forgetOwner()
            val shown = state.value.takeIf { it.signedOut }?.plans.orEmpty()
            state.value = PremiumUiState(signedOut = true, plans = shown)
            showPublicPlans(request)
            return
        }
        val payment = pending.takeIf { statusOwner == owner }
        val attempt = purchaseGeneration
        if (!force && payment == null) {
            val cached = cache.get(owner, System.currentTimeMillis())
            if (cached != null) {
                showStatus(owner, cached)
                return
            }
        }
        val keepVisibleStatus = (force || payment != null) && statusOwner == owner && state.value.status != null
        state.value = when {
            keepVisibleStatus -> state.value.copy(signedOut = false, loading = true, notice = keptNotice())
            // Same owner (e.g. back from the Play sheet): keep the purchase in progress.
            statusOwner == owner -> state.value.copy(signedOut = false, loading = true, status = null, notice = keptNotice())
            else -> {
                forgetOwner()
                statusOwner = owner
                PremiumUiState(signedOut = false, loading = true)
            }
        }
        viewModelScope.launch {
            try {
                val snapshot = status.invoke()
                if (request != generation) return@launch
                val abandoned = payment != null && payment === pending && !state.value.purchaseBusy &&
                    snapshot.accountId == owner && sessions.load()?.accountId == owner &&
                    paymentAbandoned(payment, snapshot.status)
                if (request != generation) return@launch
                if (sessions.load()?.accountId != owner || snapshot.accountId != owner) {
                    cache.clear()
                    forgetOwner()
                    state.value = PremiumUiState(signedOut = true)
                    return@launch
                }
                if (abandoned && payment === pending && attempt == purchaseGeneration && !state.value.purchaseBusy) {
                    launch = null
                    pending = null
                }
                acceptSnapshot(snapshot)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Exception) {
                if (request != generation) return@launch
                cache.clear()
                if (sessions.load()?.accountId != owner) {
                    forgetOwner()
                    state.value = PremiumUiState(signedOut = true)
                    return@launch
                }
                state.value = state.value.copy(
                    loading = false,
                    status = null,
                    notice = noticeFor(error),
                    plans = emptyList(),
                    plansLoading = false,
                    plansUnavailable = false,
                )
                plansOffer = null
            }
        }
    }

    /** A receipt confirms the request, not necessarily payment. Only the status route lists offers. */
    private fun acceptSnapshot(snapshot: PremiumStatusSnapshot, receiptNotice: PremiumNotice? = null) {
        val verified = snapshot.status
        val payment = pending
        if (verified.state == PremiumState.PENDING) {
            pending = PendingPayment(payment?.offer ?: launch?.offer ?: verified.playOffer ?: state.value.status?.playOffer)
            cache.clear()
        } else {
            // A verification retry after an offline read may have started without a visible catalog.
            if (payment != null && payment.offer == null && verified.playOffer != null) {
                pending = PendingPayment(verified.playOffer)
            }
            cache.put(snapshot, System.currentTimeMillis())
        }
        if (receiptNotice != null) launch = null
        showStatus(snapshot.accountId, verified, receiptNotice)
    }

    /** A free server status cannot distinguish an abandoned payment from one still held by Play. */
    private suspend fun paymentAbandoned(payment: PendingPayment, verified: PremiumStatus): Boolean =
        verified.purchaseEligibility() == PurchaseEligibility.AVAILABLE &&
            (payment.offer == null || payment.offer.sameCatalog(verified.playOffer)) &&
            ownedSubscriptions()?.isEmpty() == true

    /** Play ownership is per product. Plan ordering and the management link can change independently. */
    private fun StoreOffer.sameCatalog(other: StoreOffer?): Boolean =
        other != null && provider == other.provider && accountBinding == other.accountBinding &&
            products.map { it.productId }.toSet() == other.products.map { it.productId }.toSet()

    /** Earned time is not a subscription (B-BR-ADS-06, B-BR-COIN-16): a pending purchase stays pending. */
    private fun PremiumStatus.hasSubscription(): Boolean =
        hasPaidSource || purchaseEligibility() == PurchaseEligibility.MANAGED_IN_STORE

    /** Preserve even unfamiliar products: a filtered list cannot prove that Play is empty. */
    private suspend fun ownedSubscriptions(): List<StorePurchase>? {
        val result = try {
            store.ownedSubscriptions()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            return null
        }
        return if (result is StoreQueryResult.Ok) result.value else null
    }

    fun forceRefresh() {
        refresh(force = true)
    }

    fun invalidateCache() {
        cache.clear()
    }

    fun clearNotice() {
        state.value = state.value.copy(notice = null)
    }

    fun restoreUnavailable() {
        state.value = state.value.copy(notice = PremiumNotice.RESTORE_UNAVAILABLE)
    }

    fun storeOpenFailed() {
        state.value = state.value.copy(notice = PremiumNotice.STORE_FAILED)
    }

    fun retryPlans() {
        val owner = statusOwner ?: return
        val verified = state.value.status ?: return
        plansOffer = null
        loadPlansFor(owner, verified)
    }

    /** BUC-STORE-01: opens the Play sheet for [plan] bound to the current account. */
    fun subscribe(host: StorePurchaseHost, plan: StorePlan) {
        val current = state.value
        val verified = current.status ?: return
        val offer = verified.playOffer ?: return
        if (current.purchaseBusy || !current.offers(offer, plan)) return
        val owner = sessions.load()?.accountId
        if (owner == null || owner != statusOwner) {
            refresh(force = true)
            return
        }
        val attempt = ++purchaseGeneration
        state.value = current.copy(purchasePhase = PremiumPurchasePhase.LAUNCHING, notice = null)
        viewModelScope.launch {
            // Reopening Premium loses the in-memory pending flag. Check Play before opening a second sheet.
            val owned = ownedSubscriptions()
            if (!currentAttempt(owner, attempt)) return@launch
            if (!state.value.offers(offer, plan)) {
                finishPurchase(null)
                return@launch
            }
            if (owned == null || owned.isNotEmpty()) {
                val catalog = owned.orEmpty().filter(offer::sells)
                val mine = catalog.filter { it.boundTo(offer.accountBinding) }
                when {
                    catalog.isEmpty() -> finishPurchase(PremiumNotice.PURCHASE_STORE_ERROR)
                    mine.isEmpty() -> finishPurchase(PremiumNotice.RESTORE_OTHER_ACCOUNT)
                    mine.any { it.state == StorePurchaseState.PENDING } -> markPending(offer)
                    mine.any { it.state == StorePurchaseState.PURCHASED } -> finishPurchase(PremiumNotice.PURCHASE_ALREADY_OWNED)
                    else -> finishPurchase(PremiumNotice.PURCHASE_STORE_ERROR)
                }
                return@launch
            }
            launch = LaunchContext(owner, offer, attempt)
            val result = try {
                store.launchPurchase(host, plan, offer.accountBinding)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                StoreLaunchResult.FAILED
            }
            if (!currentAttempt(owner, attempt) || launch == null) return@launch
            when (result) {
                StoreLaunchResult.LAUNCHED -> Unit
                StoreLaunchResult.CANCELLED -> reconcileIfPending(PremiumNotice.PURCHASE_CANCELLED)
                StoreLaunchResult.ALREADY_OWNED -> finishPurchase(PremiumNotice.PURCHASE_ALREADY_OWNED)
                StoreLaunchResult.UNAVAILABLE,
                StoreLaunchResult.FAILED,
                -> finishPurchase(PremiumNotice.PURCHASE_STORE_ERROR)
            }
        }
    }

    /**
     * The person is back from the Play sheet. Play normally reports the result at once; when it
     * does not, stop waiting so the page never stays on "waiting for Google Play".
     */
    fun onReturnFromStore() {
        val sheet = launch ?: return
        if (state.value.purchasePhase != PremiumPurchasePhase.LAUNCHING) return
        viewModelScope.launch {
            delay(STORE_RESULT_GRACE_MILLIS)
            if (sheet !== launch || state.value.purchasePhase != PremiumPurchasePhase.LAUNCHING) return@launch
            val owned = ownedSubscriptions().orEmpty().filter { sheet.offer.sells(it) && it.boundTo(sheet.offer.accountBinding) }
            if (sheet !== launch || state.value.purchasePhase != PremiumPurchasePhase.LAUNCHING) return@launch
            when {
                !currentAttempt(sheet.owner, sheet.attempt) -> Unit
                owned.any { it.state == StorePurchaseState.PENDING } -> markPending(sheet.offer)
                else -> {
                    // The sheet stays known, so a late result is still handled.
                    state.value = state.value.copy(purchasePhase = PremiumPurchasePhase.IDLE)
                    if (owned.any { it.state == StorePurchaseState.PURCHASED }) retryVerification()
                }
            }
        }
    }

    private fun PremiumUiState.offers(offer: StoreOffer, plan: StorePlan): Boolean =
        !loading && !storePending && eligibility == PurchaseEligibility.AVAILABLE &&
            status?.playOffer == offer && plan in plans

    /** BUC-STORE-02: sends this account's owned Play subscriptions to the signed restore route. */
    fun restore() {
        val current = state.value
        val offer = current.status?.playOffer
        if (offer == null) {
            restoreUnavailable()
            return
        }
        if (current.purchaseBusy) return
        val owner = sessions.load()?.accountId
        if (owner == null || owner != statusOwner) {
            refresh(force = true)
            return
        }
        val attempt = ++purchaseGeneration
        launch = null
        state.value = current.copy(purchasePhase = PremiumPurchasePhase.RESTORING, notice = null)
        viewModelScope.launch {
            val result = try {
                restorePurchases(owner, offer)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                StoreRestoreResult.NotRestored(StoreVerification.Unavailable)
            }
            if (!currentAttempt(owner, attempt)) return@launch
            when (result) {
                is StoreRestoreResult.Restored -> applyOutcome(
                    owner,
                    StoreVerification.Verified(result.status, replayed = false),
                    PremiumNotice.RESTORE_DONE,
                )
                StoreRestoreResult.NothingToRestore -> reconcileIfPending(PremiumNotice.RESTORE_NONE)
                StoreRestoreResult.OtherAccount -> finishPurchase(PremiumNotice.RESTORE_OTHER_ACCOUNT)
                StoreRestoreResult.Pending -> markPending(offer)
                StoreRestoreResult.InProgress -> finishPurchase(PremiumNotice.RESTORE_RETRY)
                StoreRestoreResult.StoreUnavailable -> finishPurchase(PremiumNotice.PURCHASE_STORE_ERROR)
                // Trying again must restore again: a restored purchase is already acknowledged,
                // so the verification retry would find nothing to send.
                is StoreRestoreResult.NotRestored -> when (result.verification) {
                    StoreVerification.Unavailable, is StoreVerification.RetryLater -> finishPurchase(PremiumNotice.RESTORE_RETRY)
                    else -> applyOutcome(owner, result.verification)
                }
            }
        }
    }

    /** Sends unacknowledged Play purchases again, reusing the operation ID of a retried attempt. */
    fun retryVerification() {
        val current = state.value
        if (current.purchaseBusy) return
        val owner = sessions.load()?.accountId
        if (owner == null || owner != statusOwner) {
            refresh(force = true)
            return
        }
        val attempt = ++purchaseGeneration
        state.value = current.copy(purchasePhase = PremiumPurchasePhase.VERIFYING, notice = null)
        viewModelScope.launch {
            val result = try {
                recoverPurchases()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                StoreRecoveryResult.ServerUnavailable
            }
            if (!currentAttempt(owner, attempt)) return@launch
            when (result) {
                StoreRecoveryResult.SignedOut,
                StoreRecoveryResult.OwnerChanged,
                -> ownerChanged()
                StoreRecoveryResult.StoreUnavailable -> finishPurchase(PremiumNotice.PURCHASE_STORE_ERROR)
                StoreRecoveryResult.ServerUnavailable -> finishPurchase(PremiumNotice.PURCHASE_RETRY)
                StoreRecoveryResult.NothingToVerify,
                StoreRecoveryResult.ChannelOff,
                -> {
                    finishPurchase(null)
                    refresh(force = true)
                }
                is StoreRecoveryResult.Submitted -> applyOutcome(owner, result.outcome)
            }
        }
    }

    /** Without a launched sheet, only a completed, explicitly bound purchase can resume a known payment. */
    private fun recoveredContext(): LaunchContext? {
        val offer = pending?.offer ?: return null
        val owner = statusOwner ?: return null
        if (state.value.purchaseBusy || !offer.sameCatalog(state.value.status?.playOffer)) return null
        return LaunchContext(owner, offer, purchaseGeneration)
    }

    /** Process callbacks in order so a duplicate cannot terminate an in-flight verification. */
    private suspend fun onStoreUpdate(event: StorePurchaseUpdate) {
        val sheet = launch
        val context = sheet ?: recoveredContext() ?: return
        if (!currentAttempt(context.owner, context.attempt)) return
        val update = if (sheet != null) event else {
            if (event !is StorePurchaseUpdate.Purchases) return
            val matching = event.purchases.filter {
                it.state == StorePurchaseState.PURCHASED && it.accountBinding == context.offer.accountBinding &&
                    context.offer.sells(it) && StorePurchase.isValidToken(it.purchaseToken)
            }
            if (matching.isEmpty()) return
            StorePurchaseUpdate.Purchases(matching)
        }
        if (update is StorePurchaseUpdate.Purchases) {
            state.value = state.value.copy(purchasePhase = PremiumPurchasePhase.VERIFYING)
        }
        val result = try {
            handleUpdate(context.owner, context.offer, update)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            StoreFlowResult.Handled(StoreVerification.Unavailable)
        }
        if (sheet !== launch || !currentAttempt(context.owner, context.attempt)) return
        when (result) {
            StoreFlowResult.Cancelled -> reconcileIfPending(PremiumNotice.PURCHASE_CANCELLED)
            StoreFlowResult.AlreadyOwned -> finishPurchase(PremiumNotice.PURCHASE_ALREADY_OWNED)
            StoreFlowResult.StoreFailed -> finishPurchase(PremiumNotice.PURCHASE_STORE_ERROR)
            is StoreFlowResult.Handled -> applyOutcome(context.owner, result.outcome)
        }
    }

    private fun currentAttempt(owner: String, attempt: Long): Boolean {
        if (attempt != purchaseGeneration) return false
        if (sessions.load()?.accountId == owner && statusOwner == owner) return true
        ownerChanged()
        return false
    }

    private fun applyOutcome(
        owner: String,
        outcome: StorePurchaseOutcome,
        verifiedNotice: PremiumNotice = PremiumNotice.PURCHASE_VERIFIED,
    ) {
        when (outcome) {
            is StoreVerification.Verified -> {
                // The receipt is the newest server view: fence in-flight status reads.
                generation++
                acceptSnapshot(PremiumStatusSnapshot(owner, outcome.status), verifiedNotice)
            }
            StorePurchaseOutcome.Pending -> markPending(launch?.offer ?: state.value.status?.playOffer)
            StoreVerification.OwnerChanged -> ownerChanged()
            StoreVerification.SignInRequired -> finishPurchase(PremiumNotice.DENIED)
            StoreVerification.Denied -> finishPurchase(PremiumNotice.PURCHASE_DENIED)
            StoreVerification.Invalid -> finishPurchase(PremiumNotice.ERROR)
            StorePurchaseOutcome.NotPurchased -> finishPurchase(PremiumNotice.PURCHASE_STORE_ERROR)
            StorePurchaseOutcome.InProgress,
            StoreVerification.Unavailable,
            is StoreVerification.RetryLater,
            -> finishPurchase(PremiumNotice.PURCHASE_RETRY)
        }
    }

    private fun markPending(offer: StoreOffer?) {
        // A restore or store callback can arrive after a newer server activation.
        if (state.value.status?.hasSubscription() == true) return finishPurchase(null)
        cache.clear()
        pending = PendingPayment(offer)
        state.value = state.value.copy(
            purchasePhase = PremiumPurchasePhase.IDLE,
            storePending = true,
            notice = PremiumNotice.PURCHASE_PENDING,
        )
    }

    private fun reconcileIfPending(notice: PremiumNotice) {
        if (pending == null) return finishPurchase(notice)
        finishPurchase(null)
        refresh(force = true)
    }

    private fun finishPurchase(notice: PremiumNotice?) {
        launch = null
        state.value = state.value.copy(purchasePhase = PremiumPurchasePhase.IDLE, notice = notice)
    }

    /** The signed-in account changed: drop the purchase result and read the new owner's status. */
    private fun ownerChanged() {
        cache.clear()
        forgetOwner()
        refresh(force = true)
        if (!state.value.signedOut) {
            state.value = state.value.copy(notice = PremiumNotice.PURCHASE_OWNER_CHANGED)
        }
    }

    private fun showStatus(owner: String, verified: PremiumStatus, receiptNotice: PremiumNotice? = null) {
        val base = if (statusOwner == owner) {
            state.value.copy(notice = keptNotice())
        } else {
            forgetOwner()
            PremiumUiState()
        }
        statusOwner = owner
        if (verified.hasSubscription()) {
            pending = null
            // A receipt verification already in flight must still deliver its signed verdict.
            if (!base.purchaseBusy) launch = null
        }
        state.value = base.copy(
            signedOut = false,
            loading = false,
            status = verified,
            purchasePhase = if (receiptNotice == null) base.purchasePhase else PremiumPurchasePhase.IDLE,
            storePending = pending != null,
            notice = when {
                verified.state == PremiumState.PENDING -> PremiumNotice.PURCHASE_PENDING
                receiptNotice != null && pending != null -> PremiumNotice.PURCHASE_PENDING
                receiptNotice != null -> receiptNotice
                pending == null && base.notice == PremiumNotice.PURCHASE_PENDING -> null
                else -> base.notice
            },
        )
        loadPlansFor(owner, verified)
    }

    private fun keptNotice(): PremiumNotice? = state.value.notice?.takeIf { it in purchaseNotices }

    /**
     * B-BR-STORE-14: prices before the account step. They can only lead to sign-in: a purchase
     * needs the owner's verified status and offer. A failure keeps the signed-out card as it is.
     */
    private fun showPublicPlans(request: Long) {
        viewModelScope.launch {
            val plans = try {
                (publicPlans() as? StoreQueryResult.Ok)?.value.orEmpty()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                emptyList()
            }
            if (request != generation || sessions.load() != null || !state.value.signedOut) return@launch
            state.value = state.value.copy(plans = plans)
        }
    }

    private fun loadPlansFor(owner: String, verified: PremiumStatus) {
        val offer = verified.playOffer
        if (offer == null || verified.purchaseEligibility() != PurchaseEligibility.AVAILABLE) {
            plansGeneration++
            plansOffer = null
            state.value = state.value.copy(plans = emptyList(), plansLoading = false, plansUnavailable = false)
            return
        }
        if (offer == plansOffer) return
        plansOffer = offer
        val request = ++plansGeneration
        state.value = state.value.copy(plans = emptyList(), plansLoading = true, plansUnavailable = false)
        viewModelScope.launch {
            val result = try {
                loadPlans(offer)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                StoreQueryResult.Unavailable
            }
            if (request != plansGeneration || statusOwner != owner || sessions.load()?.accountId != owner) return@launch
            state.value = when (result) {
                is StoreQueryResult.Ok -> state.value.copy(
                    plans = result.value,
                    plansLoading = false,
                    plansUnavailable = result.value.isEmpty(),
                )
                StoreQueryResult.Unavailable -> {
                    plansOffer = null
                    state.value.copy(plans = emptyList(), plansLoading = false, plansUnavailable = true)
                }
            }
        }
    }

    /** Forget every owner-bound purchase and plan state; late results for it are discarded. */
    private fun forgetOwner() {
        statusOwner = null
        plansOffer = null
        plansGeneration++
        purchaseGeneration++
        launch = null
        pending = null
    }

    private companion object {
        const val STORE_RESULT_GRACE_MILLIS = 5_000L
    }

    private fun noticeFor(error: Exception): PremiumNotice = when (error) {
        is PremiumStatusException.SignedOut -> PremiumNotice.DENIED
        is PremiumStatusException.Denied -> PremiumNotice.DENIED
        is PremiumStatusException.Unavailable -> PremiumNotice.OFFLINE
        is PremiumStatusException.Invalid -> PremiumNotice.ERROR
        is IOException -> PremiumNotice.OFFLINE
        else -> PremiumNotice.ERROR
    }
}
