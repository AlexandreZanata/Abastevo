import SwiftUI
import Network
import AnpFuelCore

/// Explore Tab + Station Detail + Price History + EV Explore + Location/Week Pickers + Quality/Suggest/FAQ.
public struct ExploreRootView: View {
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        ExploreHome(viewModel: viewModel, anp: viewModel.anpSurvey)
    }
}

/// Same order as Android's Explorar: tank or city difference, hero, benefits, price source, one card per fuel, map, shortcuts.
@MainActor
private struct ExploreHome: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    @Environment(\.colorScheme) private var scheme
    @AppStorage("home.benefits.dismissed") private var benefitsDismissed = false
    @State private var communitySelected = false
    @State private var metric: ExplorePriceMetric = .average
    @State private var retrySummary = 0

    private var needsSetup: Bool {
        !communitySelected && (anp.manifests.isEmpty || viewModel.selectedMunicipality == nil)
    }

    private var hasVehicle: Bool {
        viewModel.snapshot.vehicles.contains { $0.propulsion.supportsFuel }
    }

    var body: some View {
        NavigationStack(path: $viewModel.explorePath) {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    if let city = viewModel.followedCity {
                        EnergiaCard {
                            Text(String(localized: "android.home_city_followed", defaultValue: "Showing \(city.name), \(city.state.rawValue), where you are now"))
                            Button(String(localized: "android.home_city_followed_undo")) { viewModel.undoCityFollow() }
                                .buttonStyle(.abastevoText)
                        }
                    }
                    if !communitySelected, anp.hasHomeStatus {
                        AnpSyncStatusView(anp: anp)
                    }
                    // The driver's own tank leads; without a vehicle, the city's difference does.
                    if hasVehicle {
                        VehicleTankCarousel(app: viewModel, survey: anp)
                    }
                    if !communitySelected, let week = anp.displayWeek, let city = viewModel.selectedMunicipality,
                       let saving = CitySavingsRule.saving(anp.cityAverages) {
                        HomeSavingsCard(
                            saving: saving, parity: CitySavingsRule.ethanolParity(anp.cityAverages),
                            week: AnpWeekText.compact(week), city: "\(city.name), \(city.state.rawValue)"
                        ) {
                            viewModel.selectFuel(saving.product)
                            viewModel.activeSheet = .stations
                        }
                    }
                    if !hasVehicle, !needsSetup {
                        CommunityHeroCard { viewModel.activeSheet = .capturePrice }
                    }
                    if !benefitsDismissed, !needsSetup {
                        BenefitsCard { benefitsDismissed = true }
                    }
                    SegmentedChoice(
                        label: String(localized: "android.map_sheet_price_source"),
                        options: [
                            (value: false, title: String(localized: "android.home_source_anp")),
                            (value: true, title: String(localized: "android.home_source_community")),
                        ],
                        selection: $communitySelected
                    )
                    if communitySelected {
                        Text(String(localized: "android.home_community_prices_title"))
                            .font(.titleLarge)
                            .accessibilityAddTraits(.isHeader)
                        metricFilter
                        MunicipalPriceCard(app: viewModel, metric: metric, retry: $retrySummary)
                    } else {
                        officialPrices
                    }
                    if needsSetup {
                        if !hasVehicle {
                            CommunityHeroCard { viewModel.activeSheet = .capturePrice }
                        }
                        if !benefitsDismissed {
                            BenefitsCard { benefitsDismissed = true }
                        }
                    }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .abastevoScreen()
            .task { await viewModel.followCityIfDue() }
            .refreshable {
                await viewModel.refreshCityData()
                if communitySelected { retrySummary &+= 1 }
                else { await anp.manualSync() }
            }
        }
    }

    @ViewBuilder
    private var officialPrices: some View {
        if anp.manifests.isEmpty {
            EmptyStateCard(
                icon: "calendar_month_outlined",
                message: String(localized: "android.home_empty_message"),
                hint: String(localized: "android.home_empty_hint"),
                actionLabel: String(localized: "android.home_choose_survey_week")
            ) { viewModel.activeSheet = .weekPicker }
        } else if viewModel.selectedMunicipality == nil {
            EmptyStateCard(
                icon: "location_on_outlined",
                message: String(localized: "android.home_no_location_message"),
                hint: String(localized: "android.home_no_location_hint"),
                actionLabel: String(localized: "android.onboarding_setup_manual")
            ) { viewModel.activeSheet = .locationPicker }
            shortcuts
        } else if anp.cityAverages.isEmpty {
            EmptyStateCard(message: anp.availabilityText)
            shortcuts
        } else {
            Text(String(localized: "android.home_reference_prices_title"))
                .font(.titleLarge)
                .accessibilityAddTraits(.isHeader)
            metricFilter
            ForEach(anp.cityAverages, id: \.product) { average in
                AnpReferencePriceCard(average: average, metric: metric) {
                    viewModel.selectFuel(average.product)
                    viewModel.activeSheet = .stations
                }
            }
            if let note = anp.displayManifest?.operationalNote {
                Text(String(localized: "android.week_picker_operational_note", defaultValue: "Note: \(note)"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            Button { viewModel.selectTab(.map) } label: {
                HStack(spacing: 8) {
                    AbIcon("map", size: 20)
                    Text(String(localized: "android.home_open_map")).frame(maxWidth: .infinity, alignment: .leading)
                    AbIcon("arrow_forward", size: 20)
                }
                .frame(minHeight: 40)
            }
            .buttonStyle(.abastevoFilled)
            shortcuts
        }
    }

    private var metricFilter: some View {
        Menu {
            Picker(String(localized: "android.home_filter_title"), selection: $metric) {
                ForEach(ExplorePriceMetric.allCases, id: \.self) { choice in
                    Text(choice.title).tag(choice)
                }
            }
        } label: {
            SelectorCard(title: String(localized: "android.home_filter_button"), value: metric.title) {
                AbIcon("filter_list").foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "android.home_filter_button"))
        .accessibilityValue(metric.title)
    }

    private var shortcuts: some View {
        FlowRow {
            PillButton(title: String(localized: "android.nav_location"), icon: "location_on_outlined") { viewModel.activeSheet = .locationPicker }
            if viewModel.snapshot.surveyPreferences.showHistory {
                PillButton(title: String(localized: "android.nav_history"), icon: "history") { viewModel.activeSheet = .priceHistory }
            }
            PillButton(title: String(localized: "android.nav_stations"), icon: "local_gas_station_outlined") { viewModel.activeSheet = .stations }
            PillButton(title: String(localized: "android.nav_vehicles"), icon: "directions_car_outlined") { viewModel.activeSheet = .vehiclesLedger }
            PillButton(title: String(localized: "android.nav_settings"), icon: "settings_outlined") { viewModel.activeSheet = .settings }
        }
    }
}

/// B-BR-HOME-SAVINGS-01: what choosing the station changes in this city, before any account or vehicle.
private struct HomeSavingsCard: View {
    @Environment(\.colorScheme) private var scheme
    let saving: CitySaving
    let parity: EthanolParity?
    let week: String
    let city: String
    let viewStations: () -> Void

    private var lowest: String { AnpPriceRounding.formatBrl(milli: saving.lowestMilli, locale: .current) }
    private var average: String { AnpPriceRounding.formatBrl(milli: saving.averageMilli, locale: .current) }
    private var amount: String { AnpPriceRounding.formatBrl(milli: saving.amountMilli, locale: .current) }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(String(
                        format: String(localized: "android.home_savings_overline"), saving.product.localizedName, saving.litres
                    ))
                    .font(.labelMedium)
                    .foregroundStyle(AbastevoTheme.chromeMuted)
                    Text(String(format: String(localized: "android.home_savings_amount"), amount)).font(.headlineMedium)
                    Text(String(format: String(localized: "android.home_savings_detail"), lowest, average)).font(.bodyMedium)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityElement(children: .combine)
                ShareLink(item: shareText) {
                    AbIcon("share", size: 20)
                        .frame(width: 48, height: 48)
                        .background(AbastevoTheme.chromeControl, in: Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.home_savings_share"))
            }
            if let parity {
                Rectangle().fill(AbastevoTheme.chromeMuted.opacity(0.35)).frame(height: 1)
                HStack(spacing: 12) {
                    FuelIcon(.ethanol, size: 28)
                    VStack(alignment: .leading, spacing: 0) {
                        Text(String(format: String(localized: "android.home_savings_ethanol_ratio"), parity.wholePercent))
                            .font(.titleSmall)
                        Text(String(format: comparison(parity.position)))
                            .font(.bodySmall)
                            .foregroundStyle(AbastevoTheme.chromeMuted)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .accessibilityElement(children: .combine)
            }
            Button(action: viewStations) {
                Text(String(localized: "android.home_savings_action")).frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoOnHero)
            Text(String(format: String(localized: "android.home_savings_source"), week))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.chromeMuted)
        }
        .foregroundStyle(.white)
        .padding(16)
        .background(AbastevoTheme.hero(scheme), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    private func comparison(_ position: EthanolParityPosition) -> String {
        switch position {
        case .below: return String(localized: "android.home_savings_ethanol_below")
        case .even: return String(localized: "android.home_savings_ethanol_even")
        case .above: return String(localized: "android.home_savings_ethanol_above")
        }
    }

    /// The same figures with their source and week. No account, position or vehicle goes along.
    private var shareText: String {
        String(
            format: String(localized: "android.home_savings_share_text"),
            saving.product.localizedName, city, lowest, average, amount, saving.litres, week, ForumPublicPost.publicHome
        )
    }
}

private struct CommunityHeroCard: View {
    let contribute: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            VStack(alignment: .leading, spacing: 0) {
                Text(String(localized: "android.home_hero_title")).font(.titleLarge)
                Text(String(localized: "android.home_hero_title_accent"))
                    .font(.titleLarge)
                    .foregroundStyle(AbastevoTheme.heroMint)
                Text(String(localized: "android.home_hero_description"))
                    .font(.bodySmall)
                    .padding(.top, 4)
            }
            .foregroundStyle(.white)
            .containerRelativeFrame(.horizontal, alignment: .leading) { width, _ in width * 0.68 }
            .accessibilityElement(children: .combine)
            Button(action: contribute) {
                HStack(spacing: 8) {
                    AbIcon("add_circle", size: 20)
                    Text(String(localized: "android.home_hero_contribute")).font(.labelLarge)
                    AbIcon("arrow_forward", size: 18)
                }
                .foregroundStyle(AbastevoTheme.heroOnMint)
                .padding(.horizontal, 24)
                .padding(.vertical, 8)
                .frame(minHeight: 48)
                .background(AbastevoTheme.heroMint, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            }
            .buttonStyle(.plain)
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background {
            ZStack {
                AbastevoTheme.heroNavy
                GeometryReader { box in
                    Image(decorative: "CommunityHero")
                        .resizable()
                        .scaledToFill()
                        .frame(width: box.size.width, height: box.size.height, alignment: .trailing)
                        .clipped()
                }
                LinearGradient(stops: [
                    .init(color: AbastevoTheme.heroNavy.opacity(0.96), location: 0),
                    .init(color: AbastevoTheme.heroNavy.opacity(0.88), location: 0.65),
                    .init(color: AbastevoTheme.heroNavy.opacity(0.16), location: 1),
                ], startPoint: .leading, endPoint: .trailing)
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
    }
}

private struct BenefitsCard: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var textSize
    let dismiss: () -> Void

    var body: some View {
        // Three columns break words apart at the largest text sizes, so those get one row for each benefit.
        let columns = textSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 12)) : AnyLayout(HStackLayout(alignment: .top, spacing: 0))
        columns {
            benefit("ic_home_savings", String(localized: "android.home_benefit_savings"), Color(red: 0.125, green: 0.58, blue: 0.216))
            if !textSize.isAccessibilitySize { separator }
            benefit("ic_home_community", String(localized: "android.home_benefit_community"), Color(red: 0.078, green: 0.471, blue: 0.867))
            if !textSize.isAccessibilitySize { separator }
            benefit("ic_home_trust", String(localized: "android.home_benefit_trust"), Color(red: 0.961, green: 0.486, blue: 0))
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(.vertical, 16)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .overlay(alignment: .topTrailing) {
            Button(action: dismiss) {
                AbIcon("close", size: 20)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(String(localized: "android.home_benefits_dismiss"))
        }
    }

    private var separator: some View {
        Rectangle().fill(AbastevoTheme.divider(scheme).opacity(0.5)).frame(width: 1)
    }

    private func benefit(_ artwork: String, _ title: String, _ tint: Color) -> some View {
        let rows = textSize.isAccessibilitySize
        let layout = rows ? AnyLayout(HStackLayout(spacing: 12)) : AnyLayout(VStackLayout(spacing: 8))
        return layout {
            Image(decorative: artwork)
                .resizable()
                .scaledToFit()
                .frame(width: 28, height: 28)
                .frame(width: 44, height: 44)
                .background(tint.opacity(0.12), in: Circle())
            Text(title).font(.labelLarge).multilineTextAlignment(rows ? .leading : .center)
        }
        .padding(.horizontal, rows ? 16 : 8)
        .frame(maxWidth: .infinity, alignment: rows ? .leading : .center)
    }
}

/// One fuel: artwork, name, price in the fuel's color, stations and where the number comes from.
struct ReferencePriceCard: View {
    @Environment(\.colorScheme) private var scheme
    let product: FuelProduct
    let price: String
    let source: String
    var unit: String?
    var note: String?
    var stations: Int?
    var confirmations: Int64?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 14) {
                FuelIcon(product, size: 36)
                VStack(alignment: .leading, spacing: 4) {
                    HStack(spacing: 6) {
                        Text(product.localizedName).font(.bodyMedium)
                        if let confirmations { ConfirmationBadge(count: confirmations) }
                    }
                    Text(price)
                        .font(.headlineSmall)
                        .foregroundStyle(AbastevoTheme.fuelColor(product, colorScheme: scheme))
                    if let unit { Text(unit).font(.bodySmall) }
                    if let note { Text(note).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme)) }
                    if let stations {
                        Text(String(format: String(localized: "android.prices_station_count"), stations))
                            .font(.bodySmall)
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Text(source)
                    .font(.labelSmall)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 4)
                    .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(AbastevoTheme.primary(scheme)) }
                AbIcon("chevron_right")
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .multilineTextAlignment(.leading)
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
    }
}

/// How many drivers confirmed a community price.
struct ConfirmationBadge: View {
    @Environment(\.colorScheme) private var scheme
    let count: Int64

    var body: some View {
        HStack(spacing: 6) {
            AbIcon("verified", size: 16)
            Text(count.formatted()).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(String(localized: "community.confirmation_count", defaultValue: "Confirmations: \(count.formatted())"))
    }
}

@MainActor
public struct StationDetailSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord

    @StateObject private var dossier = StationDossierModel()
    @State private var readAttempt = 0
    @State private var showRoute = false
    @State private var captureTarget: StationRecord?

    private struct ReadScope: Hashable {
        let stationId: String
        let origin: String
        let attempt: Int
    }

    public var body: some View {
        let read = ReadScope(stationId: station.id, origin: viewModel.snapshot.apiEnvironment.origin, attempt: readAttempt)
        let current = dossier.matches(seed: station, origin: read.origin)
        let verified = current ? dossier.canonicalStation : nil
        let identityState: StationDossierModel.IdentityState = current ? dossier.identityState : .loading
        let displayStation = verified ?? station
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    identityCard(displayStation, state: identityState)
                    if current, identityState != .notFound {
                        StationDossierPricesCard(viewModel: viewModel, dossier: dossier, retry: retry)
                        StationOfficialHistoryCard(viewModel: viewModel, station: displayStation)
                    }

                    if let canonical = verified {
                        StationLinkedPlacesCard(app: viewModel, evCatalog: viewModel.evCatalog, stationId: canonical.id)
                        StationQualityCard(viewModel: viewModel, station: canonical, fuel: viewModel.snapshot.selectedFuel)
                        StationFeedbackCard(app: viewModel, station: canonical, fuel: viewModel.snapshot.selectedFuel)
                            .id(canonical.id + viewModel.snapshot.selectedFuel.wireCode)
                        StationCommentComposerCard(viewModel: viewModel, station: canonical)
                        StationBusinessProfileCard(
                            viewModel: viewModel, canonicalStationId: canonical.id, fuel: viewModel.snapshot.selectedFuel
                        )
                        if let registry = dossier.identity {
                            StationCorrectionEntry(app: viewModel, dossier: registry)
                                .id(canonical.id + read.origin)
                            StationDirectorySourcesCard(dossier: registry)
                        }
                        StationOwnerCard()
                    } else {
                        if identityState == .unavailable && CommunityWire.isUuid(station.id) {
                            StationLinkedPlacesCard(app: viewModel, evCatalog: viewModel.evCatalog, stationId: station.id)
                        }
                        EnergiaCard {
                            Text(String(localized: "android.station_page_experience_title"))
                                .font(.titleMedium)
                            Text(String(localized: "android.station_page_participation_pending"))
                                .font(.bodySmall)
                                .foregroundStyle(.secondary)
                            Button(String(localized: "android.action_retry"), action: retry).buttonStyle(.abastevoOutlined)
                        }
                    }
                }
                .padding(16)
            }
            .task(id: read) {
                await dossier.load(station, on: viewModel)
            }
            .pageCover(item: $captureTarget) { target in
                CapturePriceSheetView(viewModel: viewModel, station: target)
            }
            .pageCover(isPresented: $showRoute) {
                let station = displayStation
                NativeRouteSheetView(viewModel: viewModel, station: station)
            }
            .rootPageTitle(String(localized: "android.station_profile_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private func retry() { readAttempt += 1 }

    @ViewBuilder
    private func identityCard(_ displayStation: StationRecord, state: StationDossierModel.IdentityState) -> some View {
        BrandBanner()
        Text(String(localized: "android.station_page_artwork_note"))
            .font(.labelSmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
        HStack(alignment: .top, spacing: 14) {
            AbastevoMark(size: 40)
                .padding(12)
                .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
            VStack(alignment: .leading, spacing: 4) {
                Text(displayStation.name)
                    .font(.titleLarge)
                    .accessibilityAddTraits(.isHeader)
                if !displayStation.brand.isEmpty {
                    Text(String(format: String(localized: "android.stations_brand_label"), displayStation.brand))
                        .font(.titleSmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                if let promotion = displayStation.ownerPromotionText {
                    Text(String(localized: "station.price.promotion", defaultValue: "Reported promotion: \(promotion)"))
                        .font(.labelMedium)
                        .foregroundStyle(AbastevoTheme.accent(scheme))
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if state == .loading { ProgressView() }
        }
        HStack(alignment: .top, spacing: 8) {
            AbIcon("location_on", size: 20)
            VStack(alignment: .leading, spacing: 2) {
                let address = [displayStation.address, displayStation.neighborhood].filter { !$0.isEmpty }.joined(separator: " – ")
                if !address.isEmpty { Text(address).font(.bodyMedium) }
                Text(displayStation.pinTier.localizedLabel)
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                if state != .resolved, let cnpj = BrazilianCNPJ.normalized(displayStation.cnpj) {
                    Text(String(localized: "station.price.tax_id", defaultValue: "CNPJ: \(cnpj)"))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
        }
        if state == .unavailable || state == .notFound {
            Text(state == .notFound ? String(localized: "station.dossier.not_found")
                 : String(localized: "android.station_profile_unavailable"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            Button(String(localized: "android.feed_retry"), action: retry).buttonStyle(.abastevoWideOutlined)
        }
        Button { showRoute = true } label: {
            Text(String(localized: "android.map_route_go")).frame(maxWidth: .infinity)
        }
        .buttonStyle(.abastevoFilled)
        .disabled(state == .notFound || !displayStation.pinTier.allowsMapPin)
        Button { captureTarget = displayStation } label: {
            Text(String(localized: "android.nav_update_price")).frame(maxWidth: .infinity)
        }
        .buttonStyle(.abastevoOutlined)
        .disabled(state != .resolved)
        let saved = viewModel.visibleSavedMap.hasStation(displayStation.id)
        Button { viewModel.toggleSavedStation(displayStation) } label: {
            HStack(spacing: 8) {
                AbIcon(saved ? "bookmark" : "bookmark_border", size: 20)
                Text(saved ? String(localized: "android.map25_favorite_remove") : String(localized: "android.map25_favorite_add"))
            }
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(.abastevoOutlined)
        .disabled(state == .notFound || viewModel.currentSavedMapScope == nil)
    }
}

/// Default artwork of every station: the brand, never a business badge.
private struct BrandBanner: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(spacing: 14) {
            AbastevoMark(size: 72)
            Image(decorative: "abastevo_wordmark")
                .renderingMode(scheme == .dark ? .template : .original)
                .resizable()
                .scaledToFit()
                .foregroundStyle(.white)
                .containerRelativeFrame(.horizontal) { width, _ in width * 0.62 }
        }
        .padding(28)
        .frame(maxWidth: .infinity)
        .background(scheme == .dark ? AbastevoTheme.darkElevated : AbastevoTheme.paper, in: RoundedRectangle(cornerRadius: 32, style: .continuous))
        .accessibilityHidden(true)
    }
}

/// Android's two steps: the state, then its municipalities. A search also finds a city directly.
public struct LocationPickerSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @State private var showWeeks = false
    @State private var query = ""
    @State private var selectedState: BrazilianState?
    @State private var resolving = false
    @State private var failure: String?
    @State private var lookup: Task<Void, Never>?

    private var hasWeek: Bool { viewModel.anpSurvey.displayWeek != nil }

    private func choose(_ city: Municipality) {
        lookup?.cancel()
        resolving = false
        if viewModel.selectMunicipality(city) { dismiss() }
        else { failure = viewModel.anpSurvey.displayWeek == nil ? nil : String(localized: "anp.error.save") }
    }

    private func useDeviceCity() {
        guard !resolving else { return }
        failure = nil
        resolving = true
        lookup = Task {
            let city = await viewModel.deviceCity()
            guard !Task.isCancelled else { return }
            resolving = false
            if let city { choose(city) }
            else { failure = String(localized: "android.onboarding_location_failed") }
        }
    }

    private var states: [BrazilianState] {
        let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !term.isEmpty else { return BrazilianState.allCases.sorted { $0.fullName < $1.fullName } }
        return BrazilianState.allCases.filter {
            $0.fullName.localizedStandardContains(term) || $0.rawValue.caseInsensitiveCompare(term) == .orderedSame
        }.sorted { $0.fullName < $1.fullName }
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    VStack(alignment: .leading, spacing: 12) {
                        if !hasWeek {
                            Text(String(localized: "anp.week.no_downloads_full")).font(.bodyMedium)
                            Button { showWeeks = true } label: {
                                Text(String(localized: "android.home_choose_survey_week")).frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.abastevoFilled)
                        } else if selectedState == nil {
                            Button(action: useDeviceCity) {
                                HStack(spacing: 8) {
                                    if resolving { ProgressView() } else { AbIcon("my_location", size: 20) }
                                    Text(resolving ? String(localized: "android.onboarding_location_resolving") : String(localized: "android.location_use_current"))
                                }
                                .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.abastevoOutlined)
                            .disabled(resolving)
                        }
                        if let failure {
                            Text(failure).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                        SearchField(
                            placeholder: selectedState == nil ? String(localized: "android.location_search_state_hint")
                                : String(localized: "android.location_search_municipality_hint"),
                            text: $query
                        )
                        Text(selectedState.map { String(format: String(localized: "android.location_municipality_label"), $0.fullName) }
                             ?? String(localized: "android.location_state_label"))
                            .font(.titleSmall)
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                            .accessibilityAddTraits(.isHeader)
                        if selectedState == nil, let city = viewModel.selectedMunicipality {
                            Text(String(format: String(localized: "android.location_current_selection"), city.name, city.state.rawValue))
                                .font(.bodyMedium)
                                .foregroundStyle(AbastevoTheme.accent(scheme))
                        }
                    }
                    .padding(.horizontal, 16)
                    .padding(.vertical, 12)
                    results
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .pageCover(isPresented: $showWeeks) { WeekPickerSheetView(viewModel: viewModel) }
            .onDisappear { lookup?.cancel() }
            .rootPageTitle(String(localized: "android.location_picker_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton {
                        if selectedState == nil { dismiss() } else {
                            selectedState = nil
                            query = ""
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var results: some View {
        if viewModel.municipalityCatalog.count == 0 {
            EmptyStateCard(message: String(localized: "city.search.unavailable")).padding(16)
        } else if let selectedState {
            cityRows(viewModel.municipalityCatalog.search(query: query, state: selectedState))
        } else {
            let matches = states
            ForEach(matches) { state in
                row(state.fullName, detail: state.rawValue, selected: false) {
                    selectedState = state
                    query = ""
                }
            }
            if !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                let cities = viewModel.municipalityCatalog.search(query: query, state: nil)
                if matches.isEmpty || !cities.isEmpty { cityRows(cities) }
            }
        }
    }

    @ViewBuilder
    private func cityRows(_ cities: [Municipality]) -> some View {
        if cities.isEmpty {
            EmptyStateCard(message: String(localized: "android.location_search_no_matches")).padding(16)
        }
        ForEach(cities) { city in
            row(city.name, detail: city.state.fullName, selected: city.ibgeCode == viewModel.selectedMunicipality?.ibgeCode) { choose(city) }
                .disabled(!hasWeek)
        }
    }

    private func row(_ title: String, detail: String, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            VStack(spacing: 0) {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title).font(.bodyLarge).foregroundStyle(AbastevoTheme.primary(scheme))
                        Text(detail).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                    Spacer()
                    if selected { AbIcon("check").foregroundStyle(AbastevoTheme.accent(scheme)) }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 10)
                RowDivider()
            }
            .background(AbastevoTheme.cardBackground(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

private struct VehicleTankRow: Identifiable, Sendable {
    let vehicle: VehicleRecord
    let details: VehicleLocalDetails?
    let estimate: VehicleTankEstimate?
    var id: String { vehicle.id }
}

private struct VehicleTankInput: Equatable, Sendable {
    let owner: VehicleEditorContext
    let revision: UUID
    let vehicles: [VehicleRecord]
    let city: Municipality?
    let week: AnpSurveyWeekRef?
    let averages: [AnpMunicipalityAverage]
    let stations: [AnpStationWeekPrice]
    let inBackground: Bool
    let readingStations: Bool

    func read(from store: VehicleDetailsStore) -> [VehicleTankRow] {
        let rows = week.map { AnpWeekRows(week: $0, averages: averages, stations: stations) }
        var cards: [VehicleTankRow] = []
        for vehicle in vehicles {
            guard !Task.isCancelled else { return [] }
            let details = try? store.load(id: vehicle.id, scope: owner.scope)
            var estimate: VehicleTankEstimate?
            if let details, let city, let rows {
                estimate = TankFillUseCase.vehicleEstimate(
                    vehicle: vehicle, preference: details.preference, city: city, rows: rows
                )
            }
            cards.append(VehicleTankRow(vehicle: vehicle, details: details, estimate: estimate))
        }
        return cards
    }
}

/// BR-024. Vehicle pricing always follows the displayed ANP survey, even on the Community feed.
@MainActor
private struct VehicleTankCarousel: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var survey: AnpSurveyModel
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.scenePhase) private var phase
    @Environment(\.colorScheme) private var scheme
    @Environment(\.locale) private var locale
    @State private var loaded: (input: VehicleTankInput, cards: [VehicleTankRow])?
    @State private var routeTarget: StationRecord?
    @State private var pendingRouteID: String?
    @State private var failedRouteID: String?

    private var input: VehicleTankInput {
        VehicleTankInput(
            owner: app.vehicleEditorContext, revision: app.vehicleDetailsRevision,
            vehicles: app.snapshot.vehicles.filter { $0.propulsion.supportsFuel },
            city: app.selectedMunicipality, week: survey.displayWeek,
            averages: survey.cityAverages, stations: survey.displayStations,
            inBackground: phase == .background, readingStations: survey.readingStations
        )
    }

    var body: some View {
        let request = input
        VStack(alignment: .leading, spacing: 0) {
            if let loaded, loaded.input == request {
                ScrollView(.horizontal) {
                    HStack(alignment: .top, spacing: 12) {
                        ForEach(loaded.cards) { row in
                            card(row, city: request.city, week: request.week)
                                .containerRelativeFrame(.horizontal) { width, _ in
                                    loaded.cards.count == 1 ? width : width * 0.85
                                }
                        }
                    }
                    .scrollTargetLayout()
                }
                .scrollTargetBehavior(.viewAligned)
                .scrollIndicators(.hidden)
            } else {
                ProgressView(String(localized: "android.home_tank_fill_cost_title"))
                    .frame(maxWidth: .infinity, minHeight: 202)
            }
        }
        .task(id: request) {
            pendingRouteID = nil
            failedRouteID = nil
            loaded = nil
            guard !request.vehicles.isEmpty, !request.inBackground, !request.readingStations else { return }
            let store = app.vehicleDetails
            let worker = Task.detached(priority: .userInitiated) { request.read(from: store) }
            let cards = await withTaskCancellationHandler(operation: { await worker.value }, onCancel: { worker.cancel() })
            guard !Task.isCancelled, input == request else { return }
            loaded = (request, cards)
        }
        .task(id: pendingRouteID) { await resolvePendingRoute() }
        .pageCover(item: $routeTarget) { target in
            NativeRouteSheetView(viewModel: app, station: target, source: .anp)
        }
    }

    private func card(_ row: VehicleTankRow, city: Municipality?, week: AnpSurveyWeekRef?) -> some View {
        let total = row.estimate.map { LedgerFormat.money($0.totalCentavos) }
            ?? String(localized: "android.home_tank_fill_cost_unavailable")
        let volume = LedgerUnits.formatScaled(row.vehicle.tankCapacityMilliLiters, fractionDigits: 3, locale: locale)
        return VStack(alignment: .leading, spacing: 8) {
            Button { app.activeSheet = .vehiclesLedger } label: {
                let layout = typeSize.isAccessibilitySize
                    ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8))
                    : AnyLayout(HStackLayout(spacing: 12))
                layout {
                    thumbnail(row).accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 4) {
                        Text(String(localized: "android.home_tank_fill_cost_title"))
                            .font(.labelMedium).foregroundStyle(AbastevoTheme.chromeMuted)
                        Text(total).font(.displaySmall).minimumScaleFactor(0.6)
                        Text(String(
                            format: String(localized: "android.home_tank_fill_cost_vehicle_format"),
                            row.vehicle.name, volume
                        ))
                        .font(.titleMedium)
                        Text(row.vehicle.primaryFuel.localizedName).font(.bodyMedium)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityHint(String(localized: "android.profile_tool_vehicles_title"))
            if let week {
                Text(String(localized: "android.home_source_anp") + " · " + AnpWeekText.compact(week))
                    .font(.bodySmall)
            }
            priceDetails(row, city: city, week: week)
            NavigationLink {
                VehicleEditorView(viewModel: app, existing: row.vehicle)
            } label: {
                Label(String(localized: "android.vehicle_edit"), systemImage: "pencil").frame(minHeight: 44)
            }
            .buttonStyle(.plain)
            .foregroundStyle(AbastevoTheme.accentDark)
        }
        .multilineTextAlignment(.leading)
        .fixedSize(horizontal: false, vertical: true)
        .padding(16)
        .frame(maxWidth: .infinity, minHeight: 202, alignment: .leading)
        .foregroundStyle(AbastevoTheme.paper)
        .background(AbastevoTheme.hero(scheme), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .privacySensitive()
    }

    @ViewBuilder
    private func thumbnail(_ row: VehicleTankRow) -> some View {
        if let jpeg = row.details?.jpeg {
            VehiclePhotoPreview(data: jpeg)
                .frame(width: 88, height: 88)
                .clipShape(RoundedRectangle(cornerRadius: 14))
        } else {
            AbIcon("directions_car", size: 36)
                .frame(width: 88, height: 88)
                .background(AbastevoTheme.darkElevated, in: RoundedRectangle(cornerRadius: 14))
        }
    }

    @ViewBuilder
    private func priceDetails(_ row: VehicleTankRow, city: Municipality?, week: AnpSurveyWeekRef?) -> some View {
        if row.details == nil {
            Text(String(localized: "vehicle.storage_unavailable")).font(.bodySmall)
        } else if row.vehicle.primaryFuel.unitWire != "L" {
            Text(String(localized: "tank.vehicle.incompatible_unit")).font(.bodySmall)
        } else if city == nil {
            Button(String(localized: "android.feed_choose_city")) { app.activeSheet = .locationPicker }
                .buttonStyle(.abastevoOnHero)
        } else if week == nil {
            Button(String(localized: "anp.survey")) { app.activeSheet = .weekPicker }
                .buttonStyle(.abastevoOnHero)
        } else if let estimate = row.estimate, let city {
            if row.details?.preference.stationCNPJ != nil, estimate.source != .specific {
                Text(String(localized: "tank.vehicle.preferred_missing")).font(.bodySmall)
            }
            Text(sourceLabel(estimate.source) + " · " + String(
                format: String(localized: "tank.vehicle.unit_price"), AbastevoTheme.formatBrlMilli(estimate.unitMilli)
            ))
                .font(.bodySmall)
            if let station = estimate.station {
                Text(String(format: String(localized: "android.home_tank_fill_cost_station_name"), station.displayName))
                    .font(.bodyMedium)
                routeControl(row, estimate: estimate, city: city)
            }
        } else {
            Text(String(localized: "tank.vehicle.no_observation")).font(.bodySmall)
        }
    }

    @ViewBuilder
    private func routeControl(_ row: VehicleTankRow, estimate: VehicleTankEstimate, city: Municipality) -> some View {
        let local = estimate.routeStation(in: app.stations, city: city)
        if local != nil || (!app.isOfflineSimulation && estimate.needsDirectoryLookup(in: app.stations, city: city)) {
            Button {
                guard input == loaded?.input else { return }
                failedRouteID = nil
                if let target = estimate.routeStation(in: app.stations, city: city) {
                    routeTarget = target
                } else if estimate.needsDirectoryLookup(in: app.stations, city: city) {
                    pendingRouteID = row.id
                }
            } label: {
                HStack {
                    if pendingRouteID == row.id { ProgressView() }
                    Label(String(localized: "android.home_tank_fill_cost_go_to_station"), systemImage: "location.fill")
                }
                .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.abastevoOnHero)
            .disabled(pendingRouteID != nil)
            if failedRouteID == row.id {
                Text(String(localized: "map.route.destination_unverified")).font(.bodySmall)
            }
        } else {
            Text(String(localized: "map.route.destination_unverified")).font(.bodySmall)
        }
    }

    /// A page can omit the selected public CNPJ. Resolve only on a tap, with no vehicle or GPS data.
    private func resolvePendingRoute() async {
        guard let id = pendingRouteID else { return }
        defer {
            if !Task.isCancelled, pendingRouteID == id { pendingRouteID = nil }
        }
        guard let loaded, input == loaded.input, let city = loaded.input.city,
              let estimate = loaded.cards.first(where: { $0.id == id })?.estimate,
              let station = estimate.station, let cnpj = BrazilianCNPJ.normalized(station.cnpj),
              estimate.needsDirectoryLookup(in: app.stations, city: city), !app.isOfflineSimulation else { return }
        let dossier = try? await app.socialReadClient().fetchStationDossier(.legacyCNPJ(cnpj))
        guard !Task.isCancelled, pendingRouteID == id, input == loaded.input, !app.isOfflineSimulation else { return }
        guard let dossier, dossier.state == nil || dossier.state == city.state,
              let target = estimate.routeStation(in: [dossier.station], city: city),
              estimate.needsDirectoryLookup(in: app.stations, city: city) ||
                estimate.routeStation(in: app.stations, city: city)?.id == target.id else {
            failedRouteID = id
            return
        }
        routeTarget = target
    }

    private func sourceLabel(_ source: VehicleTankEstimate.Source) -> String {
        switch source {
        case .specific: return String(localized: "android.vehicle_price_source_specific")
        case .cheapest: return String(localized: "android.vehicle_price_source_cheapest")
        case .minimum: return String(localized: "tank.vehicle.minimum")
        }
    }
}

private extension ExplorePriceMetric {
    var title: String {
        switch self {
        case .average: return String(localized: "android.home_filter_default")
        case .minimum: return String(localized: "android.home_filter_lowest")
        case .maximum: return String(localized: "android.home_filter_highest")
        }
    }
}

/// The first feed page is scoped to one product and cannot stand in for this projection.
@MainActor
private struct MunicipalPriceCard: View {
    @ObservedObject var app: AppStateViewModel
    let metric: ExplorePriceMetric
    @Binding var retry: Int
    @Environment(\.colorScheme) private var colors
    @Environment(\.scenePhase) private var phase

    private struct Scope: Equatable {
        let environment: ApiEnvironment
        let city: Municipality
    }
    private struct Request: Equatable {
        let scope: Scope
        let offline: Bool
        let retry: Int
    }

    @State private var displayed: Scope?
    @State private var summary: CommunityCityPrices?
    @State private var loading = false
    @State private var failed = false
    @State private var cached = false
    @State private var connected = true
    @State private var generation = UUID()
    @State private var monitor: NWPathMonitor?

    private var scope: Scope? {
        app.selectedMunicipality.map { Scope(environment: app.snapshot.apiEnvironment, city: $0) }
    }

    private var active: Bool {
        phase == .active && app.hasAcceptedTerms && app.selectedTab == .explore &&
            app.explorePath.isEmpty && app.activeSheet == nil
    }

    private var request: Request? {
        guard active, let scope else { return nil }
        return Request(scope: scope, offline: !connected || app.isOfflineSimulation || scope.environment == .preview, retry: retry)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if scope == nil {
                EmptyStateCard(
                    icon: "location_on_outlined",
                    message: String(localized: "android.home_no_location_message"),
                    hint: String(localized: "android.home_no_location_hint"),
                    actionLabel: String(localized: "android.onboarding_setup_manual")
                ) { app.activeSheet = .locationPicker }
            } else if displayed == scope {
                if loading { ProgressView().frame(maxWidth: .infinity) }
                if let summary {
                    let dates = summary.items.map(\.expiresAt) + [summary.generatedAt.addingTimeInterval(60), Date()]
                    TimelineView(.explicit(dates.sorted())) { _ in
                        VStack(alignment: .leading, spacing: 12) { prices(summary, at: Date()) }
                    }
                    if failed {
                        Button(String(localized: "android.feed_retry")) { retry &+= 1 }.buttonStyle(.abastevoText)
                    }
                } else if failed {
                    unavailable
                }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .task(id: request) { await reload(request) }
        .onChange(of: active, initial: true) { _, visible in watchNetwork(visible) }
        .onDisappear {
            generation = UUID()
            watchNetwork(false)
        }
    }

    @ViewBuilder
    private func prices(_ page: CommunityCityPrices, at now: Date) -> some View {
        let live = page.live(at: now)
        if let updated = live.map(\.updatedAt).max() {
            Text(String(localized: "android.home_community_updated", defaultValue: "Community · updated \(updated.formatted(date: .abbreviated, time: .shortened))"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
            if cached || failed || now.timeIntervalSince(page.generatedAt) >= 60 {
                Text(String(localized: "android.feed_cached_hint")).font(.bodySmall)
            }
            ForEach(live, id: \.product) { row in
                ReferencePriceCard(
                    product: row.product, price: AbastevoTheme.formatBrlMilli(row.featured(metric)),
                    source: String(localized: "android.home_source_community"), unit: row.product.communityUnitLabel,
                    stations: Int(row.stationCount), confirmations: row.confirmations(metric).map { Int64($0) }
                ) {
                    app.selectFuel(row.product)
                    app.selectTab(.community)
                }
            }
        } else if failed {
            unavailable
        } else if !loading {
            EmptyStateCard(
                icon: "groups_outlined",
                message: String(localized: "android.home_community_empty"),
                hint: String(localized: "android.home_community_empty_hint"),
                actionLabel: String(localized: "android.community_action_contribute")
            ) { app.activeSheet = .capturePrice }
        }
    }

    private var unavailable: some View {
        EmptyStateCard(
            icon: "cloud_off_outlined",
            message: String(localized: "android.home_community_unavailable"),
            actionLabel: String(localized: "android.feed_retry")
        ) { retry &+= 1 }
    }

    private func watchNetwork(_ visible: Bool) {
        monitor?.cancel()
        monitor = nil
        guard visible else { return }
        let next = NWPathMonitor()
        monitor = next
        next.pathUpdateHandler = { [weak next] path in
            let online = path.status != .unsatisfied
            Task { @MainActor [weak next] in
                guard let next, monitor === next else { return }
                connected = online
            }
        }
        next.start(queue: DispatchQueue(label: "com.anpfuel.municipal-prices"))
    }

    private func reload(_ target: Request?) async {
        guard !Task.isCancelled else { return }
        let token = UUID()
        generation = token
        loading = false
        guard let target else { return }
        let city = target.scope.city
        let origin = target.scope.environment.origin
        let cache = app.publicReadCache
        let snapshot = await Task.detached {
            cache.summary(origin: origin, state: city.state, code: city.ibgeCode)
        }.value
        guard !Task.isCancelled, token == generation, target == request else { return }
        summary = snapshot
        displayed = target.scope
        cached = summary != nil
        failed = target.offline
        guard !target.offline else { return }
        let client = AbastevoHttpClient(environment: target.scope.environment)
        var failures = 0
        while !Task.isCancelled && token == generation && target == request {
            loading = true
            do {
                let fresh = try await client.fetchCommunitySummary(city: city)
                guard !Task.isCancelled, token == generation, target == request else { return }
                summary = fresh
                failed = false
                cached = false
                failures = 0
                loading = false
                cache.saveSummary(fresh, origin: origin)
            } catch {
                guard !Task.isCancelled, token == generation, target == request else { return }
                failed = true
                loading = false
                failures += 1
                if failures >= 5 { return }
            }
            let delay: TimeInterval
            if failures > 0 {
                delay = TimeInterval(15 << (failures - 1))
            } else {
                let now = Date()
                let staleIn = (summary?.generatedAt.timeIntervalSince(now) ?? 0) + 60
                let expiresIn = summary?.live(at: now).map(\.expiresAt).min()?.timeIntervalSince(now) ?? 60
                delay = max(5, min(60, staleIn, expiresIn))
            }
            do { try await Task.sleep(for: .seconds(delay)) } catch { return }
        }
    }
}
