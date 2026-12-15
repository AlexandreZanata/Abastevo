package com.anpfuel.application.usecase.vehicle

import com.anpfuel.domain.premium.AdmissionAuthority
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.AdmissionScope
import com.anpfuel.domain.premium.VehicleAdmissionRule
import com.anpfuel.domain.repository.VehicleAdmissionRepository

data class VehicleAdmissionStatus(
    val registered: Int,
    val outcomeForNew: AdmissionOutcome,
)

/** Advisory preview. Saving revalidates both the permission and the slot count. */
class GetVehicleAdmissionStatusUseCase(
    private val admissionRepository: VehicleAdmissionRepository,
    private val access: VehiclePremiumAccess,
) {
    suspend operator fun invoke(): VehicleAdmissionStatus {
        val count = admissionRepository.countVehicles()
        val outcome = VehicleAdmissionRule.decide(AdmissionScope.LOCAL, AdmissionAuthority.NONE, count, 1)
        if (outcome != AdmissionOutcome.PREMIUM_REQUIRED) return VehicleAdmissionStatus(count, outcome)
        return access.withGuard { guard ->
            VehicleAdmissionStatus(count, if (guard?.isCurrent() == true) AdmissionOutcome.ACCEPT else outcome)
        }
    }
}
