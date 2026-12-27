import SwiftUI
import AnpFuelCore

/// Survey weeks, as a sheet over a tab or as a page inside another one. Choosing a week closes it; downloading does not.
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
                    refresh
                }
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(.horizontal, 16)
                .padding(.top, 24)
                AnpWeekPickerContent(app: viewModel, anp: viewModel.anpSurvey, chosen: { dismiss() })
            }
            .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
            .weekDownloadDialog(viewModel.anpSurvey)
            .presentationDetents([.medium, .large])
            .presentationDragIndicator(.visible)
            .presentationCornerRadius(28)
        } else {
            NavigationStack {
                AnpWeekPickerContent(app: viewModel, anp: viewModel.anpSurvey, chosen: { dismiss() })
                    .rootPageTitle(String(localized: "android.week_picker_title"))
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) { PageBackButton { dismiss() } }
                        ToolbarItem(placement: .primaryAction) { refresh }
                    }
            }
            .weekDownloadDialog(viewModel.anpSurvey)
        }
    }

    private var refresh: some View {
        Button { viewModel.anpSurvey.loadCatalog() } label: {
            AbIcon("refresh").frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
        }
        .accessibilityLabel(String(localized: "anp.week.refresh_list"))
    }
}

struct AnpWeekPickerContent: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    /// The person chose a week and the app shows it now.
    let chosen: () -> Void
    /// Chosen while it still has to be downloaded.
    @State private var awaited: AnpSurveyWeekRef?
    @State private var asked = SurveyWeekRequest()

    var body: some View {
        VStack(spacing: 0) {
            if !anp.catalog.isEmpty || anp.isLoadingCatalog {
                latestButton.padding(.horizontal, 16).padding(.top, 8).padding(.bottom, 12)
            }
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    status
                    WeekContentsCard()
                    if groupedWeeks.isEmpty, anp.isLoadingCatalog { WeekListSkeleton() }
                    LongRows(spacing: 10) {
                        ForEach(groupedWeeks, id: \.year) { group in
                            Text(String(group.year))
                                .font(.titleSmallBold)
                                .padding(.leading, 4)
                                .padding(.top, 8)
                                .accessibilityAddTraits(.isHeader)
                            ForEach(group.weeks) { row in card(row) }
                        }
                    }
                    footer
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.bottom, 16)
            }
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .onAppear {
            if anp.catalog.isEmpty { anp.loadCatalog() }
        }
        .onChange(of: anp.isSyncing) { _, running in
            guard !running else { return }
            asked.finished(failed: anp.syncError != nil)
            if let awaited, anp.activeWeekId == awaited.id, anp.isInUse(awaited) { chosen() }
            awaited = nil
        }
    }

    private var latestButton: some View {
        Button { if let latest = anp.catalog.first { select(latest) } } label: {
            IconLabel(title: String(localized: "android.week_picker_latest"), icon: "update")
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(anp.catalog.isEmpty || anp.isSyncing || app.isOfflineSimulation)
    }

    @ViewBuilder
    private var status: some View {
        if let error = anp.catalogError, !anp.isLoadingCatalog {
            ErrorStateView(message: error) { anp.loadCatalog() }
        } else if let error = anp.syncError, !anp.isSyncing {
            ErrorStateView(message: error, retry: retry)
        } else if anp.newWeekInTransfer == nil {
            AnpSyncStatusView(anp: anp, showVerification: true)
        }
        if anp.isLoadingCatalog, !groupedWeeks.isEmpty {
            DownloadBar(fraction: nil).accessibilityLabel(String(localized: "anp.week.loading"))
        }
    }

    private var footer: some View {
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

    // MARK: Weeks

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

    private func card(_ row: WeekRow) -> some View {
        WeekCard(
            row: row, isLatest: row.entry != nil && row.entry == anp.catalog.first, isShown: anp.isInUse(row.week),
            canDownload: !app.isOfflineSimulation, use: { use(row) },
            download: { if let entry = row.entry { request(entry, onlyDownload: true) } }
        )
        .contextMenu {
            if row.manifest != nil {
                Button(role: .destructive) { anp.delete(weekId: row.week.id) } label: {
                    Text(String(localized: "android.map_downloads_delete"))
                }
            }
        }
        .disabled(anp.isSyncing)
    }

    /// Starts at once, also for an older week. Only the first setup asks before it.
    private func request(_ entry: AnpSurveyCatalogEntry, onlyDownload: Bool) {
        guard !anp.isLoadingCatalog, !anp.isSyncing else { return }
        if onlyDownload {
            asked.ask(entry, downloadOnly: true)
            anp.download(entry)
        } else {
            select(entry)
        }
    }

    private func retry() {
        switch asked.retry(in: anp.catalog) {
        case .download(let entry): request(entry, onlyDownload: true)
        case .select(let entry): request(entry, onlyDownload: false)
        case .checkLatest: Task { await anp.manualSync() }
        }
    }

    private func select(_ entry: AnpSurveyCatalogEntry) {
        asked.ask(entry, downloadOnly: false)
        awaited = entry.week
        anp.select(entry)
        closeIfShown(entry.week)
    }

    private func use(_ row: WeekRow) {
        // Averages that were published after the stations are still to be downloaded.
        if let manifest = row.manifest, manifest.hasAverages || row.entry?.summaryUrl == nil || app.isOfflineSimulation {
            asked.ask(row.entry, downloadOnly: false)
            anp.useStoredWeek(manifest.week)
            closeIfShown(manifest.week)
        } else if let entry = row.entry, !app.isOfflineSimulation {
            request(entry, onlyDownload: false)
        }
    }

    /// A week that is already here changes at once, or was the shown one all along.
    private func closeIfShown(_ week: AnpSurveyWeekRef) {
        guard !anp.isSyncing, anp.isInUse(week) else { return }
        awaited = nil
        chosen()
    }
}

/// One week of the ANP list, of this device, or both.
private struct WeekRow: Identifiable {
    let week: AnpSurveyWeekRef
    let entry: AnpSurveyCatalogEntry?
    let manifest: AnpWeekManifest?
    var id: String { week.id }
}

/// What a week can have: said once above the list. A row only says when one of the two is not out yet.
private struct WeekContentsCard: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(String(localized: "android.week_picker_contents_title")).font(.titleSmallBold)
            line("bar_chart", String(localized: "android.week_picker_weekly_summary_line"))
            line("local_gas_station", String(localized: "android.week_picker_station_detail_line"))
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private func line(_ icon: String, _ text: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            AbIcon(icon, size: 18)
            Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .accessibilityElement(children: .combine)
    }
}

