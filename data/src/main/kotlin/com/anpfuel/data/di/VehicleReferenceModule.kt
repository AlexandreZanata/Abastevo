package com.anpfuel.data.di

import android.content.Context
import com.anpfuel.application.usecase.notification.CheckWeatherAlertsUseCase
import com.anpfuel.data.local.preferences.HomeEnergyChoicePreferenceStore
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.remote.roadcost.VehicleReferenceHttpClient
import com.anpfuel.data.remote.roadcost.VehicleReferenceJson
import com.anpfuel.data.remote.roadcost.WeatherAlertsHttpClient
import com.anpfuel.data.worker.WeatherAlertSwitchStore
import com.anpfuel.domain.energy.HomeEnergyChoiceStore
import com.anpfuel.domain.energy.HomeEnergyReference
import com.anpfuel.domain.motoroil.MotorOilReport
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.SystemNotificationPoster
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.vehicleeconomy.FuelEconomyCatalog
import com.anpfuel.domain.vehicleeconomy.ReferenceSource
import com.anpfuel.domain.weather.WeatherAlertGateway
import com.anpfuel.domain.weather.WeatherAlertSwitch
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import java.io.File
import javax.inject.Named
import javax.inject.Singleton

/** B-BR-ROAD-07/09/10/11 public references, read anonymously and free for everyone (B-BR-ROAD-12). */
@Module
@InstallIn(SingletonComponent::class)
object VehicleReferenceModule {

    @Provides
    @Singleton
    fun fuelEconomy(
        @ApplicationContext context: Context,
        @Named("apiOrigin") environment: ApiEnvironment,
    ): ReferenceSource<FuelEconomyCatalog> = VehicleReferenceHttpClient(
        http = OkHttpClientFactory.create(maxRetries = 0),
        url = environment.join("/v1/road-costs/vehicles"),
        cacheFile = context.cacheFile("vehicles"),
        budgetBytes = 4L * 1024 * 1024,
        parse = VehicleReferenceJson::vehicles,
        bundled = { context.assets.open(SHIPPED_VEHICLES).bufferedReader().use { it.readText() } },
        edition = { it.edition },
    )

    @Provides
    @Singleton
    fun homeEnergy(
        @ApplicationContext context: Context,
        @Named("apiOrigin") environment: ApiEnvironment,
    ): ReferenceSource<HomeEnergyReference> = VehicleReferenceHttpClient(
        http = OkHttpClientFactory.create(maxRetries = 0),
        url = environment.join("/v1/road-costs/energy"),
        cacheFile = context.cacheFile("energy"),
        budgetBytes = 512L * 1024,
        parse = VehicleReferenceJson::energy,
    )

    @Provides
    @Singleton
    fun motorOils(
        @ApplicationContext context: Context,
        @Named("apiOrigin") environment: ApiEnvironment,
    ): ReferenceSource<MotorOilReport> = VehicleReferenceHttpClient(
        http = OkHttpClientFactory.create(maxRetries = 0),
        url = environment.join("/v1/road-costs/motor-oils"),
        cacheFile = context.cacheFile("motor-oils"),
        budgetBytes = 2L * 1024 * 1024,
        parse = VehicleReferenceJson::motorOils,
    )

    @Provides
    @Singleton
    fun weatherAlerts(@Named("apiOrigin") environment: ApiEnvironment): WeatherAlertGateway =
        WeatherAlertsHttpClient(OkHttpClientFactory.create(maxRetries = 0), environment.origin)

    @Provides
    fun weatherAlertSwitch(store: WeatherAlertSwitchStore): WeatherAlertSwitch = store

    @Provides
    fun homeEnergyChoice(store: HomeEnergyChoicePreferenceStore): HomeEnergyChoiceStore = store

    @Provides
    fun checkWeatherAlerts(
        switch: WeatherAlertSwitch,
        preferences: UserPreferencesRepository,
        municipalities: MunicipalityCatalogRepository,
        gateway: WeatherAlertGateway,
        inbox: LocalNotificationInbox,
        poster: SystemNotificationPoster,
    ): CheckWeatherAlertsUseCase =
        CheckWeatherAlertsUseCase(switch, preferences, municipalities, gateway, inbox, poster)

    private fun Context.cacheFile(name: String) = File(filesDir, "road-costs/$name.cache")

    private const val SHIPPED_VEHICLES = "road-costs/vehicles.json"
}
