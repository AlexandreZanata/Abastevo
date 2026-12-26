import SwiftUI
import AnpFuelCore

/// The page of one station, block by block as Android's `StationPageScreen`. What only the iPhone has (saved places, the
/// weekly history and the registry sources) follows the block it belongs to.
@MainActor
public struct StationDetailSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord

    @StateObject private var dossier = StationDossierModel()
    @StateObject private var business = StationBusinessProfileModel()
    /// The fuel of this page only. It starts as the fuel of the app, or of the notice that led here, and never changes it.
    @State private var fuel: FuelProduct
    @State private var readAttempt = 0
    @State private var route: RouteRequest?
    @State private var captureTarget: StationRecord?

    init(viewModel: AppStateViewModel, station: StationRecord, fuel: FuelProduct? = nil) {
        self.viewModel = viewModel
        self.station = station
        _fuel = State(initialValue: fuel ?? viewModel.snapshot.selectedFuel)
    }

    /// What the button meant when it was tapped; a later answer of the directory does not change an open route.
    private struct RouteRequest: Identifiable {
        let id = UUID()
        let station: StationRecord
        let target: MapStationRoute.Target
    }

    private struct ReadScope: Hashable {
        let stationId: String
        let origin: String
        let attempt: Int
    }

    private struct FeedScope: Hashable {
        let stationId: String?
        let fuel: FuelProduct
        let appFuel: FuelProduct
        let origin: String
        let attempt: Int
    }

    private struct BusinessScope: Equatable {
        let key: StationBusinessProfileModel.Key?
        let attempt: Int
    }

    private var origin: String { viewModel.snapshot.apiEnvironment.origin }
    /// Another service has no page yet, so nothing of the old one shows.
    private var page: StationPageState { dossier.matches(seed: station, origin: origin) ? dossier.page : StationPageState() }
    private var shown: StationRecord { page.dossier?.station ?? station }
    /// A station of the survey has no directory identity until the directory answers.
    private var canonicalId: String? { page.dossier?.station.id ?? (CommunityWire.isUuid(station.id) ? station.id : nil) }

    private var feedScope: FeedScope {
        FeedScope(
            stationId: page.dossier?.station.id, fuel: fuel, appFuel: viewModel.snapshot.selectedFuel,
            origin: origin, attempt: readAttempt
        )
    }

    private var businessKey: StationBusinessProfileModel.Key? {
        page.dossier.map { StationBusinessProfileModel.Key($0.station.id, on: viewModel) }
    }

    private var profile: StationBusinessProfile? { businessKey.flatMap { business.profile(for: $0) } }
    private var isVerified: Bool { profile?.showsVerifiedBadge(isOld: business.stale || page.isIdentityOld) == true }

    private var routeTarget: MapStationRoute.Target? {
        // A directory station that the directory does not have any more leads nowhere. One of the survey keeps its address.
        guard page.directory != .notFound || !CommunityWire.isUuid(station.id) else { return nil }
        return MapStationRoute.target(for: shown, in: viewModel.municipalityCatalog.municipality(code: shown.municipalityCode))
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    StationArtworkHeader()
                    head
                    prices
                    community
                }
                .frame(maxWidth: 720)
                .frame(maxWidth: .infinity)
                .padding(20)
            }
            .scrollDismissesKeyboard(.interactively)
            .task(id: ReadScope(stationId: station.id, origin: origin, attempt: readAttempt)) {
                await dossier.load(station, on: viewModel)
            }
            .task(id: feedScope) { await dossier.loadFeedPrice(for: fuel, on: viewModel) }
            .task(id: BusinessScope(key: businessKey, attempt: readAttempt)) {
                if let businessKey { await business.load(businessKey, on: viewModel) }
            }
            .pageCover(item: $captureTarget) { target in
                CapturePriceSheetView(viewModel: viewModel, station: target, fuel: fuel)
            }
            .pageCover(item: $route) { request in
                StationRouteCover(viewModel: viewModel, station: request.station, target: request.target)
            }
            .rootPageTitle(String(localized: "android.station_profile_title"))
            .lightsTab(viewModel.selectedTab == .map ? .map : .explore)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
    }

    private func retry() { readAttempt += 1 }

    @ViewBuilder
    private var head: some View {
        VStack(alignment: .leading, spacing: 12) {
            if page.isLoading { ProgressView().progressViewStyle(.linear).accessibilityLabel(String(localized: "android.a11y_loading")) }
            StationIdentity(viewModel: viewModel, page: page, seed: station, isVerified: isVerified)
            StationReadNotice(page: page, isDirectoryStation: CommunityWire.isUuid(station.id), retry: retry)
            StationPageActions(
                viewModel: viewModel, page: page, station: shown, hasRoute: routeTarget != nil,
                openRoute: { route = routeTarget.map { RouteRequest(station: shown, target: $0) } }, updatePrice: { captureTarget = shown }
            )
        }
        if let canonicalId, page.directory != .notFound {
            StationLinkedPlacesCard(app: viewModel, evCatalog: viewModel.evCatalog, stationId: canonicalId)
        }
    }

    @ViewBuilder
    private var prices: some View {
        if page.directory != .notFound || dossier.officialRead != nil {
            StationFuelChips(selected: $fuel)
            StationCommunityPriceCard(viewModel: viewModel, dossier: dossier, page: page, fuel: fuel, retry: retry)
            StationOfficialPriceCard(viewModel: viewModel, dossier: dossier, page: page, fuel: fuel, canonicalId: canonicalId)
            if let canonicalId { StationOfficialHistoryCard(viewModel: viewModel, stationId: canonicalId, fuel: fuel) }
            if let canonicalId, viewModel.coins.community.tab != nil {
                StationGuardianRow(host: viewModel, stationId: canonicalId, attempt: readAttempt)
            }
        }
    }

    @ViewBuilder
    private var community: some View {
        if let canonical = page.dossier?.station {
            NavigationLink {
                StationQualityView(viewModel: viewModel, station: canonical, fuel: fuel)
            } label: {
                Text(String(localized: "android.quality_entry"))
            }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(!page.canParticipate)
        }
        if let canonical = page.dossier?.station, page.canParticipate {
            StationFeedbackCard(app: viewModel, station: canonical, fuel: fuel).id(canonical.id + fuel.wireCode)
        } else {
            StationSectionCard(title: String(localized: "android.station_page_experience_title")) {
                Text(String(localized: "android.station_page_participation_pending")).font(.bodyLarge)
                Button(String(localized: "android.action_retry"), action: retry)
                    .buttonStyle(.abastevoOutlined)
                    .disabled(page.isLoading)
            }
        }
        if let profile, !profile.business.isEmpty { StationBusinessProfileCard(business: profile.business) }
        if let registry = page.dossier {
            #if DEBUG && targetEnvironment(simulator)
            InterfaceRepresentationDoor(viewModel: viewModel, stationId: registry.station.id, fuel: fuel, model: business)
            #endif
            StationDirectorySourcesCard(dossier: registry)
        }
        StationOwnerCard()
    }
}

