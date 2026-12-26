package com.anpfuel.data.di

import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.dao.AveragePriceDao
import com.anpfuel.data.local.dao.ImportAuditLogDao
import com.anpfuel.data.local.dao.MunicipalityFtsDao
import com.anpfuel.data.local.dao.StationPriceDao
import com.anpfuel.data.local.dao.SurveyWeekDao
import com.anpfuel.data.local.catalog.MunicipalityAnpAliasMerger
import com.anpfuel.data.local.catalog.MunicipalityCatalogSeeder
import com.anpfuel.data.local.fts.MunicipalityFtsIndexer
import com.anpfuel.data.local.importing.ImportAuditLogger
import com.anpfuel.data.local.importing.PriceTableBatchImporter
import com.anpfuel.data.local.preferences.AddressGeocodeCacheDataStore
import com.anpfuel.data.local.preferences.AddressGeocodeCacheStore
import com.anpfuel.data.local.preferences.GeocodeCacheDataStore
import com.anpfuel.data.local.preferences.GeocodeCacheStore
import com.anpfuel.data.local.preferences.DataStorePriceTableMetadataStore
import com.anpfuel.data.local.preferences.PriceTableMetadataStore
import com.anpfuel.application.port.AnonymousContributionFlagProvider
import com.anpfuel.application.port.AnonymousDeviceKeyPort
import com.anpfuel.application.port.CaptureOcrFlagProvider
import com.anpfuel.application.port.CommunityReadsFlagProvider
import com.anpfuel.application.port.CommunityHelpfulnessFlagProvider
import com.anpfuel.application.port.CommunityVoteFlagProvider
import com.anpfuel.application.port.ContributionOutboxFlagProvider
import com.anpfuel.application.port.TrainingConsentLocalStore
import com.anpfuel.application.port.FeedbackFlagProvider
import com.anpfuel.data.local.auth.AndroidAnonymousDeviceKeys
import com.anpfuel.data.local.preferences.AnonymousContributionFlagStore
import com.anpfuel.data.local.preferences.CaptureOcrFlagStore
import com.anpfuel.data.local.preferences.CommunityReadsFlagStore
import com.anpfuel.data.local.preferences.CommunityHelpfulnessFlagStore
import com.anpfuel.data.local.preferences.CommunityVoteFlagStore
import com.anpfuel.data.local.preferences.ContributionOutboxFlagStore
import com.anpfuel.data.local.preferences.TrainingConsentStateStore
import com.anpfuel.data.local.preferences.FeedbackFlagStore
import com.anpfuel.data.remote.CommunityHelpfulnessHttpClient
import com.anpfuel.data.remote.CommunityVoteHttpClient
import com.anpfuel.data.remote.ContributionUploadHttpClient
import com.anpfuel.data.remote.TrainingConsentHttpClient
import com.anpfuel.data.remote.FeedbackHttpClient
import com.anpfuel.data.repository.AddressGeocodeRepositoryImpl
import com.anpfuel.data.repository.AveragePriceRepositoryImpl
import com.anpfuel.data.repository.BackendPriceCacheRepositoryImpl
import com.anpfuel.data.repository.BackendPriceHttpGatewayImpl
import com.anpfuel.data.repository.CacheRepositoryImpl
import com.anpfuel.data.repository.DirectoryStationGatewayImpl
import com.anpfuel.data.repository.DirectoryStationRoomCache
import com.anpfuel.data.repository.FeedbackCacheMemory
import com.anpfuel.data.repository.FeedbackOutboxMemory
import com.anpfuel.data.repository.RoomContributionOutboxRepository
import com.anpfuel.data.repository.MunicipalityCatalogRepositoryImpl
import com.anpfuel.data.repository.MunicipalitySearchRepositoryImpl
import com.anpfuel.data.repository.NetworkConnectivityRepositoryImpl
import com.anpfuel.data.repository.NoOpDomainEventPublisher
import com.anpfuel.data.repository.PriceTableRepositoryImpl
import com.anpfuel.data.repository.PriceTableSyncGatewayImpl
import com.anpfuel.data.repository.StationPriceRepositoryImpl
import com.anpfuel.data.repository.StorageStatsRepositoryImpl
import com.anpfuel.data.repository.SyncJobRepositoryImpl
import com.anpfuel.data.repository.PriceDropAlertHistoryRepositoryImpl
import com.anpfuel.data.repository.UserPreferencesRepositoryImpl
import com.anpfuel.data.repository.ReverseGeocodeRepositoryImpl
import com.anpfuel.data.repository.VehicleRepositoryImpl
import com.anpfuel.domain.repository.BackendPriceCacheRepository
import com.anpfuel.domain.repository.BackendPriceHttpGateway
import com.anpfuel.domain.repository.ServerStationCache
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.repository.CommunityHelpfulnessGateway
import com.anpfuel.domain.repository.CommunityVoteGateway
import com.anpfuel.domain.repository.ContributionOutboxRepository
import com.anpfuel.domain.repository.ContributionSubmissionGateway
import com.anpfuel.domain.repository.TrainingConsentGateway
import com.anpfuel.domain.repository.FeedbackCacheRepository
import com.anpfuel.domain.repository.FeedbackGateway
import com.anpfuel.domain.repository.FeedbackOutboxPort
import com.anpfuel.data.notification.PriceDropNotificationRepositoryImpl
import com.anpfuel.domain.repository.AddressGeocodeRepository
import com.anpfuel.domain.repository.ReverseGeocodeRepository
import com.anpfuel.domain.repository.VehicleRepository
import com.anpfuel.domain.repository.PriceDropAlertHistoryRepository
import com.anpfuel.domain.repository.PriceDropNotificationRepository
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
import dagger.Binds
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
abstract class RepositoryModule {

