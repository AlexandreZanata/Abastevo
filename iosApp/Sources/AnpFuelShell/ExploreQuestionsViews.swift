import SwiftUI
import AnpFuelCore

@MainActor
public struct MasterFaqSheetView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var survey: AnpSurveyModel
    @State private var question = ""
    @State private var intent: ExploreIntent?
    @State private var draft = ExploreRankDraft()
    @State private var week: AnpSurveyWeekRef?
    @State private var submitted: ExploreRankQuery?
    @State private var showingGarage = false
    @State private var showingCharging = false
    @State private var showingActions = false
    @State private var selectedVehicle: String?
    @StateObject private var connection = ConnectionWatch()

    private var examples: [(title: String, text: String)] {
        [
            (String(localized: "questions.high"), "Qual o maior preço observado da gasolina comum no Brasil?"),
            (String(localized: "questions.state"), "Qual a maior média de preço do etanol por estado?"),
            (String(localized: "questions.low"), "Qual o menor preço observado do diesel s10 no Brasil?"),
            (ExploreRecordKind.actions.title, "Quais ações de fiscalização da ANP no Distrito Federal?"),
            (ExploreRecordKind.assays.title, "Quais análises de qualidade do combustível em São Paulo?"),
            (ExploreRecordKind.infractions.title, "Quais infrações informadas pela fonte no Rio de Janeiro?")
        ]
    }

    private var activeQuery: ExploreRankQuery? {
        ExploreRankQuery(draft, week: week, catalog: app.municipalityCatalog)
    }

    private var weeks: [AnpSurveyWeekRef] {
        Set(survey.manifests.map(\.week) + survey.catalog.map(\.week) + [week].compactMap { $0 }).sorted(by: >)
    }

    public var body: some View {
        NavigationStack {
            CardPage(spacing: 8) {
                if app.isOfflineSimulation || !connection.isOnline {
                    StatusBanner(text: String(localized: "android.banner_offline"), tone: .warning)
                }
                FormField(String(localized: "android.master_explore_hint"), text: Binding(
                    get: { question },
                    set: { input in
                        question = input
                        intent = nil
                    }
                ))
                .submitLabel(.search)
                .onSubmit { ask(question) }
                Button(String(localized: "android.master_explore_ask")) { ask(question) }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(question.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                Text(String(localized: "android.master_explore_suggestions")).font(.titleSmall).accessibilityAddTraits(.isHeader)
                FlowRow(spacing: 8) {
                    ForEach(examples.indices, id: \.self) { index in
                        let item = examples[index]
                        PillButton(title: item.title, selected: false) { ask(item.text) }
                    }
                }

                if let intent { interpretation(intent) }

                Text(String(localized: "questions.hint")).font(.bodySmall).foregroundStyle(.secondary)
                Button(String(localized: "android.map_filters")) { adopt(.prices(draft)) }

                PageSection {
                    DisclosureGroup(String(localized: "explore.faq")) {
                        faqRow(q: String(localized: "explore.faq.sources_question"), a: String(localized: "explore.faq.sources_answer"))
                        faqRow(q: String(localized: "explore.faq.payment_question"), a: String(localized: "explore.faq.payment_answer"))
                        faqRow(q: String(localized: "explore.faq.offline_question"), a: String(localized: "explore.faq.offline_answer"))
                        faqRow(q: String(localized: "explore.faq.photos_question"), a: String(localized: "explore.faq.photos_answer"))
                    }
                    .tint(AbastevoTheme.primary(scheme))
                }
            }
            .rootPageTitle(String(localized: "android.master_explore_title"))
            .navigationDestination(item: $submitted) { query in ExplorePriceResults(app: app, query: query) }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .onAppear {
            connection.start()
            if week == nil { week = survey.displayWeek }
        }
        .onDisappear { connection.stop() }
        .pageCover(isPresented: $showingActions) {
            if case let .official(.actions, state) = intent {
                OfficialOccurrenceExplorerView(viewModel: app, initialFilter: OccurrenceFilter(state: state))
            }
        }
        .pageCover(isPresented: $showingGarage) { VehiclesAndLedgerSheetView(viewModel: app) }
        .pageCover(isPresented: $showingCharging) { EvChargingExploreSheetView(viewModel: app) }
    }

    private func ask(_ text: String) {
        question = text
        adopt(ExploreIntent.parse(text, catalog: app.municipalityCatalog))
    }

    private func adopt(_ value: ExploreIntent) {
        if case .prices(let parsed) = value { draft = parsed }
        selectedVehicle = nil
        intent = value
    }

    @ViewBuilder
    private func interpretation(_ value: ExploreIntent) -> some View {
        switch value {
        case .prices:
            filters
        case .unsupported:
            PageSection { Text(String(localized: "questions.unsupported")) }
        case .official(let kind, let state):
            PageSection(state?.fullName ?? String(localized: "region.brazil")) {
                if let kind {
                    official(kind, state: state)
                } else {
                    ForEach(ExploreRecordKind.allCases, id: \.self) { record in
                        Button(record.title) { adopt(.official(record, state)) }
                    }
                }
            }
        case .energy:
            PageSection { Text(String(localized: "android.master_explore_energy_pending")) }
        case .scenario:
            PageSection { Text(String(localized: "android.master_explore_scenario_pending")) }
        case .costChoice:
            PageSection(String(localized: "android.master_explore_alternatives")) {
                Button(String(localized: "ev.trip.energy")) { adopt(.energy) }
                Button(String(localized: "ev.catalog.dc")) { adopt(.charging(nil, .dc, false)) }
            }
        case .componentChoice:
            PageSection(String(localized: "android.master_explore_alternatives")) {
                Button(String(localized: "ev.trip.energy")) { adopt(.energy) }
                Button(String(localized: "android.enterprise_expenses_category_parking")) { adopt(.scenario) }
            }
        case .charging(let connector, let current, let publicOnly):
            charging(connector, current: current, publicOnly: publicOnly)
        }
    }

    @ViewBuilder
    private func official(_ kind: ExploreRecordKind, state: BrazilianState?) -> some View {
        Text(kind.title).font(.titleMedium)
        Text(String(localized: "android.occurrence_no_guilt")).font(.bodySmall)
        switch kind {
        case .actions:
            Button(String(localized: "android.master_explore_open_official")) { showingActions = true }.buttonStyle(.abastevoText)
        case .assays:
            Text(String(localized: "questions.assayStation"))
            NavigationLink(String(localized: "capture.station")) { ExploreAssaySearch(app: app, initialState: state) }
        case .infractions:
            if state != nil {
                Text(String(localized: "questions.nationalOnly"))
                Button(String(localized: "region.brazil")) { adopt(.official(.infractions, nil)) }
            } else {
                NavigationLink(String(localized: "android.master_explore_open_official")) { ExploreSanctionResults(app: app) }
            }
        }
    }

    @ViewBuilder
    private var filters: some View {
        PageSection(String(localized: "android.map_filters")) {
            Text(String(localized: "questions.weekly"))
            CardPicker(String(localized: "android.week_picker_title"), selection: $week) {
                Text(String(localized: "questions.choose")).tag(AnpSurveyWeekRef?.none)
                ForEach(weeks) { item in Text(AnpWeekText.range(item)).tag(Optional(item)) }
            }
            if survey.isLoadingCatalog {
                ProgressView()
            } else {
                Button(String(localized: "android.enterprise_assets_refresh")) { survey.loadCatalog() }
            }
            if let error = survey.catalogError { Text(error).font(.bodySmall) }
            if draft.fuel == nil && draft.fuelChoices != FuelProduct.allCases {
                Text(String(localized: "android.master_explore_alternatives"))
                ForEach(draft.fuelChoices) { fuel in
                    Button(fuel.localizedName) { draft.fuel = fuel }
                }
            }
            CardPicker(String(localized: "android.map_filter_fuel"), selection: $draft.fuel) {
                Text(String(localized: "questions.choose")).tag(FuelProduct?.none)
                ForEach(FuelProduct.allCases) { fuel in
                    Text(fuel.localizedName + " · " + fuel.shortUnitLabel).tag(Optional(fuel))
                }
            }
            CardPicker(String(localized: "questions.measure"), selection: $draft.metric) {
                Text(String(localized: "questions.choose")).tag(ExploreMetric?.none)
                ForEach(ExploreMetric.allCases, id: \.self) { metric in Text(metric.title).tag(Optional(metric)) }
            }
            CardPicker(String(localized: "android.home_filter_title"), selection: $draft.ascending) {
                Text(String(localized: "questions.choose")).tag(Bool?.none)
                Text(String(localized: "android.home_filter_lowest")).tag(Optional(true))
                Text(String(localized: "android.home_filter_highest")).tag(Optional(false))
            }
        }
        PageSection(String(localized: "ev.catalog.scope")) {
            if !draft.cityChoices.isEmpty {
                Text(String(localized: "android.master_explore_alternatives"))
                ForEach(draft.cityChoices) { city in Button(city.displayTitle) { select(city) } }
            }
            CardPicker(String(localized: "android.location_state_label"), selection: Binding(
                get: { draft.state },
                set: { state in
                    draft.state = state
                    draft.city = nil
                    draft.cityChoices = []
                }
            )) {
                Text(String(localized: "region.brazil")).tag(BrazilianState?.none)
                ForEach(BrazilianState.allCases) { state in Text(state.fullName).tag(Optional(state)) }
            }
            NavigationLink(draft.city?.displayTitle ?? String(localized: "android.map_city_label")) {
                ExploreCitySelector(catalog: app.municipalityCatalog, state: draft.state) { select($0) }
            }
            if draft.city != nil {
                Button(String(localized: "android.charging_explore_all")) { draft.city = nil }
            }
            if let city = app.selectedMunicipality, city != draft.city {
                Button(city.displayTitle) { select(city) }
            }
            if app.isOfflineSimulation { Text(String(localized: "identity.offline")) }
            Button(String(localized: "android.map_search")) { submitted = activeQuery }
                .buttonStyle(.abastevoWideFilled)
                .disabled(activeQuery == nil || app.isOfflineSimulation)
        }
    }

    private func select(_ city: Municipality) {
        draft.state = city.state
        draft.city = city
        draft.cityChoices = []
    }

    /// Android's blocks: the button for one plug-in vehicle, chips for several, or the way to add one.
    @ViewBuilder
    private func charging(_ connector: ChargingConnector?, current: ChargingCurrent?, publicOnly: Bool) -> some View {
        let vehicles = app.snapshot.vehicles.filter { $0.propulsion.supportsElectric && $0.batteryCapacityWh > 0 }
        let vehicle = vehicles.count == 1 ? vehicles.first : vehicles.first { $0.id == selectedVehicle }
        if vehicles.isEmpty {
            FormCard(spacing: 8) {
                Text(String(localized: "android.master_explore_add_vehicle_message")).font(.bodyMedium)
                Button(String(localized: "android.master_explore_add_vehicle")) { showingGarage = true }
                    .buttonStyle(.abastevoText)
            }
        } else if vehicles.count > 1 {
            GroupTitle(text: String(localized: "android.master_explore_choose_vehicle"))
            FlowRow(spacing: 8) {
                ForEach(vehicles) { candidate in
                    PillButton(title: candidate.name, selected: candidate.id == vehicle?.id) {
                        selectedVehicle = candidate.id
                        if let connector, candidate.chargeConnector == connector {
                            openCharging(connector, current: current, publicOnly: publicOnly)
                        }
                    }
                }
            }
        }
        if let vehicle {
            if let connector, vehicle.chargeConnector == connector {
                Button(String(localized: "android.master_explore_open_charging")) {
                    openCharging(connector, current: current, publicOnly: publicOnly)
                }
                .buttonStyle(.abastevoWideFilled)
            } else {
                connectorChoice(vehicle, asked: connector, current: current, publicOnly: publicOnly)
            }
        }
    }

    /// The question named no connector, or not the one of the vehicle.
    private func connectorChoice(
        _ vehicle: VehicleRecord, asked connector: ChargingConnector?, current: ChargingCurrent?, publicOnly: Bool
    ) -> some View {
        PageSection(String(localized: "android.charging_explore_connector_label")) {
            Text(vehicle.chargeConnector?.label ?? ChargingConnector.unknown.label)
            if let current { Text(current == .ac ? String(localized: "ev.catalog.ac") : String(localized: "ev.catalog.dc")) }
            if publicOnly { Text(String(localized: "android.charging_explore_public_only")) }
            if connector != nil {
                Text(String(localized: "questions.connectorMismatch"))
                Button(String(localized: "android.enterprise_assets_kind_vehicle")) { showingGarage = true }
            }
            FlowRow(spacing: 8) {
                ForEach(ChargingConnector.vehicleChoices) { choice in
                    PillButton(title: choice.label, selected: choice == connector) {
                        adopt(.charging(choice, current, publicOnly))
                        selectedVehicle = vehicle.id
                    }
                }
            }
        }
    }

    private func openCharging(_ connector: ChargingConnector, current: ChargingCurrent?, publicOnly: Bool) {
        app.evCatalog.filter = ChargingFilter(connector: connector, current: current, publicOnly: publicOnly)
        app.evCatalog.scope = .country
        showingCharging = true
    }

    private func faqRow(q: String, a: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(q).font(.titleMedium)
            Text(a).font(.bodyMedium).foregroundStyle(.secondary)
        }
        .padding(.vertical, 4)
    }
}

