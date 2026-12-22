package com.anpfuel.data.di

import android.content.Context
import com.anpfuel.application.port.EstimatedEfficiencyStore
import com.anpfuel.application.port.RoadCostPreferences
import com.anpfuel.application.usecase.roadcost.EstimateRouteFuelUseCase
import com.anpfuel.application.usecase.roadcost.FindRouteTollsUseCase
import com.anpfuel.application.usecase.vehicle.GetTankFillCostEstimatesUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.data.local.preferences.RoadCostPreferenceStore
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.roadcost.HttpRoadCostRepository
import com.anpfuel.data.roadcost.RoadCostHttpClient
import com.anpfuel.data.roadcost.RoadCostStore
import com.anpfuel.data.roadcost.ShippedRoadCosts
import com.anpfuel.domain.roadcost.RoadCostRepository
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import java.io.File
import java.io.IOException
import javax.inject.Named
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object RoadCostModule {

    @Provides
    @Singleton
    fun repository(
        @ApplicationContext context: Context,
        @Named("apiOrigin") origin: ApiEnvironment,
    ): RoadCostRepository = HttpRoadCostRepository(
        client = RoadCostHttpClient(OkHttpClientFactory.create(maxRetries = 0), origin.origin),
        // The cities of a trip are the person's own business, so the copies stay out of backups.
        store = RoadCostStore(File(context.noBackupFilesDir, "road-costs")),
        seed = { name ->
            try {
                ShippedRoadCosts.read(context, name)
            } catch (_: IOException) {
                null
            }
        },
    )

    @Provides
    fun preferences(store: RoadCostPreferenceStore): RoadCostPreferences = store

    @Provides
    @Singleton
    fun findRouteTolls(repository: RoadCostRepository) = FindRouteTollsUseCase(repository)

    @Provides
    @Singleton
    fun estimateRouteFuel(
        listVehicles: ListVehiclesUseCase,
        efficiency: EstimatedEfficiencyStore,
        fillCosts: GetTankFillCostEstimatesUseCase,
    ) = EstimateRouteFuelUseCase(listVehicles, efficiency, fillCosts)
}
