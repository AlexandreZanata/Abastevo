import SwiftUI
import AnpFuelCore

extension AnpSurveyModel {
    /// Only news: progress, a notice, an error or data that still has to be checked.
    var hasHomeStatus: Bool {
        if progress != nil || isCheckingLatest || notice != nil || syncError != nil { return true }
        return displayWeek != nil && !isStaleVerified && isDisplayingLatest && (isStale || latestIsStale)
    }

    var availabilityText: String {
        switch cityAvailability {
        case .noDataThisWeek:
            return String(localized: "android.prices_empty_no_data_this_week")
        case .neverInAnp:
            return String(localized: "anp.week.city_missing")
        default:
            return String(localized: "anp.week.average_unavailable")
        }
    }
}

/// Official weekly average of one fuel in the chosen city.
struct AnpReferencePriceCard: View {
    let average: AnpMunicipalityAverage
    let metric: ExplorePriceMetric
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
            source: String(localized: "android.home_source_anp"),
            note: displaysAverage && featured != nil ? String(localized: "android.home_filter_default") : nil,
            stations: average.stationCount.map { Int($0) },
            action: action
        )
        .accessibilityHint(String(localized: "android.nav_stations"))
    }
}

/// Download progress, readiness, verification and messages shared by Explore and the pickers.
struct AnpSyncStatusView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var anp: AnpSurveyModel
    var showVerification = false

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let progress = anp.progress {
                HStack {
                    if let fraction = progress.fraction {
                        ProgressView(value: fraction)
                    } else {
                        ProgressView()
                    }
                    Button(String(localized: "android.map_cancel")) { anp.cancelSync() }
                        .buttonStyle(.abastevoText)
                }
                Text(progressText(progress))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            } else if anp.isCheckingLatest {
                HStack {
                    ProgressView()
                    Text(String(localized: "anp.week.checking")).font(.bodySmall)
                }
            }
            if let week = anp.displayWeek {
                if anp.isStaleVerified, let verification = anp.verification {
                    if showVerification && anp.notice == nil && anp.syncError == nil && !anp.isSyncing {
                        Text(checkedLabel(week, epoch: verification.verifiedAtEpochSeconds))
                            .font(.bodySmall)
                            .foregroundStyle(.secondary)
                        Button(String(localized: "android.action_verify_again")) {
                            Task { await anp.manualSync() }
                        }
                        .buttonStyle(.abastevoOutlined)
                        .disabled(anp.isLoadingCatalog)
                    }
                } else if anp.isDisplayingLatest && (anp.isStale || anp.latestIsStale) && anp.syncError == nil && !anp.isSyncing {
                    Text(String(localized: "anp.week.stale", defaultValue: "Data for \(AnpWeekText.range(week)) is out of date. Pull to refresh."))
                        .font(.bodySmall)
                        .foregroundStyle(.orange)
                    Button(String(localized: "android.onboarding_action_sync_now")) { Task { await anp.manualSync() } }
                        .buttonStyle(.abastevoOutlined)
                        .disabled(anp.isLoadingCatalog)
                }
                if anp.readiness == .partial {
                    Text(String(localized: "anp.week.partial_state"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
                if !anp.isDisplayingLatest {
                    Text(String(localized: "anp.week.older_selected"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
            }
            if let notice = anp.notice {
                Text(noticeText(notice))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.accent(scheme))
            }
            if let error = anp.syncError, !anp.isSyncing {
                Text(error)
                    .font(.bodySmall)
                    .foregroundStyle(.orange)
                if anp.manualSyncNeedsRetry && anp.displayWeek != nil {
                    Button(String(localized: "android.action_retry")) { Task { await anp.manualSync() } }
                        .buttonStyle(.abastevoOutlined)
                        .disabled(anp.isLoadingCatalog)
                }
            }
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

    private func checkedLabel(_ week: AnpSurveyWeekRef, epoch: Int64) -> String {
        let local = Date(timeIntervalSince1970: TimeInterval(epoch)).formatted(date: .abbreviated, time: .shortened)
        return String(format: String(localized: "android.home_stale_verified"), local, AnpWeekText.range(week))
    }

    private func noticeText(_ notice: AnpSurveyModel.Notice) -> String {
        switch notice {
        case .updated(let week): return String(localized: "anp.week.downloaded", defaultValue: "Week \(week) downloaded and verified.")
        case .partial(let week): return String(localized: "anp.week.partial_retry", defaultValue: "Week \(week) downloaded without station prices. Try again later.")
        case .completed: return String(localized: "android.sync_completed")
        case .verifiedNoNewWeek(let week, let epoch):
            if anp.displayWeek == week && anp.isLatestAvailable { return checkedLabel(week, epoch: epoch) }
            return String(localized: "anp.week.verified_latest", defaultValue: "Confirmed: \(AnpWeekText.compact(week)) is the latest ANP week.")
        case .alreadyDownloaded(let week): return String(localized: "anp.week.already_local", defaultValue: "Week \(week) is already on this device.")
        }
    }
}

/// Survey weeks, as a sheet over a tab or as a page inside another one.
public struct WeekPickerSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    var inSheet = false

    public var body: some View {
        if inSheet {
            VStack(alignment: .leading, spacing: 0) {
                HStack {
                    Text(String(localized: "android.week_picker_title"))
                        .font(.titleLarge)
                        .accessibilityAddTraits(.isHeader)
                    Spacer()
                    refresh.foregroundStyle(AbastevoTheme.primary(scheme))
                }
                .padding(.horizontal, 16)
                .padding(.top, 24)
                AnpWeekPickerContent(app: viewModel, anp: viewModel.anpSurvey)
            }
            .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
            .presentationDetents([.medium, .large])
            .presentationDragIndicator(.visible)
            .presentationCornerRadius(28)
        } else {
            NavigationStack {
                AnpWeekPickerContent(app: viewModel, anp: viewModel.anpSurvey)
                    .rootPageTitle(String(localized: "android.week_picker_title"))
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) { PageBackButton { dismiss() } }
                        ToolbarItem(placement: .primaryAction) { refresh }
                    }
            }
        }
    }

    private var refresh: some View {
        Button { viewModel.anpSurvey.loadCatalog() } label: {
            AbIcon("refresh").frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
        }
        .accessibilityLabel(String(localized: "anp.week.refresh_list"))
    }
}

/// The shown week on a black page bar; it opens the picker.
struct PageWeekChip: View {
    @Environment(\.horizontalSizeClass) private var width
    @ObservedObject var anp: AnpSurveyModel
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                AbIcon("calendar_month_outlined", size: 18)
                HStack(alignment: .firstTextBaseline, spacing: 4) {
                    Text(anp.weekLabel).font(.labelLarge)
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
        .accessibilityLabel(anp.weekAccessibilityLabel)
    }

    /// "· Atual" on the newest week. The longer note about an old one would push the page title out of a phone's bar;
    /// VoiceOver always reads it.
    private var suffix: String? {
        guard anp.isDisplayingLatest else { return nil }
        guard anp.isStale || anp.latestIsStale else { return String(localized: "android.survey_week_chip_latest_suffix") }
        return width == .regular ? String(localized: "android.survey_week_chip_stale_suffix") : nil
    }
}

struct AnpWeekPickerContent: View {
    @State private var pending: AnpSurveyCatalogEntry?
    @State private var downloadOnly = false
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 10) {
                Button { if let latest = anp.catalog.first { anp.select(latest) } } label: {
                    HStack(spacing: 8) {
                        AbIcon("update", size: 20)
                        Text(String(localized: "android.week_picker_latest"))
                    }
                    .frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoFilled)
                .disabled(anp.catalog.isEmpty || anp.isSyncing || app.isOfflineSimulation)
                contents
                AnpSyncStatusView(anp: anp, showVerification: true)
                if anp.isLoadingCatalog {
                    ProgressView(String(localized: "anp.week.loading")).frame(maxWidth: .infinity)
                } else if let error = anp.catalogError {
                    EmptyStateCard(
                        icon: "cloud_off_outlined", message: error, actionLabel: String(localized: "android.feed_retry")
                    ) { anp.loadCatalog() }
                }
                ForEach(groupedWeeks, id: \.year) { group in
                    GroupTitle(text: String(group.year)).padding(.top, 6)
                    ForEach(group.weeks) { row in weekCard(row) }
                }
                VStack(alignment: .leading, spacing: 4) {
                    if let check = anp.lastCatalogCheck {
                        Text(String(localized: "anp.week.catalog_checked", defaultValue: "ANP week list checked \(AnpWeekText.age(since: check))."))
                    }
                    if !anp.manifests.isEmpty {
                        Text(String(localized: "anp.week.downloads_size", defaultValue: "Downloaded on this device (\(AnpWeekText.bytes(anp.storedBytes)))"))
                    }
                    Text(String(localized: "anp.week.verification"))
                }
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .padding(.top, 8)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .onAppear {
            if anp.catalog.isEmpty { anp.loadCatalog() }
        }
        .historicalWeekConfirmation($pending) { entry in
            guard anp.catalog.contains(entry), !anp.isLoadingCatalog else { return }
            if downloadOnly { anp.download(entry) } else { anp.select(entry) }
        }
    }

    private var contents: some View {
        EnergiaCard {
            Text(String(localized: "android.week_picker_contents_title")).font(.titleSmall)
            contentsLine("bar_chart", String(localized: "android.week_picker_weekly_summary_line"))
            contentsLine("local_gas_station", String(localized: "android.week_picker_station_detail_line"))
        }
    }

    private func contentsLine(_ icon: String, _ text: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            AbIcon(icon, size: 18)
            Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    private func request(_ entry: AnpSurveyCatalogEntry, onlyDownload: Bool = false) {
        guard !anp.isLoadingCatalog, !anp.isSyncing, pending == nil else { return }
        if anp.manifest(for: entry) == nil, entry != anp.catalog.first {
            downloadOnly = onlyDownload
            pending = entry
        } else if onlyDownload {
            anp.download(entry)
        } else {
            anp.select(entry)
        }
    }

    /// One week of the ANP list, of this device, or both.
    private struct WeekRow: Identifiable {
        let week: AnpSurveyWeekRef
        let entry: AnpSurveyCatalogEntry?
        let manifest: AnpWeekManifest?
        var id: String { week.id }
    }

    /// Weeks kept on the device stay listed when the ANP list is unavailable or no longer has them.
    private var groupedWeeks: [(year: Int, weeks: [WeekRow])] {
        var rows = anp.catalog.map { WeekRow(week: $0.week, entry: $0, manifest: anp.manifest(for: $0)) }
        let listed = Set(rows.map(\.id))
        rows += anp.manifests.filter { !listed.contains($0.week.id) }.map { WeekRow(week: $0.week, entry: nil, manifest: $0) }
        let groups = Dictionary(grouping: rows, by: \.week.endYear)
        return groups.keys.sorted(by: >).map { year in
            (year: year, weeks: (groups[year] ?? []).sorted { $0.week.startIso > $1.week.startIso })
        }
    }

    private func weekCard(_ row: WeekRow) -> some View {
        let kept = row.manifest != nil
        let latest = row.entry != nil && row.entry == anp.catalog.first
        let active = row.week == anp.displayWeek
        return HStack(spacing: 12) {
            Button { use(row) } label: {
                HStack(spacing: 12) {
                    AbIcon("calendar_month", size: 20)
                        .foregroundStyle(kept ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.primary(scheme))
                        .padding(9)
                        .background(kept ? AbastevoTheme.primary(scheme) : .clear, in: Circle())
                        .overlay { if !kept { Circle().strokeBorder(AbastevoTheme.divider(scheme)) } }
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 8) {
                            Text(AnpWeekText.compact(row.week)).font(.titleMedium)
                            if latest {
                                Text(String(localized: "android.active_week_label"))
                                    .font(.labelSmall)
                                    .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                                    .padding(.horizontal, 8)
                                    .padding(.vertical, 2)
                                    .background(AbastevoTheme.primary(scheme), in: Capsule())
                            }
                        }
                        if let published = row.entry?.publishedOnIso {
                            Text(String(localized: "android.week_picker_updated_at", defaultValue: "Updated \(AnpWeekText.day(published))"))
                                .font(.bodySmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                        if let note = row.entry?.operationalNote {
                            Text(String(localized: "android.week_picker_operational_note", defaultValue: "Note: \(note)"))
                                .font(.bodySmall)
                                .foregroundStyle(.orange)
                        }
                        if let skipped = row.manifest?.quarantinedRowCount, skipped > 0 {
                            Text(String(localized: "anp.week.quarantined_rows", defaultValue: "Rows skipped due to unknown labels: \(skipped.formatted())"))
                                .font(.bodySmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                    }
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(active ? [.isButton, .isSelected] : .isButton)
            .accessibilityHint(String(localized: "anp.week.use"))
            tag(row)
        }
        .padding(14)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(active ? AbastevoTheme.primary(scheme) : AbastevoTheme.cardBorder(scheme))
        .contextMenu {
            if kept {
                Button(role: .destructive) { anp.delete(weekId: row.week.id) } label: {
                    Text(String(localized: "android.map_downloads_delete"))
                }
            }
        }
        .disabled(anp.isSyncing)
    }

    @ViewBuilder
    private func tag(_ row: WeekRow) -> some View {
        if anp.syncingWeekId == row.week.id {
            ProgressView()
        } else if row.manifest != nil {
            HStack(spacing: 4) {
                AbIcon("check", size: 16)
                Text(String(localized: "android.week_picker_downloaded_tag")).font(.titleSmall)
            }
            .padding(.horizontal, 10)
            .frame(minHeight: 32)
            .overlay { Capsule().strokeBorder(AbastevoTheme.primary(scheme)) }
        } else if let entry = row.entry {
            Button { request(entry, onlyDownload: true) } label: {
                HStack(spacing: 4) {
                    AbIcon("download", size: 16)
                    Text(String(localized: "android.week_picker_download_tag")).font(.titleSmall)
                }
                .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                .padding(.horizontal, 10)
                .frame(minHeight: 32)
                .background(AbastevoTheme.primary(scheme), in: Capsule())
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(app.isOfflineSimulation)
        }
    }

    private func use(_ row: WeekRow) {
        if let entry = row.entry, !app.isOfflineSimulation { request(entry) } else if let manifest = row.manifest { anp.useStoredWeek(manifest.week) }
    }
}

public struct PriceHistorySheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        NavigationStack {
            AnpHistoryContent(app: viewModel, anp: viewModel.anpSurvey)
                .rootPageTitle(String(localized: "android.nav_history"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                    ToolbarItem(placement: .primaryAction) {
                        PageWeekChip(anp: viewModel.anpSurvey) { viewModel.activeSheet = .weekPicker }
                    }
                }
        }
    }
}

struct AnpHistoryContent: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    @Environment(\.colorScheme) private var scheme
    @State private var fuel: FuelProduct = .gasolineRegular
    @State private var history: AnpCityHistory?
    @State private var isLoading = true
    @State private var selectedWeekId: String?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(String(localized: "android.history_fuel_product_label"))
                    .font(.titleSmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                FuelSelectorMenu(selected: fuel) { fuel = $0 }
                if app.isOfflineSimulation {
                    Text(String(localized: "anp.history.offline")).font(.bodySmall)
                }
                if let city = app.selectedMunicipality {
                    Text(city.displayTitle.uppercased())
                        .font(.titleLarge)
                        .accessibilityAddTraits(.isHeader)
                    HStack(spacing: 8) {
                        FuelIcon(fuel, size: 22)
                        Text(fuel.localizedName).font(.bodyLarge)
                    }
                    if let url = URL(string: OfficialAnpAverage.anpOfficialSourceUrl) {
                        Link(destination: url) {
                            Text(String(localized: "anp.history.source"))
                                .font(.titleSmall)
                                .foregroundStyle(AbastevoTheme.primary(scheme))
                                .multilineTextAlignment(.leading)
                        }
                    }
                    if isLoading { ProgressView().frame(maxWidth: .infinity) } else { weeks }
                } else {
                    EmptyStateCard(
                        icon: "location_on_outlined",
                        message: String(localized: "android.home_no_location_message"),
                        hint: String(localized: "android.home_no_location_hint"),
                        actionLabel: String(localized: "android.onboarding_setup_manual")
                    ) { app.activeSheet = .locationPicker }
                }
            }
            .frame(maxWidth: 760)
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .onAppear { fuel = app.snapshot.selectedFuel }
        .task(id: "\(fuel.rawValue)|\(app.snapshot.selectedMunicipalityCode)|\(anp.manifests.count)") {
            isLoading = true
            selectedWeekId = nil
            let loaded = await anp.cityHistory(product: fuel)
            guard !Task.isCancelled else { return }
            history = loaded
            isLoading = false
        }
    }

    @ViewBuilder
    private var weeks: some View {
        switch history {
        case .available(let entries):
            EnergiaCard {
                AnpTrendBars(entries: entries, selectedWeekId: $selectedWeekId).frame(height: 130)
                if let selected = entries.first(where: { $0.week.id == selectedWeekId }) {
                    Text(AnpWeekText.compact(selected.week) + " · " + price(selected)).font(.titleSmall)
                }
            }
            ForEach(entries) { entry in
                HStack {
                    Text(AnpWeekText.compact(entry.week)).font(.bodyLarge)
                    Spacer()
                    Text(price(entry)).font(.titleMedium)
                }
                .padding(16)
                .background(AbastevoTheme.cardBackground(scheme))
                .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
                .accessibilityElement(children: .combine)
            }
        case .insufficient:
            EmptyStateCard(
                icon: "history",
                message: String(localized: "android.history_insufficient_data"),
                hint: String(localized: "android.history_insufficient_data_hint"),
                actionLabel: String(localized: "anp.history.more_weeks")
            ) { app.activeSheet = .weekPicker }
        case nil:
            EmptyStateCard(message: String(localized: "anp.history.unavailable"))
        }
    }

    private func price(_ entry: AnpCityHistoryEntry) -> String {
        entry.averageMilli.map { AnpPriceRounding.formatBrl(milli: $0, locale: .current) }
            ?? String(localized: "anp.history.price_unavailable")
    }
}

/// Android `PriceHistoryTrendChart`: oldest to newest bars, tap to read a week.
struct AnpTrendBars: View {
    @Environment(\.colorScheme) private var scheme
    let entries: [AnpCityHistoryEntry]
    @Binding var selectedWeekId: String?

    var body: some View {
        let ordered = entries.filter { $0.averageMilli != nil }.sorted { $0.week.startIso < $1.week.startIso }
        let fractions = AnpOfficialRules.trendBarFractions(ordered.compactMap(\.averageMilli))
        GeometryReader { proxy in
            HStack(alignment: .bottom, spacing: 10) {
                ForEach(Array(ordered.enumerated()), id: \.element.id) { index, entry in
                    let fraction = index < fractions.count ? fractions[index] : 0.15
                    RoundedRectangle(cornerRadius: 4)
                        .fill(AbastevoTheme.primary(scheme).opacity(selectedWeekId == nil || selectedWeekId == entry.week.id ? 1.0 : 0.45))
                        .frame(height: max(4, proxy.size.height * fraction))
                        .frame(maxWidth: .infinity)
                        .onTapGesture {
                            selectedWeekId = selectedWeekId == entry.week.id ? nil : entry.week.id
                        }
                        .accessibilityLabel(AnpWeekText.compact(entry.week))
                        .accessibilityValue(entry.averageMilli.map { AnpPriceRounding.formatBrl(milli: $0, locale: .current) } ?? "")
                        .accessibilityAddTraits(.isButton)
                }
            }
            .frame(maxHeight: .infinity, alignment: .bottom)
        }
    }
}

/// Weekly official prices of one directory station (backend ANP history), with offline fallback.
struct StationOfficialHistoryCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    @State private var entries: [OfficialPriceHistoryEntry] = []
    @State private var state: PublicReadState = .loading

    var body: some View {
        let fuel = viewModel.snapshot.selectedFuel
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
        .task(id: fuel) {
            entries = []
            state = .loading
            do {
                let client = try viewModel.socialReadClient()
                let loaded = try await client.fetchOfficialPriceHistory(stationId: station.id, fuel: fuel)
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