    @Binds
    @Singleton
    abstract fun bindPriceTableRepository(
        impl: PriceTableRepositoryImpl,
    ): PriceTableRepository

    @Binds
    @Singleton
    abstract fun bindAveragePriceRepository(
        impl: AveragePriceRepositoryImpl,
    ): AveragePriceRepository

    @Binds
    @Singleton
    abstract fun bindStationPriceRepository(
        impl: StationPriceRepositoryImpl,
    ): StationPriceRepository

    @Binds
    @Singleton
    abstract fun bindMunicipalityCatalogRepository(
        impl: MunicipalityCatalogRepositoryImpl,
    ): MunicipalityCatalogRepository

    @Binds
    @Singleton
    abstract fun bindMunicipalitySearchRepository(
        impl: MunicipalitySearchRepositoryImpl,
    ): MunicipalitySearchRepository

    @Binds
    @Singleton
    abstract fun bindGeocodeCacheStore(
        impl: GeocodeCacheDataStore,
    ): GeocodeCacheStore

    @Binds
    @Singleton
    abstract fun bindReverseGeocodeRepository(
        impl: ReverseGeocodeRepositoryImpl,
    ): ReverseGeocodeRepository

    @Binds
    @Singleton
    abstract fun bindAddressGeocodeCacheStore(
        impl: AddressGeocodeCacheDataStore,
    ): AddressGeocodeCacheStore

    @Binds
    @Singleton
    abstract fun bindAddressGeocodeRepository(
        impl: AddressGeocodeRepositoryImpl,
    ): AddressGeocodeRepository

    @Binds
    @Singleton
    abstract fun bindVehicleRepository(
        impl: VehicleRepositoryImpl,
    ): VehicleRepository

    @Binds
    @Singleton
    abstract fun bindVehicleAdmissionRepository(
        impl: com.anpfuel.data.repository.VehicleAdmissionRepositoryImpl,
    ): com.anpfuel.domain.repository.VehicleAdmissionRepository

    @Binds
    @Singleton
    abstract fun bindLedgerDraftStore(
        impl: com.anpfuel.data.repository.LedgerDraftStoreImpl,
    ): com.anpfuel.domain.repository.LedgerDraftStore

    @Binds
    @Singleton
    abstract fun bindPremiumCommandStore(
        impl: com.anpfuel.data.repository.PremiumCommandStoreImpl,
    ): com.anpfuel.domain.repository.PremiumCommandStore

    @Binds
    @Singleton
    abstract fun bindPremiumCursorStore(
        impl: com.anpfuel.data.repository.PremiumCursorStoreImpl,
    ): com.anpfuel.domain.repository.PremiumCursorStore

    @Binds
    @Singleton
    abstract fun bindEstimatedEfficiencyStore(
        impl: com.anpfuel.data.local.preferences.EstimatedEfficiencyPreferenceStore,
    ): com.anpfuel.application.port.EstimatedEfficiencyStore

    @Binds
    @Singleton
    abstract fun bindPriceRankingGateway(
        impl: com.anpfuel.data.repository.PriceRankingGatewayImpl,
    ): com.anpfuel.domain.repository.PriceRankingGateway

    @Binds
    abstract fun bindPublishedCityAverages(
        impl: com.anpfuel.data.repository.RankingCityAverages,
    ): com.anpfuel.domain.repository.PublishedCityAverages

