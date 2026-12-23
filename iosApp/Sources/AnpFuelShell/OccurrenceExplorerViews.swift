import SwiftUI
import AnpFuelCore

/// Enforcement actions that ANP published, block by block as Android's `OccurrenceExplorerScreen`. The list of stations
/// and the period filter are extra on iPhone.
@MainActor
struct OfficialOccurrenceExplorerView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @State private var filter = OccurrenceFilter()
    @State private var showingFilters = false
    @State private var mode = Mode.records
    @State private var showsTimeline = false
    @State private var records: [OfficialOccurrence] = []
    @State private var stations: [OccurrenceStation] = []
    @State private var coverage: OccurrenceCoverage?
    @State private var stationCoverage: OccurrenceStationCoverage?
    @State private var lease: QualityLease?
    @State private var cursor: String?
    @State private var stale = false
    @State private var loading = false
    @State private var failure: QualityReadError?
    @State private var generation = UUID()
    @State private var loadedRequest: Request?

    init(viewModel: AppStateViewModel, initialFilter: OccurrenceFilter = OccurrenceFilter()) {
        self.viewModel = viewModel
        _filter = State(initialValue: initialFilter)
    }

    private enum Mode: Hashable { case records, stations }

    private struct Request: Equatable {
        let scope: QualityReadScope
        let offline: Bool
        let mode: Mode
        let filter: OccurrenceFilter
    }

    private var request: Request {
        Request(scope: viewModel.officialQualityScope, offline: viewModel.isOfflineSimulation, mode: mode, filter: filter)
    }

    private var isCurrent: Bool { loadedRequest == request }
    private var notice: OccurrenceNotice? {
        OccurrenceNotice(
            failure: failure, isSourceAvailable: lease?.available, hasRecords: !records.isEmpty || !stations.isEmpty, isLoading: loading
        )
    }

    var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                status
                controls
                if isCurrent { results }
            }
            .rootPageTitle(String(localized: "android.occurrence_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { PageBackButton { dismiss() } }
            }
            .task(id: request) { await load() }
            .refreshable { await load() }
            .sheet(isPresented: $showingFilters) {
                OccurrenceFilterView(initial: filter, stationList: mode == .stations) { filter = $0 }
            }
        }
    }

    private var status: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(String(localized: "android.occurrence_no_guilt")).font(.bodyMedium)
            if loading && (cursor == nil || !isCurrent) {
                ProgressView().progressViewStyle(.linear).accessibilityLabel(String(localized: "android.a11y_loading"))
            }
            if isCurrent {
                if notice == .unavailable || notice == .unsupportedFilter {
                    Text(notice == .unsupportedFilter ? String(localized: "android.occurrence_unsupported_filter")
                         : String(localized: "android.occurrence_unavailable"))
                    Button(String(localized: "android.occurrence_retry")) { Task { await load(after: cursor) } }
                        .buttonStyle(.abastevoOutlined)
                }
                if stale { Text(String(localized: "android.occurrence_stale")).foregroundStyle(AbastevoTheme.error(scheme)) }
                counts
            }
        }
    }

    @ViewBuilder private var counts: some View {
        if let coverage {
            Text(String(localized: "android.occurrence_coverage",
                        defaultValue: "\(coverage.observations) records in \(coverage.cases) documents"))
                .font(.titleMedium)
        }
        if let stationCoverage {
            Text(String(localized: "quality.occurrences.station_coverage",
                        defaultValue: "\(stationCoverage.stations.formatted()) associated stations · \(stationCoverage.records.formatted()) records"))
                .font(.titleMedium)
        }
        if let lease, !lease.edition.isEmpty {
            Text(lease.edition).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    private var controls: some View {
        FlowRow {
            Button(String(localized: "android.occurrence_filter_type")) { showingFilters = true }
                .buttonStyle(.abastevoOutlined)
            PillButton(title: String(localized: "android.occurrence_timeline"), selected: showsTimeline && mode == .records) {
                showsTimeline = mode == .stations || !showsTimeline
                mode = .records
            }
            PillButton(title: String(localized: "quality.occurrences.stations"), selected: mode == .stations) {
                mode = mode == .stations ? .records : .stations
                // The list of stations knows no subject.
                if mode == .stations { filter.subject = nil }
            }
            if filter != OccurrenceFilter() {
                Button(String(localized: "android.occurrence_clear")) { filter = OccurrenceFilter() }
                    .buttonStyle(.abastevoOutlined)
            }
        }
    }

    @ViewBuilder private var results: some View {
        if notice == .empty {
            Text(String(localized: "android.occurrence_empty"))
        }
        if mode == .stations {
            stationSection
        } else if showsTimeline {
            section(title: String(localized: "android.occurrence_company_section"), company: true)
            section(title: String(localized: "android.occurrence_global_section"), company: false)
        } else {
            ForEach(records) { item in card(item) }
        }
        if let cursor {
            Button { Task { await load(after: cursor) } } label: {
                if loading { ProgressView() } else { Text(String(localized: "quality.occurrences.more")) }
            }
            .disabled(loading)
        }
    }

    @ViewBuilder private func section(title: String, company: Bool) -> some View {
        let items = records.filter { $0.isCompanyShaped == company }.sorted { $0.documentDay > $1.documentDay }
        if !items.isEmpty {
            Text(title).font(.titleMedium).accessibilityAddTraits(.isHeader)
            ForEach(items) { item in card(item) }
        }
    }

    private func card(_ item: OfficialOccurrence) -> some View {
        NavigationLink {
            OccurrenceRecordView(viewModel: viewModel, id: item.id, revision: lease?.revisionId)
        } label: {
            OccurrenceRow(record: item)
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder private var stationSection: some View {
        if !stations.isEmpty {
            VStack(alignment: .leading, spacing: 16) {
                Text(String(localized: "android.occurrence_company_note")).font(.bodySmall)
                ForEach(stations) { station in
                    FormCard(spacing: 4) {
                        Text(station.displayName).font(.titleMedium)
                        Text([station.municipality, station.state].compactMap { $0 }.joined(separator: ", "))
                            .foregroundStyle(.secondary)
                        Text(String(localized: "quality.occurrences.records_count",
                                    defaultValue: "Records: \(station.recordCount.formatted())"))
                    }
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }

    private func load(after: String? = nil) async {
        let current = request
        if after != nil && (loading || loadedRequest != current) { return }
        let ticket = UUID()
        generation = ticket
        if loadedRequest != current {
            records = []
            stations = []
            coverage = nil
            stationCoverage = nil
            lease = nil
            cursor = nil
            stale = false
        }
        loadedRequest = current
        failure = nil
        loading = true
        defer { if generation == ticket { loading = false } }
        let reader = viewModel.officialQualityReader
        let pinned = after == nil ? nil : lease?.revisionId
        do {
            switch current.mode {
            case .records:
                let page = try await reader.occurrences(filter: current.filter, revision: pinned, cursor: after)
                let counts: OccurrenceCoverage?
                if after == nil && page.lease?.available == true {
                    counts = try? await reader.occurrenceCoverage(revision: page.lease?.revisionId)
                } else {
                    counts = coverage
                }
                guard !Task.isCancelled, generation == ticket, current == request else { return }
                let old = after == nil ? [] : records
                let existing = Set(old.map(\.id))
                records = old + page.items.filter { !existing.contains($0.id) }
                coverage = counts?.lease.revisionId == page.lease?.revisionId ? counts : nil
                cursor = page.nextCursor
                lease = page.lease
                stale = page.stale || (after != nil && stale)
            case .stations:
                let page = try await reader.occurrenceStations(filter: current.filter, revision: pinned, cursor: after)
                let counts: OccurrenceStationCoverage?
                if after == nil && page.lease?.available == true {
                    counts = try? await reader.occurrenceStationCoverage(revision: page.lease?.revisionId)
                } else {
                    counts = stationCoverage
                }
                guard !Task.isCancelled, generation == ticket, current == request else { return }
                let old = after == nil ? [] : stations
                let existing = Set(old.map(\.id))
                stations = old + page.items.filter { !existing.contains($0.id) }
                stationCoverage = counts?.lease.revisionId == page.lease?.revisionId ? counts : nil
                cursor = page.nextCursor
                lease = page.lease
                stale = page.stale || (after != nil && stale)
            }
        } catch {
            guard !Task.isCancelled, generation == ticket, current == request else { return }
            failure = error as? QualityReadError ?? .unavailable
            if failure == .disabled {
                records = []
                stations = []
                coverage = nil
                stationCoverage = nil
                lease = nil
                cursor = nil
            }
            stale = !records.isEmpty || !stations.isEmpty
        }
    }
}

private struct OccurrenceFilterView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    @State private var draft: OccurrenceFilter
    @State private var fromDay: String
    @State private var toDay: String
    let stationList: Bool
    let apply: (OccurrenceFilter) -> Void

    init(initial: OccurrenceFilter, stationList: Bool, apply: @escaping (OccurrenceFilter) -> Void) {
        self.stationList = stationList
        self.apply = apply
        _draft = State(initialValue: initial)
        _fromDay = State(initialValue: initial.fromDay ?? "")
        _toDay = State(initialValue: initial.toDay ?? "")
    }

    /// The states that Android offers, plus the one that is chosen now.
    private var states: [BrazilianState?] {
        let common: [BrazilianState?] = [nil, .SP, .RJ, .DF]
        return common.contains(draft.state) ? common : common + [draft.state]
    }

    var body: some View {
        ContributionSheet(title: String(localized: "android.occurrence_filter_type")) {
            Text(String(localized: "android.occurrence_filter_uf"))
            FlowRow {
                ForEach(states, id: \.self) { state in
                    PillButton(title: state?.rawValue ?? Self.country, selected: draft.state == state) { draft.state = state }
                }
                otherStates
            }
            Text(String(localized: "android.occurrence_filter_segment"))
            FlowRow {
                ForEach(Self.segments, id: \.self) { segment in
                    PillButton(title: Self.label(segment), selected: draft.segment == segment) { draft.segment = segment }
                }
            }
            if !stationList {
                Text(String(localized: "android.occurrence_filter_kind"))
                FlowRow {
                    ForEach([nil] + OccurrenceSubject.allCases.map(Optional.some), id: \.self) { subject in
                        PillButton(title: subject?.label ?? String(localized: "android.occurrence_all"), selected: draft.subject == subject) {
                            draft.subject = subject
                        }
                    }
                }
            }
            Text(String(localized: "android.occurrence_filter_period"))
            FormField(String(localized: "quality.occurrences.from_day"), text: $fromDay).keyboardType(.numbersAndPunctuation)
            FormField(String(localized: "quality.occurrences.to_day"), text: $toDay).keyboardType(.numbersAndPunctuation)
            HStack(spacing: 8) {
                Button(String(localized: "android.occurrence_clear")) { finish(OccurrenceFilter()) }.buttonStyle(.abastevoWideOutlined)
                Button(String(localized: "android.occurrence_apply")) {
                    draft.fromDay = fromDay.isEmpty ? nil : fromDay
                    draft.toDay = toDay.isEmpty ? nil : toDay
                    finish(draft)
                }
                .buttonStyle(.abastevoWideFilled)
            }
        }
    }

    private static let country = "BR"
    private static let segments: [String?] = [nil, "Revenda de Combustíveis", "Revenda de GLP"]

    private static func label(_ segment: String?) -> String {
        switch segment {
        case "Revenda de Combustíveis"?: return String(localized: "quality.occurrences.fuel_retail")
        case "Revenda de GLP"?: return String(localized: "quality.occurrences.lpg_retail")
        default: return String(localized: "android.occurrence_all")
        }
    }

    private var otherStates: some View {
        Menu {
            Picker(String(localized: "android.occurrence_filter_uf"), selection: $draft.state) {
                Text(String(localized: "android.occurrence_all")).tag(nil as BrazilianState?)
                ForEach(BrazilianState.allCases) { state in Text(state.rawValue).tag(Optional(state)) }
            }
        } label: {
            AbIcon("more_vert")
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
        }
        .accessibilityLabel(String(localized: "android.occurrence_filter_uf"))
    }

    private func finish(_ filter: OccurrenceFilter) {
        apply(filter)
        dismiss()
    }
}

private extension OccurrenceSubject {
    var label: String {
        switch self {
        case .company: return String(localized: "quality.occurrences.subject_company")
        case .personal: return String(localized: "quality.occurrences.subject_personal")
        case .other: return String(localized: "quality.occurrences.subject_other")
        }
    }
}

private extension OfficialOccurrence {
    var place: String {
        let known = [municipality, uf].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
        return known.isEmpty ? String(localized: "android.quality_unknown") : known
    }

    var dayLine: String {
        let date = QualityDisplay.date(documentDay)
        return String(localized: "android.occurrence_document_day", defaultValue: "Document date: \(date)")
    }
}

private struct OccurrenceRow: View {
    @Environment(\.colorScheme) private var scheme
    let record: OfficialOccurrence

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(String(localized: "android.occurrence_action_label")).font(.titleMedium)
            if !record.result.isEmpty { Text(record.result).font(.bodyMedium).lineLimit(2) }
            Text(record.dayLine).font(.bodySmall)
            Text(record.place).font(.bodySmall)
        }
        .multilineTextAlignment(.leading)
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

@MainActor
private struct OccurrenceRecordView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let id: String
    let revision: String?
    @State private var detail: OfficialOccurrenceDetail?
    @State private var failed = false

    var body: some View {
        CardPage {
            if let detail {
                content(detail.record)
                if detail.stale { Text(String(localized: "android.occurrence_stale")).foregroundStyle(AbastevoTheme.error(scheme)) }
                Text(String(localized: "android.occurrence_no_guilt")).font(.bodySmall)
            } else if failed {
                Text(String(localized: "android.occurrence_unavailable"))
            } else {
                ProgressView().progressViewStyle(.linear).accessibilityLabel(String(localized: "android.a11y_loading"))
            }
        }
        .pageTitle(String(localized: "android.occurrence_detail_title"))
        .task(id: viewModel.officialQualityScope) {
            detail = nil
            failed = false
            let scope = viewModel.officialQualityScope
            let loaded = try? await viewModel.officialQualityReader.occurrence(id: id, revision: revision)
            guard !Task.isCancelled, viewModel.officialQualityScope == scope else { return }
            detail = loaded
            failed = loaded == nil
        }
    }

    @ViewBuilder private func content(_ record: OfficialOccurrence) -> some View {
        Text(String(localized: "android.occurrence_action_label")).font(.titleLarge).accessibilityAddTraits(.isHeader)
        if !record.result.isEmpty { Text(record.result).font(.bodyLarge) }
        Group {
            Text(record.dayLine)
            if !record.procedure.isEmpty { Text(record.procedure) }
            Text(record.place)
            if let segment = record.segment, !segment.isEmpty { Text(segment) }
        }
        .font(.bodyMedium)
        Group {
            Text(record.documentNumber)
            Text(record.evidenceRef).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .font(.bodySmall)
        .textSelection(.enabled)
    }
}