private extension ExploreMetric {
    var title: String {
        switch self {
        case .station: return String(localized: "questions.station")
        case .state: return String(localized: "questions.stateMean")
        case .municipality: return String(localized: "questions.cityMean")
        }
    }
}

private extension ExploreRecordKind {
    var title: String {
        switch self {
        case .actions: return String(localized: "questions.actions")
        case .assays: return String(localized: "questions.assays")
        case .infractions: return String(localized: "questions.infractions")
        }
    }
}

private struct ExploreCitySelector: View {
    @Environment(\.dismiss) private var dismiss
    let catalog: MunicipalityCatalog
    let state: BrazilianState?
    let select: (Municipality) -> Void
    @State private var text = ""

    var body: some View {
        CardPage {
            let rows = catalog.search(query: text, state: state)
            LongRows {
                ForEach(rows) { city in
                    Button {
                        select(city)
                        dismiss()
                    } label: {
                        SelectorCard(title: city.displayTitle) { AbIcon("location_on_outlined") }
                    }
                    .buttonStyle(.plain)
                }
            }
            if rows.isEmpty { EmptyStateCard(icon: "location_on_outlined", message: String(localized: "android.map_no_results")) }
        }
        .searchable(text: $text)
        .pageTitle(String(localized: "android.map_city_label"))
    }
}

