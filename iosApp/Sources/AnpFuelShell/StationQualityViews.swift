import SwiftUI
import AnpFuelCore

@MainActor
extension AppStateViewModel {
    var officialQualityScope: QualityReadScope {
        QualityReadScope(origin: snapshot.apiEnvironment.origin, accountId: currentAccountIdOrNil)
    }

    var officialQualityReader: QualityPublicReader {
        QualityPublicReader(client: publicClient, cache: qualityPublicCache,
                            scope: officialQualityScope, offline: isOfflineSimulation)
    }
}

/// The ANP quality programme for one station and fuel, block by block as Android's `QualityScreen`.
@MainActor
struct StationQualityView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    @State private var fuel: FuelProduct
    @State private var revision: String?
    @State private var summary: QualitySummary?
    @State private var assayPage: QualityPage<QualityAssay>?
    @State private var revisions: [QualityRevision] = []
    @State private var revisionCursor: String?
    @State private var loadedInput: Input?
    @State private var loadTicket = UUID()
    @State private var catalogTicket = UUID()
    @State private var failure = false
    @State private var stale = false
    @State private var loading = false
    @State private var catalogLoading = false
    @State private var catalogFailed = false
    @State private var detail: Detail?
    @State private var showPeriods = false

    private struct Input: Equatable {
        let scope: QualityReadScope
        let offline: Bool
        let selection: QualitySelection
    }

    private enum Detail: Identifiable {
        case sample(QualityAssay, revision: String, fuel: FuelProduct)
        case provenance(String)

        var id: String {
            switch self {
            case .sample(let assay, let revision, _): return revision + "/" + assay.sampleRef
            case .provenance(let revision): return revision
            }
        }
    }

    init(viewModel: AppStateViewModel, station: StationRecord, fuel: FuelProduct) {
        self.viewModel = viewModel
        self.station = station
        _fuel = State(initialValue: fuel)
    }

    private var input: Input {
        Input(scope: viewModel.officialQualityScope, offline: viewModel.isOfflineSimulation,
              selection: QualitySelection(stationId: station.id, fuel: fuel, revisionId: revision))
    }

    /// Nothing of another station, fuel or period shows while a new one is read.
    private var current: QualitySummary? { loadedInput == input ? summary : nil }

    var body: some View {
        CardPage(spacing: 16) {
            header
            FlowRow {
                ForEach(FuelProduct.allCases) { product in
                    PillButton(title: product.localizedName, selected: product == fuel) { fuel = product }
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel(String(localized: "android.vehicle_fuel_product_label"))
            VStack(alignment: .leading, spacing: 4) {
                Text(String(localized: "android.quality_score_unavailable")).font(.bodyMedium)
                if let current { summaryDetails(current) }
                Text(String(localized: "android.quality_aspect_note")).font(.bodySmall)
            }
            periods
            if let page = assayPage, current?.lease.available == true { assays(page) }
        }
        .pageTitle(String(localized: "android.quality_title"))
        .task(id: input) { await load() }
        .task(id: viewModel.officialQualityScope) { await loadRevisions() }
        .refreshable { await load() }
        .sheet(item: $detail) { item in
            NavigationStack {
                switch item {
                case .sample(let assay, let revision, let selectedFuel):
                    QualitySampleView(viewModel: viewModel, stationId: station.id, fuel: selectedFuel,
                                      revision: revision, ref: assay.sampleRef)
                case .provenance(let revision):
                    QualitySourceView(viewModel: viewModel, revision: revision)
                }
            }
            .presentationDetents([.medium, .large])
            .abastevoDefaults()
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(String(localized: "android.quality_note")).font(.bodyMedium)
            NavigationLink(String(localized: "android.quality_reports_entry")) {
                QualityReportScreen(viewModel: viewModel, target: QualityReportTarget(stationId: station.id, fuel: fuel))
            }
            .buttonStyle(.abastevoOutlined)
            if loading {
                ProgressView().progressViewStyle(.linear).accessibilityLabel(String(localized: "android.a11y_loading"))
            }
            if failure {
                Text(String(localized: "android.quality_unavailable"))
                Button(String(localized: "android.action_retry")) { Task { await load() } }
                    .buttonStyle(.abastevoOutlined)
                    .disabled(loading)
            }
            if let current, stale || current.stale {
                Text(String(localized: "android.quality_stale")).foregroundStyle(AbastevoTheme.error(scheme))
            }
        }
    }

    @ViewBuilder
    private var periods: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button(String(localized: "android.quality_periods")) { showPeriods.toggle() }
            if showPeriods {
                Button(String(localized: "android.quality_current")) { choose(nil) }.buttonStyle(.abastevoText).disabled(loading)
                if catalogFailed {
                    Text(String(localized: "android.quality_revisions_unavailable"))
                    Button(String(localized: "android.action_retry")) { Task { await loadRevisions() } }.buttonStyle(.abastevoText)
                }
                if catalogLoading { ProgressView().progressViewStyle(.linear) }
                ForEach(revisions) { item in
                    Button(item.edition + (item.isCurrentStream ? " • " + String(localized: "android.quality_current") : "")) { choose(item.id) }
                        .accessibilityAddTraits(item.id == revision ? .isSelected : [])
                        .disabled(!item.isSelectable || loading)
                }
                if revisionCursor != nil {
                    Button(String(localized: "android.quality_more_periods")) { Task { await loadRevisions(next: true) } }
                        .buttonStyle(.abastevoText)
                        .disabled(catalogLoading)
                }
            }
        }
    }

    private func choose(_ id: String?) {
        revision = id
        showPeriods = false
    }

    @ViewBuilder
    private func assays(_ page: QualityPage<QualityAssay>) -> some View {
        if page.items.isEmpty { Text(String(localized: "android.quality_empty")) }
        ForEach(page.items) { assay in
            if let revision = page.lease?.revisionId {
                Button {
                    detail = .sample(assay, revision: revision, fuel: fuel)
                } label: {
                    QualityAssayRow(assay: assay)
                        .padding(16)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(AbastevoTheme.cardBackground(scheme))
                        .abastevoCardOutline(AbastevoTheme.outline(scheme))
                }
                .buttonStyle(.plain)
            }
        }
        VStack(spacing: 0) {
            if let cursor = page.nextCursor {
                Button(String(localized: "android.quality_more_assays")) { Task { await load(cursor: cursor) } }
                    .buttonStyle(.abastevoWideFilled)
            }
            Button(String(localized: "android.quality_first_page")) { Task { await load() } }
        }
        .disabled(loading)
    }

    @ViewBuilder private func summaryDetails(_ result: QualitySummary) -> some View {
        if !result.lease.available {
            Text(String(localized: "android.quality_no_source"))
        } else {
            let edition = result.lease.edition
            let published = QualityDisplay.date(result.lease.publishedAt)
            Text(String(localized: "android.quality_edition", defaultValue: "Edition \(edition) · published \(published)"))
            if result.lease.isCurrentStream == false { Text(String(localized: "android.quality_historical")) }
            if let dimensions = result.sampleDimensions {
                ForEach(dimensions, id: \.fuelProduct) { item in dimension(item) }
            } else {
                Text(String(localized: "android.quality_pending_dimensions"))
            }
            ForEach(result.cells, id: \.conformity) { cell in
                Text(QualityDisplay.verdict(cell.conformity))
                let last = QualityDisplay.date(cell.lastObserved)
                Text(String(localized: "android.quality_assay_count", defaultValue: "\(cell.count) assays · last on \(last)"))
            }
            if let edition = result.lease.revisionId {
                Button(String(localized: "android.quality_source")) { detail = .provenance(edition) }.buttonStyle(.abastevoText)
            }
        }
    }

    @ViewBuilder private func dimension(_ item: QualityDimensions) -> some View {
        Text(String(localized: "android.quality_samples", defaultValue: "\(item.samples) samples · \(item.visits) visits")).font(.titleMedium)
        Text(String(localized: "android.quality_verdicts", defaultValue: "\(item.conforming) conforming · \(item.nonconforming) nonconforming · \(item.unresolved) unresolved"))
        let first = QualityDisplay.date(item.oldestObservedOn)
        let last = QualityDisplay.date(item.newestObservedOn)
        Text(String(localized: "android.quality_sample_range", defaultValue: "From \(first) to \(last)"))
    }

    private func load(cursor: String? = nil) async {
        let request = input
        if cursor != nil && loading { return }
        if loadedInput != request {
            summary = nil
            assayPage = nil
            stale = false
        }
        let ticket = UUID()
        loadTicket = ticket
        loading = true
        failure = false
        let reader = viewModel.officialQualityReader
        defer { if loadTicket == ticket { loading = false } }
        do {
            let previous = cursor == nil ? nil : summary
            let result: QualitySummary
            if let previous { result = previous } else { result = try await reader.summary(request.selection) }
            guard !Task.isCancelled, ticket == loadTicket, request == input else { return }
            let page: QualityPage<QualityAssay>?
            if result.lease.available, let revision = result.lease.revisionId {
                let selection = QualitySelection(stationId: station.id, fuel: request.selection.fuel, revisionId: revision)
                let next = try await reader.assays(selection, cursor: cursor)
                if let existing = assayPage?.items.last, cursor != nil, let first = next.items.first,
                   first.observedOn + first.id <= existing.observedOn + existing.id {
                    throw QualityReadError.invalid
                }
                page = next
            } else {
                page = nil
            }
            guard !Task.isCancelled, ticket == loadTicket, request == input else { return }
            summary = result
            assayPage = page
            stale = result.stale || (page?.stale ?? false)
            loadedInput = request
        } catch {
            guard !Task.isCancelled, ticket == loadTicket, request == input else { return }
            if error as? QualityReadError == .disabled {
                summary = nil
                assayPage = nil
            }
            failure = true
            stale = summary != nil
        }
    }

    private func loadRevisions(next: Bool = false) async {
        if next && catalogLoading { return }
        let scope = viewModel.officialQualityScope
        let ticket = UUID()
        catalogTicket = ticket
        let requestCursor = next ? revisionCursor : nil
        catalogLoading = true
        catalogFailed = false
        defer { if catalogTicket == ticket { catalogLoading = false } }
        do {
            let page = try await viewModel.officialQualityReader.revisions(cursor: requestCursor)
            guard !Task.isCancelled, catalogTicket == ticket, viewModel.officialQualityScope == scope else { return }
            let before = next ? revisions : []
            let existing = Set(before.map(\.id))
            revisions = before + page.items.filter { !existing.contains($0.id) }
            revisionCursor = page.nextCursor
        } catch {
            guard !Task.isCancelled, catalogTicket == ticket, viewModel.officialQualityScope == scope else { return }
            catalogFailed = true
            if !next { revisions = [] }
        }
    }
}