/// White card of one week: a black badge when it is on the device, its date, and what a tap on the tag does.
private struct WeekCard: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    let row: WeekRow
    let isLatest: Bool
    let isShown: Bool
    let canDownload: Bool
    let use: () -> Void
    let download: () -> Void

    private var kept: Bool { row.manifest != nil }

    /// What the week has when ANP lists only one of its two files.
    private var onlyFile: String? {
        guard let entry = row.entry else { return nil }
        if entry.stationUrl == nil { return String(localized: "android.week_picker_only_averages") }
        return entry.summaryUrl == nil ? String(localized: "android.week_picker_only_stations") : nil
    }

    var body: some View {
        let line = typeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8)) : AnyLayout(HStackLayout(spacing: 12))
        VStack(alignment: .leading, spacing: 12) {
            line {
                Button(action: use) { week }
                    .buttonStyle(.plain)
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(isShown ? [.isButton, .isSelected] : .isButton)
                    .accessibilityHint(String(localized: "anp.week.use"))
                tag
            }
            if let onlyFile {
                Text(onlyFile).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            if let note = row.entry?.operationalNote { OperationalNoteBanner(note: note) }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private var week: some View {
        HStack(spacing: 12) {
            AbIcon("calendar_month", size: 20)
                .foregroundStyle(kept ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.primary(scheme))
                .frame(width: 40, height: 40)
                .background(kept ? AbastevoTheme.primary(scheme) : .clear, in: Circle())
                .overlay { if !kept { Circle().strokeBorder(AbastevoTheme.divider(scheme)) } }
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 8) {
                    Text(AnpWeekText.compact(row.week)).font(.titleMediumBold)
                    if isLatest {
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
            }
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .contentShape(Rectangle())
    }

    @ViewBuilder
    private var tag: some View {
        if kept {
            WeekTagLabel(title: String(localized: "android.week_picker_downloaded_tag"), icon: "check", filled: false)
                .accessibilityElement(children: .combine)
        } else if row.entry != nil {
            Button(action: download) {
                WeekTagLabel(title: String(localized: "android.week_picker_download_tag"), icon: "download", filled: true)
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(!canDownload)
        }
    }
}

private struct WeekTagLabel: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let icon: String
    let filled: Bool

    var body: some View {
        HStack(spacing: 4) {
            AbIcon(icon, size: 16)
            Text(title).font(.labelLarge).lineLimit(1).fixedSize()
        }
        .foregroundStyle(filled ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.primary(scheme))
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(filled ? AbastevoTheme.primary(scheme) : .clear, in: Capsule())
        .overlay { if !filled { Capsule().strokeBorder(AbastevoTheme.primary(scheme)) } }
    }
}

/// Takes the place of the list, piece by piece, so nothing moves when it arrives.
private struct WeekListSkeleton: View {
    var body: some View {
        SkeletonGroup {
            SkeletonBlock(width: 40, height: 20).padding(.leading, 4).padding(.top, 8)
            ForEach(0..<5, id: \.self) { _ in SkeletonCard(height: 74) }
        }
    }
}