/// Android's section card: a roomy card with its title in the size of a page section.
struct StationSectionCard<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(title).font(.display(20, .semiBold)).accessibilityAddTraits(.isHeader)
            content()
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(24)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }
}

/// A verified position routes at once. An address opens the place search, where the driver confirms the match first.
@MainActor
struct StationRouteCover: View {
    enum HomeSelection { case tapped, restored }

    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    let target: MapStationRoute.Target
    var home: HomeSelection? = nil
    @State private var destination: NavigationDestination?

    var body: some View {
        switch target {
        case .pin:
            NativeRouteSheetView(viewModel: viewModel, station: station, home: home)
        case .search(let text):
            if let destination {
                ActiveNavigationSheetView(viewModel: viewModel, destination: destination, automaticOrigin: home != .restored)
            } else {
                MapDiscoverySearchSheet(
                    viewModel: viewModel, showStations: false, showCharging: false, onFocus: { _ in },
                    onSelect: { choose($0) }, destination: text
                )
            }
        }
    }

    private func choose(_ result: MapSearchSelection) {
        guard let point = result.coordinate else { return }
        destination = NavigationDestination(
            title: StationText.display(station.name), latitude: point.latitude, longitude: point.longitude,
            allowsWaze: home == nil, approximateEntrance: true, staysInApp: home != nil
        )
    }
}

// MARK: - Artwork and identity

/// The brand stands in for a picture of every station. The note says that it is no seal of the business.
struct StationArtworkHeader: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            StationBrandBanner()
            Text(String(localized: "android.station_page_artwork_note"))
                .font(.labelSmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }
}

struct StationBrandBanner: View {
    @Environment(\.colorScheme) private var scheme
    private static let width: CGFloat = 520
    private static let padding: CGFloat = 28