enum QualityDisplay {
    /// A day, a time of the source without a zone, or an instant. What the source wrote otherwise shows as it is.
    static func date(_ text: String?) -> String {
        guard let text, !text.isEmpty else { return String(localized: "android.quality_unknown") }
        if let day = AnpCalendar.parseIsoDay(text) {
            var style = Date.FormatStyle(date: .abbreviated, time: .omitted)
            style.timeZone = .gmt
            return day.formatted(style)
        }
        let source = DateFormatter()
        source.locale = Locale(identifier: "en_US_POSIX")
        source.dateFormat = "yyyy-MM-dd HH:mm:ss"
        guard let instant = source.date(from: text) ?? ISO8601DateFormatter().date(from: text) else { return text }
        return instant.formatted(date: .abbreviated, time: .shortened)
    }

    static func verdict(_ value: String) -> String {
        switch value {
        case "CONFORMING": return String(localized: "android.quality_conforming")
        case "NONCONFORMING": return String(localized: "android.quality_nonconforming")
        default: return String(localized: "android.quality_unknown")
        }
    }
}

private struct QualityAssayRow: View {
    let assay: QualityAssay

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(assay.assayRef).font(.titleSmall).accessibilityAddTraits(.isHeader)
            let observed = QualityDisplay.date(assay.sourceObservedAt ?? assay.observedOn)
            Text(String(localized: "android.quality_observed", defaultValue: "Observed \(observed)"))
            let value = [assay.resultText, assay.unit].filter { !$0.isEmpty }.joined(separator: " ")
            Text(value.isEmpty ? String(localized: "android.quality_blank_result") : value)
            Text(QualityDisplay.verdict(assay.conformity))
        }
        .accessibilityElement(children: .combine)
    }
}