    @Binds
    @Singleton
    abstract fun bindMunicipalityIbgeLookup(
        impl: com.anpfuel.data.repository.MunicipalityIbgeLookupImpl,
    ): com.anpfuel.domain.repository.MunicipalityIbgeLookup

    @Binds
    @Singleton
    abstract fun bindLedgerSyncGateway(
        impl: com.anpfuel.data.remote.ledger.LedgerSyncHttpClient,
    ): com.anpfuel.domain.repository.LedgerSyncGateway

    @Binds
    @Singleton
    abstract fun bindLedgerRecordsGateway(
        impl: com.anpfuel.data.remote.ledger.LedgerSyncHttpClient,
    ): com.anpfuel.domain.repository.LedgerRecordsGateway

    @Binds
    @Singleton
    abstract fun bindLedgerConsentGateway(
        impl: com.anpfuel.data.remote.ledger.LedgerSyncHttpClient,
    ): com.anpfuel.domain.repository.LedgerConsentGateway

    @Binds
    @Singleton
    abstract fun bindLedgerErasureLog(
        impl: com.anpfuel.data.repository.LedgerErasureLogImpl,
    ): com.anpfuel.domain.repository.LedgerErasureLog

    @Binds
    @Singleton
    abstract fun bindLedgerDraftDecoder(
        impl: com.anpfuel.data.repository.LedgerDraftDecoderImpl,
    ): com.anpfuel.domain.repository.LedgerDraftDecoder

    @Binds
    @Singleton
    abstract fun bindLedgerSyncScope(
        impl: com.anpfuel.data.local.preferences.LedgerSyncScopeStore,
    ): com.anpfuel.domain.repository.LedgerSyncScope

    @Binds
    @Singleton
    abstract fun bindLedgerSyncAckStore(
        impl: com.anpfuel.data.local.preferences.LedgerSyncAckMemory,
    ): com.anpfuel.domain.repository.LedgerSyncAckStore

    @Binds
    @Singleton
    abstract fun bindLedgerSyncFlag(
        impl: com.anpfuel.data.local.preferences.LedgerSyncFlagStore,
    ): com.anpfuel.application.port.LedgerSyncFlagProvider

    @Binds
    @Singleton
    abstract fun bindPriceDropNotificationRepository(
        impl: PriceDropNotificationRepositoryImpl,
    ): PriceDropNotificationRepository

    @Binds
    @Singleton
    abstract fun bindPriceDropAlertHistoryRepository(
        impl: PriceDropAlertHistoryRepositoryImpl,
    ): PriceDropAlertHistoryRepository

    @Binds
    @Singleton
    abstract fun bindUserPreferencesRepository(
        impl: UserPreferencesRepositoryImpl,
    ): UserPreferencesRepository

    @Binds
    @Singleton
    abstract fun bindSyncJobRepository(
        impl: SyncJobRepositoryImpl,
    ): SyncJobRepository

    @Binds
    @Singleton
    abstract fun bindCacheRepository(
        impl: CacheRepositoryImpl,
    ): CacheRepository

    @Binds
    @Singleton
    abstract fun bindStorageStatsRepository(
        impl: StorageStatsRepositoryImpl,
    ): StorageStatsRepository

    @Binds
    @Singleton
    abstract fun bindPriceTableSyncGateway(
        impl: PriceTableSyncGatewayImpl,
    ): PriceTableSyncGateway

    @Binds
    @Singleton
    abstract fun bindNetworkConnectivityGateway(
        impl: NetworkConnectivityRepositoryImpl,
    ): NetworkConnectivityGateway

    @Binds
    @Singleton
    abstract fun bindDomainEventPublisher(
        impl: NoOpDomainEventPublisher,
    ): DomainEventPublisher

    @Binds
    @Singleton
    abstract fun bindPriceTableMetadataStore(
        impl: DataStorePriceTableMetadataStore,
    ): PriceTableMetadataStore

    @Binds
    @Singleton
    abstract fun bindBackendPriceHttpGateway(
        impl: BackendPriceHttpGatewayImpl,
    ): BackendPriceHttpGateway

    @Binds
    @Singleton
    abstract fun bindBackendPriceCacheRepository(
        impl: BackendPriceCacheRepositoryImpl,
    ): BackendPriceCacheRepository

    @Binds
    @Singleton
    abstract fun bindServerStationGateway(
        impl: DirectoryStationGatewayImpl,
    ): ServerStationGateway