@MainActor
private struct ExplorePriceResults: View {
    @ObservedObject var app: AppStateViewModel
    let query: ExploreRankQuery
    @State private var results: ExploreRanking?
    @State private var ticket = UUID()
    @State private var append = false
    @State private var loading = false
    @State private var failure: String?
    @State private var selectedStation: StationRecord?
    @State private var lookingUp: String?
    @State private var lookupFailed = false
    @StateObject private var connection = ConnectionWatch()

    var body: some View {
        CardPage {
            if app.isOfflineSimulation || !connection.isOnline {
                StatusBanner(text: String(localized: "android.banner_offline"), tone: .warning)
            }
            PageSection {
                Text(query.fuel.localizedName + " · " + query.fuel.shortUnitLabel).font(.titleMedium)
                Text(query.city?.displayTitle ?? query.state?.fullName ?? String(localized: "region.brazil"))
                Text(query.metric.title + " · " + (query.ascending ? String(localized: "android.home_filter_lowest")
                                                    : String(localized: "android.home_filter_highest")))
                Text(AnpWeekText.range(query.week))
                Text(String(localized: "questions.weekly")).font(.bodySmall)
            }
            if let results {
                PageSection(String(localized: "ev.catalog.scope")) {
                    coverage(results)
                }
                rows(results)
            }
            footer
        }
        .pageTitle(String(localized: "android.master_explore_results"))
        .onAppear { connection.start() }
        .onDisappear { connection.stop() }
        .task(id: ticket) { await load(ticket) }
        .task(id: lookingUp) { if let id = lookingUp { await open(id) } }
        .pageCover(item: $selectedStation) { station in StationDetailSheetView(viewModel: app, station: station) }
        .alert(String(localized: "android.occurrence_unavailable"), isPresented: $lookupFailed) {
            Button(String(localized: "android.feed_close")) {}
        }
        .onChange(of: app.isOfflineSimulation) { _, offline in
            if offline {
                lookingUp = nil
                request(append: false)
            } else if results == nil {
                request(append: false)
            }
        }
    }

