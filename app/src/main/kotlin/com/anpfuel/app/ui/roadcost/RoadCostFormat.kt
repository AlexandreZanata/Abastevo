package com.anpfuel.app.ui.roadcost

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.domain.roadcost.Toll
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.domain.roadcost.TollPriceStatus
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.roadcost.TripEnergy
import com.anpfuel.domain.valueobject.PriceAmount
import java.math.BigDecimal
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

internal fun formatCentavos(centavos: Long, locale: Locale): String =
    PriceFormatter.formatAmount(PriceAmount.of(BigDecimal.valueOf(centavos, 2)), locale).orEmpty()

internal fun formatDay(day: LocalDate, locale: Locale): String =
    day.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale))

@Composable
internal fun tollName(toll: Toll): String = toll.name.ifBlank { stringResource(R.string.road_toll_unnamed) }

@Composable
internal fun tollClassLabel(value: TollVehicleClass): String = when (value) {
    TollVehicleClass.MOTORCYCLE -> stringResource(R.string.road_class_motorcycle)
    TollVehicleClass.CAR -> stringResource(R.string.road_class_car)
    TollVehicleClass.CAR_TRAILER_3_AXLES, TollVehicleClass.CAR_TRAILER_4_AXLES ->
        stringResource(R.string.road_class_trailer, value.axles)
    else -> stringResource(R.string.road_class_commercial, value.axles)
}

@StringRes
internal fun tollKindRes(kind: TollKind): Int =
    if (kind == TollKind.FREE_FLOW) R.string.road_kind_free_flow else R.string.road_kind_plaza

@StringRes
internal fun tollStatusRes(status: TollPriceStatus): Int = when (status) {
    TollPriceStatus.OFFICIAL -> R.string.road_status_official
    TollPriceStatus.COMMUNITY -> R.string.road_status_community
    TollPriceStatus.UNCONFIRMED -> R.string.road_status_unconfirmed
    TollPriceStatus.UNKNOWN -> R.string.road_status_unknown
}

/** Source and date of a price, or null when there is no price to explain. */
@Composable
internal fun tollSourceLine(toll: Toll): String? {
    val source = when (toll.priceSource) {
        null -> return null
        "OSM" -> "OpenStreetMap"
        else -> toll.priceSource.orEmpty()
    }
    val day = toll.priceDate ?: return stringResource(R.string.road_source_no_date, source)
    return stringResource(R.string.road_source_date, source, formatDay(day, LocalConfiguration.current.locales[0]))
}

@StringRes
internal fun tripEnergyRes(energy: TripEnergy): Int = when (energy) {
    TripEnergy.GASOLINE -> R.string.road_energy_gasoline
    TripEnergy.ETHANOL -> R.string.road_energy_ethanol
    TripEnergy.DIESEL -> R.string.road_energy_diesel
    TripEnergy.CNG -> R.string.road_energy_cng
    TripEnergy.ELECTRIC -> R.string.road_energy_electric
}

/** Unit symbols are the same in every language of the app. */
internal val TripEnergy.unit: String
    get() = when (this) {
        TripEnergy.CNG -> "m³"
        TripEnergy.ELECTRIC -> "kWh"
        else -> "L"
    }

internal fun Context.openOfficialPage(url: String) = open(Intent(Intent.ACTION_VIEW, Uri.parse(url)))

/** Opens the dialer with the number; the person places the call. */
internal fun Context.dial(phone: String) = open(Intent(Intent.ACTION_DIAL, Uri.fromParts("tel", phone, null)))

private fun Context.open(intent: Intent) {
    try {
        startActivity(intent)
    } catch (_: android.content.ActivityNotFoundException) {
        Toast.makeText(this, R.string.road_open_failed, Toast.LENGTH_SHORT).show()
    }
}

/** A plain decimal ("12.5") in the way the person writes it. */
internal fun localNumber(plain: String, locale: Locale): String =
    plain.replace('.', java.text.DecimalFormatSymbols.getInstance(locale).decimalSeparator)
