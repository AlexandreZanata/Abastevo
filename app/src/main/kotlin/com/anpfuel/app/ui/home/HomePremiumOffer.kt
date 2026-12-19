package com.anpfuel.app.ui.home

import com.anpfuel.app.ui.premium.PremiumTeaser
import com.anpfuel.application.port.StoreQueryResult
import com.anpfuel.application.usecase.premium.LoadPublicStorePlansUseCase
import com.anpfuel.application.usecase.vehicle.GetVehicleAdmissionStatusUseCase
import com.anpfuel.application.usecase.vehicle.VehicleAdmissionStatus
import com.anpfuel.data.local.preferences.DriverEngagementStore
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.StorePlan
import com.anpfuel.domain.rule.DriverEngagement
import com.anpfuel.domain.rule.DriverEngagementRule
import java.time.LocalDate
import javax.inject.Inject
import kotlinx.coroutines.CancellationException

/**
 * B-BR-STORE-15 Explorar card: a driver with one vehicle who would need
 * Premium for a second, on a due day, with a Play plan to quote.
 */
class HomePremiumOffer internal constructor(
    private val engagement: () -> DriverEngagement,
    private val recordShown: (LocalDate) -> Unit,
    private val recordClosed: (LocalDate) -> Unit,
    private val vehicleStatus: suspend () -> VehicleAdmissionStatus,
    private val plans: suspend () -> StoreQueryResult<List<StorePlan>>,
    private val today: () -> LocalDate = LocalDate::now,
) {
    @Inject constructor(
        store: DriverEngagementStore,
        admission: GetVehicleAdmissionStatusUseCase,
        publicPlans: LoadPublicStorePlansUseCase,
    ) : this(store::get, store::recordPremiumOfferShown, store::closePremiumOffer, { admission() }, { publicPlans() })

    /** Local check only, so Explorar can keep the rating request away without waiting. */
    fun mayBeDue(hasVehicle: Boolean): Boolean = hasVehicle && DriverEngagementRule.mayOfferPremium(engagement(), today())

    /** The card to show now, recording the day; null when it must not show. */
    suspend fun load(hasVehicle: Boolean): PremiumTeaser? {
        val day = today()
        if (!hasVehicle || !DriverEngagementRule.mayOfferPremium(engagement(), day)) return null
        return try {
            val status = vehicleStatus()
            if (status.registered != 1 || status.outcomeForNew != AdmissionOutcome.PREMIUM_REQUIRED) return null
            val teaser = (plans() as? StoreQueryResult.Ok)?.value?.let(PremiumTeaser::from) ?: return null
            recordShown(day)
            teaser
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        }
    }

    /** Closing the card or opening Premium from it. */
    fun close() = recordClosed(today())
}