    @ViewBuilder
    private func rows(_ results: ExploreRanking) -> some View {
        if results.stations.isEmpty && results.areas.isEmpty {
            EmptyStateCard(message: String(localized: "android.master_explore_no_results"))
        } else {
            Text(String(localized: "android.master_explore_results")).font(.titleSmall).accessibilityAddTraits(.isHeader)
        }
        ForEach(results.stations) { row in
            Button { lookingUp = row.id } label: {
                FormCard {
                    HStack {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(money(Decimal(row.amountMilliBrl))).font(.titleMedium)
                            Text([row.name, place(row.ibgeCode, row.state), AnpWeekText.day(row.collectedOn)].compactMap { $0 }.joined(separator: " · "))
                                .font(.bodySmall)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        if lookingUp == row.id { ProgressView() } else { AbIcon("chevron_right") }
                    }
                }
            }
            .buttonStyle(.plain)
            .accessibilityHint(String(localized: "capture.station"))
            .disabled(lookingUp != nil || app.isOfflineSimulation)
        }
        ForEach(results.areas) { row in
            FormCard(spacing: 4) {
                Text(place(row.ibgeCode, row.state)).font(.titleMedium)
                if let mean = row.meanMilliBrl { Text(money(mean)) }
                Text(money(Decimal(row.minMilliBrl)) + " – " + money(Decimal(row.maxMilliBrl))).font(.bodySmall)
                LabeledContent(String(localized: "questions.spread"), value: money(Decimal(row.variationMilliBrl)))
                LabeledContent(String(localized: "account.export.price_observations"), value: row.observations.formatted())
            }
        }
    }

