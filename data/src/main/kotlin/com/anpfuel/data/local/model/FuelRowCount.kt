package com.anpfuel.data.local.model

/** How many rows of a stored week have a fuel. */
data class FuelRowCount(
    val fuelProduct: String,
    val rowCount: Int,
)
