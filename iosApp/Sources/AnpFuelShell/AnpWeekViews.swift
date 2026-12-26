import SwiftUI
import AnpFuelCore

extension AnpSurveyModel {
    /// Only news: progress, an error, or data that is incomplete or still has to be checked.
    var hasHomeStatus: Bool {
        if progress != nil || isCheckingLatest || syncError != nil || readiness == .partial { return true }
        return needsManualCheck
    }

    /// The newest week on the device may be old and nobody confirmed yet that ANP has nothing newer.
    var needsManualCheck: Bool {
        displayWeek != nil && !isStaleVerified && isDisplayingLatest && (isStale || latestIsStale)
    }

    var availabilityText: String {
        switch cityAvailability {
        case .noDataThisWeek: return String(localized: "android.prices_empty_no_data_this_week")
        case .neverInAnp: return String(localized: "android.prices_empty_never_in_anp")
        default: return String(localized: "android.prices_empty_municipality")
        }
    }

    func noticeText(_ notice: Notice) -> String {
        switch notice {
        case .updated(let week): return String(localized: "anp.week.downloaded", defaultValue: "Week \(week) downloaded and verified.")
        case .partial(let week): return String(localized: "anp.week.partial_retry", defaultValue: "Week \(week) downloaded without station prices. Try again later.")
        case .completed: return String(localized: "android.sync_completed")
        case .verifiedNoNewWeek(let week, let epoch):
            if displayWeek == week && isLatestAvailable { return checkedLabel(week, epoch: epoch) }
            return String(localized: "anp.week.verified_latest", defaultValue: "Confirmed: \(AnpWeekText.compact(week)) is the latest ANP week.")
        case .alreadyDownloaded(let week): return String(localized: "anp.week.already_local", defaultValue: "Week \(week) is already on this device.")
        }
    }

    func checkedLabel(_ week: AnpSurveyWeekRef, epoch: Int64) -> String {
        let local = Date(timeIntervalSince1970: TimeInterval(epoch)).formatted(date: .abbreviated, time: .shortened)
        return String(format: String(localized: "android.home_stale_verified"), local, AnpWeekText.range(week))
    }
}

/// Which week is on the screen while a newer one is not (B-BR-APP-SURVEY-04 and 05).
struct SurveyWeekNotice: View {
    @Environment(\.colorScheme) private var scheme
    let text: String

    /// What happened with the averages of a newer week.
    static func text(_ newer: NewerSurveyWeek, shown: AnpSurveyWeekRef, fromServer: Bool) -> String {
        let format: String
        switch newer.reason {
        case .unreadable where fromServer: format = String(localized: "android.home_newer_week_from_server")
        case .unreadable: format = String(localized: "android.home_newer_week_unreadable")
        case .onlyStations: format = String(localized: "android.home_newer_week_only_stations")
        }
        return String(format: format, AnpWeekText.compact(newer.week), AnpWeekText.compact(shown))
    }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            AbIcon("calendar_month_outlined", size: 20)
            Text(text).font(.bodyMedium).frame(maxWidth: .infinity, alignment: .leading)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .accessibilityElement(children: .combine)
    }
}

/// The week of the averages below it, and who worked them out. Only when two weeks are on the screen.
struct AveragesHeading: View {
    let week: AnpSurveyWeekRef
    let source: String

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(String(format: String(localized: "android.home_averages_week"), AnpWeekText.compact(week))).font(.titleMediumBold)
            Text(source).font(.bodyMedium)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// Weekly average of one fuel in the chosen city.
struct AnpReferencePriceCard: View {
    let average: AnpMunicipalityAverage
    let metric: ExplorePriceMetric
    var source = String(localized: "android.home_source_anp")
    let action: () -> Void

    private var featured: Int64? {
        metric.featured(average: average.averageMilli, minimum: average.minimumMilli, maximum: average.maximumMilli)
    }

