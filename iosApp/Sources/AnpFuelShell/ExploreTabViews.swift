import SwiftUI
import Network
import AnpFuelCore

/// Explore Tab + Station Detail + Price History + EV Explore + Location/Week Pickers + Quality/Suggest/FAQ.
public struct ExploreRootView: View {
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        ExploreHome(viewModel: viewModel, anp: viewModel.anpSurvey, engagement: viewModel.engagement)
    }
}

/// Same order as Android's Explorar: tank, city difference, contribute, one offer, price source, one card per fuel, map, shortcuts.
@MainActor
private struct ExploreHome: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    @ObservedObject var engagement: DriverEngagementModel
    @AppStorage("home.benefits.dismissed") private var benefitsDismissed = false
    @Environment(\.dynamicTypeSize) private var typeSize
    @StateObject private var connection = ConnectionWatch()
    @State private var twoColumnsFit = false
    @State private var metric: ExplorePriceMetric = .average
    @State private var retrySummary = 0

    private var communitySelected: Bool { viewModel.exploreShowsCommunity }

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
                    if !communitySelected, anp.hasHomeStatus { AnpSyncStatusView(anp: anp) }
                    if !connection.isOnline, communitySelected || !anp.manifests.isEmpty {
                        StatusBanner(text: String(localized: "android.banner_offline"), tone: .warning)
                    }
                    VStack(alignment: .leading, spacing: 0) {
                        if hasVehicle || !needsSetup { highlights }
                        sourceSwitch
                    }
                    if communitySelected { communityPrices } else { officialPrices }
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
            .passingMessage(message)
            .onGeometryChange(for: Bool.self) { $0.size.width >= 760 } action: { twoColumnsFit = $0 }
            .task { await viewModel.followCityIfDue() }
            .refreshable {
                await viewModel.refreshCityData()
                if communitySelected { retrySummary &+= 1 }
                else { await anp.manualSync() }
            }
            .onAppear { connection.start() }
            .onDisappear { connection.stop() }
        }
    }

    /// What just happened, one at a time: the city that was followed, alerts turned on, the result of a check.
    private var message: PassingMessage? {
        if let city = viewModel.followedCity {
            return PassingMessage(
                id: "city-" + city.ibgeCode,
                text: String(localized: "android.home_city_followed", defaultValue: "Showing \(city.name), \(city.state.rawValue), where you are now"),
                actionLabel: String(localized: "android.home_city_followed_undo"),
                action: { viewModel.undoCityFollow() }, shown: { viewModel.cityFollowShown() }
            )
        }
        if engagement.alertsJustEnabled {
            return PassingMessage(id: "alerts", text: String(localized: "android.weekly_alert_ready"), shown: {
                engagement.alertsJustEnabled = false
            })
        }
        guard !communitySelected, let notice = anp.notice else { return nil }
        let text = anp.noticeText(notice)
        return PassingMessage(id: "week-" + text, text: text, shown: { anp.noticeShown(notice) })
    }

    private var sourceSwitch: some View {
        SegmentedChoice(
            label: String(localized: "android.map_sheet_price_source"),
            options: [
                (value: false, title: String(localized: "android.home_source_anp")),
                (value: true, title: String(localized: "android.home_source_community")),
            ],
            selection: $viewModel.exploreShowsCommunity
        )
    }

    @ViewBuilder
    private var communityPrices: some View {
        Text(String(localized: "android.home_community_prices_title"))
            .font(.titleLarge)
            .accessibilityAddTraits(.isHeader)
        metricFilter
        MunicipalPriceCard(app: viewModel, metric: metric, retry: $retrySummary)
        if viewModel.selectedMunicipality == nil { shortcuts }
    }

    private var wide: Bool { twoColumnsFit && !typeSize.isAccessibilitySize }

    private var highlights: some View {
        let saving = communitySelected ? nil : CitySavingsRule.saving(anp.cityAverages)
        let sideBySide = wide && hasVehicle && !needsSetup && saving != nil && anp.displayWeek != nil
        let layout = sideBySide
            ? AnyLayout(HStackLayout(alignment: .top, spacing: 16))
            : AnyLayout(VStackLayout(alignment: .leading, spacing: 0))
        return layout {
            if hasVehicle {
                VehicleTankCarousel(app: viewModel, survey: anp)
                    .frame(maxWidth: .infinity)
                    .padding(.bottom, 12)
            }
            VStack(alignment: .leading, spacing: 0) {
                if let saving { savingsCard(saving) }
                if !needsSetup {
                    if !hasVehicle {
                        CommunityHeroCard { viewModel.activeSheet = .capturePrice }.padding(.bottom, 12)
                    }
                    ExploreDriverPrompt(
                        host: viewModel, engagement: engagement,
                        showsPrices: !communitySelected && !anp.cityAverages.isEmpty
                    ) {
                        if !benefitsDismissed { BenefitsCard { benefitsDismissed = true }.padding(.bottom, 12) }
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    @ViewBuilder
    private func savingsCard(_ saving: CitySaving) -> some View {
        if let week = anp.displayWeek, let city = viewModel.selectedMunicipality {
            HomeSavingsCard(
                saving: saving, averages: anp.cityAverages, week: AnpWeekText.compact(week), city: city,
                garage: viewModel.snapshot.vehicles
            ) {
                viewModel.selectFuel(saving.product)
                viewModel.activeSheet = .stations
            }
            .padding(.bottom, 12)
        }
    }

    @ViewBuilder
    private var priceCards: some View {
        ForEach(anp.cityAverages, id: \.product) { average in
            AnpReferencePriceCard(average: average, metric: metric) {
                viewModel.selectFuel(average.product)
                viewModel.activeSheet = .stations
            }
        }
    }

    @ViewBuilder
    private var officialPrices: some View {
        if anp.manifests.isEmpty {
            FirstSurveyCard(anp: anp) { viewModel.activeSheet = .weekPicker }
        } else if viewModel.selectedMunicipality == nil {
            EmptyStateCard(
                icon: "location_on_outlined",
                message: String(localized: "android.home_no_location_message"),
                hint: String(localized: "android.home_no_location_hint"),
                actionLabel: String(localized: "android.onboarding_setup_manual")
            ) { viewModel.activeSheet = .locationPicker }
            shortcuts
        } else if anp.cityAverages.isEmpty {
            MissingCityPrices(anp: anp)
            shortcuts
        } else {
            Text(String(localized: "android.home_reference_prices_title"))
                .font(.titleLarge)
                .accessibilityAddTraits(.isHeader)
            metricFilter
            if wide {
                LazyVGrid(columns: [GridItem(.flexible(), spacing: 16), GridItem(.flexible())], spacing: 12) {
                    priceCards
                }
            } else {
                priceCards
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
        MetricFilter(metric: $metric)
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

/// Which statistic of the source the cards show. The native menu stands for Android's dialog.
private struct MetricFilter: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var metric: ExplorePriceMetric

    var body: some View {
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
}

/// Nothing downloaded yet: the first week on its way, what went wrong with it, or how to start.
private struct FirstSurveyCard: View {
    @ObservedObject var anp: AnpSurveyModel
    let chooseWeek: () -> Void

    var body: some View {
        if let week = anp.newWeekInTransfer {
            LoadingStateView(message: String(format: String(localized: "android.onboarding_setup_import"), AnpWeekText.compact(week)))
        } else if anp.isCheckingLatest {
            LoadingStateView(message: String(localized: "android.onboarding_survey_finding"))
        } else if let error = anp.syncError {
            ErrorStateView(message: error) { Task { await anp.manualSync() } }
            Button(String(localized: "android.onboarding_survey_change"), action: chooseWeek)
                .buttonStyle(.abastevoOutlined)
                .frame(maxWidth: .infinity)
        } else {
            EmptyStateCard(
                icon: "calendar_month_outlined",
                message: String(localized: "android.home_empty_message"),
                hint: String(localized: "android.home_empty_hint"),
                actionLabel: String(localized: "android.home_choose_survey_week"), action: chooseWeek
            )
        }
    }
}

/// The week has no price for this city; ANP's own note may say why.
private struct MissingCityPrices: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var anp: AnpSurveyModel

    var body: some View {
        VStack(spacing: 12) {
            AbIcon(anp.cityAvailability == .neverInAnp ? "location_off_outlined" : "event_busy_outlined", size: 48)
            Text(String(localized: "android.state_empty_title"))
                .font(.titleMedium)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .accessibilityAddTraits(.isHeader)
            Text(anp.availabilityText).font(.bodyLarge)
            if let note = anp.displayManifest?.operationalNote { Text(note).font(.bodyMedium) }
        }
        .multilineTextAlignment(.center)
        .foregroundStyle(AbastevoTheme.muted(scheme))
        .frame(maxWidth: .infinity)
        .padding(24)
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
            // 78% of the card, which has 16 pt of page and 16 pt of its own at each side.
            .containerRelativeFrame(.horizontal, alignment: .leading) { width, _ in max(0, width - 64) * 0.78 }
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
        if let url = PublicWebLinks.station(displayStation.id) {
            let city = viewModel.municipalityCatalog.municipality(code: displayStation.municipalityCode)
            let footer = String(format: String(localized: "android.station_share_link"), url.absoluteString)
            let message = [displayStation.name, city?.displayTitle, footer].compactMap { $0 }.joined(separator: "\n")
            ShareLink(item: message) {
                Label(String(localized: "android.station_share"), systemImage: "square.and.arrow.up")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoOutlined)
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
    var linkedCity: Municipality?
    @State private var appliedLink = false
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
            .onAppear {
                guard !appliedLink, let linkedCity else { return }
                appliedLink = true
                selectedState = linkedCity.state
                query = linkedCity.name
            }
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
                TankSkeleton()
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
        return VStack(alignment: .leading, spacing: 6) {
            Button { app.activeSheet = .vehiclesLedger } label: { summary(row, total: total) }
                .buttonStyle(.plain)
                .accessibilityLabel(String(format: String(localized: "android.a11y_tank_fill_cost_card"), row.vehicle.name, total))
                .accessibilityHint(String(localized: "android.profile_tool_vehicles_title"))
            priceDetails(row, city: city, week: week)
        }
        .multilineTextAlignment(.leading)
        .fixedSize(horizontal: false, vertical: true)
        .padding(16)
        .frame(maxWidth: .infinity, minHeight: 112, alignment: .leading)
        .foregroundStyle(AbastevoTheme.paper)
        .background(AbastevoTheme.hero(scheme), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        // Android edits from the garage; the pencil keeps the shorter way iOS already had.
        .overlay(alignment: .topTrailing) { editLink(row.vehicle) }
        .privacySensitive()
    }

    private func summary(_ row: VehicleTankRow, total: String) -> some View {
        let layout = typeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8)) : AnyLayout(HStackLayout(spacing: 12))
        let volume = LedgerUnits.formatScaled(row.vehicle.tankCapacityMilliLiters, fractionDigits: 3, locale: locale)
        return layout {
            thumbnail(row).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 6) {
                Text(String(localized: "android.home_tank_fill_cost_title"))
                    .font(.labelMedium)
                    .foregroundStyle(AbastevoTheme.chromeMuted)
                    .padding(.trailing, 28)
                Text(total).font(.displaySmall).minimumScaleFactor(0.6)
                Text(String(format: String(localized: "android.home_tank_fill_cost_vehicle_format"), row.vehicle.name, volume))
                    .font(.titleMedium)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
    }

    private func editLink(_ vehicle: VehicleRecord) -> some View {
        NavigationLink {
            VehicleEditorView(viewModel: app, existing: vehicle)
        } label: {
            AbIcon("edit_outlined", size: 18)
                .foregroundStyle(AbastevoTheme.chromeMuted)
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "android.vehicle_edit"))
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

    /// The station the price comes from, or why there is no price.
    @ViewBuilder
    private func priceDetails(_ row: VehicleTankRow, city: Municipality?, week: AnpSurveyWeekRef?) -> some View {
        if row.details == nil {
            Text(String(localized: "vehicle.storage_unavailable")).font(.bodySmall)
        } else if row.vehicle.primaryFuel.unitWire != "L" {
            Text(String(localized: "tank.vehicle.incompatible_unit")).font(.bodySmall)
        } else if city == nil {
            Button { app.activeSheet = .locationPicker } label: { wideLabel(String(localized: "android.feed_choose_city")) }
                .buttonStyle(.abastevoOnHero)
        } else if week == nil {
            Button { app.activeSheet = .weekPicker } label: { wideLabel(String(localized: "android.home_choose_survey_week")) }
                .buttonStyle(.abastevoOnHero)
        } else if let estimate = row.estimate, let city {
            if row.details?.preference.stationCNPJ != nil, estimate.source != .specific {
                Text(String(localized: "tank.vehicle.preferred_missing")).font(.bodySmall)
            }
            if let station = estimate.station {
                Text(String(format: String(localized: "android.home_tank_fill_cost_station_name"), station.displayName))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.chromeMuted)
                routeControl(row, estimate: estimate, city: city)
            }
        } else {
            Text(String(localized: "tank.vehicle.no_observation")).font(.bodySmall)
        }
    }

    private func wideLabel(_ title: String) -> some View { Text(title).frame(maxWidth: .infinity) }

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
                HStack(spacing: 8) {
                    if pendingRouteID == row.id { ProgressView().tint(AbastevoTheme.ink) }
                    Text(String(localized: "android.home_tank_fill_cost_go_to_station"))
                }
                .frame(maxWidth: .infinity)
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
}

/// Stands where the tank card will be, so the contribute card never flashes first.
private struct TankSkeleton: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        SkeletonGroup {
            SkeletonBlock(width: 150, height: 14)
            SkeletonBlock(width: 190, height: 32)
            SkeletonBlock(width: 170, height: 20)
            SkeletonBlock(height: 44)
        }
        .padding(16)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }
}

/// Placeholders of the price cards while a source is read for the first time.
struct PriceListSkeleton: View {
    var body: some View {
        SkeletonGroup {
            SkeletonBlock(width: 200, height: 24)
            SkeletonBlock(width: 260)
            SkeletonCard(height: 104)
            SkeletonCard(height: 104)
            SkeletonBlock(height: 48, radius: 12)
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
                if loading {
                    if summary == nil { PriceListSkeleton() } else { DownloadBar(fraction: nil) }
                }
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
                PriceListSkeleton()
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
            if cached || failed || now.timeIntervalSince(page.generatedAt) >= 60 {
                Text(String(localized: "android.feed_cached_hint")).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(colors))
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
        ErrorStateView(message: String(localized: "android.home_community_unavailable")) { retry &+= 1 }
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