    @ViewBuilder
    private var footer: some View {
        if loading {
            ProgressView().frame(maxWidth: .infinity)
        } else if app.isOfflineSimulation {
            EmptyView()
        } else if let failure {
            ErrorStateView(message: failure) { request(append: false) }
        } else if results?.cursor != nil {
            Button(String(localized: "android.master_explore_more")) { request(append: true) }.buttonStyle(.abastevoWideFilled)
        }
    }

    @ViewBuilder
    private func coverage(_ result: ExploreRanking) -> some View {
        let counts = result.coverage
        Text(String(localized: "questions.sample")).font(.bodySmall)
        Text(String(localized: "android.master_explore_revision", defaultValue: "Revision \(result.source.revisionId)"))
            .font(.bodySmall).textSelection(.enabled)
        LabeledContent(String(localized: "android.map_published"), value: timestamp(result.source.publishedAt))
        LabeledContent(String(localized: "driver.server.generated"), value: timestamp(result.generatedAt))
        LabeledContent(String(localized: "account.export.price_observations"), value: counts.sourceObservations.formatted())
        LabeledContent(String(localized: "android.nav_stations"), value: counts.sourceStations.formatted())
        LabeledContent(String(localized: "questions.withPrice"), value: counts.stationsWithPrice.formatted())
        LabeledContent(String(localized: "questions.unlocated"), value: counts.unlocatedObservations.formatted())
        LabeledContent(String(localized: "questions.states"), value: counts.states.formatted())
        LabeledContent(String(localized: "questions.cities"), value: counts.municipalities.formatted())
    }

    private func timestamp(_ value: String) -> String {
        let parser = ISO8601DateFormatter()
        parser.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let instant = parser.date(from: value) ?? ISO8601DateFormatter().date(from: value)
        return instant?.formatted(date: .abbreviated, time: .shortened) ?? value
    }

    private func money(_ milli: Decimal) -> String {
        let amount = (milli / 1_000).formatted(.currency(code: "BRL").precision(.fractionLength(3)))
        return amount + " / " + query.fuel.shortUnitLabel
    }

    private func place(_ code: String?, _ state: BrazilianState?) -> String {
        if let code, !code.isEmpty {
            if let city = app.municipalityCatalog.municipality(code: code), city.state == state { return city.displayTitle }
            return [code, state?.rawValue].compactMap { $0 }.joined(separator: " · ")
        }
        return state?.fullName ?? String(localized: "capture.location_unknown")
    }

