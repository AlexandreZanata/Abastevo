package com.anpfuel.data.di

import androidx.room.withTransaction

import com.anpfuel.application.port.AnonymousContributionFlagProvider
import com.anpfuel.application.port.AnonymousDeviceKeyPort
import com.anpfuel.application.port.CaptureOcrFlagProvider
import com.anpfuel.application.port.CommunityHelpfulnessFlagProvider
import com.anpfuel.application.port.CommunityReadsFlagProvider
import com.anpfuel.application.port.StationDirectoryScopeProvider
import com.anpfuel.application.port.CommunityVoteFlagProvider
import com.anpfuel.application.port.TrainingConsentLocalStore
import com.anpfuel.application.port.ContributionOutboxFlagProvider
import com.anpfuel.application.port.ContributionScopeProvider
import com.anpfuel.application.port.FeedbackFlagProvider
import com.anpfuel.application.port.OcrPort
import com.anpfuel.application.usecase.alert.ConfigurePriceDropAlertUseCase
import com.anpfuel.application.usecase.alert.EvaluatePriceDropAlertsUseCase
import com.anpfuel.application.usecase.capture.ConfirmPriceCaptureUseCase
import com.anpfuel.application.usecase.community.GetCommunityPriceGroupsUseCase
import com.anpfuel.application.usecase.community.SubmitCommunityVoteUseCase
import com.anpfuel.application.usecase.community.SubmitHelpfulnessVoteUseCase
import com.anpfuel.application.usecase.privacy.TrainingConsentUseCase
import com.anpfuel.application.usecase.directory.GetServerStationDetailUseCase
import com.anpfuel.application.usecase.directory.GetNearbyServerStationsUseCase
import com.anpfuel.application.usecase.directory.GetServerStationsUseCase
import com.anpfuel.application.usecase.intake.CancelOwnedSuggestionUseCase
import com.anpfuel.application.usecase.intake.GetOwnedSuggestionsUseCase
import com.anpfuel.application.usecase.intake.GetSuggestionStatusUseCase
import com.anpfuel.application.usecase.intake.SubmitStationSuggestionUseCase
import com.anpfuel.application.usecase.contribution.CancelOwnedContributionUseCase
import com.anpfuel.application.usecase.contribution.CheckContributionValidationUseCase
import com.anpfuel.application.usecase.contribution.EnqueueContributionUseCase
import com.anpfuel.application.usecase.contribution.GetOwnedContributionsUseCase
import com.anpfuel.application.usecase.feedback.GetFeedbackPageUseCase
import com.anpfuel.application.usecase.feedback.SubmitFeedbackUseCase
import com.anpfuel.application.usecase.identity.AnonymousDeviceFlow
import com.anpfuel.domain.repository.BackendPriceCacheRepository
import com.anpfuel.domain.repository.BackendPriceHttpGateway
import com.anpfuel.domain.repository.ServerStationCache
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.repository.StationIntakeGateway
import com.anpfuel.domain.repository.CommunityHelpfulnessGateway
import com.anpfuel.domain.repository.TrainingConsentGateway
import com.anpfuel.domain.repository.CommunityVoteGateway
import com.anpfuel.domain.repository.ContributionOutboxRepository
import com.anpfuel.domain.repository.ContributionSubmissionGateway
import com.anpfuel.domain.repository.FeedbackCacheRepository
import com.anpfuel.domain.repository.FeedbackGateway
import com.anpfuel.domain.repository.FeedbackOutboxPort
import com.anpfuel.application.usecase.location.SearchMunicipalityUseCase
import com.anpfuel.application.usecase.location.ResolveDeviceLocationUseCase
import com.anpfuel.application.usecase.location.SelectLocationUseCase
import com.anpfuel.application.usecase.navigation.ResolveAppStartDestinationUseCase
import com.anpfuel.application.usecase.network.ObserveNetworkConnectivityUseCase
import com.anpfuel.application.usecase.onboarding.CompleteLocationPromptUseCase
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingUseCase
import com.anpfuel.application.usecase.onboarding.FirstSurveyDownload
import com.anpfuel.application.usecase.onboarding.OnboardingSelectWeekAndSyncUseCase
import com.anpfuel.application.usecase.readiness.GetDataReadinessUseCase
import com.anpfuel.application.usecase.price.GetMunicipalityPricesUseCase
import com.anpfuel.application.usecase.price.GetPriceHistoryUseCase
import com.anpfuel.application.usecase.price.GetShownSurveyWeekUseCase
import com.anpfuel.application.usecase.price.GetStationPricesUseCase
import com.anpfuel.application.usecase.settings.ApplyStationDetailRetentionUseCase
import com.anpfuel.application.usecase.settings.ClearCacheUseCase
import com.anpfuel.application.usecase.settings.GetSettingsUseCase
import com.anpfuel.application.usecase.settings.GetStorageUsageUseCase
import com.anpfuel.application.usecase.settings.UpdatePreferencesUseCase
import com.anpfuel.application.usecase.station.BuildStationNavigationQueryUseCase
import com.anpfuel.application.usecase.station.FindNearestBestPriceStationUseCase
import com.anpfuel.application.usecase.sync.AutoDownloadLatestWeekUseCase
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogUseCase
import com.anpfuel.application.usecase.sync.DownloadStationDetailUseCase
import com.anpfuel.application.usecase.sync.DownloadSurveyWeekUseCase
import com.anpfuel.application.usecase.sync.GetDownloadedSurveyWeeksUseCase
import com.anpfuel.application.usecase.sync.SelectSurveyWeekUseCase
import com.anpfuel.application.usecase.sync.SelectWeekAndSyncUseCase
import com.anpfuel.application.sync.SyncExecutionLock
import com.anpfuel.application.usecase.sync.SyncPriceTablesUseCase
import com.anpfuel.application.usecase.vehicle.DeleteVehicleUseCase
import com.anpfuel.application.usecase.vehicle.GetVehicleAdmissionStatusUseCase
import com.anpfuel.application.usecase.vehicle.GetVehicleUseCase
import com.anpfuel.application.usecase.vehicle.GetTankFillCostEstimatesUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.application.usecase.vehicle.SaveVehicleUseCase
import com.anpfuel.application.usecase.vehicle.VehiclePremiumAccess
import com.anpfuel.data.worker.SyncWorkScheduler
import com.anpfuel.data.worker.WeeklyImportEventPublisher
import com.anpfuel.data.worker.tryEnqueuePriceDropEvaluation
import com.anpfuel.domain.repository.AddressGeocodeRepository
import com.anpfuel.domain.repository.PriceDropAlertHistoryRepository
import com.anpfuel.domain.repository.PriceDropNotificationRepository
import com.anpfuel.domain.repository.ReverseGeocodeRepository
import com.anpfuel.domain.repository.VehicleRepository
import com.anpfuel.domain.repository.AveragePriceRepository
import com.anpfuel.domain.repository.CacheRepository
import com.anpfuel.domain.repository.DomainEventPublisher
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.MunicipalitySearchRepository
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.PriceTableSyncGateway
import com.anpfuel.domain.repository.StationPriceRepository
import com.anpfuel.domain.repository.StorageStatsRepository
import com.anpfuel.domain.repository.SyncJobRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob

@Module
@InstallIn(SingletonComponent::class)
object UseCaseModule {
    @Provides
    fun provideResolveStationByCnpjUseCase(
        flags: CommunityReadsFlagProvider, gateway: ServerStationGateway, cache: ServerStationCache,
    ) = com.anpfuel.application.usecase.directory.ResolveStationByCnpjUseCase(flags, gateway, cache)

    @Provides
    fun provideFindStationPinUseCase(
        flags: CommunityReadsFlagProvider, cache: ServerStationCache,
        resolve: com.anpfuel.application.usecase.directory.ResolveStationByCnpjUseCase,
    ) = com.anpfuel.application.usecase.directory.FindStationPinUseCase(flags, cache, resolve)

    @Provides
    @Singleton
    fun provideClearPublicCatalogUseCase(
        cache: ServerStationCache,
        userPreferencesRepository: UserPreferencesRepository,
        directory: GetServerStationsUseCase,
    ) = com.anpfuel.application.usecase.directory.ClearPublicCatalogUseCase(cache, userPreferencesRepository, directory)


    @Provides
    @Singleton
    fun provideResolveAppStartDestinationUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        priceTableRepository: PriceTableRepository,
    ): ResolveAppStartDestinationUseCase = ResolveAppStartDestinationUseCase(
        userPreferencesRepository = userPreferencesRepository,
        priceTableRepository = priceTableRepository,
    )

    @Provides
    @Singleton
    fun provideApplyStationDetailRetentionUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        stationPriceRepository: StationPriceRepository,
    ): ApplyStationDetailRetentionUseCase = ApplyStationDetailRetentionUseCase(
        userPreferencesRepository = userPreferencesRepository,
        stationPriceRepository = stationPriceRepository,
    )

    @Provides
    @Singleton
    fun provideDiscoverSurveyWeekCatalogUseCase(
        priceTableSyncGateway: PriceTableSyncGateway,
    ): DiscoverSurveyWeekCatalogUseCase = DiscoverSurveyWeekCatalogUseCase(
        priceTableSyncGateway = priceTableSyncGateway,
    )

    @Provides
    @Singleton
    fun provideGetDownloadedSurveyWeeksUseCase(
        priceTableRepository: PriceTableRepository,
    ): GetDownloadedSurveyWeeksUseCase = GetDownloadedSurveyWeeksUseCase(
        priceTableRepository = priceTableRepository,
    )

    @Provides
    @Singleton
    fun provideDownloadSurveyWeekUseCase(
        syncPriceTablesUseCase: SyncPriceTablesUseCase,
    ): DownloadSurveyWeekUseCase = DownloadSurveyWeekUseCase(
        syncPriceTablesUseCase = syncPriceTablesUseCase,
    )

    @Provides
    @Singleton
    fun provideSelectSurveyWeekUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        eventPublisher: DomainEventPublisher,
    ): SelectSurveyWeekUseCase = SelectSurveyWeekUseCase(
        userPreferencesRepository = userPreferencesRepository,
        eventPublisher = eventPublisher,
    )

    @Provides
    @Singleton
    fun provideSyncExecutionLock(): SyncExecutionLock = SyncExecutionLock()

    @Provides
    @Singleton
    fun provideSyncPriceTablesUseCase(
        syncJobRepository: SyncJobRepository,
        priceTableRepository: PriceTableRepository,
        priceTableSyncGateway: PriceTableSyncGateway,
        userPreferencesRepository: UserPreferencesRepository,
        eventPublisher: DomainEventPublisher,
        applyStationDetailRetentionUseCase: ApplyStationDetailRetentionUseCase,
        syncExecutionLock: SyncExecutionLock,
        syncWorkScheduler: SyncWorkScheduler,
    ): SyncPriceTablesUseCase = SyncPriceTablesUseCase(
        syncJobRepository = syncJobRepository,
        priceTableRepository = priceTableRepository,
        priceTableSyncGateway = priceTableSyncGateway,
        userPreferencesRepository = userPreferencesRepository,
        eventPublisher = WeeklyImportEventPublisher(eventPublisher, syncWorkScheduler),
        applyStationDetailRetentionUseCase = applyStationDetailRetentionUseCase,
        syncExecutionLock = syncExecutionLock,
    )

    @Provides
    @Singleton
    fun provideDownloadStationDetailUseCase(
        syncJobRepository: SyncJobRepository,
        priceTableRepository: PriceTableRepository,
        priceTableSyncGateway: PriceTableSyncGateway,
        userPreferencesRepository: UserPreferencesRepository,
        eventPublisher: DomainEventPublisher,
        syncExecutionLock: SyncExecutionLock,
    ): DownloadStationDetailUseCase = DownloadStationDetailUseCase(
        syncJobRepository = syncJobRepository,
        priceTableRepository = priceTableRepository,
        priceTableSyncGateway = priceTableSyncGateway,
        userPreferencesRepository = userPreferencesRepository,
        eventPublisher = eventPublisher,
        syncExecutionLock = syncExecutionLock,
    )

    @Provides
    @Singleton
    fun provideGetDataReadinessUseCase(
        priceTableRepository: PriceTableRepository,
        syncJobRepository: SyncJobRepository,
    ): GetDataReadinessUseCase = GetDataReadinessUseCase(
        priceTableRepository = priceTableRepository,
        syncJobRepository = syncJobRepository,
    )

    @Provides
    @Singleton
    fun provideGetShownSurveyWeekUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        priceTableRepository: PriceTableRepository,
        syncJobRepository: SyncJobRepository,
    ): GetShownSurveyWeekUseCase = GetShownSurveyWeekUseCase(
        userPreferencesRepository = userPreferencesRepository,
        priceTableRepository = priceTableRepository,
        syncJobRepository = syncJobRepository,
    )

    @Provides
    @Singleton
    fun provideObserveNetworkConnectivityUseCase(
        networkConnectivityGateway: NetworkConnectivityGateway,
    ): ObserveNetworkConnectivityUseCase = ObserveNetworkConnectivityUseCase(
        networkConnectivityGateway = networkConnectivityGateway,
    )

    @Provides
    @Singleton
    fun provideCompleteLocationPromptUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        eventPublisher: DomainEventPublisher,
    ): CompleteLocationPromptUseCase = CompleteLocationPromptUseCase(
        userPreferencesRepository = userPreferencesRepository,
        eventPublisher = eventPublisher,
    )

    @Provides
    @Singleton
    fun provideCompleteOnboardingUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        priceTableRepository: PriceTableRepository,
    ): CompleteOnboardingUseCase = CompleteOnboardingUseCase(
        userPreferencesRepository = userPreferencesRepository,
        priceTableRepository = priceTableRepository,
    )

    @Provides
    @Singleton
    fun provideAutoDownloadLatestWeekUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        priceTableRepository: PriceTableRepository,
        discoverSurveyWeekCatalogUseCase: DiscoverSurveyWeekCatalogUseCase,
        selectWeekAndSyncUseCase: SelectWeekAndSyncUseCase,
        syncWorkScheduler: SyncWorkScheduler,
    ): AutoDownloadLatestWeekUseCase = AutoDownloadLatestWeekUseCase(
        userPreferencesRepository = userPreferencesRepository,
        priceTableRepository = priceTableRepository,
        discoverSurveyWeekCatalogUseCase = discoverSurveyWeekCatalogUseCase,
        selectWeekAndSyncUseCase = selectWeekAndSyncUseCase,
        onCachedWeekActivated = syncWorkScheduler::tryEnqueuePriceDropEvaluation,
    )

    @Provides
    @Singleton
    fun provideSelectWeekAndSyncUseCase(
        selectSurveyWeekUseCase: SelectSurveyWeekUseCase,
        syncPriceTablesUseCase: SyncPriceTablesUseCase,
    ): SelectWeekAndSyncUseCase = SelectWeekAndSyncUseCase(
        selectSurveyWeekUseCase = selectSurveyWeekUseCase,
        syncPriceTablesUseCase = syncPriceTablesUseCase,
    )

    @Provides
    @Singleton
    fun provideOnboardingSelectWeekAndSyncUseCase(
        selectSurveyWeekUseCase: SelectSurveyWeekUseCase,
        syncPriceTablesUseCase: SyncPriceTablesUseCase,
        completeOnboardingUseCase: CompleteOnboardingUseCase,
    ): OnboardingSelectWeekAndSyncUseCase = OnboardingSelectWeekAndSyncUseCase(
        selectSurveyWeekUseCase = selectSurveyWeekUseCase,
        syncPriceTablesUseCase = syncPriceTablesUseCase,
        completeOnboardingUseCase = completeOnboardingUseCase,
    )

    /** Process-wide: the download continues when the setup screen gives way to the city picker. */
    @Provides
    @Singleton
    fun provideFirstSurveyDownload(
        discoverSurveyWeekCatalogUseCase: DiscoverSurveyWeekCatalogUseCase,
        onboardingSelectWeekAndSyncUseCase: OnboardingSelectWeekAndSyncUseCase,
        userPreferencesRepository: UserPreferencesRepository,
    ): FirstSurveyDownload = FirstSurveyDownload(
        discoverSurveyWeekCatalogUseCase = discoverSurveyWeekCatalogUseCase,
        onboardingSelectWeekAndSyncUseCase = onboardingSelectWeekAndSyncUseCase,
        userPreferencesRepository = userPreferencesRepository,
        scope = CoroutineScope(SupervisorJob() + Dispatchers.IO),
    )

    @Provides
    @Singleton
    fun provideSearchMunicipalityUseCase(
        municipalitySearchRepository: MunicipalitySearchRepository,
        municipalityCatalogRepository: MunicipalityCatalogRepository,
        priceTableRepository: PriceTableRepository,
        userPreferencesRepository: UserPreferencesRepository,
    ): SearchMunicipalityUseCase = SearchMunicipalityUseCase(
        municipalitySearchRepository = municipalitySearchRepository,
        municipalityCatalogRepository = municipalityCatalogRepository,
        priceTableRepository = priceTableRepository,
        userPreferencesRepository = userPreferencesRepository,
    )

    @Provides
    @Singleton
    fun provideSelectLocationUseCase(
        municipalityCatalogRepository: MunicipalityCatalogRepository,
        priceTableRepository: PriceTableRepository,
        userPreferencesRepository: UserPreferencesRepository,
        eventPublisher: DomainEventPublisher,
    ): SelectLocationUseCase = SelectLocationUseCase(
        municipalityCatalogRepository = municipalityCatalogRepository,
        priceTableRepository = priceTableRepository,
        userPreferencesRepository = userPreferencesRepository,
        eventPublisher = eventPublisher,
    )

    @Provides
    @Singleton
    fun provideResolveDeviceLocationUseCase(
        reverseGeocodeRepository: ReverseGeocodeRepository,
        selectLocationUseCase: SelectLocationUseCase,
        eventPublisher: DomainEventPublisher,
    ): ResolveDeviceLocationUseCase = ResolveDeviceLocationUseCase(
        reverseGeocodeRepository = reverseGeocodeRepository,
        selectLocationUseCase = selectLocationUseCase,
        eventPublisher = eventPublisher,
    )

    @Provides
    @Singleton
    fun provideGetMunicipalityPricesUseCase(
        averagePriceRepository: AveragePriceRepository,
        municipalityCatalogRepository: MunicipalityCatalogRepository,
        priceTableRepository: PriceTableRepository,
        userPreferencesRepository: UserPreferencesRepository,
    ): GetMunicipalityPricesUseCase = GetMunicipalityPricesUseCase(
        averagePriceRepository = averagePriceRepository,
        municipalityCatalogRepository = municipalityCatalogRepository,
        priceTableRepository = priceTableRepository,
        userPreferencesRepository = userPreferencesRepository,
    )

    @Provides
    @Singleton
    fun provideGetPriceHistoryUseCase(
        averagePriceRepository: AveragePriceRepository,
        priceTableRepository: PriceTableRepository,
        userPreferencesRepository: UserPreferencesRepository,
    ): GetPriceHistoryUseCase = GetPriceHistoryUseCase(
        averagePriceRepository = averagePriceRepository,
        priceTableRepository = priceTableRepository,
        userPreferencesRepository = userPreferencesRepository,
    )

    @Provides
    @Singleton
    fun provideBuildStationNavigationQueryUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        eventPublisher: DomainEventPublisher,
    ): BuildStationNavigationQueryUseCase = BuildStationNavigationQueryUseCase(
        userPreferencesRepository = userPreferencesRepository,
        eventPublisher = eventPublisher,
    )

    @Provides
    @Singleton
    fun provideFindNearestBestPriceStationUseCase(
        getStationPricesUseCase: GetStationPricesUseCase,
        addressGeocodeRepository: AddressGeocodeRepository,
        buildStationNavigationQueryUseCase: BuildStationNavigationQueryUseCase,
        userPreferencesRepository: UserPreferencesRepository,
    ): FindNearestBestPriceStationUseCase = FindNearestBestPriceStationUseCase(
        getStationPricesUseCase = getStationPricesUseCase,
        addressGeocodeRepository = addressGeocodeRepository,
        buildStationNavigationQueryUseCase = buildStationNavigationQueryUseCase,
        userPreferencesRepository = userPreferencesRepository,
    )

    @Provides
    @Singleton
    fun provideGetStationPricesUseCase(
        stationPriceRepository: StationPriceRepository,
        priceTableRepository: PriceTableRepository,
        userPreferencesRepository: UserPreferencesRepository,
    ): GetStationPricesUseCase = GetStationPricesUseCase(
        stationPriceRepository = stationPriceRepository,
        priceTableRepository = priceTableRepository,
        userPreferencesRepository = userPreferencesRepository,
    )

    @Provides
    @Singleton
    fun provideGetSettingsUseCase(
        userPreferencesRepository: UserPreferencesRepository,
    ): GetSettingsUseCase = GetSettingsUseCase(
        userPreferencesRepository = userPreferencesRepository,
    )

    @Provides
    @Singleton
    fun provideGetStorageUsageUseCase(
        storageStatsRepository: StorageStatsRepository,
    ): GetStorageUsageUseCase = GetStorageUsageUseCase(
        storageStatsRepository = storageStatsRepository,
    )

    @Provides
    @Singleton
    fun provideUpdatePreferencesUseCase(
        userPreferencesRepository: UserPreferencesRepository,
        eventPublisher: DomainEventPublisher,
    ): UpdatePreferencesUseCase = UpdatePreferencesUseCase(
        userPreferencesRepository = userPreferencesRepository,
        eventPublisher = eventPublisher,
    )

    @Provides
    @Singleton
    fun provideClearCacheUseCase(
        cacheRepository: CacheRepository,
        stationPriceRepository: StationPriceRepository,
        userPreferencesRepository: UserPreferencesRepository,
        eventPublisher: DomainEventPublisher,
    ): ClearCacheUseCase = ClearCacheUseCase(
        cacheRepository = cacheRepository,
        stationPriceRepository = stationPriceRepository,
        userPreferencesRepository = userPreferencesRepository,
        eventPublisher = eventPublisher,
    )

    @Provides
    @Singleton
    fun provideGetTankFillCostEstimatesUseCase(
        averagePriceRepository: AveragePriceRepository,
        stationPriceRepository: StationPriceRepository,
        priceTableRepository: PriceTableRepository,
        userPreferencesRepository: UserPreferencesRepository,
    ): GetTankFillCostEstimatesUseCase = GetTankFillCostEstimatesUseCase(
        averagePriceRepository = averagePriceRepository,
        stationPriceRepository = stationPriceRepository,
        priceTableRepository = priceTableRepository,
        userPreferencesRepository = userPreferencesRepository,
    )

    @Provides
    @Singleton
    fun provideListVehiclesUseCase(
        vehicleRepository: VehicleRepository,
    ): ListVehiclesUseCase = ListVehiclesUseCase(
        vehicleRepository = vehicleRepository,
    )

    @Provides
    @Singleton
    fun provideGetVehicleUseCase(
        vehicleRepository: VehicleRepository,
    ): GetVehicleUseCase = GetVehicleUseCase(
        vehicleRepository = vehicleRepository,
    )

    @Provides
    @Singleton
    fun provideVehiclePremiumAccess(
        admissionRepository: com.anpfuel.domain.repository.VehicleAdmissionRepository,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
        premiumStatus: com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase,
    ): VehiclePremiumAccess = VehiclePremiumAccess(admissionRepository, sessions, environment.origin, premiumStatus)

    @Provides
    @Singleton
    fun provideSaveVehicleUseCase(
        vehicleRepository: VehicleRepository,
        eventPublisher: DomainEventPublisher,
        admissionRepository: com.anpfuel.domain.repository.VehicleAdmissionRepository,
        access: VehiclePremiumAccess,
    ): SaveVehicleUseCase = SaveVehicleUseCase(vehicleRepository, eventPublisher, admissionRepository, access)

    @Provides
    @Singleton
    fun provideGetVehicleAdmissionStatusUseCase(
        admissionRepository: com.anpfuel.domain.repository.VehicleAdmissionRepository,
        access: VehiclePremiumAccess,
    ): GetVehicleAdmissionStatusUseCase = GetVehicleAdmissionStatusUseCase(admissionRepository, access)

    @Provides
    @Singleton
    fun provideSaveLedgerDraftUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
    ): com.anpfuel.application.usecase.ledger.SaveLedgerDraftUseCase =
        com.anpfuel.application.usecase.ledger.SaveLedgerDraftUseCase(
            drafts = drafts,
            sessions = sessions,
            origin = environment.origin,
        )

    @Provides
    @Singleton
    fun provideEnqueueLedgerCommandUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
    ): com.anpfuel.application.usecase.ledger.EnqueueLedgerCommandUseCase =
        com.anpfuel.application.usecase.ledger.EnqueueLedgerCommandUseCase(
            drafts = drafts,
            commands = commands,
            sessions = sessions,
            origin = environment.origin,
        )

    @Provides
    @Singleton
    fun provideRecoverLedgerOutboxUseCase(
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
    ): com.anpfuel.application.usecase.ledger.RecoverLedgerOutboxUseCase =
        com.anpfuel.application.usecase.ledger.RecoverLedgerOutboxUseCase(
            commands = commands,
        )

    @Provides
    @Singleton
    fun provideDispatchLedgerCommandUseCase(
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        gateway: com.anpfuel.domain.repository.LedgerSyncGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
        flags: com.anpfuel.application.port.LedgerSyncFlagProvider,
        syncScope: com.anpfuel.domain.repository.LedgerSyncScope,
        acks: com.anpfuel.domain.repository.LedgerSyncAckStore,
        erasures: com.anpfuel.domain.repository.LedgerErasureLog,
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
    ): com.anpfuel.application.usecase.ledger.DispatchLedgerCommandUseCase =
        com.anpfuel.application.usecase.ledger.DispatchLedgerCommandUseCase(
            outbox = commands,
            gateway = gateway,
            sessions = sessions,
            origin = environment.origin,
            enabled = flags::isEnabled,
            syncScope = syncScope,
            acks = acks,
            erasures = erasures,
            drafts = drafts,
        )

    @Provides
    @Singleton
    fun provideSetLedgerConsentUseCase(
        gateway: com.anpfuel.domain.repository.LedgerConsentGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
    ): com.anpfuel.application.usecase.ledger.SetLedgerConsentUseCase =
        com.anpfuel.application.usecase.ledger.SetLedgerConsentUseCase(gateway, sessions)

    @Provides
    @Singleton
    fun provideResolveLedgerConflictUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        records: com.anpfuel.domain.repository.LedgerRecordsGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
        erasures: com.anpfuel.domain.repository.LedgerErasureLog,
        decoder: com.anpfuel.domain.repository.LedgerDraftDecoder,
        database: com.anpfuel.data.local.AnpFuelDatabase,
    ): com.anpfuel.application.usecase.ledger.ResolveLedgerConflictUseCase =
        com.anpfuel.application.usecase.ledger.ResolveLedgerConflictUseCase(
            drafts = drafts,
            commands = commands,
            records = records,
            sessions = sessions,
            origin = environment.origin,
            erasures = erasures,
            decoder = decoder,
            localTransaction = { block -> database.withTransaction { block() } },
        )

    @Provides
    @Singleton
    fun providePreviewLedgerRestoreUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        erasures: com.anpfuel.domain.repository.LedgerErasureLog,
        records: com.anpfuel.domain.repository.LedgerRecordsGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        scope: com.anpfuel.domain.repository.LedgerSyncScope,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
    ): com.anpfuel.application.usecase.ledger.PreviewLedgerRestoreUseCase =
        com.anpfuel.application.usecase.ledger.PreviewLedgerRestoreUseCase(
            drafts = drafts,
            commands = commands,
            erasures = erasures,
            records = records,
            sessions = sessions,
            scope = scope,
            origin = environment.origin,
        )

    @Provides
    @Singleton
    fun provideConfirmLedgerRestoreUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        erasures: com.anpfuel.domain.repository.LedgerErasureLog,
        records: com.anpfuel.domain.repository.LedgerRecordsGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        scope: com.anpfuel.domain.repository.LedgerSyncScope,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
        decoder: com.anpfuel.domain.repository.LedgerDraftDecoder,
        database: com.anpfuel.data.local.AnpFuelDatabase,
    ): com.anpfuel.application.usecase.ledger.ConfirmLedgerRestoreUseCase =
        com.anpfuel.application.usecase.ledger.ConfirmLedgerRestoreUseCase(
            drafts = drafts,
            commands = commands,
            erasures = erasures,
            records = records,
            sessions = sessions,
            scope = scope,
            origin = environment.origin,
            decoder = decoder,
            localTransaction = { block -> database.withTransaction { block() } },
        )

    @Provides
    @Singleton
    fun provideGetLedgerSyncStatusUseCase(
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        acks: com.anpfuel.domain.repository.LedgerSyncAckStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
        flags: com.anpfuel.application.port.LedgerSyncFlagProvider,
        scope: com.anpfuel.domain.repository.LedgerSyncScope,
    ): com.anpfuel.application.usecase.ledger.GetLedgerSyncStatusUseCase =
        com.anpfuel.application.usecase.ledger.GetLedgerSyncStatusUseCase(
            commands = commands,
            acks = acks,
            sessions = sessions,
            origin = environment.origin,
            flags = flags,
            scope = scope,
        )

    @Provides
    @Singleton
    fun provideListLedgerEntriesUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
        vehicles: com.anpfuel.domain.repository.VehicleRepository,
    ): com.anpfuel.application.usecase.ledger.ListLedgerEntriesUseCase =
        com.anpfuel.application.usecase.ledger.ListLedgerEntriesUseCase(
            drafts = drafts,
            commands = commands,
            sessions = sessions,
            origin = environment.origin,
            vehicles = vehicles,
        )

    @Provides
    @Singleton
    fun provideDeleteLedgerEntryUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        erasures: com.anpfuel.domain.repository.LedgerErasureLog,
        database: com.anpfuel.data.local.AnpFuelDatabase,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
    ): com.anpfuel.application.usecase.ledger.DeleteLedgerEntryUseCase =
        com.anpfuel.application.usecase.ledger.DeleteLedgerEntryUseCase(
            drafts = drafts,
            commands = commands,
            sessions = sessions,
            origin = environment.origin,
            erasures = erasures,
            localTransaction = { block -> database.withTransaction { block() } },
        )

    @Provides
    @Singleton
    fun provideDeclareLedgerGapUseCase(
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
    ): com.anpfuel.application.usecase.ledger.DeclareLedgerGapUseCase =
        com.anpfuel.application.usecase.ledger.DeclareLedgerGapUseCase(
            commands = commands,
            sessions = sessions,
            origin = environment.origin,
        )

    @Provides
    @Singleton
    fun provideResetLedgerSegmentUseCase(
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
    ): com.anpfuel.application.usecase.ledger.ResetLedgerSegmentUseCase =
        com.anpfuel.application.usecase.ledger.ResetLedgerSegmentUseCase(
            commands = commands,
            sessions = sessions,
            origin = environment.origin,
        )

    @Provides
    @Singleton
    fun provideEstimatedEfficiencyUseCase(
        store: com.anpfuel.application.port.EstimatedEfficiencyStore,
    ): com.anpfuel.application.usecase.ledger.EstimatedEfficiencyUseCase =
        com.anpfuel.application.usecase.ledger.EstimatedEfficiencyUseCase(
            store = store,
        )

    @Provides
    @Singleton
    fun provideGetMonthlyIndicatorsUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        vehicles: com.anpfuel.domain.repository.VehicleRepository,
        efficiency: com.anpfuel.application.port.EstimatedEfficiencyStore,
        commands: com.anpfuel.domain.repository.PremiumCommandStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
    ): com.anpfuel.application.usecase.ledger.GetMonthlyIndicatorsUseCase =
        com.anpfuel.application.usecase.ledger.GetMonthlyIndicatorsUseCase(
            drafts = drafts,
            vehicles = vehicles,
            efficiency = efficiency,
            commands = commands,
            sessions = sessions,
            origin = environment.origin,
        )

    @Provides
    @Singleton
    fun provideGetLedgerEntryDraftUseCase(
        drafts: com.anpfuel.domain.repository.LedgerDraftStore,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
        @javax.inject.Named("apiOrigin") environment: com.anpfuel.data.remote.ApiEnvironment,
    ): com.anpfuel.application.usecase.ledger.GetLedgerEntryDraftUseCase =
        com.anpfuel.application.usecase.ledger.GetLedgerEntryDraftUseCase(
            drafts = drafts,
            sessions = sessions,
            origin = environment.origin,
        )

    @Provides
    @Singleton
    fun provideDeleteVehicleUseCase(
        vehicleRepository: VehicleRepository,
        eventPublisher: DomainEventPublisher,
    ): DeleteVehicleUseCase = DeleteVehicleUseCase(
        vehicleRepository = vehicleRepository,
        eventPublisher = eventPublisher,
    )

    @Provides
    @Singleton
    fun provideEvaluatePriceDropAlertsUseCase(
        vehicleRepository: VehicleRepository,
        averagePriceRepository: AveragePriceRepository,
        stationPriceRepository: StationPriceRepository,
        priceTableRepository: PriceTableRepository,
        userPreferencesRepository: UserPreferencesRepository,
        priceDropNotificationRepository: PriceDropNotificationRepository,
        priceDropAlertHistoryRepository: PriceDropAlertHistoryRepository,
        localInbox: com.anpfuel.domain.notification.LocalNotificationInbox,
    ): EvaluatePriceDropAlertsUseCase = EvaluatePriceDropAlertsUseCase(
        vehicleRepository = vehicleRepository,
        averagePriceRepository = averagePriceRepository,
        stationPriceRepository = stationPriceRepository,
        priceTableRepository = priceTableRepository,
        userPreferencesRepository = userPreferencesRepository,
        priceDropNotificationRepository = priceDropNotificationRepository,
        priceDropAlertHistoryRepository = priceDropAlertHistoryRepository,
        localInbox = localInbox,
    )

    @Provides
    @Singleton
    fun provideConfigurePriceDropAlertUseCase(
        priceDropNotificationRepository: PriceDropNotificationRepository,
    ): ConfigurePriceDropAlertUseCase = ConfigurePriceDropAlertUseCase(
        priceDropNotificationRepository = priceDropNotificationRepository,
    )

    @Provides
    @Singleton
    fun provideGetCommunityPriceGroupsUseCase(
        flagProvider: CommunityReadsFlagProvider,
        httpGateway: BackendPriceHttpGateway,
        cache: BackendPriceCacheRepository,
    ): GetCommunityPriceGroupsUseCase = GetCommunityPriceGroupsUseCase(
        flagProvider = flagProvider,
        httpGateway = httpGateway,
        cache = cache,
    )

    @Provides
    @Singleton
    fun provideStationDirectoryScopeProvider(
        preferences: UserPreferencesRepository,
        municipalities: MunicipalityCatalogRepository,
    ): StationDirectoryScopeProvider = StationDirectoryScopeProvider {
        val selected = preferences.getPreferences()
        val state = selected.preferredState
        val city = selected.preferredMunicipality
        if (state == null || city == null) null
        else municipalities.findCatalogEntry(state, city)?.ibgeCode
    }

    @Provides
    @Singleton
    fun provideGetServerStationsUseCase(
        flagProvider: CommunityReadsFlagProvider,
        gateway: ServerStationGateway,
        cache: ServerStationCache,
        scopeProvider: StationDirectoryScopeProvider,
    ): GetServerStationsUseCase = GetServerStationsUseCase(
        flagProvider = flagProvider,
        gateway = gateway,
        cache = cache,
        scopeProvider = scopeProvider,
    )

    @Provides
    @Singleton
    fun provideSyncPublicCatalogUseCase(
        getServerStations: GetServerStationsUseCase,
        userPreferencesRepository: UserPreferencesRepository,
    ) = com.anpfuel.application.usecase.directory.SyncPublicCatalogUseCase(
        getServerStations = getServerStations,
        userPreferencesRepository = userPreferencesRepository,
    )

    @Provides
    @Singleton
    fun provideGetServerStationDetailUseCase(
        flagProvider: CommunityReadsFlagProvider,
        gateway: ServerStationGateway,
        cache: ServerStationCache,
    ): GetServerStationDetailUseCase = GetServerStationDetailUseCase(
        flagProvider = flagProvider,
        gateway = gateway,
        cache = cache,
    )

    @Provides
    @Singleton
    fun provideGetNearbyServerStationsUseCase(
        flagProvider: CommunityReadsFlagProvider,
        gateway: ServerStationGateway,
    ): GetNearbyServerStationsUseCase =
        GetNearbyServerStationsUseCase(
            flagProvider = flagProvider,
            gateway = gateway,
        )

    @Provides
    @Singleton
    fun provideFollowDeviceCityUseCase(
        nearbyStations: GetNearbyServerStationsUseCase,
        catalog: MunicipalityCatalogRepository,
        locations: SelectLocationUseCase,
    ): com.anpfuel.application.usecase.location.FollowDeviceCityUseCase =
        com.anpfuel.application.usecase.location.FollowDeviceCityUseCase(
            nearbyStations = nearbyStations,
            catalog = catalog,
            locations = locations,
        )

    @Provides
    @Singleton
    fun provideSubmitStationSuggestionUseCase(
        gateway: StationIntakeGateway,
    ): SubmitStationSuggestionUseCase = SubmitStationSuggestionUseCase(gateway)

    @Provides
    @Singleton
    fun provideGetSuggestionStatusUseCase(
        gateway: StationIntakeGateway,
    ): GetSuggestionStatusUseCase = GetSuggestionStatusUseCase(gateway)

    @Provides
    @Singleton
    fun provideCancelOwnedSuggestionUseCase(
        gateway: StationIntakeGateway,
    ): CancelOwnedSuggestionUseCase = CancelOwnedSuggestionUseCase(gateway)

    @Provides
    @Singleton
    fun provideGetOwnedSuggestionsUseCase(
        gateway: StationIntakeGateway,
    ): GetOwnedSuggestionsUseCase = GetOwnedSuggestionsUseCase(gateway)

    @Provides
    @Singleton
    fun provideAnonymousDeviceFlow(
        flagProvider: AnonymousContributionFlagProvider,
        keys: AnonymousDeviceKeyPort,
    ): AnonymousDeviceFlow = AnonymousDeviceFlow(
        flagProvider = flagProvider,
        keys = keys,
    )

    @Provides
    @Singleton
    fun provideConfirmPriceCaptureUseCase(
        flagProvider: CaptureOcrFlagProvider,
        ocr: OcrPort,
    ): ConfirmPriceCaptureUseCase = ConfirmPriceCaptureUseCase(
        flagProvider = flagProvider,
        ocr = ocr,
    )

    @Provides
    @Singleton
    fun provideEnqueueContributionUseCase(
        flagProvider: ContributionOutboxFlagProvider,
        outbox: ContributionOutboxRepository,
        scopeProvider: ContributionScopeProvider,
    ): EnqueueContributionUseCase = EnqueueContributionUseCase(
        flagProvider = flagProvider,
        outbox = outbox,
        scopeProvider = scopeProvider,
    )

    @Provides
    @Singleton
    fun provideGetOwnedContributionsUseCase(
        outbox: ContributionOutboxRepository,
        scopeProvider: ContributionScopeProvider,
    ): GetOwnedContributionsUseCase = GetOwnedContributionsUseCase(outbox, scopeProvider)

    @Provides
    fun provideCheckContributionValidationUseCase(
        outbox: ContributionOutboxRepository,
        gateway: ContributionSubmissionGateway,
    ): CheckContributionValidationUseCase = CheckContributionValidationUseCase(outbox, gateway)

    @Provides
    @Singleton
    fun provideCancelOwnedContributionUseCase(
        outbox: ContributionOutboxRepository,
        scopeProvider: ContributionScopeProvider,
    ): CancelOwnedContributionUseCase = CancelOwnedContributionUseCase(outbox, scopeProvider)

    @Provides
    @Singleton
    fun provideSubmitCommunityVoteUseCase(
        flagProvider: CommunityVoteFlagProvider,
        gateway: CommunityVoteGateway,
    ): SubmitCommunityVoteUseCase = SubmitCommunityVoteUseCase(
        flagProvider = flagProvider,
        gateway = gateway,
    )

    @Provides
    @Singleton
    fun provideSubmitHelpfulnessVoteUseCase(
        flagProvider: CommunityHelpfulnessFlagProvider,
        gateway: CommunityHelpfulnessGateway,
    ): SubmitHelpfulnessVoteUseCase = SubmitHelpfulnessVoteUseCase(
        flagProvider = flagProvider,
        gateway = gateway,
    )

    @Provides
    @Singleton
    fun provideTermsAcceptanceUseCase(
        store: com.anpfuel.application.port.TermsAcceptanceStore,
    ): com.anpfuel.application.usecase.legal.TermsAcceptanceUseCase =
        com.anpfuel.application.usecase.legal.TermsAcceptanceUseCase(
            store = store,
            documents = com.anpfuel.domain.legal.PublishedLegalDocuments.CURRENT,
        )

    @Provides
    @Singleton
    fun provideTrainingConsentUseCase(
        local: TrainingConsentLocalStore,
        gateway: TrainingConsentGateway,
        network: NetworkConnectivityGateway,
        scopes: com.anpfuel.application.port.ContributionScopeProvider,
    ): TrainingConsentUseCase = TrainingConsentUseCase(
        local = local,
        gateway = gateway,
        network = network,
        scopes = scopes,
    )

    @Provides
    @Singleton
    fun provideSubmitFeedbackUseCase(
        flagProvider: FeedbackFlagProvider,
        gateway: FeedbackGateway,
        outbox: FeedbackOutboxPort,
        delivery: com.anpfuel.data.repository.DurableStationFeedback,
    ): SubmitFeedbackUseCase = SubmitFeedbackUseCase(
        flagProvider = flagProvider,
        gateway = gateway,
        outbox = outbox,
        delivery = delivery.takeIf { com.anpfuel.data.worker.StationFeedbackWorker.installed },
    )

    @Provides
    @Singleton
    fun provideGetFeedbackPageUseCase(
        flagProvider: FeedbackFlagProvider,
        gateway: FeedbackGateway,
        cache: FeedbackCacheRepository,
    ): GetFeedbackPageUseCase = GetFeedbackPageUseCase(
        flagProvider = flagProvider,
        gateway = gateway,
        cache = cache,
    )

    @Provides
    @Singleton
    fun provideGetPriceRankingUseCase(
        gateway: com.anpfuel.domain.repository.PriceRankingGateway,
        catalog: com.anpfuel.domain.repository.MunicipalityIbgeLookup,
    ): com.anpfuel.application.usecase.ranking.GetPriceRankingUseCase =
        com.anpfuel.application.usecase.ranking.GetPriceRankingUseCase(
            gateway = gateway,
            catalog = catalog,
        )

    @Provides
    @Singleton
    fun provideGetPremiumStatusUseCase(
        gateway: com.anpfuel.domain.repository.PremiumStatusGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
    ): com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase =
        com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase(
            gateway = gateway,
            sessions = sessions,
        )

    @Provides
    @Singleton
    fun provideGetContributorsUseCase(
        gateway: com.anpfuel.domain.repository.ContributorsGateway,
    ): com.anpfuel.application.usecase.contributor.GetContributorsUseCase =
        com.anpfuel.application.usecase.contributor.GetContributorsUseCase(
            gateway = gateway,
        )

    @Provides
    @Singleton
    fun provideGetGitHubContributorStatsUseCase(
        gateway: com.anpfuel.domain.repository.GitHubContributorStatsGateway,
    ): com.anpfuel.application.usecase.contributor.GetGitHubContributorStatsUseCase =
        com.anpfuel.application.usecase.contributor.GetGitHubContributorStatsUseCase(
            gateway = gateway,
        )

    @Provides
    @Singleton
    fun provideOpenClaimUseCase(
        gateway: com.anpfuel.domain.repository.ContributorSelfGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
    ): com.anpfuel.application.usecase.contributor.OpenClaimUseCase =
        com.anpfuel.application.usecase.contributor.OpenClaimUseCase(
            gateway = gateway,
            sessions = sessions,
        )

    @Provides
    @Singleton
    fun provideReadOwnClaimsUseCase(
        gateway: com.anpfuel.domain.repository.ContributorSelfGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
    ): com.anpfuel.application.usecase.contributor.ReadOwnClaimsUseCase =
        com.anpfuel.application.usecase.contributor.ReadOwnClaimsUseCase(
            gateway = gateway,
            sessions = sessions,
        )

    @Provides
    @Singleton
    fun provideSubmitClaimProofUseCase(
        gateway: com.anpfuel.domain.repository.ContributorSelfGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
    ): com.anpfuel.application.usecase.contributor.SubmitClaimProofUseCase =
        com.anpfuel.application.usecase.contributor.SubmitClaimProofUseCase(
            gateway = gateway,
            sessions = sessions,
        )

    @Provides
    @Singleton
    fun provideWithdrawClaimUseCase(
        gateway: com.anpfuel.domain.repository.ContributorSelfGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
    ): com.anpfuel.application.usecase.contributor.WithdrawClaimUseCase =
        com.anpfuel.application.usecase.contributor.WithdrawClaimUseCase(
            gateway = gateway,
            sessions = sessions,
        )

    @Provides
    @Singleton
    fun provideReadOwnProfileUseCase(
        gateway: com.anpfuel.domain.repository.ContributorSelfGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
    ): com.anpfuel.application.usecase.contributor.ReadOwnProfileUseCase =
        com.anpfuel.application.usecase.contributor.ReadOwnProfileUseCase(
            gateway = gateway,
            sessions = sessions,
        )

    @Provides
    @Singleton
    fun provideUpsertProfileUseCase(
        gateway: com.anpfuel.domain.repository.ContributorSelfGateway,
        sessions: com.anpfuel.application.portable.AuthSessionStore,
    ): com.anpfuel.application.usecase.contributor.UpsertProfileUseCase =
        com.anpfuel.application.usecase.contributor.UpsertProfileUseCase(
            gateway = gateway,
            sessions = sessions,
        )
}