@MainActor
private struct QualitySampleView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    let stationId: String
    let fuel: FuelProduct
    let revision: String
    let ref: String
    @State private var sample: QualitySample?
    @State private var failed = false

    var body: some View {
        CardPage(spacing: 16) {
            if let sample {
                if sample.stale { Text(String(localized: "android.quality_stale")) }
                Text(String(localized: "android.quality_aspect_note"))
                NavigationLink {
                    QualityReportScreen(
                        viewModel: viewModel,
                        target: QualityReportTarget(stationId: stationId, fuel: fuel, revision: revision, sample: ref)
                    )
                } label: {
                    Text(String(localized: "android.quality_reports_link"))
                }
                .buttonStyle(.abastevoText)
                ForEach(sample.assays) { assay in QualityAssayRow(assay: assay) }
            } else if failed {
                Text(String(localized: "android.quality_source_unavailable"))
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .rootPageTitle(String(localized: "android.quality_sample_title"))
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { PageBackButton { dismiss() } }
        }
        .task(id: viewModel.officialQualityScope) {
            sample = nil
            failed = false
            let scope = viewModel.officialQualityScope
            let result = try? await viewModel.officialQualityReader.sample(ref: ref, revision: revision, fuel: fuel)
            guard !Task.isCancelled, viewModel.officialQualityScope == scope else { return }
            sample = result
            failed = result == nil
        }
    }
}

@MainActor
private struct QualitySourceView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    let revision: String
    @State private var source: QualityProvenance?
    @State private var failed = false

    var body: some View {
        CardPage(spacing: 16) {
            if let source {
                if source.stale { Text(String(localized: "android.quality_stale")) }
                ForEach(source.resources) { resource in
                    VStack(alignment: .leading, spacing: 8) {
                        if let member = resource.memberName, !member.isEmpty {
                            Text(String(format: String(localized: "android.quality_provenance"), member))
                        }
                        Text(String(localized: "android.quality_hash", defaultValue: "SHA-256: \(resource.sha256)"))
                            .font(.bodySmall)
                            .textSelection(.enabled)
                        Link(String(localized: "android.quality_source"), destination: resource.url).buttonStyle(.abastevoText)
                    }
                }
            } else if failed {
                Text(String(localized: "android.quality_source_unavailable"))
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .rootPageTitle(String(localized: "android.quality_source"))
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { PageBackButton { dismiss() } }
        }
        .task(id: viewModel.officialQualityScope) {
            source = nil
            failed = false
            let scope = viewModel.officialQualityScope
            let result = try? await viewModel.officialQualityReader.provenance(revision: revision)
            guard !Task.isCancelled, viewModel.officialQualityScope == scope else { return }
            source = result
            failed = result == nil
        }
    }
}
