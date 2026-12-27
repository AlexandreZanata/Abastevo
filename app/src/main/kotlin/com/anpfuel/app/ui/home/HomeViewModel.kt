package com.anpfuel.app.ui.home

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.error.AppError
import com.anpfuel.application.error.AppErrorResolver
import com.anpfuel.app.location.DeviceCityFollowGate
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.usecase.location.CityFollowOutcome
import com.anpfuel.application.usecase.location.FollowDeviceCityUseCase
import com.anpfuel.application.usecase.location.PreferredLocation
import com.anpfuel.application.usecase.location.SelectLocationUseCase
import com.anpfuel.application.usecase.network.ObserveNetworkConnectivityUseCase
import com.anpfuel.application.usecase.onboarding.FirstSurveyDownload
import com.anpfuel.application.usecase.onboarding.FirstSurveyState
import com.anpfuel.application.usecase.price.GetMunicipalityPricesUseCase
import com.anpfuel.application.usecase.price.GetShownSurveyWeekUseCase
import com.anpfuel.application.usecase.readiness.GetDataReadinessUseCase
import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.application.usecase.sync.SyncPriceTablesUseCase
import com.anpfuel.application.usecase.vehicle.GetTankFillCostEstimatesUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.data.local.preferences.DriverEngagementStore
import com.anpfuel.data.local.preferences.HomeBenefitsVisibilityStore
import com.anpfuel.data.local.preferences.HomeVehiclePresenceStore
import com.anpfuel.data.local.preferences.ManualSyncVerificationStore
import com.anpfuel.app.mapper.TankFillCostUiMapper
import com.anpfuel.app.ui.model.AveragePriceUiModel
import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import com.anpfuel.domain.event.PriceTableImported
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.repository.PublishedCityAverages
import com.anpfuel.domain.rule.DriverEngagementRule
import com.anpfuel.domain.rule.NewerSurveyWeek
import com.anpfuel.domain.state.DataReadinessState
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DataAvailability
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import dagger.hilt.android.lifecycle.HiltViewModel
import java.util.Locale
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

enum class HomePriceSource { ANP, COMMUNITY }

data class HomeUiState(
    val priceSource: HomePriceSource = HomePriceSource.ANP,
    val communityPrices: List<AveragePriceUiModel> = emptyList(),
    val communityLoading: Boolean = false,
    val communityFailed: Boolean = false,
    val communityStale: Boolean = false,
    val communityGeneratedAt: java.time.Instant? = null,
    val communityUpdatedAt: java.time.Instant? = null,
    val communityExpiresAt: java.time.Instant? = null,
    val communityCity: com.anpfuel.domain.community.FeedCity? = null,
    val isLoading: Boolean = true,
    val isRefreshing: Boolean = false,
    val readiness: DataReadinessState = DataReadinessState.EMPTY,
    val isOffline: Boolean = false,
    val municipality: String? = null,
    val state: BrazilianState? = null,
    val surveyWeek: SurveyWeek? = null,
    /** B-BR-APP-SURVEY-05: a week after [surveyWeek] whose averages are not on the phone. */
    val newerWeek: NewerSurveyWeek? = null,
    /** B-BR-APP-SURVEY-07: the averages of [newerWeek] by the server, beside [prices]. Empty while there is none. */
    val serverPrices: List<AveragePriceUiModel> = emptyList(),
    val prices: List<AveragePriceUiModel> = emptyList(),
    /** B-BR-HOME-SAVINGS-01: null whenever the week's sample cannot support it. */
    val savings: HomeSavingsUiModel? = null,
    val tankFillCostEstimates: List<TankFillCostEstimateUiModel> = emptyList(),
    val priceSort: HomePriceSortOrder = HomePriceSortOrder.DEFAULT,
    val hasVehicle: Boolean = false,
    val showBenefits: Boolean = true,
    /** B-BR-NOTIF-06; Android decides separately whether its question can still be shown. */
    val alertOfferDue: Boolean = false,
    /** The driver has just turned the alerts on; shown once. */
    val alertsEnabledNotice: Boolean = false,
    /** B-BR-STORE-15 Premium offer with Play's price; null when it must not show. */
    val premiumOffer: com.anpfuel.app.ui.premium.PremiumTeaser? = null,
    /** B-BR-UPDATE-01: a newer version is out; null when there is nothing to say. */
    val updateNotice: com.anpfuel.domain.rule.UpdateNotice? = null,
    val hasLocation: Boolean = false,
    val hasCachedData: Boolean = false,
    val isEmptyMunicipality: Boolean = false,
    val dataAvailability: DataAvailability? = null,
    val operationalNote: String? = null,
    val error: AppError? = null,
    val errorMessage: String? = null,
    val lastVerifiedAtMillis: Long? = null,
    val verifiedSurveyWeek: SurveyWeek? = null,
    val lastSyncOutcome: SyncJobOutcome? = null,
    /** B-BR-SYNC-FEEDBACK-01: a failed manual sync is shown inline; cached prices stay. */
    val syncError: AppError? = null,
    /** One-shot confirmation of a manual sync; the screen shows it once and consumes it. */
    val syncNotice: HomeSyncNotice? = null,
    /** B-BR-LOC-03: one-shot "now showing the city you are in"; consumed after it is shown. */
    val cityFollowNotice: HomeCityFollowNotice? = null,
    /** B-BR-FIRST-01: explains an empty Home while the first survey downloads, or after it failed. */
    val firstSurvey: FirstSurveyState = FirstSurveyState(),
) {
    /**
     * True when STALE is already verified for the displayed week:
     * manual sync confirmed ANP has no newer week yet. Global per week,
     * so switching city keeps the same verified state.
     */
    val isStaleVerified: Boolean
        get() = readiness == DataReadinessState.STALE &&
            lastSyncOutcome == SyncJobOutcome.NO_NEW_DATA &&
            lastVerifiedAtMillis != null &&
            verifiedSurveyWeek != null &&
            verifiedSurveyWeek == surveyWeek
}

