import AnpFuelCore
import SwiftUI

/// The words of the city price radar, the same in the list, in the system notification and in the detail (B-BR-NOTIF-11).
enum PriceRadarText {
    /// With the unit of the fuel. A limit of R$ 5,999 never reads as R$ 6,00.
    static func amount(_ milli: Int64, _ fuel: FuelProduct) -> String {
        PersonalNoticeText.unitPrice(CommunityFeedText.price(milli: milli), fuel)
    }

    static func rule(_ fuel: FuelProduct, _ limit: Int64) -> String {
        String(format: String(localized: "android.radar_rule"), fuel.localizedName, amount(limit, fuel))
    }

    static func title(_ notice: RadarNotice) -> String {
        guard notice.fuels.count == 1, let row = notice.fuels.first else {
            return String(format: String(localized: "android.radar_official_title_many"), notice.city.name)
        }
        return String(
            format: String(localized: "android.radar_official_title"), row.fuel.localizedName,
            amount(row.limitMilli, row.fuel), notice.city.name
        )
    }

    static func body(_ notice: RadarNotice, _ survey: AnpSurveyWeekRef) -> String {
        String(
            format: String(localized: "android.radar_official_body"), stations(notice),
            AnpWeekText.day(survey.startIso), AnpWeekText.day(survey.endIso)
        )
    }

    static func communityTitle(_ notice: RadarNotice) -> String {
        String(format: String(localized: "android.radar_community_title"), notice.city.name)
    }

    /// The title of this notice has no room for the fuel, so the text names it.
    static func communityBody(_ notice: RadarNotice) -> String {
        let list = notice.fuels.count == 1 ? price(notice.fuels[0].fuel.localizedName, stations(notice)) : stations(notice)
        return String(format: String(localized: "android.radar_community_body"), list, notice.latestReport.map(moment) ?? "—")
    }

    /// Never today's price: the day of the ANP visit, or when a driver reported it.
    static func seen(_ station: RadarStation) -> String {
        switch station.seen {
        case .collected(let day): return String(format: String(localized: "android.radar_visited"), AnpWeekText.day(day))
        case .reported(let at): return String(format: String(localized: "android.radar_reported"), moment(at))
        }
    }

    private static func stations(_ notice: RadarNotice) -> String {
        notice.headline.compactMap { entry -> String? in
            guard let fuel = entry.fuel ?? notice.fuels.first?.fuel else { return nil }
            let text = price(entry.station.name, amount(entry.station.amountMilli, fuel))
            return entry.fuel.map { price($0.localizedName, text) } ?? text
        }.joined(separator: "; ")
    }

    private static func price(_ name: String, _ value: String) -> String {
        String(format: String(localized: "android.radar_station_price"), name, value)
    }

    private static func moment(_ epochSeconds: Int64) -> String {
        Date(timeIntervalSince1970: TimeInterval(epochSeconds)).formatted(date: .abbreviated, time: .shortened)
    }
}

/// Every station of a radar notice, with its price and its date. A tap opens the public page of the station.
@MainActor
struct RadarNoticeDetail: View {
    private struct Row: Equatable {
        let station: String
        let fuel: FuelProduct
    }