    private var displaysAverage: Bool {
        (metric == .minimum && average.minimumMilli == nil) || (metric == .maximum && average.maximumMilli == nil)
    }

    var body: some View {
        ReferencePriceCard(
            product: average.product,
            price: featured.map { AnpPriceRounding.formatBrl(milli: $0, locale: .current) } ?? "—",
            source: source,
            note: displaysAverage && featured != nil ? String(localized: "android.home_filter_default") : nil,
            stations: average.stationCount.map { Int($0) },
            action: action
        )
        .accessibilityHint(String(localized: "android.nav_stations"))
    }
}

/// Download progress, readiness, verification and errors shared by the price pages.
struct AnpSyncStatusView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var anp: AnpSurveyModel
    /// Settings also say when the week was last confirmed, what was downloaded and whether an older week is shown.
    var showVerification = false
    /// The page already says that a newer week could not be used.
    var saysNewerWeek = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if anp.progress != nil || anp.isCheckingLatest {
                running
            } else {
                readiness
                if let error = anp.syncError { failure(saysNewerWeek && anp.syncErrorIsRefusal ? nil : error) }
                if anp.needsManualCheck, anp.syncError == nil {
                    Button(String(localized: "android.onboarding_action_sync_now"), action: check).buttonStyle(.abastevoWideText)
                }
            }
            if showVerification { verification }
        }
    }

    private func check() { Task { await anp.manualSync() } }

    private var running: some View {
        VStack(alignment: .leading, spacing: 8) {
            StatusBanner(text: anp.progress.map(progressText) ?? String(localized: "android.banner_syncing"))
            HStack(spacing: 12) {
                DownloadBar(fraction: anp.progress?.fraction)
                if anp.progress != nil {
                    Button(String(localized: "android.map_cancel")) { anp.cancelSync() }.buttonStyle(.abastevoText)
                }
            }
        }
    }

    @ViewBuilder
    private var readiness: some View {
        if anp.syncError != nil, anp.displayWeek != nil {
            StatusBanner(text: String(localized: "android.banner_sync_error"), tone: .error)
        } else if anp.needsManualCheck {
            if !saysNewerWeek { StatusBanner(text: String(localized: "android.banner_stale_data"), tone: .warning) }
        } else if anp.readiness == .partial {
            StatusBanner(text: String(localized: "android.banner_partial_data"))
        }
    }

    @ViewBuilder
    private func failure(_ error: String?) -> some View {
        if let error {
            Text(error)
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.error(scheme))
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
        }
        if anp.manualSyncNeedsRetry && anp.displayWeek != nil {
            Button(String(localized: "android.onboarding_action_sync_now"), action: check)
                .buttonStyle(.abastevoWideText)
                .disabled(anp.isLoadingCatalog)
        }
    }

    @ViewBuilder
    private var verification: some View {
        if let notice = anp.notice {
            Text(anp.noticeText(notice)).font(.bodySmall).foregroundStyle(AbastevoTheme.accent(scheme))
        } else if let week = anp.displayWeek, anp.isStaleVerified, let checked = anp.verification, !anp.isSyncing, anp.syncError == nil {
            Text(anp.checkedLabel(week, epoch: checked.verifiedAtEpochSeconds))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            Button(String(localized: "android.action_verify_again"), action: check)
                .buttonStyle(.abastevoOutlined)
                .disabled(anp.isLoadingCatalog)
        }
        if anp.displayWeek != nil, !anp.isDisplayingLatest {
            Text(String(localized: "anp.week.older_selected")).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    private func progressText(_ progress: AnpDownloadProgress) -> String {
        let received = AnpWeekText.bytes(progress.receivedBytes)
        let transfer = progress.expectedBytes.map { total in
            String(localized: "android.map_downloads_progress", defaultValue: "\(received) of \(AnpWeekText.bytes(total))")
        } ?? received
        switch progress.stage {
        case .summary: return String(localized: "anp.week.downloading_averages", defaultValue: "Downloading city averages: \(transfer)")
        case .stations: return String(localized: "anp.week.downloading_prices", defaultValue: "Downloading station prices: \(transfer)")
        case .importing: return String(localized: "android.sync_progress_importing")
        case .saving: return String(localized: "anp.week.saving")
        }
    }
}

/// The shown week on a black page bar; it opens the picker. Without a survey on the device there is nothing to show.
struct PageWeekChip: View {
    @Environment(\.horizontalSizeClass) private var width
    @ObservedObject var anp: AnpSurveyModel
    /// The week of what the page shows, which may not be the one of the averages.
    let week: AnpSurveyWeekRef?
    let action: () -> Void

    var body: some View {
        if let week { chip(week) }
    }

    private func chip(_ week: AnpSurveyWeekRef) -> some View {
        Button(action: action) {
            HStack(spacing: 8) {
                AbIcon("calendar_month_outlined", size: 18)
                HStack(alignment: .firstTextBaseline, spacing: 4) {
                    Text(AnpWeekText.compact(week)).font(.labelLarge)
                    if let suffix { Text(suffix).font(.labelSmall) }
                }
                .lineLimit(1)
            }
            .foregroundStyle(AbastevoTheme.ink)
            .padding(.leading, 8)
            .padding(.trailing, 12)
            .frame(minHeight: 32)
            .background(AbastevoTheme.mist, in: Capsule())
            .fixedSize()
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .dynamicTypeSize(...DynamicTypeSize.xLarge)
        .accessibilityLabel(anp.accessibilityLabel(week: week))
    }

    /// "· Atual" on the newest week. The longer note about an old one would push the page title out of a phone's bar;
    /// VoiceOver always reads it.
    private var suffix: String? {
        guard week == anp.displayWeek, anp.isDisplayingLatest else { return nil }
        guard anp.isStale || anp.latestIsStale else { return String(localized: "android.survey_week_chip_latest_suffix") }
        return width == .regular ? String(localized: "android.survey_week_chip_stale_suffix") : nil
    }
}

/// Weekly official prices of one directory station (backend ANP history), with offline fallback.
struct StationOfficialHistoryCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    /// The directory identity: this history has no other key.
    let stationId: String
    let fuel: FuelProduct
    @State private var entries: [OfficialPriceHistoryEntry] = []
    @State private var state: PublicReadState = .loading

    var body: some View {
        EnergiaCard {
            Text(String(localized: "anp.station_history.title", defaultValue: "Station ANP history · \(fuel.localizedName)"))
                .font(.titleMedium)
            switch state {
            case .loading:
                ProgressView()
            case .unavailable:
                Text(viewModel.isOfflineSimulation
                     ? String(localized: "anp.station_history.offline")
                     : String(localized: "anp.station_history.unavailable"))
                    .font(.bodyMedium)
                    .foregroundStyle(.secondary)
            case .loaded:
                if entries.isEmpty {
                    Text(String(localized: "anp.station_history.empty"))
                        .font(.bodyMedium)
                        .foregroundStyle(.secondary)
                }
                ForEach(entries) { entry in
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(AnpWeekText.compact(entry.surveyWeek)).font(.bodyMedium)
                            Text(String(localized: "anp.station_history.collected", defaultValue: "Collected on \(AnpWeekText.day(entry.collectedOn))"))
                                .font(.bodySmall)
                                .foregroundStyle(.secondary)
                        }
                        Spacer()
                        Text(AbastevoTheme.formatBrlMilli(entry.amountMilli))
                            .font(.titleSmall)
                    }
                }
            }
        }
        .task(id: stationId + fuel.rawValue) {
            entries = []
            state = .loading
            do {
                let client = try viewModel.socialReadClient()
                let loaded = try await client.fetchOfficialPriceHistory(stationId: stationId, fuel: fuel)
                guard !Task.isCancelled else { return }
                entries = loaded
                state = .loaded
            } catch {
                guard !Task.isCancelled else { return }
                state = .unavailable
            }
        }
    }
}