/** B-BR-LOC-03: the city Explorar switched to; Undo exists only when a previous city did. */
data class HomeCityFollowNotice(val municipality: String, val state: BrazilianState, val canUndo: Boolean)

/** Transient outcome of a manual sync (B-BR-SYNC-FEEDBACK-01). */
enum class HomeSyncNotice { VERIFIED_NO_NEW_WEEK, UPDATED }

@HiltViewModel
class HomeViewModel @Inject constructor(
    private val getDataReadinessUseCase: GetDataReadinessUseCase,
    private val getMunicipalityPricesUseCase: GetMunicipalityPricesUseCase,
    private val selectLocationUseCase: SelectLocationUseCase,
    private val syncPriceTablesUseCase: SyncPriceTablesUseCase,
    private val listVehiclesUseCase: ListVehiclesUseCase,
    private val getTankFillCostEstimatesUseCase: GetTankFillCostEstimatesUseCase,
    private val homeVehiclePresenceStore: HomeVehiclePresenceStore,
    private val homeBenefitsVisibilityStore: HomeBenefitsVisibilityStore,
    private val manualSyncVerificationStore: ManualSyncVerificationStore,
    observeNetworkConnectivityUseCase: ObserveNetworkConnectivityUseCase,
    private val communitySummary: com.anpfuel.application.usecase.community.GetCityCommunitySummaryUseCase,
    private val communitySnapshot: com.anpfuel.domain.community.CommunityFeedLocalSnapshot,
    private val locationHandler: LocationPermissionHandler? = null,
    private val followDeviceCity: FollowDeviceCityUseCase? = null,
    private val cityFollowGate: DeviceCityFollowGate? = null,
    private val driverEngagement: DriverEngagementStore? = null,
    private val firstSurvey: FirstSurveyDownload? = null,
    private val premiumOfferSource: HomePremiumOffer? = null,
    private val updateNoticeSource: HomeUpdateNotice? = null,
    private val stationPin: com.anpfuel.application.usecase.directory.FindStationPinUseCase? = null,
    private val shownWeek: GetShownSurveyWeekUseCase? = null,
    private val serverAverages: PublishedCityAverages? = null,
) : ViewModel() {

    private val _uiState = MutableStateFlow(
        HomeUiState(
            hasVehicle = homeVehiclePresenceStore.hasVehicle(),
            showBenefits = homeBenefitsVisibilityStore.isVisible(),
            alertOfferDue = isAlertOfferDue(),
        ),
    )
    val uiState: StateFlow<HomeUiState> = _uiState.asStateFlow()

    private var hasPresentedContent = false
    private var loadJob: kotlinx.coroutines.Job? = null
    private var loadGeneration = 0L
    private var communityJob: kotlinx.coroutines.Job? = null
    private var communityGeneration = 0L
    private var communitySession = 0L
    private var communityForeground = false
    private var consecutiveCommunityFailures = 0
    private var lastCommunityAttemptMillis: Long? = null
    internal var communityNow: () -> java.time.Instant = { java.time.Instant.now() }
    /** Download, parsing and import of ANP tables never run on the main thread. */
    internal var ioDispatcher: kotlinx.coroutines.CoroutineDispatcher = kotlinx.coroutines.Dispatchers.IO
    internal var nowMillis: () -> Long = { System.currentTimeMillis() }
    /** A resumed screen owns a lease; cleanup from an older screen cannot cancel this one. */
    fun startCommunitySession(): Long {
        communityForeground = true
        consecutiveCommunityFailures = 0
        return ++communitySession
    }

    fun selectPriceSource(source: HomePriceSource, locale: Locale) {
        if (source == _uiState.value.priceSource) return
        loadGeneration++
        loadJob?.cancel()
        stopCommunityRefresh()
        _uiState.update { it.copy(priceSource = source, isLoading = false, communityPrices = emptyList(),
            communityGeneratedAt = null, communityUpdatedAt = null, communityExpiresAt = null) }
        if (source == HomePriceSource.ANP) load(locale)
    }

    fun stopCommunityRefresh(session: Long? = null) {
        if (session != null && session != communitySession) return
        communityForeground = false
        communitySession++
        communityGeneration++
        communityJob?.cancel()
        _uiState.update { it.copy(communityLoading = false) }
    }

    internal fun expireCommunity(expectedExpiry: java.time.Instant) {
        _uiState.update { state ->
            if (state.priceSource == HomePriceSource.COMMUNITY && state.communityExpiresAt == expectedExpiry)
                state.copy(communityPrices = emptyList(), communityGeneratedAt = null,
                    communityUpdatedAt = null, communityExpiresAt = null)
            else state
        }
    }

    /**
     * The Compose caller schedules asynchronously: a pending city/network job
     * must still yield, as must an empty city. Every path honors the loop floor.
     */
    fun communityAutoRefreshDelayMillis(): Long {
        if (communityJob?.isActive == true) return com.anpfuel.domain.community.CommunityRefreshPolicy.MIN_LOOP_DELAY_MILLIS
        if (!communityForeground || _uiState.value.communityCity == null || _uiState.value.isOffline) {
            return com.anpfuel.domain.community.CommunityRefreshPolicy.SWEEP_INTERVAL_MILLIS
        }
        if (shouldFetchCommunity(explicit = false)) return com.anpfuel.domain.community.CommunityRefreshPolicy.MIN_LOOP_DELAY_MILLIS
        val nowMillis = communityNow().toEpochMilli()
        var delay = com.anpfuel.domain.community.CommunityRefreshPolicy.SWEEP_INTERVAL_MILLIS
        _uiState.value.communityGeneratedAt?.let { generated ->
            val remaining = com.anpfuel.domain.community.CommunityRefreshPolicy.STALE_AFTER_MILLIS - (nowMillis - generated.toEpochMilli())
            if (remaining > 0) delay = minOf(delay, remaining)
        }
        if (consecutiveCommunityFailures > 0 && com.anpfuel.domain.community.CommunityRefreshPolicy.shouldKeepRetrying(consecutiveCommunityFailures)) {
            val lastAttempt = lastCommunityAttemptMillis ?: nowMillis
            val remaining = com.anpfuel.domain.community.CommunityRefreshPolicy.retryDelayMillis(consecutiveCommunityFailures) - (nowMillis - lastAttempt)
            if (remaining > 0) delay = minOf(delay, remaining)
        }
        return maxOf(delay, com.anpfuel.domain.community.CommunityRefreshPolicy.MIN_LOOP_DELAY_MILLIS)
    }

    fun refreshCommunity(periodic: Boolean = false) {
        if (_uiState.value.priceSource != HomePriceSource.COMMUNITY) return
        // A periodic tick must not restart a slow city lookup plus HTTP load.
        // Explicit refreshes still replace it so city changes and retries win.
        if (periodic && communityJob?.isActive == true) return
        if (!periodic) consecutiveCommunityFailures = 0
        val ticket = ++communityGeneration
        communityJob?.cancel()
        _uiState.update { state ->
            state.copy(communityLoading = true,
                communityPrices = if (state.communityExpiresAt?.let { it > communityNow() } == true) state.communityPrices else emptyList())
        }
        communityJob = viewModelScope.launch {
            try {
                val city = communitySummary.city()
                if (ticket != communityGeneration) return@launch
                if (city != _uiState.value.communityCity) {
                    consecutiveCommunityFailures = 0
                    lastCommunityAttemptMillis = null
                    _uiState.update { it.copy(communityPrices = emptyList(), communityGeneratedAt = null,
                        communityUpdatedAt = null, communityExpiresAt = null, communityStale = false, communityCity = city) }
                }
                _uiState.update { it.copy(hasLocation = city != null, municipality = city?.name, state = city?.state) }
                if (city == null) {
                    _uiState.update { it.copy(communityLoading = false) }
                    return@launch
                }
                paintCommunitySnapshot(city, ticket)
                if (ticket != communityGeneration || _uiState.value.priceSource != HomePriceSource.COMMUNITY) return@launch
                if (!shouldFetchCommunity(!periodic)) {
                    if (ticket == communityGeneration) {
                        _uiState.update {
                            it.copy(
                                communityLoading = false,
                                // Skipping a query must not erase its last failure indication.
                                communityFailed = it.isOffline || it.communityFailed,
                            )
                        }
                    }
                    refreshCommunityStale()
                    return@launch
                }
                _uiState.update { it.copy(communityFailed = false) }
                lastCommunityAttemptMillis = communityNow().toEpochMilli()
                val summary = communitySummary(city)
                if (ticket != communityGeneration || _uiState.value.priceSource != HomePriceSource.COMMUNITY) return@launch
                require(summary.city == city)
                val now = communityNow()
                consecutiveCommunityFailures = 0
                val live = summary.items.filter { it.expiresAt > now }
                val prices = live.sortedBy { it.fuel.ordinal }.map { price ->
                    AveragePriceUiModel(price.fuel,
                        com.anpfuel.app.community.CommunityPriceDisplay.formatMilliBrl(price.averageMilliBrl),
                        com.anpfuel.app.community.CommunityPriceDisplay.formatMilliBrl(price.minimumMilliBrl),
                        com.anpfuel.app.community.CommunityPriceDisplay.formatMilliBrl(price.maximumMilliBrl), price.stationCount, price.confirmationCounts)
                }
                _uiState.update { it.copy(communityLoading = false, communityFailed = false, communityStale = false, communityPrices = prices,
                    communityGeneratedAt = summary.generatedAt, communityUpdatedAt = live.maxOfOrNull { row -> row.updatedAt },
                    communityExpiresAt = live.minOfOrNull { row -> row.expiresAt }) }
            } catch (cancelled: kotlinx.coroutines.CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                if (ticket == communityGeneration) {
                    consecutiveCommunityFailures++
                    val current = _uiState.value
                    val retains = current.communityPrices.isNotEmpty() &&
                        (current.communityExpiresAt == null || communityNow().isBefore(current.communityExpiresAt))
                    _uiState.update {
                        it.copy(communityLoading = false, communityFailed = true,
                            communityStale = true,
                            communityPrices = if (retains) it.communityPrices else emptyList(),
                            communityGeneratedAt = if (retains) it.communityGeneratedAt else null,
                            communityUpdatedAt = if (retains) it.communityUpdatedAt else null,
                            communityExpiresAt = if (retains) it.communityExpiresAt else null)
                    }
                }
            }
        }
    }

    private suspend fun paintCommunitySnapshot(city: com.anpfuel.domain.community.FeedCity, ticket: Long) {
        val current = _uiState.value
        if (current.communityPrices.isNotEmpty() || current.communityGeneratedAt != null) return
        val snapshot = try {
            communitySnapshot.snapshotSummary(city)
        } catch (cancelled: kotlinx.coroutines.CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        } ?: return
        if (ticket != communityGeneration) return
        val now = communityNow()
        val live = snapshot.items.filter { it.expiresAt > now }
        val prices = live.sortedBy { it.fuel.ordinal }.map { price ->
            AveragePriceUiModel(price.fuel,
                com.anpfuel.app.community.CommunityPriceDisplay.formatMilliBrl(price.averageMilliBrl),
                com.anpfuel.app.community.CommunityPriceDisplay.formatMilliBrl(price.minimumMilliBrl),
                com.anpfuel.app.community.CommunityPriceDisplay.formatMilliBrl(price.maximumMilliBrl), price.stationCount, price.confirmationCounts)
        }
        _uiState.update {
            it.copy(communityLoading = false, communityFailed = false, communityPrices = prices,
                communityGeneratedAt = snapshot.generatedAt,
                communityUpdatedAt = live.maxOfOrNull { row -> row.updatedAt },
                communityExpiresAt = live.minOfOrNull { row -> row.expiresAt })
        }
        refreshCommunityStale()
    }

    private fun shouldFetchCommunity(explicit: Boolean): Boolean {
        if (_uiState.value.priceSource != HomePriceSource.COMMUNITY) return false
        // No query without a connection; an aged snapshot stays with an error mark.
        if (_uiState.value.isOffline) return false
        // Never refetch within the loop floor of the previous attempt, except for
        // explicit refreshes; the loop delay already guarantees progress.
        val lastAttempt = lastCommunityAttemptMillis
        if (!explicit && lastAttempt != null &&
            communityNow().toEpochMilli() - lastAttempt < com.anpfuel.domain.community.CommunityRefreshPolicy.MIN_LOOP_DELAY_MILLIS
        ) return false
        if (!explicit) {
            if (consecutiveCommunityFailures > 0) {
                if (!com.anpfuel.domain.community.CommunityRefreshPolicy.shouldKeepRetrying(consecutiveCommunityFailures)) return false
                val lastAttempt = lastCommunityAttemptMillis ?: return true
                if (communityNow().toEpochMilli() - lastAttempt <
                    com.anpfuel.domain.community.CommunityRefreshPolicy.retryDelayMillis(consecutiveCommunityFailures)
                ) return false
            }
            val state = _uiState.value
            if (state.communityPrices.isEmpty() && state.communityGeneratedAt == null) return true
            return com.anpfuel.domain.community.CommunityRefreshPolicy.isStale(
                communityNow().toEpochMilli(), state.communityGeneratedAt?.toEpochMilli(),
            )
        }
        return true
    }

    private fun refreshCommunityStale() {
        val nowMillis = communityNow().toEpochMilli()
        _uiState.update { state ->
            state.copy(
                communityStale = state.communityGeneratedAt?.let { generated ->
                    com.anpfuel.domain.community.CommunityRefreshPolicy.isStale(nowMillis, generated.toEpochMilli())
                } ?: false,
            )
        }
    }

    fun retryFirstSurvey() {
        firstSurvey?.retry()
    }

    init {
        firstSurvey?.let { download ->
            viewModelScope.launch {
                download.state.collect { survey -> _uiState.update { it.copy(firstSurvey = survey) } }
            }
        }
        viewModelScope.launch {
            var wasOffline = false
            observeNetworkConnectivityUseCase().collect { isConnected ->
                _uiState.update { it.copy(isOffline = !isConnected) }
                // A new network is an explicit event: reset backoff and re-evaluate.
                if (wasOffline && isConnected && communityForeground && _uiState.value.priceSource == HomePriceSource.COMMUNITY) {
                    consecutiveCommunityFailures = 0
                    refreshCommunity(periodic = true)
                }
                wasOffline = !isConnected
            }
        }
    }

    fun load(locale: Locale, showLoadingIndicator: Boolean = false) = load(locale, showLoadingIndicator, null)

    /**
     * [checkedAtMillis] marks a manual sync that just confirmed the ANP
     * listing; it verifies the newest imported week once readiness is known.
     */
    private fun load(locale: Locale, showLoadingIndicator: Boolean, checkedAtMillis: Long?) {
        if(_uiState.value.priceSource==HomePriceSource.COMMUNITY) {refreshCommunity();return}
        val ticket=++loadGeneration;loadJob?.cancel()
        loadJob=viewModelScope.launch {
            val showLoading = showLoadingIndicator || !hasPresentedContent
            if (showLoading) {
                _uiState.update { it.copy(isLoading = true, error = null, errorMessage = null) }
            } else {
                _uiState.update { it.copy(error = null, errorMessage = null) }
            }
            runCatching {
                val readinessResult = getDataReadinessUseCase()
                val preferred = selectLocationUseCase.getPreferredLocation()
                val vehicles = listVehiclesUseCase()
                val syncing = readinessResult.readiness == DataReadinessState.SYNCING
                // The last answer stays while a sync runs: only its end says whether the file can be used.
                val newerWeek = if (syncing) _uiState.value.newerWeek else shownWeek?.invoke()?.newer
                if(ticket!=loadGeneration) return@launch
                val newest = readinessResult.latestSurveyWeek
                if (checkedAtMillis != null && newest != null) {
                    manualSyncVerificationStore.saveVerified(
                        weekStartIso = newest.startDate.toString(),
                        weekEndIso = newest.endDate.toString(),
                        verifiedAtMillis = checkedAtMillis,
                    )
                }

                if (preferred == null || !readinessResult.hasCachedData) {
                    homeVehiclePresenceStore.setHasVehicle(vehicles.isNotEmpty())
                    val displayed = readinessResult.latestSurveyWeek
                    val verification = resolveVerification(displayed, readinessResult.latestSurveyWeek, newerWeek)
                    _uiState.update {
                        it.copy(
                            isLoading = false,
                            readiness = readinessResult.readiness,
                            hasCachedData = readinessResult.hasCachedData,
                            hasLocation = preferred != null,
                            municipality = preferred?.municipality,
                            state = preferred?.state,
                            surveyWeek = displayed,
                            newerWeek = newerWeek,
                            serverPrices = emptyList(),
                            prices = emptyList(),
                            savings = null,
                            tankFillCostEstimates = emptyList(),
                            isEmptyMunicipality = false,
                            dataAvailability = null,
                            operationalNote = null,
                            hasVehicle = vehicles.isNotEmpty(),
                            lastVerifiedAtMillis = verification.first,
                            verifiedSurveyWeek = verification.second,
                            lastSyncOutcome = verification.third,
                        )
                    }
                    hasPresentedContent = true
                    return@launch
                }

                val pricesResult = getMunicipalityPricesUseCase()
                val tankFillResult = getTankFillCostEstimatesUseCase(
                    vehicles = vehicles,
                    state = pricesResult.state,
                    municipality = pricesResult.municipality,
                    surveyWeek = pricesResult.surveyWeek,
                )
                val uiPrices = com.anpfuel.app.mapper.AveragePriceUiMapper.toUiModels(
                    prices = pricesResult.prices,
                    locale = locale,
                )
                val uiTankFillEstimates = TankFillCostUiMapper.toUiModels(
                    items = tankFillResult.items,
                    locale = locale,
                    state = tankFillResult.state,
                    municipality = tankFillResult.municipality,
                )
                val storedPins = stationPins(uiTankFillEstimates.mapNotNull { it.stationCnpj }) { stored(it) }

                if(ticket!=loadGeneration) return@launch
                homeVehiclePresenceStore.setHasVehicle(vehicles.isNotEmpty())
                val asked = newerWeek?.takeIf { it.reason == NewerSurveyWeek.Reason.UNREADABLE }
                    ?.let { ServerQuestion(it.week, pricesResult.state, pricesResult.municipality) }
                val verification = resolveVerification(
                    pricesResult.surveyWeek,
                    readinessResult.latestSurveyWeek,
                    newerWeek,
                )
                _uiState.update {
                    it.copy(
                        isLoading = false,
                        readiness = readinessResult.readiness,
                        hasCachedData = readinessResult.hasCachedData,
                        hasLocation = true,
                        municipality = pricesResult.municipality,
                        state = pricesResult.state,
                        surveyWeek = pricesResult.surveyWeek,
                        newerWeek = newerWeek,
                        serverPrices = answerTo(asked, locale),
                        prices = uiPrices,
                        savings = HomeSavingsUiMapper.toUiModel(pricesResult.prices, pricesResult.surveyWeek, locale),
                        tankFillCostEstimates = uiTankFillEstimates.routedTo(storedPins),
                        isEmptyMunicipality = pricesResult.isEmpty,
                        dataAvailability = pricesResult.dataAvailability,
                        operationalNote = pricesResult.operationalNote,
                        hasVehicle = vehicles.isNotEmpty(),
                        lastVerifiedAtMillis = verification.first,
                        verifiedSurveyWeek = verification.second,
                        lastSyncOutcome = verification.third,
                    )
                }
                hasPresentedContent = true
                val unplaced = uiTankFillEstimates.mapNotNull { it.stationCnpj } - storedPins.keys
                // A running sync reloads every few seconds; the server is asked at once and when it ends.
                val foundPins = if (syncing && syncChecks > 0) emptyMap() else stationPins(unplaced) { invoke(it) }
                if (ticket == loadGeneration && foundPins.isNotEmpty()) {
                    _uiState.update { it.copy(tankFillCostEstimates = it.tankFillCostEstimates.routedTo(foundPins)) }
                }
                // The averages of the server can wait for the sync: it may bring the ones of ANP.
                if (asked != null && !syncing && answerTo(asked, locale).isEmpty()) {
                    serverAnswer = asked to serverAverages?.of(asked.week, asked.state, asked.municipality).orEmpty()
                    if (ticket == loadGeneration) _uiState.update { it.copy(serverPrices = answerTo(asked, locale)) }
                }
                loadAfterRunningSync(syncing, locale)
            }.onFailure { error ->
                if(error is kotlinx.coroutines.CancellationException) throw error
                if(ticket!=loadGeneration) return@launch
                val appError = AppErrorResolver.fromThrowable(error)
                _uiState.update {
                    it.copy(
                        isLoading = false,
                        error = appError,
                        errorMessage = error.message ?: error.javaClass.simpleName,
                    )
                }
                hasPresentedContent = true
            }
        }
    }

    private data class ServerQuestion(val week: SurveyWeek, val state: BrazilianState, val municipality: String)

    /** The last answer of the server, so coming back to this screen does not ask again. */
    private var serverAnswer: Pair<ServerQuestion, List<AveragePrice>>? = null

    private fun answerTo(question: ServerQuestion?, locale: Locale): List<AveragePriceUiModel> =
        com.anpfuel.app.mapper.AveragePriceUiMapper.toUiModels(
            serverAnswer?.takeIf { it.first == question }?.second.orEmpty(), locale,
        )

    private var syncChecks = 0

    /**
     * The sync of the app start runs behind this screen. Its week, or the notice that it could not be used, shows as
     * soon as it ends. A sync that a closed app left open is not waited for.
     */
    private suspend fun loadAfterRunningSync(syncing: Boolean, locale: Locale) {
        if (!syncing || syncChecks == MAX_SYNC_CHECKS) {
            syncChecks = 0
            return
        }
        syncChecks++
        kotlinx.coroutines.delay(SYNC_CHECK_MILLIS)
        load(locale)
    }

    fun onPriceSortChanged(order: HomePriceSortOrder) {
        _uiState.update { it.copy(priceSort = order) }
    }

    fun dismissBenefits() {
        homeBenefitsVisibilityStore.setVisible(false)
        _uiState.update { it.copy(showBenefits = false) }
    }

    private fun isAlertOfferDue(): Boolean =
        driverEngagement?.let { DriverEngagementRule.offersAlert(it.get()) } == true

    /** The driver may come back from a station list that made the offer due. */
    fun refreshAlertOffer() {
        _uiState.update { it.copy(alertOfferDue = isAlertOfferDue()) }
    }

    fun closeAlertOffer() = onAlertAnswered(granted = false)

    fun onAlertAnswered(granted: Boolean) {
        driverEngagement?.closeAlertOffer()
        _uiState.update { it.copy(alertOfferDue = false, alertsEnabledNotice = granted) }
    }

    /** Checked at most once a day per screen; the server is asked only when the card would show. */
    private var premiumOfferCheckedOn: java.time.LocalDate? = null
    private var premiumOfferJob: kotlinx.coroutines.Job? = null

    /**
     * True while the Premium offer shows or today's check is running, so the
     * rating request waits. A check that finds Premium or two vehicles frees it.
     */
    fun premiumOfferPending(): Boolean =
        _uiState.value.premiumOffer != null || premiumOfferJob?.isActive == true

    fun refreshPremiumOffer() {
        val source = premiumOfferSource ?: return
        val today = java.time.LocalDate.now()
        if (premiumOfferCheckedOn == today || !source.mayBeDue(_uiState.value.hasVehicle)) return
        premiumOfferCheckedOn = today
        premiumOfferJob = viewModelScope.launch {
            val offer = source.load(_uiState.value.hasVehicle)
            _uiState.update { it.copy(premiumOffer = offer) }
        }
    }

    /** Closing the card or opening Premium from it hides it for the day. */
    fun closePremiumOffer() {
        premiumOfferSource?.close()
        _uiState.update { it.copy(premiumOffer = null) }
    }

    /** Asked at most once a day per screen, and only when the weekly turn is free. */
    private var updateCheckedOn: java.time.LocalDate? = null
    private var updateJob: kotlinx.coroutines.Job? = null

    /** True while the notice shows or its check runs, so the rating request waits. */
    fun updateNoticePending(): Boolean = _uiState.value.updateNotice != null || updateJob?.isActive == true

    fun refreshUpdateNotice() {
        val source = updateNoticeSource ?: return
        val today = java.time.LocalDate.now()
        if (updateCheckedOn == today || !source.mayBeDue()) return
        updateCheckedOn = today
        updateJob = viewModelScope.launch {
            val notice = source.load()
            _uiState.update { it.copy(updateNotice = notice) }
        }
    }

    fun closeUpdateNotice() {
        _uiState.update { it.copy(updateNotice = null) }
    }

    fun onAlertNoticeShown() {
        _uiState.update { it.copy(alertsEnabledNotice = false) }
    }

    /**
     * B-BR-REVIEW-01: true when the driver is back from a station list and a
     * rating request is due. Each visit is used once, also when [anotherQuestion]
     * takes its turn, so two questions never follow each other.
     */
    fun claimReviewMoment(anotherQuestion: Boolean): Boolean {
        val engagement = driverEngagement ?: return false
        if (!engagement.takeStationVisit() || anotherQuestion) return false
        return DriverEngagementRule.mayRequestReview(engagement.get(), java.time.LocalDate.now())
    }

    fun onReviewRequested() {
        driverEngagement?.recordReviewRequest()
    }

    fun refresh(locale: Locale) {
        if(_uiState.value.priceSource==HomePriceSource.COMMUNITY) {refreshCommunity();return}
        if (_uiState.value.isRefreshing) {
            return
        }

        viewModelScope.launch {
            _uiState.update {
                it.copy(isRefreshing = true, error = null, errorMessage = null, syncError = null, syncNotice = null)
            }
            val result = try {
                Result.success(withContext(ioDispatcher) { syncPriceTablesUseCase(SyncRequestSource.MANUAL) })
            } catch (cancelled: kotlinx.coroutines.CancellationException) {
                throw cancelled
            } catch (error: Throwable) {
                Result.failure(error)
            }
            var checkedAtMillis: Long? = null
            var syncError: AppError? = null
            var notice: HomeSyncNotice? = null
            result.onSuccess { sync ->
                when (sync.outcome) {
                    // The ANP listing was read: the newest imported week is verified,
                    // even when ANP itself has not published a fresher week yet.
                    SyncJobOutcome.NO_NEW_DATA -> {
                        checkedAtMillis = nowMillis()
                        // A newer week whose averages are missing has its own notice on the screen.
                        notice = HomeSyncNotice.VERIFIED_NO_NEW_WEEK.takeIf { _uiState.value.newerWeek == null }
                    }
                    SyncJobOutcome.SUCCESS, SyncJobOutcome.PARTIAL -> {
                        manualSyncVerificationStore.clear()
                        checkedAtMillis = nowMillis()
                        syncError = sync.error.takeUnless { sync.broughtAverages }
                        notice = HomeSyncNotice.UPDATED.takeIf { syncError == null }
                    }
                    SyncJobOutcome.FAILED -> syncError = sync.error ?: AppError.SyncNetworkError
                }
            }.onFailure { error ->
                syncError = AppErrorResolver.fromThrowable(error)
            }
            _uiState.update { it.copy(isRefreshing = false, syncError = syncError, syncNotice = notice) }
            load(locale, showLoadingIndicator = false, checkedAtMillis = checkedAtMillis)
        }
    }

    fun onSyncNoticeShown() {
        _uiState.update { it.copy(syncNotice = null) }
    }

    private var cityFollowJob: kotlinx.coroutines.Job? = null
    private var undoCity: PreferredLocation? = null

    /** B-BR-LOC-03: Explorar asks for location once per app process, only while it is not granted. */
    fun shouldAskLocationPermission(): Boolean {
        val handler = locationHandler ?: return false
        val gate = cityFollowGate ?: return false
        if (handler.hasLocationPermission()) return false
        return gate.claimPermissionPrompt()
    }

    /**
     * B-BR-LOC-03 — makes the city the device is in the preferred city, paced
     * by [DeviceCityFollowGate]. The fix stays in memory for one nearby read;
     * any failure keeps the current city without a message.
     */
    fun followDeviceCity(locale: Locale) {
        val handler = locationHandler ?: return
        val follow = followDeviceCity ?: return
        val gate = cityFollowGate ?: return
        if (!handler.hasLocationPermission() || cityFollowJob?.isActive == true) return
        if (!gate.tryBeginFollow(nowMillis())) return
        cityFollowJob = viewModelScope.launch {
            try {
                val fix = handler.getCurrentLocation() ?: return@launch
                val city = follow.surroundings(fix)?.city ?: return@launch
                // A manual choice made while locating wins.
                if (gate.isSuppressed) return@launch
                val switched = follow.follow(city) as? CityFollowOutcome.Switched ?: return@launch
                undoCity = switched.previous
                _uiState.update {
                    it.copy(
                        cityFollowNotice = HomeCityFollowNotice(
                            municipality = city.name,
                            state = city.state,
                            canUndo = switched.previous != null,
                        ),
                    )
                }
                load(locale, showLoadingIndicator = true)
            } catch (cancelled: kotlinx.coroutines.CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                // Offline, no fix or a city outside the catalog: keep the current city.
            }
        }
    }

    /** Puts the previous city back and stops following until the app process ends. */
    fun undoCityFollow(locale: Locale) {
        val previous = undoCity ?: return
        val follow = followDeviceCity ?: return
        undoCity = null
        cityFollowGate?.suppressForSession()
        viewModelScope.launch {
            if (follow.restore(previous)) load(locale, showLoadingIndicator = true)
        }
    }

    fun onCityFollowNoticeShown() {
        _uiState.update { it.copy(cityFollowNotice = null) }
    }

    /**
     * Verification is global per week (one sync covers every city).
     * Only present it when the displayed week is also the latest imported
     * week; a pinned old week must surface the week switch instead.
     */
    private fun resolveVerification(
        displayed: SurveyWeek?,
        latest: SurveyWeek?,
        newer: NewerSurveyWeek?,
    ): Triple<Long?, SurveyWeek?, SyncJobOutcome?> {
        if (newer != null) return Triple(null, null, null)
        val stored = manualSyncVerificationStore.get() ?: return Triple(null, null, null)
        if (displayed == null || latest == null) return Triple(null, null, null)
        if (stored.weekStartIso != displayed.startDate.toString() ||
            stored.weekEndIso != displayed.endDate.toString()
        ) {
            return Triple(null, null, null)
        }
        if (displayed != latest) return Triple(null, null, null)
        if (stored.weekStartIso != latest.startDate.toString() ||
            stored.weekEndIso != latest.endDate.toString()
        ) {
            manualSyncVerificationStore.clear()
            return Triple(null, null, null)
        }
        return Triple(stored.verifiedAtMillis, displayed, SyncJobOutcome.NO_NEW_DATA)
    }

    /** The prices of this screen; the stations of the same week may have come alone. */
    private val SyncPriceTablesResult.broughtAverages: Boolean
        get() = events.any { it is PriceTableImported && it.payload.tableType == PriceTableType.WEEKLY_SUMMARY }

    /** B-BR-MAP-ROUTE-04: stations without a known position stay out and keep their address. */
    private suspend fun stationPins(
        cnpjs: List<String>,
        find: suspend com.anpfuel.application.usecase.directory.FindStationPinUseCase.(String) -> com.anpfuel.domain.valueobject.GeoCoordinates?,
    ): Map<String, com.anpfuel.domain.valueobject.GeoCoordinates> {
        val pins = stationPin ?: return emptyMap()
        return cnpjs.distinct().mapNotNull { cnpj -> pins.find(cnpj)?.let { cnpj to it } }.toMap()
    }

    private fun List<TankFillCostEstimateUiModel>.routedTo(pins: Map<String, com.anpfuel.domain.valueobject.GeoCoordinates>) =
        map { estimate ->
            pins[estimate.stationCnpj]?.let {
                estimate.copy(stationNavigationQuery = com.anpfuel.app.ui.map.MapRouteTarget.pointQuery(it))
            } ?: estimate
        }

    private companion object {
        const val SYNC_CHECK_MILLIS = 2_000L
        const val MAX_SYNC_CHECKS = 60
    }
}