    private func request(append next: Bool) {
        append = next
        ticket = UUID()
    }

    private func load(_ id: UUID) async {
        let context = app.officialQualityScope
        guard ticket == id else { return }
        failure = nil
        loading = true
        defer { if ticket == id { loading = false } }
        guard !app.isOfflineSimulation else { return }
        do {
            let result = try await app.socialReadClient().explorePrices(query, previous: append ? results : nil)
            guard !Task.isCancelled, ticket == id, app.officialQualityScope == context, !app.isOfflineSimulation else { return }
            results = result
        } catch {
            guard !Task.isCancelled, ticket == id, app.officialQualityScope == context, !app.isOfflineSimulation else { return }
            switch error as? HttpClientError {
            case .httpStatus(_, "prices.ranking-disabled"):
                failure = String(localized: "questions.disabled")
            case .httpStatus(_, "prices.ranking-unavailable"):
                failure = String(localized: "questions.unpublished")
            case .httpStatus(_, "prices.invalid-cursor"), .invalidJson:
                failure = String(localized: "questions.restart")
            case .httpStatus(_, "prices.invalid-query"):
                failure = String(localized: "questions.unsupported")
            default:
                failure = String(localized: "android.map_sheet_price_load_failed")
            }
        }
    }

    private func open(_ id: String) async {
        let context = app.officialQualityScope
        defer { if lookingUp == id { lookingUp = nil } }
        let result = try? await app.socialReadClient().fetchStationDossier(.canonical(id))
        guard !Task.isCancelled, lookingUp == id, app.officialQualityScope == context, !app.isOfflineSimulation else { return }
        if let result { selectedStation = result.station } else { lookupFailed = true }
    }
}

@MainActor
private struct ExploreSanctionResults: View {
    @ObservedObject var app: AppStateViewModel
    @State private var results: ExploreSanctions?
    @State private var ticket = UUID()
    @State private var append = false
    @State private var loading = false
    @State private var failed = false
    @StateObject private var connection = ConnectionWatch()

    var body: some View {
        CardPage {
            if app.isOfflineSimulation || !connection.isOnline {
                StatusBanner(text: String(localized: "android.banner_offline"), tone: .warning)
            }
            PageSection(String(localized: "region.brazil")) {
                Text(String(localized: "questions.snapshots"))
                Text(String(localized: "android.occurrence_no_guilt")).font(.bodySmall)
                if let results {
                    if let revision = results.lease.revisionId {
                        Text(String(localized: "android.master_explore_revision", defaultValue: "Revision \(revision)"))
                            .font(.bodySmall)
                    }
                    if results.stale { Text(String(localized: "android.occurrence_stale")) }
                    if !results.lease.available {
                        Text(String(localized: "android.occurrence_unavailable"))
                    } else if results.items.isEmpty {
                        Text(String(localized: "android.master_explore_no_results"))
                    }
                }
            }
            if let results {
                LongRows {
                    ForEach(results.items) { item in
                        FormCard(spacing: 4) {
                            Text(item.proceedingRef).font(.titleMedium)
                            Text(item.status)
                            if let extracted = item.sourceClockValue ?? item.asOf ?? item.sourcePeriod {
                                LabeledContent(String(localized: "questions.extracted"), value: extracted)
                            }
                        }
                    }
                }
            }
            if loading {
                ProgressView().frame(maxWidth: .infinity)
            } else if failed || results?.lease.available == false {
                ErrorStateView(message: String(localized: "android.occurrence_unavailable")) {
                    append = false
                    ticket = UUID()
                }
            } else if results?.cursor != nil {
                Button(String(localized: "android.master_explore_more")) {
                    append = true
                    ticket = UUID()
                }
                .buttonStyle(.abastevoWideFilled)
            }
        }
        .pageTitle(ExploreRecordKind.infractions.title)
        .onAppear { connection.start() }
        .onDisappear { connection.stop() }
        .task(id: ticket) { await load(ticket) }
        .onChange(of: app.isOfflineSimulation) { _, _ in
            append = false
            ticket = UUID()
        }
    }

