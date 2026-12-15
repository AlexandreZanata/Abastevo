package com.anpfuel.application.usecase.vehicle

import com.anpfuel.domain.event.DomainEvent
import com.anpfuel.domain.event.PriceDropAlertConfigured
import com.anpfuel.domain.event.VehicleRegistered
import com.anpfuel.domain.event.VehicleUpdated
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.premium.AdmissionAuthority
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.AdmissionScope
import com.anpfuel.domain.premium.VehicleAdmissionRefused
import com.anpfuel.domain.premium.VehicleAdmissionRule
import com.anpfuel.domain.repository.DomainEventPublisher
import com.anpfuel.domain.repository.VehicleAdmissionRepository
import com.anpfuel.domain.repository.VehicleRepository

data class SaveVehicleResult(
    val vehicle: Vehicle,
    val events: List<DomainEvent>,
)

/**
 * MEX-08 admission-gated vehicle save. The first local vehicle is free;
 * extra creation needs a valid capability lease or fresh server proof,
 * decided by [VehicleAdmissionRule] and enforced atomically by the
 * repository (the recount lives inside the write transaction). Edits of
 * held IDs replay without consuming a slot; legacy over-ceiling rows
 * stay readable and editable. Hosted scope is never used here: a local
 * offline lease cannot authorize a server write.
 */
class SaveVehicleUseCase(
    private val vehicleRepository: VehicleRepository,
    private val eventPublisher: DomainEventPublisher,
    private val admissionRepository: VehicleAdmissionRepository,
    private val access: VehiclePremiumAccess,
) {

    suspend operator fun invoke(vehicle: Vehicle): SaveVehicleResult {
        val existing = vehicleRepository.findById(vehicle.id)
        val outcome = VehicleAdmissionRule.decide(
            AdmissionScope.LOCAL,
            AdmissionAuthority.NONE,
            admissionRepository.countVehicles(),
            if (existing == null) 1 else 0,
        )
        when (outcome) {
            AdmissionOutcome.ACCEPT -> admissionRepository.admit(vehicle, null)
            AdmissionOutcome.PREMIUM_REQUIRED -> access.withGuard { guard ->
                if (guard?.isCurrent() != true) throw VehicleAdmissionRefused(outcome)
                admissionRepository.admit(vehicle, guard)
            }
            else -> throw VehicleAdmissionRefused(outcome)
        }

        val events = buildList {
            if (existing == null) {
                add(
                    VehicleRegistered.create(
                        payload = VehicleRegistered.Payload(
                            vehicleId = vehicle.id,
                            displayName = vehicle.displayName,
                            fuelProduct = vehicle.fuelProduct,
                        ),
                    ),
                )
            } else {
                add(
                    VehicleUpdated.create(
                        payload = VehicleUpdated.Payload(
                            vehicleId = vehicle.id,
                            displayName = vehicle.displayName,
                            fuelProduct = vehicle.fuelProduct,
                        ),
                    ),
                )
            }

            if (shouldPublishPriceDropAlertConfigured(existing, vehicle)) {
                add(
                    PriceDropAlertConfigured.create(
                        payload = PriceDropAlertConfigured.Payload(
                            vehicleId = vehicle.id,
                            enabled = vehicle.priceDropAlertEnabled,
                            alertPriceSource = vehicle.priceSource,
                        ),
                    ),
                )
            }
        }

        events.forEach { event -> eventPublisher.publish(event) }

        return SaveVehicleResult(
            vehicle = vehicle,
            events = events,
        )
    }

    internal fun shouldPublishPriceDropAlertConfigured(
        existing: Vehicle?,
        updated: Vehicle,
    ): Boolean {
        if (existing == null) {
            return updated.priceDropAlertEnabled
        }
        return existing.priceDropAlertEnabled != updated.priceDropAlertEnabled ||
            existing.priceSource != updated.priceSource
    }
}
