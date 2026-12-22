package com.anpfuel.data.local.entity

import androidx.room.ColumnInfo
import androidx.room.Entity
import androidx.room.PrimaryKey

@Entity(tableName = "vehicle")
data class VehicleEntity(
    @PrimaryKey val id: String,
    @ColumnInfo(name = "display_name") val displayName: String,
    @ColumnInfo(name = "tank_capacity_liters") val tankCapacityLiters: Double?,
    @ColumnInfo(name = "fuel_product") val fuelProduct: String?,
    @ColumnInfo(name = "price_source_mode") val priceSourceMode: String,
    @ColumnInfo(name = "specific_station_cnpj") val specificStationCnpj: String?,
    @ColumnInfo(name = "price_drop_alert_enabled") val priceDropAlertEnabled: Boolean,
    @ColumnInfo(name = "sort_order") val sortOrder: Int,
    @ColumnInfo(name = "photo_path") val photoPath: String? = null,
    @ColumnInfo(name = "propulsion") val propulsion: String = "ICE",
    @ColumnInfo(name = "battery_wh") val batteryWh: Long? = null,
    @ColumnInfo(name = "charge_connector") val chargeConnector: String? = null,
    // B-BR-ROAD-07 consumption, device only: tenths of km/l and of kWh per 100 km.
    @ColumnInfo(name = "ethanol_city_tenths") val ethanolCityTenths: Int? = null,
    @ColumnInfo(name = "ethanol_highway_tenths") val ethanolHighwayTenths: Int? = null,
    @ColumnInfo(name = "gasoline_city_tenths") val gasolineCityTenths: Int? = null,
    @ColumnInfo(name = "gasoline_highway_tenths") val gasolineHighwayTenths: Int? = null,
    @ColumnInfo(name = "diesel_city_tenths") val dieselCityTenths: Int? = null,
    @ColumnInfo(name = "diesel_highway_tenths") val dieselHighwayTenths: Int? = null,
    @ColumnInfo(name = "kwh_100km_tenths") val kwhPer100KmTenths: Int? = null,
    @ColumnInfo(name = "official_model_id") val officialModelId: String? = null,
    @ColumnInfo(name = "official_model_label") val officialModelLabel: String? = null,
    @ColumnInfo(name = "official_model_edition") val officialModelEdition: String? = null,
)
