package com.anpfuel.app.ui.map

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.community.CommunityPriceDisplay
import com.anpfuel.domain.charging.ChargingConnector
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.maps.engine.MapOverlayMarker
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.LocalDate
import java.util.Locale
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class SheetPrice(
    val product: String,
    val unit: String,
    val amount: String,
    val source: MapPriceSource,
    val observedOn: LocalDate?,
    val stale: Boolean = false,
    val conditionKind: String = "STANDARD",
    val conditionQualifier: String? = null,
    val surveyWeek: SurveyWeek? = null,
    val brand: String? = null,
) {
    init {
        require(conditionKind.isNotBlank()) { "conditionKind must not be blank" }
    }

    val isConditional: Boolean
        get() = conditionKind.trim().uppercase(Locale.ROOT) != "STANDARD"

    val conditionSummary: String
        get() = CommunityPriceDisplay.formatCondition(conditionKind, conditionQualifier)
}

data class SheetPriceRequest(
    val stationUuid: String,
    val source: MapPriceSource,
    val marker: MapOverlayMarker,
    val fuelProduct: FuelProduct? = null,
    val surveyPeriod: String? = null,
    val chargingConnector: ChargingConnector? = null,
)

data class MapSheetUi(
    val marker: MapOverlayMarker? = null,
    val source: MapPriceSource = MapPriceSource.ANP,
    val product: FuelProduct = FuelProduct.GASOLINE_REGULAR,
    val surveyPeriod: String? = null,
    val chargingConnector: ChargingConnector? = null,
    val price: SheetPrice? = null,
    val priceAbsent: Boolean = false,
    val absentReason: String? = null,
    val loading: Boolean = false,
    val generation: Long = 0,
    val details: List<SheetPrice> = emptyList(),
    val detailsLoading: Boolean = false,
    val detailsFailed: Boolean = false,
)

/**
 * MAP-19 bottom sheet: exact source/date/product/unit/condition prices with
 * explicit absence. ANP shows station-specific observations; Community shows
 * the validated projection with its condition; charging in ANP explains the
 * missing electric tariff. Rapid source/station/period switches and clear()
 * invalidate generation and cancel in-flight jobs before any branch or debounce.
 * No silent fallback, no float money, no N+1 (single lookup per selection).
 */
@HiltViewModel
class MapSheetViewModel @Inject constructor(
    private val prices: SheetPriceSource,
) : ViewModel() {
    private val _ui = MutableStateFlow(MapSheetUi())
    val ui: StateFlow<MapSheetUi> = _ui.asStateFlow()
    private var job: Job? = null
    private var detailsJob: Job? = null
    private var generation = 0L

    fun select(
        marker: MapOverlayMarker,
        source: MapPriceSource,
        product: FuelProduct? = null,
        surveyPeriod: String? = null,
        chargingConnector: ChargingConnector? = null,
    ) {
        // B-BR-MAP-SHEET-RACE-01: invalidate generation and cancel in-flight
        // lookup immediately before any early-return branch or debounce.
        val gen = ++generation
        detailsJob?.cancel()
        detailsJob = null
        job?.cancel()
        job = null
        val resolvedProduct = product ?: _ui.value.product
        val resolvedPeriod = surveyPeriod
        val resolvedConnector = chargingConnector
        // Charging in ANP mode never invents a tariff.
        if (source == MapPriceSource.ANP && !marker.fuel && marker.charging) {
            _ui.update {
                MapSheetUi(
                    marker = marker,
                    source = source,
                    product = resolvedProduct,
                    surveyPeriod = resolvedPeriod,
                    chargingConnector = resolvedConnector,
                    price = null,
                    priceAbsent = true,
                    absentReason = "anp-no-tariff",
                    loading = false,
                    generation = gen,
                )
            }
            return
        }
        _ui.update {
            MapSheetUi(
                marker = marker,
                source = source,
                product = resolvedProduct,
                surveyPeriod = resolvedPeriod,
                chargingConnector = resolvedConnector,
                loading = true,
                price = null,
                priceAbsent = false,
                absentReason = null,
                generation = gen,
            )
        }
        job = viewModelScope.launch {
            delay(100)
            if (gen != generation) return@launch
            try {
                val result = prices.lookup(
                    SheetPriceRequest(
                        stationUuid = marker.uuid,
                        source = source,
                        marker = marker,
                        fuelProduct = product,
                        surveyPeriod = surveyPeriod,
                        chargingConnector = chargingConnector,
                    ),
                )
                if (gen != generation) return@launch
                if (result == null) {
                    _ui.update { it.copy(loading = false, priceAbsent = true, absentReason = "no-price") }
                } else {
                    _ui.update { it.copy(loading = false, price = result, priceAbsent = false, absentReason = null) }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                if (gen != generation) return@launch
                _ui.update { it.copy(loading = false, priceAbsent = true, absentReason = "load-failed") }
            }
        }
    }

    /** One bounded request on explicit expansion. Never leak a result across selections. */
    fun loadDetails() {
        val snapshot = _ui.value
        val marker = snapshot.marker ?: return
        if (!marker.fuel || detailsJob != null) return
        _ui.update { it.copy(detailsLoading = true, detailsFailed = false) }
        detailsJob = viewModelScope.launch {
            try {
                val request = SheetPriceRequest(marker.uuid, snapshot.source, marker, snapshot.product, snapshot.surveyPeriod)
                val rows = prices.otherPrices(request).filter { it.source == snapshot.source }
                if (generation == snapshot.generation) {
                    _ui.update { it.copy(details = rows, detailsLoading = false) }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                if (generation == snapshot.generation) {
                    _ui.update { it.copy(detailsFailed = true, detailsLoading = false) }
                    detailsJob = null
                }
            }
        }
    }

    fun clear() {
        val gen = ++generation
        detailsJob?.cancel()
        detailsJob = null
        job?.cancel()
        job = null
        _ui.update { MapSheetUi(generation = gen) }
    }
}

/** Single lookup per selection; null means explicit absence (never fallback). */
fun interface SheetPriceSource {
    suspend fun lookup(stationUuid: String, source: MapPriceSource, marker: MapOverlayMarker): SheetPrice?

    suspend fun otherPrices(request: SheetPriceRequest): List<SheetPrice> = emptyList()

    suspend fun lookup(request: SheetPriceRequest): SheetPrice? =
        lookup(request.stationUuid, request.source, request.marker)
}