    var body: some View {
        VStack(spacing: 12) {
            AbastevoMark(size: 88)
            Image(decorative: "abastevo_wordmark")
                .renderingMode(scheme == .dark ? .template : .original)
                .resizable()
                .scaledToFit()
                .foregroundStyle(.white)
                .containerRelativeFrame(.horizontal) { page, _ in
                    max(0, (min(page - 40, Self.width) - 2 * Self.padding) * 0.8)
                }
        }
        .padding(Self.padding)
        .frame(maxWidth: Self.width)
        .background(scheme == .dark ? Color(hex: 0x0B0C0D) : Color.white, in: RoundedRectangle(cornerRadius: 32, style: .continuous))
        .frame(maxWidth: .infinity)
        .accessibilityHidden(true)
    }
}

@MainActor
private struct StationIdentity: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let page: StationPageState
    let seed: StationRecord
    let isVerified: Bool

    private var station: StationRecord { page.dossier?.station ?? seed }
    /// The directory record carries no brand; the ANP survey does.
    private var brand: String { station.brand.isEmpty ? seed.brand : station.brand }

    private var address: String {
        [station.address, station.neighborhood].filter { !$0.isEmpty }.joined(separator: " – ")
    }

    private var city: String? {
        guard let city = viewModel.municipalityCatalog.municipality(code: station.municipalityCode) else { return page.dossier?.state?.rawValue }
        // The address of the directory already ends in the city.
        return address.localizedCaseInsensitiveContains(city.name) ? nil : city.displayTitle
    }

    var body: some View {
        HStack(spacing: 14) {
            AbastevoMark(size: 52)
                .padding(8)
                .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
            VStack(alignment: .leading, spacing: 4) {
                Text(station.name).font(.headlineSmall).accessibilityAddTraits(.isHeader)
                if let legalName = page.dossier?.secondaryLegalName {
                    Text(legalName).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                if !brand.isEmpty {
                    Text(String(format: String(localized: "android.stations_brand_label"), brand))
                        .font(.labelLarge)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                if isVerified { Text(String(localized: "android.station_profile_verified")).font(.labelLarge) }
                if let promotion = seed.ownerPromotionText {
                    Text(String(localized: "station.price.promotion", defaultValue: "Reported promotion: \(promotion)"))
                        .font(.labelMedium)
                        .foregroundStyle(AbastevoTheme.accent(scheme))
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        if !address.isEmpty || city != nil {
            HStack(alignment: .top, spacing: 8) {
                AbIcon("location_on", size: 24).foregroundStyle(AbastevoTheme.primary(scheme))
                VStack(alignment: .leading, spacing: 0) {
                    if !address.isEmpty { Text(address).font(.bodyMedium) }
                    if let city { Text(city).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme)) }
                }
            }
            .accessibilityElement(children: .combine)
        }
    }
}

/// What the directory could not say, with the way to ask again.
private struct StationReadNotice: View {
    @Environment(\.colorScheme) private var scheme
    let page: StationPageState
    /// A station of the ANP survey shows what the survey has, so a refused directory is no empty page.
    let isDirectoryStation: Bool
    let retry: () -> Void

    var body: some View {
        if page.isIdentityOld {
            Text(String(localized: "android.server_station_cached")).font(.bodyLarge).foregroundStyle(AbastevoTheme.error(scheme))
        }
        if page.directory == .notFound || (page.directory == .refused && page.dossier == nil && isDirectoryStation) {
            Text(page.directory == .notFound ? String(localized: "station.dossier.not_found")
                 : String(localized: "android.station_profile_unavailable"))
                .font(.bodyLarge)
            Button(String(localized: "android.action_retry"), action: retry)
                .buttonStyle(.abastevoWideOutlined)
                .disabled(page.isLoading)
        }
    }
}

@MainActor
private struct StationPageActions: View {
    @ObservedObject var viewModel: AppStateViewModel
    let page: StationPageState
    let station: StationRecord
    let hasRoute: Bool
    let openRoute: () -> Void
    let updatePrice: () -> Void

    /// The name, its city and UF, and the link to the public page. No price.
    private var shareText: String? {
        guard page.dossier != nil, let url = PublicWebLinks.station(station.id) else { return nil }
        let city = viewModel.municipalityCatalog.municipality(code: station.municipalityCode)?.displayTitle
        let place = [station.name, city].compactMap { $0 }.joined(separator: "\n")
        return place + "\n\n" + String(format: String(localized: "android.station_share_link"), url.absoluteString)
    }

    var body: some View {
        Button(String(localized: "android.map_route_go"), action: openRoute)
            .buttonStyle(.abastevoWideFilled)
            .disabled(!hasRoute)
        Button(String(localized: "android.nav_update_price"), action: updatePrice)
            .buttonStyle(.abastevoWideOutlined)
            .disabled(!page.canParticipate)
        if let shareText {
            ShareLink(item: shareText) {
                IconLabel(title: String(localized: "android.station_share"), icon: "share", size: 18)
            }
            .buttonStyle(.abastevoWideOutlined)
            .accessibilityIdentifier("station_share")
        }
        if let registry = page.dossier, page.canParticipate {
            StationCorrectionEntry(app: viewModel, dossier: registry).id(registry.station.id)
        }
        bookmark
    }

    private var bookmark: some View {
        let isSaved = viewModel.visibleSavedMap.hasStation(station.id)
        return Button { viewModel.toggleSavedStation(station) } label: {
            IconLabel(
                title: isSaved ? String(localized: "android.map25_favorite_remove") : String(localized: "android.map25_favorite_add"),
                icon: isSaved ? "bookmark" : "bookmark_border", size: 18
            )
        }
        .buttonStyle(.abastevoWideOutlined)
        .disabled(page.directory == .notFound || viewModel.currentSavedMapScope == nil)
    }
}

// MARK: - Prices

struct StationFuelChips: View {
    @Binding var selected: FuelProduct

    var body: some View {
        FlowRow {
            ForEach(FuelProduct.allCases) { product in
                PillButton(title: product.localizedName, fuel: product, selected: product == selected) { selected = product }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(String(localized: "android.vehicle_fuel_product_label"))
    }
}

private struct StationPriceSkeleton: View {
    var body: some View {
        SkeletonGroup {
            SkeletonBlock(width: 180, height: 32)
            SkeletonBlock(width: 140)
            SkeletonBlock(width: 200)
        }
    }
}

/// An amount in the size that both price cards share, with its unit below.
private struct StationAmount: View {
    @Environment(\.colorScheme) private var scheme
    let amountMilli: Int64
    let fuel: FuelProduct

    private var unit: String {
        switch fuel.unitWire {
        case "M3": return String(localized: "android.feed_unit_m3")
        case "KG_13": return String(localized: "android.feed_unit_cylinder")
        default: return String(localized: "android.feed_unit_litre")
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(AbastevoTheme.formatBrlMilli(amountMilli)).font(.display(30, .bold)).foregroundStyle(AbastevoTheme.primary(scheme))
            Text(unit).font(.bodySmall)
        }
        .accessibilityElement(children: .combine)
    }
}

/// The price that drivers reported, with the votes, the confirmation and the report of its exact contribution.
@MainActor
struct StationCommunityPriceCard: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var dossier: StationDossierModel
    let page: StationPageState
    let fuel: FuelProduct
    let retry: () -> Void
    @State private var clock = Date()

    var body: some View {
        let projected = page.community[fuel]
        let reported = dossier.feedPrice(for: fuel, on: viewModel)
        let isRefused = page.isPriceRefused || dossier.isFeedRefused
        StationSectionCard(title: String(localized: "android.community_section_title")) {
            if let projected {
                projection(projected)
            } else if let observation = reported {
                StationAmount(amountMilli: observation.amountMilli, fuel: fuel)
                if observation.condition != .standard { Text(observation.condition.localizedLabel).font(.labelSmall) }
                actions(observation)
            } else if page.isLoading {
                StationPriceSkeleton()
            } else {
                Text(isRefused ? String(localized: "android.community_unavailable_retry")
                     : String(localized: "android.station_page_community_empty"))
                    .font(.bodyLarge)
            }
            if isRefused && !page.isLoading {
                Button(String(localized: "android.action_retry"), action: retry).buttonStyle(.abastevoText)
            }
            Text(String(localized: "android.community_confidence_note"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            if page.isCommunityOld(fuel) || (dossier.isFeedRefused && reported != nil) {
                Text(String(localized: "android.community_stale_label")).font(.bodyLarge)
            }
        }
        .task(id: projected?.expiryDate) { await followExpiry(projected?.expiryDate) }
    }

    /// The price leaves the page in the second it expires.
    private func followExpiry(_ expiry: Date?) async {
        clock = Date()
        guard let expiry, expiry > clock else { return }
        do {
            try await Task.sleep(for: .seconds(expiry.timeIntervalSince(clock)))
            clock = Date()
        } catch {}
    }

    @ViewBuilder
    private func projection(_ price: StationDossierCommunityPrice) -> some View {
        let now = max(clock, Date())
        if price.availability == .disputed {
            Text(String(localized: "station.dossier.community_disputed")).font(.bodyLarge)
        } else if let amount = price.amount(at: now) {
            StationAmount(amountMilli: amount, fuel: fuel)
            support(price)
            if let observation = dossier.feedPrice(for: fuel, on: viewModel), observation.amountMilli == amount { actions(observation) }
        } else if price.freshness == "STALE" || price.expiryDate.map({ $0 <= now }) == true {
            Text(String(localized: "station.dossier.community_expired")).font(.bodyLarge)
        } else {
            Text(String(localized: "android.station_page_community_empty")).font(.bodyLarge)
        }
    }

    private func support(_ price: StationDossierCommunityPrice) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(String(localized: "station.dossier.community_support", defaultValue: "Independent supporters: \(price.independentSupporters.formatted())"))
            Text(String(localized: "station.price.confirmations_short", defaultValue: "Confirmations: \(price.confirmationCount.formatted())"))
            if let received = price.receivedDate { Text(received.formatted(date: .abbreviated, time: .shortened)) }
        }
        .font(.bodySmall)
        .foregroundStyle(AbastevoTheme.muted(scheme))
    }

    @ViewBuilder
    private func actions(_ observation: CommunityPriceObservation) -> some View {
        if let contribution = observation.contribution {
            CommunityPriceActionsRow(viewModel: viewModel, reference: contribution).id(contribution)
        } else {
            Text(String(localized: "android.community_action_unavailable")).font(.bodyLarge)
        }
    }
}

/// The price of the ANP survey with the day it was collected and the week it belongs to.
@MainActor
struct StationOfficialPriceCard: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var dossier: StationDossierModel
    let page: StationPageState
    let fuel: FuelProduct
    let canonicalId: String?

    var body: some View {
        StationSectionCard(title: String(localized: "android.station_detail_anp_title")) {
            if let read = dossier.officialRead {
                if let row = read.prices.first(where: { $0.product == fuel }) {
                    price(row)
                } else {
                    Text(String(localized: "android.community_official_empty")).font(.bodyLarge)
                }
                source(read.source)
            } else if page.isLoading {
                StationPriceSkeleton()
            } else {
                Text(String(localized: "android.community_official_empty")).font(.bodyLarge)
            }
            if page.isOfficialOld { Text(String(localized: "android.community_stale_label")).font(.bodyLarge) }
            if let canonicalId {
                StationComparisonButton(viewModel: viewModel, stationId: canonicalId, fuel: fuel)
                    .id(canonicalId + fuel.wireCode + (viewModel.privateAccountScope?.sessionFamilyId ?? ""))
            }
        }
    }

    @ViewBuilder
    private func price(_ row: OfficialStationPrice) -> some View {
        StationAmount(amountMilli: row.amountMilli, fuel: fuel)
        Text(AnpCalendar.parseIsoDay(row.collectedOn) == nil ? String(localized: "android.station_detail_unknown_date")
             : String(format: String(localized: "android.stations_collected_at_label"), AnpWeekText.day(row.collectedOn)))
            .font(.bodyLarge)
        let week = AnpWeekText.range(startIso: row.surveyStart, endIso: row.surveyEnd)
        HStack(alignment: .top, spacing: 4) {
            AbIcon("date_range", size: 24)
            Text(String(format: String(localized: "android.source_badge_anp_dated"), week))
                .font(.labelLarge)
                .lineLimit(typeSize.isAccessibilitySize ? nil : 1)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        // Android raises this badge by one step, which darkens its white a little.
        .background(AbastevoTheme.primary(scheme).opacity(0.05), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(String(format: String(localized: "android.a11y_source_badge_anp_dated"), week))
        if AnpOfficialRules.isStale(weekEndIso: row.surveyEnd, todayIso: AnpCalendar.localTodayIso()) {
            Text(String(localized: "android.station_detail_stale_badge")).font(.bodyLarge).foregroundStyle(AbastevoTheme.error(scheme))
        }
    }

    @ViewBuilder
    private func source(_ source: OfficialPriceSource) -> some View {
        switch source {
        case .live:
            EmptyView()
        case .cached(let savedAt):
            Text(viewModel.cachedLabel(savedAt)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        case .anpDownload(let week):
            Text(String(localized: "station.prices.official_cached", defaultValue: "Offline: ANP prices for downloaded week \(AnpWeekText.range(week)), matched by CNPJ."))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }
}