    @Environment(\.colorScheme) private var scheme
    let host: AppStateViewModel
    let notice: RadarNotice
    let note: String
    let openStation: (NoticeStation) -> Void
    @State private var opening: Row?
    @State private var failed = false

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            ForEach(notice.fuels) { row in
                Text(PriceRadarText.rule(row.fuel, row.limitMilli)).font(.titleSmall).accessibilityAddTraits(.isHeader)
                RowsCard {
                    ForEach(row.stations) { station in
                        if station.id != row.stations.first?.id { RowDivider() }
                        button(station, row.fuel)
                    }
                }
            }
            if failed {
                Text(String(localized: "alerts.station_unavailable")).font(.bodyMedium).foregroundStyle(AbastevoTheme.errorRed)
            }
            Text(note).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .task(id: opening) {
            if let row = opening { await open(row) }
        }
    }

    private func button(_ station: RadarStation, _ fuel: FuelProduct) -> some View {
        Button {
            failed = false
            opening = Row(station: station.id, fuel: fuel)
        } label: {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(station.name).font(.bodyMedium)
                    Text(PriceRadarText.seen(station)).font(.labelMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                Text(PriceRadarText.amount(station.amountMilli, fuel)).font(.titleMediumBold)
                if opening == Row(station: station.id, fuel: fuel) {
                    ProgressView()
                } else {
                    AbIcon("chevron_right").foregroundStyle(AbastevoTheme.outline(scheme))
                }
            }
            .padding(14)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(opening != nil)
        .accessibilityHint(String(format: String(localized: "android.radar_open_station"), station.name))
    }

    /// The list on the device holds only the first stations of the city, so the others are read by their id.
    private func open(_ row: Row) async {
        let context = host.officialQualityScope
        var station = host.stations.first { $0.id == row.station }
        if station == nil {
            station = try? await host.socialReadClient().fetchStationDossier(.canonical(row.station)).station
        }
        guard !Task.isCancelled else { return }
        opening = nil
        guard host.officialQualityScope == context, let station else {
            failed = true
            return
        }
        openStation(NoticeStation(station: station, fuel: row.fuel))
    }
}

/// What the driver chose and typed in the editor of a radar.
struct RadarDraft: Identifiable {
    /// The saved radar that is being changed, or nil for a new one.
    let edited: PriceRadar?
    var city: Municipality?
    var fuel: FuelProduct
    var amount: String
    var id: String { edited?.id ?? "new" }

    init(city: Municipality?, fuel: FuelProduct) {
        edited = nil
        self.city = city
        self.fuel = PriceRadar.fuels.contains(fuel) ? fuel : .gasolineRegular
        amount = ""
    }

    init(_ radar: PriceRadar) {
        edited = radar
        city = radar.city
        fuel = radar.fuel
        amount = radar.typedLimit
    }

    /// Nil while something is missing.
    var radar: PriceRadar? { city.flatMap { PriceRadar(city: $0, fuel: fuel, amount: amount) } }

    /// A price that one more digit completes, such as "5,", is still being typed.
    var isPriceInvalid: Bool {
        !amount.isEmpty && PriceRadar.limit(amount) == nil && PriceRadar.limit(amount + "0") == nil
    }
}

