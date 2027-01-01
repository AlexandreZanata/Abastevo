package com.anpfuel.app.di

import com.anpfuel.application.usecase.auth.OwnerErasure
import com.anpfuel.application.usecase.charging.ChargingDiscovery
import com.anpfuel.application.usecase.driver.DriverWork
import com.anpfuel.application.usecase.map.MapGenerationLease
import com.anpfuel.application.usecase.map.MobileDataUsage
import com.anpfuel.application.usecase.map.OfflineMaps
import com.anpfuel.application.usecase.map.ResolveRouteEntrance
import com.anpfuel.data.map.MapPackageRepository
import com.anpfuel.data.map.RouteEntranceRepository
import com.anpfuel.data.repository.ChargingDiscoveryRepository
import com.anpfuel.data.repository.LocalDriverWork
import com.anpfuel.data.repository.NetworkConnectivityRepositoryImpl
import com.anpfuel.data.repository.OwnerLocalErasure
import com.anpfuel.domain.routing.NativeRoutePlanner
import com.anpfuel.maps.engine.MapEngine
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

@Module
@InstallIn(SingletonComponent::class)
internal interface UiUseCaseModule {
    @Binds fun bindRoutePlanner(engine: MapEngine): NativeRoutePlanner
    @Binds fun bindOwnerErasure(implementation: OwnerLocalErasure): OwnerErasure
    @Binds fun bindMobileDataUsage(implementation: NetworkConnectivityRepositoryImpl): MobileDataUsage
    @Binds fun bindOfflineMaps(implementation: MapPackageRepository): OfflineMaps
    @Binds fun bindResolveRouteEntrance(implementation: RouteEntranceRepository): ResolveRouteEntrance
    @Binds fun bindChargingDiscovery(implementation: ChargingDiscoveryRepository): ChargingDiscovery
    @Binds fun bindDriverWork(implementation: LocalDriverWork): DriverWork
    @Binds fun bindMapGenerationLease(implementation: MapPackageRepository): MapGenerationLease
}
