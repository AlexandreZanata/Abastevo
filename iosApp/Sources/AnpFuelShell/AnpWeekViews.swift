import SwiftUI
import AnpFuelCore

/// Explore card with the selected city's official ANP averages for the active week.
struct AnpCityAverageCard: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    let metric: ExplorePriceMetric
    @State private var stationProduct: FuelProduct?
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var alertMessage: String?

    var body: some View {
        let heading = typeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline))
        EnergiaCard {
            heading {
                SourceTrustBadge(isOfficial: true, label: "ANP")
                Text(String(localized: "anp.week.official_title"))
                    .font(.subheadline.bold())
                if !typeSize.isAccessibilitySize { Spacer() }
                Button {
                    app.activeSheet = .weekPicker
                } label: {
                    Label(anp.displayWeek.map(AnpWeekText.compact) ?? String(localized: "anp.week.weeks"), systemImage: "calendar")
                        .font(.caption.bold())
                }
                .buttonStyle(.abastevoOutlined)
                .accessibilityLabel(anp.weekAccessibilityLabel)
            }
            AnpSyncStatusView(anp: anp)
            if anp.needsStationDetail, let city = app.selectedMunicipality {
                Button {
                    anp.loadStationDetail(for: city, explicit: true)
                } label: {
                    Label(String(localized: "android.onboarding_action_sync_now"), systemImage: "arrow.clockwise")
                }
                .buttonStyle(.abastevoOutlined)
                .disabled(anp.isSyncing || anp.isLoadingCatalog || app.isOfflineSimulation)
            }
            if app.selectedMunicipality != nil, anp.displayWeek != nil {
                Button {
                    stationProduct = app.snapshot.selectedFuel
                } label: {
                    Label(String(localized: "android.nav_stations"), systemImage: "fuelpump")
                        .frame(minHeight: 48)
                }
            }
            content
            HStack {
                if app.snapshot.surveyPreferences.showHistory {
                    Button {
                        app.activeSheet = .priceHistory
                    } label: {
                        Label(String(localized: "android.nav_history"), systemImage: "chart.bar.xaxis")
                            .font(.caption.bold())
                    }
                    .disabled(anp.manifests.isEmpty)
                }
                Spacer()
                if let url = URL(string: OfficialAnpAverage.anpOfficialSourceUrl) {
                    Link(String(localized: "anp.week.source"), destination: url)
                        .font(.caption.bold())
                }
            }
        }
        .sheet(item: $stationProduct) { product in
            OfficialStationList(app: app, anp: anp, product: product)
        }
    }

    @ViewBuilder
    private var content: some View {
        if anp.manifests.isEmpty {
            Text(String(localized: "anp.week.no_downloads_full"))
                .font(.subheadline)
                .foregroundStyle(.secondary)
            Button {
                Task { await anp.manualSync() }
            } label: {
                Label(String(localized: "anp.week.download_latest"), systemImage: "arrow.down.circle")
            }
            .disabled(anp.isSyncing || app.isOfflineSimulation)
        } else if app.selectedMunicipality == nil {
            Button(String(localized: "android.feed_choose_city")) { app.activeSheet = .locationPicker }
        } else if anp.cityAverages.isEmpty {
            Text(availabilityText)
                .font(.subheadline)
                .foregroundStyle(.secondary)
        } else {
            ForEach(anp.cityAverages, id: \.product) { average in
                Button {
                    app.selectFuel(average.product)
                    stationProduct = average.product
                } label: {
                    AnpAverageRow(average: average, highlighted: average.product == app.snapshot.selectedFuel, metric: metric)
                        .frame(minHeight: 48)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint(String(localized: "android.nav_stations"))
            }
            if let note = anp.displayManifest?.operationalNote {
                Text(String(localized: "android.week_picker_operational_note", defaultValue: "Note: \(note)"))
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            alertToggle
        }
    }

    private var availabilityText: String {
        switch anp.cityAvailability {
        case .noDataThisWeek:
            return String(localized: "android.prices_empty_no_data_this_week")
        case .neverInAnp:
            return String(localized: "anp.week.city_missing")
        default:
            return String(localized: "anp.week.average_unavailable")
        }
    }

    private var alertToggle: some View {
        let fuel = app.snapshot.selectedFuel
        return VStack(alignment: .leading, spacing: 4) {
            Toggle(isOn: Binding(
                get: { anp.isAlertEnabled(fuel) },
                set: { enabled in
                    Task {
                        let allowed = await anp.setAlert(fuel, enabled: enabled)
                        alertMessage = enabled && !allowed
                            ? String(localized: "anp.alert.settings_permission")
                            : nil
                    }
                }
            )) {
                Text(String(localized: "anp.alert.toggle", defaultValue: "Notify me when the ANP price for \(fuel.localizedName) falls"))
                    .font(.caption)
            }
            if let alertMessage {
                Text(alertMessage)
                    .font(.caption2)
                    .foregroundStyle(.orange)
            }
        }
    }
}

struct AnpAverageRow: View {
    let average: AnpMunicipalityAverage
    let highlighted: Bool
    let metric: ExplorePriceMetric
    @Environment(\.colorScheme) private var colorScheme

    private var featured: Int64? {
        metric.featured(average: average.averageMilli, minimum: average.minimumMilli, maximum: average.maximumMilli)
    }

    private var displaysAverage: Bool {
        (metric == .minimum && average.minimumMilli == nil) || (metric == .maximum && average.maximumMilli == nil)
    }

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 2) {
                Text(average.product.localizedName)
                    .font(highlighted ? .subheadline.bold() : .subheadline)
                if let minimum = average.minimumMilli, let maximum = average.maximumMilli {
                    Text(String(localized: "anp.week.price_range", defaultValue: "Min. \(AnpPriceRounding.formatBrl(milli: minimum, locale: .current)) · Max. \(AnpPriceRounding.formatBrl(milli: maximum, locale: .current))"))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
            }
            Spacer()
            VStack(alignment: .trailing, spacing: 2) {
                Text(featured.map { AnpPriceRounding.formatBrl(milli: $0, locale: .current) } ?? "—")
                    .font(highlighted ? .title3.bold() : .headline)
                    .foregroundStyle(AbastevoTheme.fuelColor(average.product, colorScheme: colorScheme))
                if displaysAverage && featured != nil {
                    Text(String(localized: "android.home_filter_default")).font(.caption2)
                }
                if let count = average.stationCount {
                    Text(String(localized: "anp.week.station_count", defaultValue: "Stations: \(count.formatted())"))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }
}

/// Download progress, readiness, verification and messages shared by the card and the picker.
struct AnpSyncStatusView: View {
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
                        .font(.caption)
                }
                Text(progressText(progress))
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            } else if anp.isCheckingLatest {
                HStack {
                    ProgressView()
                    Text(String(localized: "anp.week.checking")).font(.caption)
                }
            }
            if let week = anp.displayWeek {
                if anp.isStaleVerified, let verification = anp.verification {
                    if showVerification && anp.notice == nil && anp.syncError == nil && !anp.isSyncing {
                        Text(checkedLabel(week, epoch: verification.verifiedAtEpochSeconds))
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                        Button(String(localized: "android.action_verify_again")) {
                            Task { await anp.manualSync() }
                        }
                        .buttonStyle(.abastevoOutlined)
                        .disabled(anp.isLoadingCatalog)
                    }
                } else if anp.isDisplayingLatest && (anp.isStale || anp.latestIsStale) && anp.syncError == nil && !anp.isSyncing {
                    Text(String(localized: "anp.week.stale", defaultValue: "Data for \(AnpWeekText.range(week)) is out of date. Pull to refresh."))
                        .font(.caption2)
                        .foregroundStyle(.orange)
                    Button(String(localized: "android.onboarding_action_sync_now")) { Task { await anp.manualSync() } }
                        .buttonStyle(.abastevoOutlined)
                        .disabled(anp.isLoadingCatalog)
                }
                if anp.readiness == .partial {
                    Text(String(localized: "anp.week.partial_state"))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
                if !anp.isDisplayingLatest {
                    Text(String(localized: "anp.week.older_selected"))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
            }
            if let notice = anp.notice {
                Text(noticeText(notice))
                    .font(.caption)
                    .foregroundStyle(Color.accentColor)
            }
            if let error = anp.syncError, !anp.isSyncing {
                Text(error)
                    .font(.caption)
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

public struct WeekPickerSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        NavigationStack {
            AnpWeekPickerContent(app: viewModel, anp: viewModel.anpSurvey)
                .navigationTitle(String(localized: "anp.week.picker"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(String(localized: "android.feed_close")) { dismiss() }
                    }
                    ToolbarItem(placement: .primaryAction) {
                        Button {
                            viewModel.anpSurvey.loadCatalog()
                        } label: {
                            Image(systemName: "arrow.clockwise")
                        }
                        .accessibilityLabel(String(localized: "anp.week.refresh_list"))
                    }
                }
        }
    }
}

struct AnpWeekPickerContent: View {
    private var activeWeekStatus: String {
        if anp.latestIsStale { return String(localized: "android.survey_week_chip_stale_suffix") }
        return anp.isDisplayingLatest ? String(localized: "anp.week.latest_downloaded") : String(localized: "anp.week.selected")
    }

    @State private var pending: AnpSurveyCatalogEntry?
    @State private var downloadOnly = false
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel

    var body: some View {
        List {
            Section {
                if let week = anp.displayWeek {
                    Text(AnpWeekText.range(week)).font(.headline)
                    Text(activeWeekStatus)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                } else {
                    Text(String(localized: "anp.week.no_downloads")).foregroundStyle(.secondary)
                }
                if let latest = anp.catalog.first {
                    Button(String(localized: "anp.week.use_latest", defaultValue: "Use the latest week (\(AnpWeekText.compact(latest.week)))")) { anp.select(latest) }
                        .disabled(anp.isSyncing)
                }
                if let check = anp.lastCatalogCheck {
                    Text(String(localized: "anp.week.catalog_checked", defaultValue: "ANP week list checked \(AnpWeekText.age(since: check))."))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
            } header: {
                Text(String(localized: "anp.week.active"))
            } footer: {
                AnpSyncStatusView(anp: anp, showVerification: true)
            }

            if !anp.manifests.isEmpty {
                Section(String(localized: "anp.week.downloads_size", defaultValue: "Downloaded on this device (\(AnpWeekText.bytes(anp.storedBytes)))")) {
                    ForEach(anp.manifests) { manifest in
                        downloadedRow(manifest)
                    }
                    .onDelete { offsets in
                        let ids = offsets.map { anp.manifests[$0].week.id }
                        ids.forEach { anp.delete(weekId: $0) }
                    }
                }
            }

            if anp.isLoadingCatalog {
                Section { ProgressView(String(localized: "anp.week.loading")) }
            } else if let error = anp.catalogError {
                Section {
                    Text(error).foregroundStyle(.secondary)
                    Button(String(localized: "android.feed_retry")) { anp.loadCatalog() }
                }
            }

            ForEach(groupedCatalog, id: \.year) { group in
                Section(String(group.year)) {
                    ForEach(group.entries) { entry in
                        catalogRow(entry)
                    }
                }
            }

            Section {
                Text(String(localized: "anp.week.verification"))
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
        }
        .onAppear {
            if anp.catalog.isEmpty { anp.loadCatalog() }
        }
        .historicalWeekConfirmation($pending) { entry in
            guard anp.catalog.contains(entry), !anp.isLoadingCatalog else { return }
            if downloadOnly { anp.download(entry) } else { anp.select(entry) }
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

    private var groupedCatalog: [(year: Int, entries: [AnpSurveyCatalogEntry])] {
        var groups: [Int: [AnpSurveyCatalogEntry]] = [:]
        for entry in anp.catalog { groups[entry.week.endYear, default: []].append(entry) }
        return groups.keys.sorted(by: >).map { year in (year: year, entries: groups[year] ?? []) }
    }

    private func downloadedRow(_ manifest: AnpWeekManifest) -> some View {
        let active = manifest.week == anp.displayWeek
        let stationText: String
        if let scope = manifest.stationScope {
            stationText = String(localized: "anp.week.station_price_count", defaultValue: "Station prices: \(manifest.stationRowCount.formatted()) (\(scope.rawValue))")
        } else {
            stationText = String(localized: "anp.week.no_station_prices")
        }
        let downloadedAt = Date(timeIntervalSince1970: TimeInterval(manifest.downloadedAtEpochSeconds))
        return Button {
            anp.useStoredWeek(manifest.week)
        } label: {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(AnpWeekText.range(manifest.week)).font(.subheadline.bold())
                    Text(String(localized: "anp.week.row_summary", defaultValue: "Averages: \(manifest.averageRowCount.formatted()) · \(stationText)"))
                        .font(.caption)
                    Text(String(localized: "anp.week.transfer_summary", defaultValue: "Downloaded \(AnpWeekText.age(since: downloadedAt)) · \(AnpWeekText.bytes(manifest.downloadedBytes)) transferred"))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                    if manifest.quarantinedRowCount > 0 {
                        Text(String(localized: "anp.week.quarantined_rows", defaultValue: "Rows skipped due to unknown labels: \(manifest.quarantinedRowCount.formatted())"))
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                    }
                }
                Spacer()
                if active {
                    Image(systemName: "checkmark.circle.fill").foregroundStyle(Color.accentColor)
                }
            }
        }
        .buttonStyle(.plain)
        .disabled(anp.isSyncing)
    }

    private func catalogRow(_ entry: AnpSurveyCatalogEntry) -> some View {
        let downloaded = anp.manifest(for: entry)
        let syncing = anp.syncingWeekId == entry.week.id
        return VStack(alignment: .leading, spacing: 4) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(AnpWeekText.range(entry.week)).font(.subheadline)
                    if let published = entry.publishedOnIso {
                        Text(String(localized: "android.week_picker_updated_at", defaultValue: "Updated \(AnpWeekText.day(published))"))
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                    }
                }
                Spacer()
                if syncing {
                    ProgressView()
                } else if downloaded != nil {
                    Label(String(localized: "android.week_picker_downloaded_tag"), systemImage: "checkmark.circle")
                        .font(.caption)
                        .foregroundStyle(Color.accentColor)
                }
            }
            if let note = entry.operationalNote {
                Text(String(localized: "android.week_picker_operational_note", defaultValue: "Note: \(note)"))
                    .font(.caption2)
                    .foregroundStyle(.orange)
            }
            HStack {
                Button(String(localized: "anp.week.use")) { request(entry) }
                    .buttonStyle(.borderedProminent)
                    .tint(AbastevoTheme.accentLight)
                if downloaded == nil {
                    Button(String(localized: "anp.week.download_only")) { request(entry, onlyDownload: true) }
                        .buttonStyle(.abastevoOutlined)
                }
            }
            .font(.caption)
            .disabled(anp.isSyncing || app.isOfflineSimulation)
        }
        .padding(.vertical, 2)
    }
}

public struct PriceHistorySheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        NavigationStack {
            AnpHistoryContent(app: viewModel, anp: viewModel.anpSurvey)
                .navigationTitle(String(localized: "android.history_title"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(String(localized: "android.feed_close")) { dismiss() }
                    }
                }
        }
    }
}

