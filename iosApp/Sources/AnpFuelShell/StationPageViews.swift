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
    @State private var readAttempt = 0
    @State private var showRoute = false
    @State private var captureTarget: StationRecord?

    private struct ReadScope: Hashable {
        let stationId: String
        let origin: String
        let attempt: Int
    }

    private var origin: String { viewModel.snapshot.apiEnvironment.origin }
    /// Another service has no page yet, so nothing of the old one shows.
    private var page: StationPageState { dossier.matches(seed: station, origin: origin) ? dossier.page : StationPageState() }
    private var shown: StationRecord { page.dossier?.station ?? station }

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
            .pageCover(item: $captureTarget) { target in
                CapturePriceSheetView(viewModel: viewModel, station: target)
            }
            .pageCover(isPresented: $showRoute) {
                NativeRouteSheetView(viewModel: viewModel, station: shown)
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
    private var head: some View {
        VStack(alignment: .leading, spacing: 12) {
            if page.isLoading { ProgressView().progressViewStyle(.linear).accessibilityLabel(String(localized: "android.a11y_loading")) }
            StationIdentity(viewModel: viewModel, page: page, seed: station)
            StationReadNotice(page: page, isDirectoryStation: CommunityWire.isUuid(station.id), retry: retry)
            StationPageActions(
                viewModel: viewModel, page: page, station: shown,
                openRoute: { showRoute = true }, updatePrice: { captureTarget = shown }
            )
        }
        if let id = page.dossier?.station.id ?? (CommunityWire.isUuid(station.id) ? station.id : nil), page.directory != .notFound {
            StationLinkedPlacesCard(app: viewModel, evCatalog: viewModel.evCatalog, stationId: id)
        }
    }

    @ViewBuilder
    private var prices: some View {
        if page.directory != .notFound || dossier.officialRead != nil {
            StationFuelChips(viewModel: viewModel)
            StationCommunityPriceCard(viewModel: viewModel, dossier: dossier, page: page, retry: retry)
            StationOfficialPriceCard(viewModel: viewModel, dossier: dossier, page: page)
            StationOfficialHistoryCard(viewModel: viewModel, station: shown)
        }
    }

    @ViewBuilder
    private var community: some View {
        let fuel = viewModel.snapshot.selectedFuel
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
        if let registry = page.dossier {
            StationBusinessProfileCard(viewModel: viewModel, canonicalStationId: registry.station.id, fuel: fuel)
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
            .disabled(page.directory == .notFound || !station.pinTier.allowsMapPin)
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

@MainActor
struct StationFuelChips: View {
    @ObservedObject var viewModel: AppStateViewModel

    var body: some View {
        FlowRow {
            ForEach(FuelProduct.allCases) { product in
                PillButton(title: product.localizedName, fuel: product, selected: product == viewModel.snapshot.selectedFuel) {
                    viewModel.selectFuel(product)
                }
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
    let retry: () -> Void
    @State private var clock = Date()

    private var fuel: FuelProduct { viewModel.snapshot.selectedFuel }

    var body: some View {
        let projected = page.community[fuel]
        StationSectionCard(title: String(localized: "android.community_section_title")) {
            if let projected {
                projection(projected)
            } else if let observation = dossier.feedPrice(for: fuel, on: viewModel) {
                StationAmount(amountMilli: observation.amountMilli, fuel: fuel)
                if observation.condition != .standard { Text(observation.condition.localizedLabel).font(.labelSmall) }
                actions(observation)
            } else if page.isLoading {
                StationPriceSkeleton()
            } else {
                Text(page.isPriceRefused ? String(localized: "android.community_unavailable_retry")
                     : String(localized: "android.station_page_community_empty"))
                    .font(.bodyLarge)
            }
            if page.isPriceRefused && !page.isLoading {
                Button(String(localized: "android.action_retry"), action: retry).buttonStyle(.abastevoText)
            }
            Text(String(localized: "android.community_confidence_note"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            if page.isCommunityOld(fuel) { Text(String(localized: "android.community_stale_label")).font(.bodyLarge) }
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
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var dossier: StationDossierModel
    let page: StationPageState

    private var fuel: FuelProduct { viewModel.snapshot.selectedFuel }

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
        }
    }

    @ViewBuilder
    private func price(_ row: OfficialStationPrice) -> some View {
        StationAmount(amountMilli: row.amountMilli, fuel: fuel)
        Text(AnpCalendar.parseIsoDay(row.collectedOn) == nil ? String(localized: "android.station_detail_unknown_date")
             : String(format: String(localized: "android.stations_collected_at_label"), AnpWeekText.day(row.collectedOn)))
            .font(.bodyLarge)
        let week = AnpWeekText.range(startIso: row.surveyStart, endIso: row.surveyEnd)
        HStack(spacing: 4) {
            AbIcon("date_range", size: 24)
            Text(String(format: String(localized: "android.source_badge_anp_dated"), week)).font(.labelLarge)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .overlay { RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(AbastevoTheme.cardBorder(scheme)) }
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