    private func load(_ id: UUID) async {
        let context = app.officialQualityScope
        guard ticket == id else { return }
        loading = true
        failed = false
        defer { if ticket == id { loading = false } }
        do {
            let page = try await app.officialQualityReader.nationalSanctions(previous: append ? results : nil)
            guard !Task.isCancelled, ticket == id, context == app.officialQualityScope else { return }
            results = page
        } catch {
            guard !Task.isCancelled, ticket == id, context == app.officialQualityScope else { return }
            failed = true
        }
    }
}

@MainActor
private struct ExploreAssaySearch: View {
    @ObservedObject var app: AppStateViewModel
    let initialState: BrazilianState?
    @State private var city: Municipality?
    @State private var name = ""
    @State private var rows: [StationRecord] = []
    @State private var cursor: String?
    @State private var visited: Set<String> = []
    @State private var request: Request?
    @State private var completed: UUID?
    @State private var loading = false
    @State private var failure = false
    @StateObject private var connection = ConnectionWatch()

    private struct Request: Identifiable {
        let id = UUID()
        let city: Municipality
        let name: String
        let cursor: String?
    }

    var body: some View {
        CardPage {
            PageSection {
                NavigationLink(city?.displayTitle ?? String(localized: "android.map_city_label")) {
                    ExploreCitySelector(catalog: app.municipalityCatalog, state: initialState) { selected in
                        city = selected
                        reset()
                    }
                }
                FormField(String(localized: "capture.station"), text: $name)
                Button(String(localized: "android.map_search")) { search(next: false) }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(city == nil || StationDossierCodec.normalizedSearch(name).isEmpty || app.isOfflineSimulation)
            }
            if app.isOfflineSimulation || !connection.isOnline {
                StatusBanner(text: String(localized: "android.banner_offline"), tone: .warning)
            }
            LongRows {
                ForEach(rows) { station in
                    LinkCard {
                        StationQualityView(viewModel: app, station: station, fuel: app.snapshot.selectedFuel)
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(station.name).font(.titleMedium)
                            Text(station.address).font(.bodySmall).foregroundStyle(.secondary)
                        }
                    }
                }
            }
            if loading {
                ProgressView().frame(maxWidth: .infinity)
            } else if failure {
                ErrorStateView(message: String(localized: "android.occurrence_unavailable")) { search(next: false) }
            } else if cursor != nil {
                Button(String(localized: "android.master_explore_more")) { search(next: true) }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(app.isOfflineSimulation)
            } else if request != nil && rows.isEmpty {
                EmptyStateCard(message: String(localized: "android.map_no_results"))
            }
        }
        .onChange(of: name) { _, _ in reset() }
        .onChange(of: app.isOfflineSimulation) { _, _ in reset() }
        .task(id: request?.id) { if let request { await load(request) } }
        .pageTitle(ExploreRecordKind.assays.title)
        .onAppear { connection.start() }
        .onDisappear { connection.stop() }
    }

    private func reset() {
        request = nil
        loading = false
        failure = false
        rows = []
        cursor = nil
        visited = []
    }

    private func search(next: Bool) {
        guard let city, !app.isOfflineSimulation else { return }
        if !next { reset() }
        request = Request(city: city, name: StationDossierCodec.normalizedSearch(name), cursor: cursor)
    }

    private func load(_ requested: Request) async {
        let scope = app.officialQualityScope
        guard requested.id != completed else { return }
        loading = true
        defer { if request?.id == requested.id { loading = false } }
        do {
            let page = try await app.socialReadClient().searchStationDirectory(
                in: requested.city, query: requested.name, cursor: requested.cursor
            )
            guard !Task.isCancelled, scope == app.officialQualityScope, request?.id == requested.id,
                  !app.isOfflineSimulation else { return }
            let joined = rows + page.stations
            guard Set(joined.map(\.id)).count == joined.count else { throw HttpClientError.invalidJson }
            if let next = page.nextCursor {
                guard !page.stations.isEmpty, visited.insert(next).inserted else { throw HttpClientError.invalidJson }
            }
            rows = joined
            cursor = page.nextCursor
            completed = requested.id
        } catch {
            guard !Task.isCancelled, scope == app.officialQualityScope, request?.id == requested.id else { return }
            failure = true
        }
    }
}