struct AnpHistoryContent: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    @State private var fuel: FuelProduct = .gasolineRegular
    @State private var history: AnpCityHistory?
    @State private var isLoading = true
    @State private var selectedWeekId: String?

    var body: some View {
        List {
            Section {
                if app.isOfflineSimulation {
                    Label(String(localized: "anp.history.offline"), systemImage: "wifi.slash")
                        .font(.caption)
                }
                Picker(String(localized: "android.history_fuel_product_label"), selection: $fuel) {
                    ForEach(AnpOfficialRules.productDisplayOrder) { product in
                        Text(product.localizedName).tag(product)
                    }
                }
                Text(app.selectedMunicipality?.displayTitle ?? String(localized: "android.feed_choose_city"))
                    .font(.headline)
            }
            if isLoading {
                Section { ProgressView() }
            } else if app.selectedMunicipality == nil {
                Section {
                    Button(String(localized: "android.feed_choose_city")) { app.activeSheet = .locationPicker }
                }
            } else {
                switch history {
                case .available(let entries):
                    Section(String(localized: "anp.history.weekly_average")) {
                        AnpTrendBars(entries: entries, selectedWeekId: $selectedWeekId)
                            .frame(height: 140)
                        if let selected = entries.first(where: { $0.week.id == selectedWeekId }) {
                            Text("\(AnpWeekText.compact(selected.week)): \(selected.averageMilli.map { AnpPriceRounding.formatBrl(milli: $0, locale: .current) } ?? "—")")
                                .font(.caption.bold())
                        }
                    }
                    Section(String(localized: "anp.week.weeks")) {
                        ForEach(entries) { entry in
                            HStack {
                                Text(AnpWeekText.compact(entry.week))
                                Spacer()
                                Text(entry.averageMilli.map { AnpPriceRounding.formatBrl(milli: $0, locale: .current) } ?? String(localized: "anp.history.price_unavailable"))
                                    .font(.headline)
                            }
                        }
                    }
                case .insufficient(let weeks):
                    Section {
                        Text(String(localized: "anp.history.insufficient", defaultValue: "History requires at least two downloaded weeks for this fuel and city. Available: \(weeks.formatted())."))
                            .foregroundStyle(.secondary)
                        Button(String(localized: "anp.history.more_weeks")) { app.activeSheet = .weekPicker }
                    }
                case nil:
                    Section { Text(String(localized: "anp.history.unavailable")).foregroundStyle(.secondary) }
                }
            }
            Section {
                if let url = URL(string: OfficialAnpAverage.anpOfficialSourceUrl) {
                    Link(String(localized: "anp.history.source"), destination: url)
                        .font(.caption)
                }
            }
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
}

/// Android `PriceHistoryTrendChart`: oldest to newest bars, tap to read a week.
struct AnpTrendBars: View {
    let entries: [AnpCityHistoryEntry]
    @Binding var selectedWeekId: String?

    var body: some View {
        let ordered = entries.filter { $0.averageMilli != nil }.sorted { $0.week.startIso < $1.week.startIso }
        let fractions = AnpOfficialRules.trendBarFractions(ordered.compactMap(\.averageMilli))
        GeometryReader { proxy in
            HStack(alignment: .bottom, spacing: 6) {
                ForEach(Array(ordered.enumerated()), id: \.element.id) { index, entry in
                    let fraction = index < fractions.count ? fractions[index] : 0.15
                    RoundedRectangle(cornerRadius: 4)
                        .fill(AbastevoTheme.accentLight.opacity(selectedWeekId == nil || selectedWeekId == entry.week.id ? 1.0 : 0.45))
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
                .font(.headline)
            switch state {
            case .loading:
                ProgressView()
            case .unavailable:
                Text(viewModel.isOfflineSimulation
                     ? String(localized: "anp.station_history.offline")
                     : String(localized: "anp.station_history.unavailable"))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            case .loaded:
                if entries.isEmpty {
                    Text(String(localized: "anp.station_history.empty"))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
                ForEach(entries) { entry in
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(AnpWeekText.compact(entry.surveyWeek)).font(.subheadline)
                            Text(String(localized: "anp.station_history.collected", defaultValue: "Collected on \(AnpWeekText.day(entry.collectedOn))"))
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                        }
                        Spacer()
                        Text(AbastevoTheme.formatBrlMilli(entry.amountMilli))
                            .font(.subheadline.bold())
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

struct NearbyRadiusPicker: View {
    @AppStorage("stations.nearby.radius.km") private var radius = 3

    var body: some View {
        Picker(String(localized: "android.settings_nearest_station_radius"), selection: Binding(
            get: { NearbySurveyRule.radii.contains(radius) ? radius : 3 },
            set: { radius = $0 }
        )) {
            ForEach(NearbySurveyRule.radii, id: \.self) { km in
                Text(Measurement(value: Double(km), unit: UnitLength.kilometers)
                    .formatted(.measurement(width: .abbreviated, usage: .asProvided))).tag(km)
            }
        }
    }
}

@MainActor
private struct OfficialStationList: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    let product: FuelProduct
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @AppStorage("stations.nearby.radius.km") private var radius = 3
    @State private var query = ""
    @State private var limit = 30
    @State private var details: StationRecord?
    @State private var route: StationRecord?
    @State private var pending: UUID?
    @State private var issue: String?

    private struct Scope: Equatable {
        let owner: MapStationRoute.LocationRequest?
        let city: Municipality?
        let week: String?
        let radius: Int
        let offline: Bool
    }

    private var scope: Scope {
        Scope(
            owner: app.mapLocationRequest, city: app.selectedMunicipality, week: anp.displayWeek?.id,
            radius: NearbySurveyRule.radii.contains(radius) ? radius : 3,
            offline: app.isOfflineSimulation || app.snapshot.apiEnvironment == .preview
        )
    }

    var body: some View {
        NavigationStack {
            List {
                Section {
                    SourceTrustBadge(isOfficial: true, label: "ANP")
                    if let city = scope.city { Text(city.displayTitle).font(.headline) }
                    if let week = anp.displayWeek { Text(AnpWeekText.range(week)).font(.subheadline) }
                    AnpSyncStatusView(anp: anp)
                }
                if let city = scope.city, anp.displayManifest != nil {
                    if anp.needsStationDetail {
                        Section {
                            Text(String(localized: "android.stations_download_prompt"))
                            Button(String(localized: "android.stations_download_action")) {
                                anp.loadStationDetail(for: city, explicit: true)
                            }
                            .disabled(anp.isSyncing || anp.isLoadingCatalog || scope.offline)
                            if scope.offline { Text(String(localized: "anp.sync.offline")) }
                        }
                    } else if anp.readingStations {
                        ProgressView()
                    } else {
                        stationRows(city: city)
                    }
                } else {
                    Text(String(localized: "anp.week.average_unavailable"))
                }
            }
            .searchable(text: $query, prompt: Text(String(localized: "android.stations_search_placeholder")))
            .navigationTitle(product.localizedName)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.feed_close")) { dismiss() }
                }
            }
        }
        .onChange(of: query) { _, _ in limit = 30 }
        .onChange(of: scope) { _, _ in
            cancelLookup()
            limit = 30
            route = nil
            details = nil
        }
        .onChange(of: anp.displayStations) { _, _ in cancelLookup() }
        .onChange(of: phase) { _, state in if state == .background { cancelLookup() } }
        .onDisappear { cancelLookup() }
        .sheet(item: $details) { StationDetailSheetView(viewModel: app, station: $0) }
        .sheet(item: $route) { NativeRouteSheetView(viewModel: app, station: $0) }
        .task(id: pending) {
            guard let token = pending else { return }
            await nearest(token, in: scope)
        }
    }

    @ViewBuilder
    private func stationRows(city: Municipality) -> some View {
        let rows = NearbySurveyRule.prices(anp.displayStations, city: city, product: product)
        let shown = NearbySurveyRule.filtered(rows, query: query)
        if rows.isEmpty {
            Text(String(localized: "android.stations_empty"))
        } else {
            Section {
                NearbyRadiusPicker()
                if scope.offline { Text(String(localized: "stations.nearby.cached")).font(.caption) }
                if pending != nil {
                    HStack {
                        ProgressView()
                        Button(String(localized: "android.action_cancel")) { cancelLookup() }
                    }
                } else {
                    Button { pending = UUID() } label: {
                        Label(String(localized: "android.stations_nearest_action"), systemImage: "location.circle")
                            .frame(minHeight: 48)
                    }
                    .disabled(scope.owner == nil)
                }
                if let issue { Text(issue).font(.subheadline) }
            }
            Section {
                Text(String(localized: "android.stations_sort_by_price")).font(.subheadline)
                Text(String(localized: "anp.week.station_count", defaultValue: "Stations: \(shown.count.formatted())"))
                if shown.isEmpty {
                    Text(String(format: String(localized: "android.stations_search_no_match"), query))
                }
                ForEach(Array(shown.prefix(limit).enumerated()), id: \.offset) { _, row in
                    Button {
                        cancelLookup()
                        details = seed(row, city: city)
                    } label: {
                        VStack(alignment: .leading, spacing: 5) {
                            Text(row.displayName).font(.headline)
                            Text(AnpPriceRounding.formatBrl(milli: row.priceMilli, locale: .current) + " / " + product.shortUnitLabel)
                                .font(.title3.bold())
                            if !row.address.isEmpty { Text(row.address).font(.subheadline) }
                            if let brand = row.brand {
                                Text(String(format: String(localized: "android.stations_brand_label"), brand)).font(.caption)
                            }
                            if let date = row.collectedOnIso {
                                Text(String(format: String(localized: "android.stations_collected_at_label"), date)).font(.caption)
                            } else {
                                Text(String(localized: "android.station_detail_unknown_date")).font(.caption)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityElement(children: .combine)
                }
                if shown.count > limit {
                    Button(String(localized: "android.server_stations_load_more")) { limit += 30 }
                }
            }
        }
    }

    private func localMatches(_ row: AnpStationWeekPrice, city: Municipality) -> [StationRecord] {
        guard let key = BrazilianCNPJ.normalized(row.cnpj) else { return [] }
        return app.stations.filter {
            $0.municipalityCode == city.ibgeCode && BrazilianCNPJ.normalized($0.cnpj) == key
        }
    }

    private func seed(_ row: AnpStationWeekPrice, city: Municipality) -> StationRecord {
        let local = localMatches(row, city: city)
        if local.count == 1, let match = local.first { return match }
        // A legacy identity has no location. The dossier checks the CNPJ before allowing any action.
        return StationRecord(
            id: row.cnpj, cnpj: row.cnpj, name: row.displayName, brand: row.brand ?? "",
            address: row.address, neighborhood: "", municipalityCode: city.ibgeCode,
            latitude: 0, longitude: 0, pinTier: .cityCentroid, officialPricesMilli: [:],
            officialDateLabel: "", communityObservations: []
        )
    }

    private func cancelLookup() {
        pending = nil
        issue = nil
    }

    private func nearest(_ token: UUID, in context: Scope) async {
        guard let city = context.city, context.owner != nil, !Task.isCancelled else { return }
        defer { if pending == token { pending = nil } }
        issue = nil
        let rows = NearbySurveyRule.prices(anp.displayStations, city: city, product: product)
        let unavailable = String(localized: "android.stations_nearest_failed")
        var matches: [(AnpStationWeekPrice, StationRecord)] = []
        for row in NearbySurveyRule.candidates(rows) {
            guard !Task.isCancelled, context == scope, pending == token else { return }
            guard let cnpj = BrazilianCNPJ.normalized(row.cnpj) else { continue }
            let cached = localMatches(row, city: city)
            if cached.count > 1 { continue }
            let station: StationRecord
            if let local = cached.first, MapStationRoute.pin(for: local) != nil {
                station = local
            } else if !context.offline {
                do {
                    let client = try app.socialReadClient()
                    station = try await client.fetchStationDossier(.legacyCNPJ(cnpj)).station
                } catch HttpClientError.httpStatus(404, _) {
                    continue
                } catch {
                    guard !Task.isCancelled, context == scope, pending == token else { return }
                    issue = unavailable
                    return
                }
            } else {
                continue
            }
            guard station.municipalityCode == city.ibgeCode, MapStationRoute.pin(for: station) != nil else { continue }
            matches.append((row, station))
        }
        guard !Task.isCancelled, context == scope, pending == token else { return }
        guard !matches.isEmpty else { issue = String(localized: "map.route.destination_unverified"); return }
        let point = await app.requestRouteOrigin()
        guard !Task.isCancelled, context == scope, pending == token, phase == .active else { return }
        guard let point else {
            issue = app.isRouteLocationAuthorized
                ? String(localized: "android.stations_nearest_no_fix")
                : String(localized: "android.stations_nearest_needs_location")
            return
        }
        let distances = matches.map { row, station in
            NearbySurveyRule.PriceDistance(
                cnpj: row.cnpj, milli: row.priceMilli,
                metres: station.distanceKm(fromLat: point.latitude, fromLon: point.longitude) * 1000
            )
        }
        guard let result = NearbySurveyRule.winner(distances, radiusKm: context.radius),
              let selection = matches.first(where: { $0.0.cnpj == result.cnpj }) else {
            issue = String(localized: "stations.nearby.no_match")
            return
        }
        route = selection.1
    }
}