#if os(iOS)
/// The radars of the account, or what a radar does (Android `PriceRadarCard`).
@MainActor
struct PriceRadarCard: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var phase
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var model: PersonalInboxModel
    @ObservedObject var premium: PremiumStoreModel
    let input: PersonalInboxModel.Context
    /// Kept by the page while Premium is open, because a guest who signs in there starts this card again.
    @Binding var draft: RadarDraft?
    @State private var edit: RadarDraft?
    @State private var access = NotificationAccess.ready

    init(host: AppStateViewModel, model: PersonalInboxModel, input: PersonalInboxModel.Context, draft: Binding<RadarDraft?>) {
        self.host = host
        self.model = model
        self.premium = host.premiumStore
        self.input = input
        _draft = draft
    }

    private var radars: [PriceRadar] { model.radars.list }

    /// Nil while the server has not said.
    private var hasPremium: Bool? {
        guard input.owner != nil else { return false }
        return premium.status?.permits(PersonalInboxModel.entitlement, at: LedgerCoordinator.nowMillis())
    }

    var body: some View {
        RowsCard {
            introduction
            ForEach(radars) { radar in
                RowDivider()
                SettingsRow(
                    icon: "local_gas_station_outlined", title: PriceRadarText.rule(radar.fuel, radar.limitMilli),
                    subtitle: radar.city.displayTitle
                ) { edit = RadarDraft(radar) }
            }
            if !radars.isEmpty { RowDivider() }
            actions.padding(.top, radars.isEmpty ? 0 : 20)
        }
        .task(id: phase) {
            if phase == .active { access = await NotificationAccess.current() }
        }
        .task(id: radars.isEmpty) {
            // Tells whether the radars are paused.
            if !radars.isEmpty { await premium.refreshIfStale() }
        }
        .sheet(item: $edit, onDismiss: showPremium) { edit in
            PriceRadarEditor(host: host, model: model, input: input, hasPremium: hasPremium, draft: edit, saved: saved) {
                draft = $0
                self.edit = nil
            }
        }
        // Back from Premium, the editor opens again with what was typed.
        .inFront(host) {
            guard edit == nil, let kept = draft else { return }
            draft = nil
            edit = kept
        }
    }

    private var introduction: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 12) {
                IconBadge(icon: "trending_down")
                Text(String(localized: "android.radar_title")).font(.titleMediumBold).accessibilityAddTraits(.isHeader)
            }
            if radars.isEmpty {
                Text(String(localized: "android.radar_intro")).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            } else if hasPremium == false {
                Text(String(localized: "android.radar_paused")).font(.bodyMedium)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(20)
    }

    private var actions: some View {
        VStack(alignment: .leading, spacing: 14) {
            if radars.count < PriceRadar.mostSaved {
                // Beside saved radars, another one is not the main step of the card.
                Button(String(localized: "android.radar_create")) { edit = RadarDraft(city: host.selectedMunicipality, fuel: host.snapshot.selectedFuel) }
                    .buttonStyle(radars.isEmpty ? .abastevoWideFilled : .abastevoWideOutlined)
                    .disabled(model.storageError)
                    .accessibilityIdentifier("radar-create")
            } else {
                Text(String(format: String(localized: "android.radar_full"), radars.count)).font(.bodyMedium)
            }
            if !radars.isEmpty, access != .ready {
                Text(String(localized: "android.radar_needs_permission")).font(.bodyMedium)
                NotificationAccessButton(access: $access)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding([.horizontal, .bottom], 20)
    }

    /// The radar is already kept, so a refusal here only leaves its notices in the inbox.
    private func saved() {
        edit = nil
        Task {
            access = await NotificationAccess.current()
            if access == .request { access = await NotificationAccess.ask() }
            await model.checkRadars(on: host)
        }
    }

    private func showPremium() {
        if draft != nil { host.activeSheet = .premium }
    }
}

/// One radar. Anyone can choose a city and a fuel and read what the ANP survey has; only saving needs Premium.
@MainActor
private struct PriceRadarEditor: View {
    @Environment(\.dismiss) private var dismiss
    let host: AppStateViewModel
    @ObservedObject var model: PersonalInboxModel
    let input: PersonalInboxModel.Context
    let hasPremium: Bool?
    let saved: () -> Void
    let openPremium: (RadarDraft) -> Void
    @State private var draft: RadarDraft
    @State private var cities: [RoadCity]?
    @State private var citiesFailed = false
    @State private var saving = false
    @State private var failed = false

    init(
        host: AppStateViewModel, model: PersonalInboxModel, input: PersonalInboxModel.Context, hasPremium: Bool?,
        draft: RadarDraft, saved: @escaping () -> Void, openPremium: @escaping (RadarDraft) -> Void
    ) {
        self.host = host
        self.model = model
        self.input = input
        self.hasPremium = hasPremium
        self.saved = saved
        self.openPremium = openPremium
        _draft = State(initialValue: draft)
    }

    var body: some View {
        ReminderSheet(
            title: draft.edited == nil ? String(localized: "android.radar_create") : String(localized: "android.radar_edit"), isBusy: saving
        ) {
            fields
            if let city = draft.city { RadarCoverageLine(host: host, city: city, fuel: draft.fuel) }
            if failed { ReminderError(text: String(localized: "android.radar_save_failed")) }
            if model.storageError { ReminderError(text: String(localized: "inbox.storage_error")) }
            buttons
        }
        // Says whether the button saves or leads to Premium.
        .task { if input.owner != nil { await host.premiumStore.refreshIfStale() } }
    }

    @ViewBuilder
    private var fields: some View {
        RoadCityField(
            title: String(localized: "android.map_city_label"), chosen: draft.city?.displayTitle, id: "radar-city",
            cities: cities, failed: citiesFailed, load: { loadCities() }
        ) { draft.city = municipality($0) }
        CardPicker(String(localized: "android.history_fuel_product_label"), selection: $draft.fuel) {
            ForEach(PriceRadar.fuels) { fuel in Text(fuel.localizedName).tag(fuel) }
        }
        CheckedField(
            label: priceLabel, text: $draft.amount,
            error: draft.isPriceInvalid ? String(localized: "android.radar_price_invalid") : nil
        )
        .keyboardType(.decimalPad)
        .accessibilityIdentifier("radar-price")
    }

    @ViewBuilder
    private var buttons: some View {
        if hasPremium == false {
            Text(String(localized: "android.radar_free_note")).font(.bodyMedium)
            Button(String(localized: "android.radar_view_premium")) { openPremium(draft) }
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("radar-open-premium")
        } else {
            Button(String(localized: "android.radar_save"), action: save)
                .buttonStyle(.abastevoWideFilled)
                .disabled(draft.radar == nil || saving)
        }
        if let radar = draft.edited {
            Button(String(localized: "android.radar_remove")) {
                if model.removeRadar(on: host, input: input, id: radar.id) { dismiss() }
            }
            .buttonStyle(.abastevoWideOutlined)
        }
        Button(String(localized: "android.action_cancel")) { dismiss() }.buttonStyle(.abastevoWideOutlined)
    }

    private var priceLabel: String {
        draft.fuel == .cng ? String(localized: "android.radar_price_cubic") : String(localized: "android.watch_amount")
    }

    /// The app's own name of the city, so a radar reads the same however the city was chosen.
    private func municipality(_ city: RoadCity) -> Municipality? {
        host.municipalityCatalog.municipality(code: city.ibge)
            ?? BrazilianState(rawValue: city.uf).map { Municipality(ibgeCode: city.ibge, name: city.name, state: $0) }
    }

    private func loadCities() {
        citiesFailed = false
        Task {
            let found = (try? await host.roadCosts.repository.cities()) ?? []
            cities = found.isEmpty ? nil : found
            citiesFailed = found.isEmpty
        }
    }

    private func save() {
        guard !saving, let radar = draft.radar else { return }
        saving = true
        Task {
            let done = await model.saveRadar(on: host, input: input, radar: radar, replacing: draft.edited?.id)
            saving = false
            failed = !done
            if done { saved() }
        }
    }
}

/// What the latest ANP survey has for the city and the fuel. Free, and readable without an account.
@MainActor
private struct RadarCoverageLine: View {
    private struct Question: Equatable {
        let city: Municipality
        let fuel: FuelProduct
        let attempt: Int
    }

    private enum Answer {
        case found(RadarSurvey, lowest: Int64), empty, failed
    }

    let host: AppStateViewModel
    let city: Municipality
    let fuel: FuelProduct
    @State private var attempt = 0
    @State private var reply: (question: Question, answer: Answer)?

    var body: some View {
        let question = Question(city: city, fuel: fuel, attempt: attempt)
        // The answer about another city or fuel is never shown.
        let answer = reply.flatMap { $0.question == question ? $0.answer : nil }
        VStack(alignment: .leading, spacing: 8) {
            Text(text(answer)).font(.bodyMedium).accessibilityIdentifier("radar-coverage")
            if case .failed? = answer {
                Button(String(localized: "android.action_retry")) { attempt += 1 }.buttonStyle(.abastevoText)
            }
        }
        .task(id: question) {
            let answer = await read()
            if !Task.isCancelled { reply = (question, answer) }
        }
    }

    private func read() async -> Answer {
        guard let survey = try? await host.socialReadClient().latestSurvey(of: fuel, in: city) else { return .failed }
        if let lowest = survey.stations.first, survey.stationsWithPrice > 0 { return .found(survey, lowest: lowest.amountMilli) }
        return survey.stations.isEmpty && survey.stationsWithPrice == 0 ? .empty : .failed
    }

    private func text(_ answer: Answer?) -> String {
        switch answer {
        case nil: return String(localized: "android.radar_coverage_loading")
        case .found(let survey, let lowest)?:
            return String(
                format: String(localized: "android.radar_coverage_found"), AnpWeekText.day(survey.week.startIso),
                AnpWeekText.day(survey.week.endIso), survey.stationsWithPrice, PriceRadarText.amount(lowest, fuel)
            )
        case .empty?: return String(format: String(localized: "android.radar_coverage_none"), city.name)
        case .failed?: return String(localized: "android.radar_coverage_failed")
        }
    }
}
#endif
