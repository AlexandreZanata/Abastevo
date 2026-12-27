package com.anpfuel.app.ui.model

import com.anpfuel.domain.rule.PumpPrice
import com.anpfuel.domain.valueobject.FuelProduct

data class StationPriceUiModel(
    val cnpjDigits: String,
    val displayName: String,
    val brand: String?,
    val address: String,
    val priceFormatted: String,
    val collectedAtLabel: String?,
    val navigationQuery: String,
    val legalName: String? = null,
    val product: FuelProduct? = null,
    val pump: PumpPrice? = null,
)
