package com.anpfuel.domain.rule

import com.anpfuel.domain.model.BackendPriceGroup
import com.anpfuel.domain.premium.permits
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import java.time.Instant

/** B-BR-NOTIF-08. Only a currently supported unconditional report can trigger a notification. */
data class FavoriteTarget(val product: String, val milliBrl: Long) {
    init {
        require(product in BackendPriceGroup.WIRE_PRODUCTS && product != "CNG" && product != "LPG_P13")
        require(milliBrl in 1..1_000_000)
    }

    fun match(station: String, groups: List<BackendPriceGroup>, now: Instant): String? {
        val report = groups.singleOrNull {
            it.stationId == station && it.fuelProductWire == product && it.unit == "L" && it.conditionKind == "STANDARD"
        }?.community ?: return null
        if (report.availability != "AVAILABLE" || report.freshness != "FRESH") return null
        if ((report.amountMilliBrl ?: return null) > milliBrl) return null
        if (report.lastReceivedAt?.isAfter(now) != false || report.expiresAt?.isAfter(now) != true) return null
        return report.representativeObservationId
    }

    companion object {
        fun parse(text: String): Long? =
            text.takeIf { it.matches(Regex("[0-9]{1,4}([.,][0-9]{1,3})?")) }
                ?.replace(',', '.')?.toBigDecimal()?.movePointRight(3)?.longValueExact()
                ?.takeIf { it in 1..1_000_000 }

        fun permitted(snapshot: PremiumStatusSnapshot, owner: String, now: Instant): Boolean =
            snapshot.permits(owner, now, "alerts.advanced")
    }
}
