package com.anpfuel.app.ui.map

import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.community.CommunityPriceDisplay
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.domain.valueobject.FuelProduct
import java.util.Locale

// Labels shared by the station panel and the map lists.

@Composable
internal fun localizedMapProductLabel(rawProduct: String): String {
    val norm = rawProduct.trim().uppercase(Locale.ROOT)
    val fuelProduct = when (norm) {
        "ETHANOL" -> FuelProduct.ETHANOL
        "GASOLINE_REGULAR" -> FuelProduct.GASOLINE_REGULAR
        "GASOLINE_ADDITIVED", "GASOLINE_PREMIUM" -> FuelProduct.GASOLINE_PREMIUM
        "GASOLINE_PREMIUM_GRADE" -> FuelProduct.GASOLINE_PREMIUM_GRADE
        "DIESEL_S500" -> FuelProduct.DIESEL_S500
        "DIESEL_S10" -> FuelProduct.DIESEL_S10
        "CNG" -> FuelProduct.CNG
        "LPG_P13" -> FuelProduct.LPG_P13
        else -> null
    }
    if (fuelProduct != null) {
        return stringResource(FuelProductI18n.toStringRes(fuelProduct))
    }
    return when (norm) {
        "CCS2" -> "CCS2"
        "TYPE2" -> "Type 2"
        "CHADEMO" -> "CHAdeMO"
        "NACS" -> "NACS"
        "UNKNOWN" -> stringResource(R.string.charging_explore_unknown)
        else -> rawProduct
    }
}

@Composable
internal fun localizedMapConditionLabel(conditionKind: String, qualifier: String?): String {
    val norm = conditionKind.trim().uppercase(Locale.ROOT)
    val label = when (norm) {
        "STANDARD" -> R.string.charging_community_condition_standard
        "OFF_PEAK" -> R.string.charging_community_condition_off_peak
        "PEAK" -> R.string.charging_community_condition_peak
        "MEMBER" -> R.string.charging_community_condition_member
        "UNKNOWN" -> R.string.charging_community_condition_unknown
        "CASH" -> R.string.map_sheet_condition_cash
        "LOYALTY" -> R.string.map_sheet_condition_loyalty
        "APP" -> R.string.map_sheet_condition_app
        "OTHER" -> R.string.map_sheet_condition_other
        else -> return CommunityPriceDisplay.formatCondition(norm, qualifier)
    }
    return listOfNotNull(stringResource(label), qualifier?.takeIf { it.isNotBlank() }).joinToString(" · ")
}

@Composable
internal fun StationActionLabel(icon: ImageVector, label: String) {
    Icon(icon, contentDescription = null, modifier = Modifier.size(18.dp))
    Spacer(Modifier.width(8.dp))
    Text(label)
}
