package com.anpfuel.app.ui.map

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.mapsaved.GetSavedTripUseCase
import com.anpfuel.domain.map.saved.SavedTrip
import com.anpfuel.domain.map.saved.SavedTripKind
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** Loads one owner-scoped saved route plan for reopening on the map. A recorded or imported track never opens as a plan (B-BR-MAP25-06). */
@HiltViewModel
class MapPlanViewModel @Inject constructor(
    private val getTrip: GetSavedTripUseCase,
) : ViewModel() {
    private val _trip = MutableStateFlow<SavedTrip?>(null)
    val trip = _trip.asStateFlow()

    fun load(id: String) {
        if (id.isBlank()) return
        viewModelScope.launch { _trip.value = getTrip(id)?.takeIf { it.kind == SavedTripKind.ROUTE_PLAN } }
    }
}