    @Binds
    @Singleton
    abstract fun bindCommunityReadsFlagProvider(
        impl: CommunityReadsFlagStore,
    ): CommunityReadsFlagProvider

    @Binds
    @Singleton
    abstract fun bindCommunityVoteFlagProvider(
        impl: CommunityVoteFlagStore,
    ): CommunityVoteFlagProvider

    @Binds
    @Singleton
    abstract fun bindCommunityVoteGateway(
        impl: CommunityVoteHttpClient,
    ): CommunityVoteGateway

    @Binds
    @Singleton
    abstract fun bindCommunityHelpfulnessFlagProvider(
        impl: CommunityHelpfulnessFlagStore,
    ): CommunityHelpfulnessFlagProvider

    @Binds
    @Singleton
    abstract fun bindCommunityHelpfulnessGateway(
        impl: CommunityHelpfulnessHttpClient,
    ): CommunityHelpfulnessGateway

    @Binds
    @Singleton
    abstract fun bindTrainingConsentLocalStore(
        impl: TrainingConsentStateStore,
    ): TrainingConsentLocalStore

    @Binds
    @Singleton
    abstract fun bindTrainingConsentGateway(
        impl: TrainingConsentHttpClient,
    ): TrainingConsentGateway

    @Binds
    @Singleton
    abstract fun bindFeedbackFlagProvider(
        impl: FeedbackFlagStore,
    ): FeedbackFlagProvider

    @Binds
    @Singleton
    abstract fun bindFeedbackGateway(
        impl: FeedbackHttpClient,
    ): FeedbackGateway

    @Binds
    @Singleton
    abstract fun bindFeedbackCacheRepository(
        impl: FeedbackCacheMemory,
    ): FeedbackCacheRepository

    @Binds
    @Singleton
    abstract fun bindFeedbackOutboxPort(
        impl: FeedbackOutboxMemory,
    ): FeedbackOutboxPort

    @Binds
    @Singleton
    abstract fun bindAnonymousContributionFlagProvider(
        impl: AnonymousContributionFlagStore,
    ): AnonymousContributionFlagProvider

    @Binds
    @Singleton
    abstract fun bindAnonymousDeviceKeyPort(
        impl: AndroidAnonymousDeviceKeys,
    ): AnonymousDeviceKeyPort

    @Binds
    @Singleton
    abstract fun bindCaptureOcrFlagProvider(
        impl: CaptureOcrFlagStore,
    ): CaptureOcrFlagProvider

    @Binds
    @Singleton
    abstract fun bindTermsAcceptanceStore(
        impl: com.anpfuel.data.local.preferences.TermsAcceptancePrefsStore,
    ): com.anpfuel.application.port.TermsAcceptanceStore

    @Binds
    @Singleton
    abstract fun bindContributionOutboxFlagProvider(
        impl: ContributionOutboxFlagStore,
    ): ContributionOutboxFlagProvider

    @Binds
    @Singleton
    abstract fun bindContributionOutboxRepository(
        impl: RoomContributionOutboxRepository,
    ): ContributionOutboxRepository

    @Binds
    @Singleton
    abstract fun bindContributionSubmissionGateway(
        impl: ContributionUploadHttpClient,
    ): ContributionSubmissionGateway

    companion object {
        @Provides
        @Singleton
        fun provideImportAuditLogger(
            importAuditLogDao: ImportAuditLogDao,
        ): ImportAuditLogger = ImportAuditLogger(importAuditLogDao)

        @Provides
        @Singleton
        fun provideMunicipalityFtsIndexer(
            municipalityFtsDao: MunicipalityFtsDao,
        ): MunicipalityFtsIndexer = MunicipalityFtsIndexer(municipalityFtsDao)

        @Provides
        @Singleton
        fun providePriceTableBatchImporter(
            database: AnpFuelDatabase,
            surveyWeekDao: SurveyWeekDao,
            averagePriceDao: AveragePriceDao,
            stationPriceDao: StationPriceDao,
            importAuditLogger: ImportAuditLogger,
            catalogSeeder: MunicipalityCatalogSeeder,
            aliasMerger: MunicipalityAnpAliasMerger,
        ): PriceTableBatchImporter = PriceTableBatchImporter(
            database = database,
            surveyWeekDao = surveyWeekDao,
            averagePriceDao = averagePriceDao,
            stationPriceDao = stationPriceDao,
            importAuditLogger = importAuditLogger,
            catalogSeeder = catalogSeeder,
            aliasMerger = aliasMerger,
        )
    }
}
