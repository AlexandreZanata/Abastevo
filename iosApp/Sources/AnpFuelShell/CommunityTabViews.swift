import SwiftUI
import Foundation
import Combine
import CoreGraphics
import AnpFuelCore
#if canImport(PhotosUI)
import PhotosUI
import CoreTransferable
import UniformTypeIdentifiers
#endif
#if canImport(Vision)
import Vision
#endif
#if canImport(ImageIO)
import ImageIO
#endif
#if os(iOS) && canImport(AVFoundation)
import AVFoundation
import CoreMedia
import CoreVideo
#endif
#if os(iOS) && canImport(UIKit)
import UIKit
#endif

/// Community Tab + Photo Capture & OCR + Forum + Contributors + My Contributions.
/// B-BR-FOR-01: contributing a price comes first, the forum second, the feed last.
public struct CommunityRootView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @State private var showsRules = false

    public var body: some View {
        NavigationStack(path: $viewModel.communityPath) {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    contributeCard
                    forumCard
                    Button { viewModel.activeSheet = .driverRanking } label: {
                        HStack(spacing: 8) {
                            AbIcon("emoji_events_outlined", size: 20)
                            Text(String(localized: "android.drivers_ranking"))
                        }
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoOutlined)
                    feedHeading
                    sortMenu
                    FuelSelectorMenu(selected: viewModel.snapshot.selectedFuel) { viewModel.selectFuel($0) }
                    feed
                    Button { showsRules = true } label: {
                        HStack(spacing: 8) {
                            AbIcon("info", size: 18)
                            Text(String(localized: "android.community_rules_title")).font(.labelLarge)
                        }
                        .foregroundStyle(AbastevoTheme.accent(scheme))
                        .frame(maxWidth: .infinity, minHeight: 48)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .abastevoScreen()
            .refreshable { await viewModel.refreshCityData() }
            .task(id: scenePhase) {
                guard scenePhase == .active else { return }
                while !Task.isCancelled {
                    await viewModel.refreshCommunityFeedIfDue()
                    try? await Task.sleep(for: .seconds(15))
                }
            }
            .alert(String(localized: "android.community_rules_title"), isPresented: $showsRules) {
                Button(String(localized: "android.feed_close"), role: .cancel) {}
            } message: {
                Text([
                    String(localized: "android.community_rules_body"),
                    String(localized: "android.community_moderation_body"),
                    String(localized: "android.community_moderation_appeal"),
                ].joined(separator: "\n\n"))
            }
        }
    }

    private var contributeCard: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(String(localized: "android.community_card_contribute_label").uppercased())
                        .font(.labelSmall)
                        .foregroundStyle(AbastevoTheme.chromeMuted)
                    Text(String(localized: "android.feed_contribute_title"))
                        .font(.titleLarge)
                        .accessibilityAddTraits(.isHeader)
                    Text(String(localized: "android.feed_contribute_hint"))
                        .font(.bodyMedium)
                        .foregroundStyle(AbastevoTheme.chromeMuted)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("sell_outlined")
                    .padding(12)
                    .background(AbastevoTheme.chromeControl, in: Circle())
            }
            Button {
                IosHaptics.lightTap()
                viewModel.activeSheet = .capturePrice
            } label: {
                HStack(spacing: 8) {
                    AbIcon("add", size: 20)
                    Text(String(localized: "android.community_action_contribute"))
                }
                .frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoOnHero)
        }
        .foregroundStyle(.white)
        .padding(16)
        .background(AbastevoTheme.hero(scheme), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    private var forumCard: some View {
        Button { viewModel.activeSheet = .forumFeed } label: {
            HStack(spacing: 12) {
                IconBadge(icon: "forum_outlined", size: 44)
                VStack(alignment: .leading, spacing: 4) {
                    Text(String(localized: "android.forum_card_title")).font(.titleMediumBold)
                    Text(String(localized: "android.forum_card_description"))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("chevron_right")
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(String(localized: "android.forum_card_cta"))
    }

    private var feedHeading: some View {
        HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(String(localized: "android.feed_prices_title"))
                    .font(.titleMediumBold)
                    .accessibilityAddTraits(.isHeader)
                Text(String(localized: "android.feed_standard_prices"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button { Task { await viewModel.refreshCityData() } } label: {
                AbIcon("refresh").frame(minWidth: 48, minHeight: 48).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(viewModel.selectedMunicipality == nil)
            .accessibilityLabel(String(localized: "android.feed_refresh"))
        }
        .padding(.trailing, -4)
    }

    private var sortMenu: some View {
        Menu {
            Picker(String(localized: "community.sort_order"), selection: $viewModel.feedSortOrder) {
                ForEach(FeedSortOrder.allCases) { order in
                    Text(sortTitle(order)).tag(order)
                }
            }
        } label: {
            SelectorCard(title: sortTitle(viewModel.feedSortOrder)) {
                AbIcon(sortIcon(viewModel.feedSortOrder))
                    .foregroundStyle(AbastevoTheme.primary(scheme))
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "community.sort_order"))
        .accessibilityValue(sortTitle(viewModel.feedSortOrder))
    }

    private func sortTitle(_ order: FeedSortOrder) -> String {
        switch order {
        case .recent: return String(localized: "android.feed_recent")
        case .cheapest: return String(localized: "android.feed_cheapest")
        case .best: return String(localized: "android.feed_best")
        case .worst: return String(localized: "android.feed_worst")
        }
    }

    private func sortIcon(_ order: FeedSortOrder) -> String {
        switch order {
        case .recent: return "schedule"
        case .cheapest: return "trending_down"
        case .best: return "star"
        case .worst: return "star_outline"
        }
    }

    @ViewBuilder
    private var feed: some View {
        let items = viewModel.visibleCommunityFeed
        if viewModel.selectedMunicipality == nil {
            EmptyStateCard(
                icon: "location_on_outlined",
                message: String(localized: "android.feed_choose_city"),
                hint: String(localized: "android.feed_no_city_hint"),
                actionLabel: String(localized: "android.feed_choose_city")
            ) { viewModel.activeSheet = .locationPicker }
        } else if items.isEmpty && viewModel.communityReadState == .loading {
            ProgressView().frame(maxWidth: .infinity, minHeight: 120)
        } else if items.isEmpty && viewModel.communityReadState == .unavailable {
            EmptyStateCard(
                icon: "cloud_off_outlined",
                message: String(localized: "android.feed_unavailable"),
                hint: String(localized: "android.feed_unavailable_hint"),
                actionLabel: String(localized: "android.feed_retry")
            ) { Task { await viewModel.refreshCityData() } }
        } else if items.isEmpty {
            EmptyStateCard(
                icon: "sell_outlined",
                message: String(localized: "android.feed_empty_title"),
                hint: String(localized: "android.feed_empty_hint"),
                actionLabel: String(localized: "android.community_action_contribute")
            ) { viewModel.activeSheet = .capturePrice }
        } else {
            if let cachedAt = viewModel.communityCachedAt {
                Text(viewModel.cachedLabel(cachedAt)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            if viewModel.hasNewCommunityPrices {
                Button { Task { await viewModel.refreshCityData() } } label: {
                    Text(String(localized: "android.feed_new_updates")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOutlined)
            }
            ForEach(items) { observation in
                FeedPriceCard(viewModel: viewModel, observation: observation)
            }
        }
        if viewModel.communityPageUnavailable {
            Text(String(localized: "observation.feed.page_failed"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        if viewModel.isLoadingMoreCommunity {
            ProgressView().frame(maxWidth: .infinity)
        } else if viewModel.nextCommunityCursor != nil {
            Button { Task { await viewModel.loadMoreCommunity() } } label: {
                Text(String(localized: "android.feed_load_more")).frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoOutlined)
        }
    }
}

/// One community price. The whole card opens its station; the action below opens the price's votes.
private struct FeedPriceCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    let observation: CommunityPriceObservation

    private var station: StationRecord? {
        viewModel.stations.first { $0.id == observation.stationId }
    }

    private var observedAt: String {
        let date = Date(timeIntervalSince1970: TimeInterval(observation.observedEpochSeconds))
        return date.formatted(.dateTime.day().month(.abbreviated)) + " · " + date.formatted(date: .omitted, time: .shortened)
    }

    var body: some View {
        EnergiaCard {
            Button { if let station { viewModel.selectedStation = station } } label: {
                VStack(alignment: .leading, spacing: 12) {
                    HStack(spacing: 10) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(observation.stationName).font(.titleSmall)
                            if let legalName = observation.stationLegalName {
                                Text(legalName).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                            }
                            if let address = observation.stationAddress ?? station?.address, !address.isEmpty {
                                Text(address).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                            }
                            Text(String(localized: "android.feed_community_source") + " · " + observedAt)
                                .font(.bodySmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                        .multilineTextAlignment(.leading)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        if station != nil { AbIcon("chevron_right", size: 20) }
                    }
                    RowDivider()
                    HStack(spacing: 12) {
                        FuelIcon(observation.product, size: 44)
                        VStack(alignment: .leading, spacing: 2) {
                            HStack(spacing: 6) {
                                Text(observation.product.localizedName).font(.bodyMedium)
                                ConfirmationBadge(count: Int64(observation.confirmations))
                            }
                            Text(AbastevoTheme.formatBrlMilli(observation.amountMilli))
                                .font(.headlineSmall)
                                .foregroundStyle(AbastevoTheme.fuelColor(observation.product, colorScheme: scheme))
                            Text(observation.product.communityUnitLabel + " · " + observation.condition.localizedLabel)
                                .font(.bodySmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                            if observation.hasPhotoEvidence {
                                HStack(spacing: 4) {
                                    AbIcon("photo_camera_outlined", size: 16)
                                    Text(String(localized: "community.with_photo")).font(.bodySmall)
                                }
                                .foregroundStyle(AbastevoTheme.accent(scheme))
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    if let average = observation.ratingsAverage, let count = observation.ratingsCount {
                        HStack(spacing: 4) {
                            AbIcon("star", size: 16)
                            Text(String(format: String(localized: "android.feed_rating_value"), locale: Locale.current, average, Int64(count)))
                                .font(.bodySmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                    }
                }
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .allowsHitTesting(station != nil)
            .accessibilityElement(children: .combine)
            .accessibilityHint(station == nil ? "" : String(localized: "android.feed_station_detail"))
            if let contribution = observation.contribution, viewModel.communityCachedAt == nil {
                NavigationLink {
                    CommunityObservationActionsView(
                        viewModel: viewModel, observation: observation, reference: contribution,
                        origin: viewModel.snapshot.apiEnvironment.origin
                    )
                } label: {
                    Text(String(localized: "observation.actions.open")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOutlined)
            }
        }
    }
}

@MainActor
public struct CapturePriceSheetView: View {
    @Environment(\.scenePhase) private var phase
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    @State private var target: StationRecord?
    @State private var candidates: [NearbyStationMatch] = []
    @State private var suggestion: NearbyStationMatch?
    @State private var locating = false
    @State private var manualChoice = false
    @State private var didTryLocation = false
    @State private var didTryRecovery = false
    @State private var checkpointID = UUID()
    @State private var recoveryOffer: CaptureRecovery?
    @State private var recoveredDraft: CaptureRecovery?
    @State private var recoveryOwner: String?
    @State private var lookup: Task<Void, Never>?
    @State private var review: CapturePriceReview
    @State private var condition: PriceConditionKind = .standard
    @State private var showChooser = false
    @State private var showDiscard = false
    @State private var confirmCity = false
    @State private var showCrop = false
    @State private var pendingStation: StationRecord?
    @State private var evidence: Evidence?
    @State private var evidenceExpired = false
    @State private var suggestions: FuelBoardOcr.Result?
    @State private var analyzing = false
    @State private var generation = UUID()
    @State private var showCamera = false
    @State private var showCity = false
    @State private var showChange = false
    @State private var showReview = false
    @State private var notice: String?
    @State private var saved: [CommunityOutboxItem] = []
    #if canImport(PhotosUI)
    @State private var photoItem: PhotosPickerItem?
    #endif
    #if canImport(ImageIO)
    @State private var preview: CGImage?
    #endif

    private struct Evidence {
        let bytes: Data
        let capturedAt: Int64
        let grant: PhotoCaptureGrant
        let owner: String
        let origin: String
    }

    public init(viewModel: AppStateViewModel, station: StationRecord? = nil) {
        self.viewModel = viewModel
        _target = State(initialValue: station.flatMap { CommunityWire.isUuid($0.id) ? $0 : nil })
        _review = State(initialValue: CapturePriceReview(initial: viewModel.snapshot.selectedFuel))
    }

    public var body: some View {
        NavigationStack {
            CardPage {
                if saved.isEmpty { stationSection } else if let target {
                    PageSection { CaptureStationLabel(station: target) }
                }
                if target != nil && saved.isEmpty {
                    photoSection
                    priceSection
                    locationSection
                    Button(String(localized: "capture.review")) { showReview = true }
                        .buttonStyle(.abastevoWideFilled)
                        .disabled(!ready)
                }
                if !saved.isEmpty {
                    CaptureReviewReceipts(identity: viewModel.identity, items: saved)
                } else if target != nil, let notice {
                    Text(notice).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
            .privacySensitive()
            .rootPageTitle(String(localized: "android.capture_screen_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton {
                        if hasDraft { showDiscard = true }
                        else {
                            changeStation()
                            dismiss()
                        }
                    }
                }
            }
            .interactiveDismissDisabled(hasDraft)
            .sheet(isPresented: $showChooser, onDismiss: finishChoice) {
                NavigationStack {
                    CaptureStationPicker(viewModel: viewModel, current: target) { candidate in
                        pendingStation = candidate
                    }
                }
            }
            .sheet(isPresented: $showReview) { finalReview }
            .sheet(item: $recoveryOffer) { draft in
                ResumeCaptureSheet(viewModel: viewModel, draft: draft) { station in
                    resume(station, from: draft)
                } discard: {
                    if viewModel.identity.discardCapture(draft.id) {
                        recoveryOffer = nil
                    } else {
                        notice = String(localized: "capture.recover_unavailable")
                        recoveryOffer = nil
                    }
                }
            }
            #if canImport(Vision) && canImport(ImageIO)
            .sheet(isPresented: $showCrop) {
                if let preview { CaptureCropSheet(image: preview, read: reread) }
            }
            #endif
            .pageCover(isPresented: $showCity) {
                LocationPickerSheetView(viewModel: viewModel)
            }
            #if os(iOS) && canImport(AVFoundation)
            .fullScreenCover(isPresented: $showCamera) {
                if let target {
                    let token = generation
                    BoardCameraView(viewModel: viewModel, station: target, allowsLocal: recoveredDraft == nil) { data, instant, grant, owner, origin in
                        guard generation == token, self.target?.id == target.id,
                              origin == viewModel.snapshot.apiEnvironment.origin,
                              owner == viewModel.identity.signedTransport.ownerScope() else { return }
                        var replacement: Evidence?
                        if let grant {
                            guard let owner, grant.admits(stationId: target.id, capturedAtMillis: instant) else { return }
                            replacement = Evidence(bytes: data, capturedAt: instant, grant: grant, owner: owner, origin: origin)
                        }
                        analyze(data, replacement: replacement)
                    }
                }
            }
            #endif
            .onAppear {
                checkForRecovery()
                if !didTryLocation && target == nil {
                    didTryLocation = true
                    locate()
                }
            }
            .onDisappear { cancelLookup() }
            .task(id: evidence?.grant.captureId) {
                guard let evidence else { return }
                let deadline = min(evidence.grant.expiresAtMillis, evidence.capturedAt + PortablePhoto.transientTTLMillis)
                let remaining = deadline - Int64(Date().timeIntervalSince1970 * 1_000)
                if remaining > 0 {
                    do { try await Task.sleep(for: .milliseconds(remaining)) } catch { return }
                }
                guard !Task.isCancelled, evidence.grant.captureId == self.evidence?.grant.captureId else { return }
                expireEvidenceIfNeeded()
            }
            .onChange(of: phase) { _, next in
                if next == .active {
                    expireEvidenceIfNeeded()
                    expireRecoveredDraft()
                } else if next == .inactive {
                    checkpoint()
                }
            }
            .onChange(of: review) { _, _ in checkpoint() }
            .onChange(of: condition) { _, _ in checkpoint() }
            .task(id: (recoveryOffer ?? recoveredDraft)?.id) {
                guard let draft = recoveryOffer ?? recoveredDraft else { return }
                let remaining = draft.expires - IdentityCoordinator.nowMillis()
                if remaining > 0 {
                    do { try await Task.sleep(for: .milliseconds(remaining)) } catch { return }
                }
                guard !Task.isCancelled else { return }
                expireRecoveredDraft()
            }
            .onChange(of: viewModel.snapshot.selectedMunicipalityCode) { _, code in
                if target?.municipalityCode == code || (target == nil && (locating || candidates.first?.municipalityCode == code)) { return }
                changeStation()
            }
            .onChange(of: viewModel.snapshot.apiEnvironment.origin) { _, _ in changeStation() }
            .onChange(of: viewModel.currentAccountIdOrNil) { _, _ in changeStation() }
            .alert(String(localized: "capture.change_title"), isPresented: $showChange) {
                Button(String(localized: "capture.discard_change"), role: .destructive) { commitChoice() }
                Button(String(localized: "android.action_cancel"), role: .cancel) { pendingStation = nil }
            } message: {
                Text(String(localized: "capture.change_body"))
            }
            .alert(String(localized: "capture.city_warning"), isPresented: $confirmCity) {
                Button(String(localized: "android.feed_choose_city")) { showCity = true }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            }
            .alert(String(localized: "capture.close_draft"), isPresented: $showDiscard) {
                Button(String(localized: "capture.discard"), role: .destructive) {
                    changeStation()
                    dismiss()
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            }
        }
    }

    /// Android's first step: the city, then the station this price belongs to.
    private var stationSection: some View {
        VStack(alignment: .leading, spacing: 14) {
                Text(String(localized: "android.capture_pick_station"))
                    .font(.titleLarge)
                    .accessibilityAddTraits(.isHeader)
                cityCard
                if let target {
                    if let suggestion { distance(suggestion) }
                    CaptureStationCard(
                        station: target, selected: true,
                        trailing: suggestion == nil ? String(localized: "android.capture_change_station") : nil, action: changeRequested
                    )
                    .disabled(analyzing)
                    if suggestion != nil {
                        Button(action: changeRequested) {
                            Text(String(localized: "android.capture_not_this_station")).frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.abastevoWideOutlined)
                        .disabled(analyzing)
                    }
                } else {
                    if locating {
                        HStack(spacing: 12) {
                            ProgressView()
                            Text(String(localized: "android.capture_locating_station"))
                                .font(.bodyMedium)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                    } else if candidates.isEmpty {
                        Button(action: locate) {
                            HStack(spacing: 8) {
                                AbIcon("my_location", size: 20)
                                Text(String(localized: "android.capture_use_my_location"))
                            }
                            .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.abastevoWideOutlined)
                        .disabled(viewModel.isOfflineSimulation)
                    }
                    if let notice {
                        Text(notice).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                    ForEach(candidates, id: \.stationId) { match in
                        VStack(alignment: .leading, spacing: 6) {
                            distance(match)
                            CaptureStationCard(station: match.station) { selectStation(match.station) }
                        }
                    }
                    if viewModel.selectedMunicipality != nil {
                        CaptureStationDirectory(viewModel: viewModel, select: selectStation)
                    }
                }
            }
    }

    private var cityCard: some View {
        HStack(spacing: 12) {
            AbIcon("location_on")
            Text(viewModel.municipalityLabel)
                .font(.titleSmall)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button(String(localized: "android.capture_choose_city")) {
                cancelLookup()
                if hasDraft { confirmCity = true } else { showCity = true }
            }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(analyzing)
        }
        .padding(.leading, 16)
        .padding(.trailing, 8)
        .padding(.vertical, 6)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private func changeRequested() {
        cancelLookup()
        if hasDraft { showChooser = true } else {
            changeStation()
            manualChoice = true
        }
    }

    private func distance(_ match: NearbyStationMatch) -> some View {
        HStack(spacing: 6) {
            AbIcon("my_location", size: 18)
            Text(String(format: String(localized: "android.capture_near_you_distance"), max(0, Int(match.distanceMeters.rounded()))))
                .font(.labelLarge)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
    }

    private func cancelLookup() {
        lookup?.cancel()
        lookup = nil
        locating = false
    }

    private func selectStation(_ station: StationRecord) {
        guard CommunityWire.isUuid(station.id), station.municipalityCode == viewModel.selectedMunicipality?.ibgeCode else { return }
        cancelLookup()
        manualChoice = true
        candidates = []
        suggestion = nil
        notice = nil
        target = station
    }

    private func locate() {
        guard target == nil, !locating, !viewModel.isOfflineSimulation else { return }
        let token = generation
        locating = true
        notice = nil
        lookup = Task {
            let choices = await viewModel.captureStationChoices()
            guard !Task.isCancelled, token == generation, target == nil else { return }
            locating = false
            guard let choices else {
                notice = String(localized: "android.capture_location_unavailable")
                return
            }
            candidates = choices.candidates
            if !manualChoice, let match = choices.suggestion {
                suggestion = match
                target = match.station
            } else if candidates.isEmpty {
                notice = String(localized: "android.capture_no_station_nearby")
            }
        }
    }

    private var hasPhoto: Bool {
        #if canImport(ImageIO)
        if preview != nil { return true }
        #endif
        return analyzing || evidence != nil || suggestions != nil || evidenceExpired
    }

    @ViewBuilder
    private var photoSection: some View {
        VStack(alignment: .leading, spacing: 12) {
            if recoveredDraft != nil {
                Label(String(localized: "capture.recover_body"), systemImage: "camera")
            }
            #if os(iOS) && canImport(AVFoundation)
            Button {
                showCamera = true
            } label: {
                HStack(spacing: 8) {
                    AbIcon("photo_camera")
                    Text(hasPhoto ? String(localized: "android.capture_retake") : String(localized: "android.capture_take_photo"))
                }
                .frame(maxWidth: .infinity)
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(analyzing)
            #endif
            #if canImport(PhotosUI) && canImport(Vision) && canImport(ImageIO)
            PhotosPicker(selection: $photoItem, matching: .images) {
                Text(String(localized: "capture.gallery"))
            }
            .disabled(analyzing || recoveredDraft != nil)
            .onChange(of: photoItem) { _, item in
                guard let item else { return }
                generation = UUID()
                analyzing = true
                let token = generation
                Task {
                    let reading = try? await item.loadTransferable(type: BoardVision.Reading.self)
                    guard token == generation else { return }
                    photoItem = nil
                    replaceReading(reading, evidence: nil)
                }
            }
            #endif
            if analyzing { ProgressView(String(localized: "capture.reading")) }
            #if canImport(ImageIO)
            if let preview, phase == .active {
                Image(preview, scale: 1, label: Text(String(localized: "capture.board_photo")))
                    .resizable().scaledToFit().frame(maxWidth: .infinity, maxHeight: 260)
                #if canImport(Vision)
                Button(String(localized: "capture.crop")) { showCrop = true }
                    .disabled(analyzing)
                Button(String(localized: "android.capture_read_again")) { reread(preview) }
                    .disabled(analyzing)
                #endif
            }
            #endif
            if evidenceExpired {
                Text(String(localized: "community.photo.grantInvalid")).font(.bodySmall)
            } else if let evidence {
                Text(String(localized: "capture.evidence_photo", defaultValue: "Photo authorized as evidence (\((evidence.bytes.count / 1024).formatted()) KiB). It will be compressed without metadata and expires after 24 hours."))
                    .font(.bodySmall)
            } else if hasPhoto {
                Text(String(localized: "capture.local_photo")).font(.bodySmall)
            }
            if hasPhoto {
                Button(String(localized: "android.vehicle_remove_photo"), role: .destructive) { clearReading(keepPrice: true) }
            }
            suggestedPrices.disabled(analyzing)
            Text(String(localized: "capture.photo_tip")).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    @ViewBuilder
    private var suggestedPrices: some View {
        if let suggestions {
            let offers = suggestions.rows.filter { review.available($0.amountMilli) }
            let unknown = suggestions.orphans.filter { review.available($0) }
            if !offers.isEmpty {
                Text(String(localized: "capture.suggestions")).font(.bodySmall)
                ForEach(offers, id: \.product) { row in
                    let product = FuelProduct.fromOcr(row.product)
                    Button {
                        review.assign(row.amountMilli, to: product)
                    } label: {
                        VStack(alignment: .leading) {
                            Text(product.localizedName).font(.titleMedium)
                            Text(AbastevoTheme.formatBrlMilli(row.amountMilli))
                        }
                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    }
                    .buttonStyle(.abastevoWideOutlined)
                    .disabled(!review.text(product).isEmpty)
                }
            }
            if !unknown.isEmpty {
                Text(String(localized: "capture.unassigned")).font(.bodySmall)
                ForEach(unknown, id: \.self) { value in
                    VStack(alignment: .leading) {
                        Text(AbastevoTheme.formatBrlMilli(value)).font(.titleMedium.monospacedDigit())
                        Menu {
                            ForEach(FuelProduct.allCases.filter { review.text($0).isEmpty }) { product in
                                Button(product.localizedName) { review.assign(value, to: product) }
                            }
                        } label: {
                            Label(String(localized: "android.capture_choose_fuel"), systemImage: "fuelpump")
                                .frame(minHeight: 44)
                        }
                        .disabled(!FuelProduct.allCases.contains { review.text($0).isEmpty })
                        Button(String(localized: "capture.ignore")) { review.dismiss(value) }
                            .buttonStyle(.abastevoWideOutlined)
                    }
                }
            } else if suggestions.rows.isEmpty && suggestions.orphans.isEmpty {
                Text(String(localized: "capture.read_failed")).font(.bodySmall)
            }
        }
    }

    private var ready: Bool {
        guard let target, CommunityWire.isUuid(target.id), !viewModel.isAuthWorking, !analyzing,
              saved.isEmpty, !evidenceExpired, recoveredDraft == nil, review.prices(condition: condition) != nil else { return false }
        return evidence == nil || condition == .standard
    }

    private var priceSection: some View {
        PageSection(String(localized: "android.capture_review_prices")) {
            CardPicker(String(localized: "capture.condition"), selection: $condition) {
                ForEach(PriceConditionKind.allCases) { kind in Text(kind.localizedLabel).tag(kind) }
            }
            .onChange(of: condition) { _, _ in review.confirmOrdinary(false) }
            if CommunityWire.conditionWire(condition) == nil {
                Text(String(localized: "community.price.pixUnavailable"))
            }
            if review.conditional || (evidence != nil && condition != .standard) {
                Label(String(localized: "android.capture_conditional_warning"), systemImage: "exclamationmark.triangle")
            }
            ForEach(review.products, id: \.self) { product in
                priceField(product)
            }
            if !review.additional.isEmpty {
                Menu {
                    ForEach(review.additional) { product in
                        Button(product.localizedName) { review.add(product) }
                    }
                } label: {
                    Text(String(localized: "android.capture_add_fuel"))
                        .font(.labelLarge)
                        .foregroundStyle(AbastevoTheme.primary(scheme))
                        .frame(maxWidth: .infinity, minHeight: 48)
                        .overlay {
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .strokeBorder(AbastevoTheme.primary(scheme), lineWidth: 1.5)
                        }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            if review.canRestore {
                Button(String(localized: "capture.restore_rows")) { review.restore() }.buttonStyle(.abastevoText)
            }
            if review.conditional && condition == .standard {
                Toggle(String(localized: "android.capture_default_confirmation"), isOn: Binding(
                    get: { review.ordinaryConfirmed }, set: { review.confirmOrdinary($0) }
                ))
            }
        }
        .disabled(analyzing)
    }

    private func priceField(_ product: FuelProduct) -> some View {
        let text = review.text(product)
        let code = PortableMoney.code(of: PortableMoney.canonicalUserInput(text))
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                FuelIcon(product)
                FormField(product.localizedName + " · " + product.shortUnitLabel, text: Binding(
                    get: { review.text(product) }, set: { review.edit(product, text: $0) }
                ), prompt: String(localized: "capture.price_example", defaultValue: "For example: \(input(5_899))"))
                #if os(iOS)
                .keyboardType(.decimalPad)
                #endif
                Button(role: .destructive) { review.remove(product) } label: {
                    AbIcon("close").frame(width: 44, height: 44)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.capture_remove_fuel") + " · " + product.localizedName)
            }
            if !text.isEmpty {
                Text(priceValidationLabel(code))
                    .font(.bodySmall)
                    .foregroundStyle(code == "ok" ? AbastevoTheme.muted(scheme) : (scheme == .dark ? .red : AbastevoTheme.errorRed))
            }
            if !review.additional.isEmpty {
                Menu {
                    ForEach(review.additional) { other in
                        Button(other.localizedName) { review.reassign(product, to: other) }
                    }
                } label: {
                    Text(String(localized: "android.capture_choose_fuel")).frame(minHeight: 44)
                }
                .buttonStyle(.borderless)
                .tint(AbastevoTheme.accent(scheme))
            }
        }
    }

    @ViewBuilder
    private var locationSection: some View {
        PageSection(String(localized: "capture.location_check")) {
            Button {
                Task { await viewModel.requestOneShotDeviceLocation(forMap: false) }
            } label: {
                HStack(spacing: 8) {
                    AbIcon("my_location", size: 20)
                    Text(String(localized: "capture.location_request"))
                }
            }
            if let risk = viewModel.lastLocationRisk {
                Text(String(localized: "capture.location_status", defaultValue: "Status: \(locationLabel(risk.verdict)) · Accuracy: \(locationLabel(risk.accuracy)) · Freshness: \(locationLabel(risk.freshness))"))
                    .font(.bodySmall)
            }
        }
    }

    private var finalReview: some View {
        NavigationStack {
            CardPage {
                if let target, let amounts = review.prices(condition: condition) {
                    PageSection(String(localized: "capture.station")) {
                        CaptureStationLabel(station: target)
                    }
                    PageSection(String(localized: "android.capture_review_prices")) {
                        ForEach(review.products, id: \.self) { product in
                            if let amount = amounts[product] {
                                VStack(alignment: .leading, spacing: 4) {
                                    Text(product.localizedName).font(.titleMedium)
                                    Text(AbastevoTheme.formatBrlMilli(amount) + " / " + product.shortUnitLabel)
                                }
                                .accessibilityElement(children: .combine)
                            }
                        }
                        Text(condition.localizedLabel)
                        Text(evidence == nil ? String(localized: "capture.no_upload") : String(localized: "capture.with_photo"))
                    }
                    Button(amounts.count == 1 ? String(localized: "android.capture_single_price") :
                           String(localized: "android.capture_send_prices", defaultValue: "Send \(amounts.count.formatted()) prices")) {
                        showReview = false
                        submit()
                    }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(!ready || phase != .active)
                }
            }
            .privacySensitive()
            .rootPageTitle(String(localized: "capture.review"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.action_cancel")) { showReview = false }
                }
            }
        }
    }

    private func submit() {
        guard ready, let target, let amounts = review.prices(condition: condition) else { return }
        if let evidence {
            guard evidence.origin == viewModel.snapshot.apiEnvironment.origin,
                  evidence.owner == viewModel.identity.signedTransport.ownerScope(),
                  evidence.grant.admits(stationId: target.id, capturedAtMillis: evidence.capturedAt),
                  Int64(Date().timeIntervalSince1970 * 1000) < evidence.grant.expiresAtMillis else {
                notice = String(localized: "community.photo.grantInvalid")
                return
            }
        }
        guard evidence == nil || viewModel.identity.discardCapture(checkpointID) else {
            notice = String(localized: "capture.recover_unavailable")
            return
        }
        switch viewModel.submitPriceReview(
            station: target, amounts: amounts, condition: condition,
            evidencePhoto: evidence?.bytes, photoMime: PortablePhoto.wireMime,
            photoCapturedAtMillis: evidence?.capturedAt, photoGrant: evidence?.grant
        ) {
        case .success(let items):
            IosHaptics.success()
            saved = items
            clearReading()
        case .failure(let error):
            checkpoint()
            IosHaptics.warning()
            notice = error.localizedDescription
        }
    }

    private func finishChoice() {
        guard let pendingStation else { return }
        if pendingStation.id == target?.id {
            self.pendingStation = nil
            selectStation(pendingStation)
        } else if hasDraft {
            showChange = true
        } else {
            commitChoice()
        }
    }

    private func commitChoice() {
        guard let pendingStation, pendingStation.municipalityCode == viewModel.selectedMunicipality?.ibgeCode else { return }
        changeStation()
        selectStation(pendingStation)
    }

    private func changeStation() {
        if let recoveryOffer { viewModel.identity.discardCapture(recoveryOffer.id) }
        recoveryOffer = nil
        cancelLookup()
        manualChoice = true
        suggestion = nil
        candidates = []
        pendingStation = nil
        showChooser = false
        showChange = false
        showDiscard = false
        confirmCity = false
        showCity = false
        showCrop = false
        clearReading()
        showCamera = false
        showReview = false
        #if canImport(PhotosUI)
        photoItem = nil
        #endif
        saved = []
        target = nil
        condition = .standard
    }

    private var hasDraft: Bool {
        saved.isEmpty && (hasPhoto || review.hasEdits || condition != .standard)
    }

    private func checkForRecovery() {
        guard !didTryRecovery else { return }
        didTryRecovery = true
        guard let draft = viewModel.identity.recoverCapture(),
              draft.matches(entry: target?.id, city: viewModel.snapshot.selectedMunicipalityCode) else { return }
        didTryLocation = true
        recoveryOffer = draft
    }

    private func resume(_ station: StationRecord, from draft: CaptureRecovery) {
        guard viewModel.identity.recoverCapture()?.id == draft.id,
              draft.matches(entry: station.id, city: viewModel.snapshot.selectedMunicipalityCode),
              station.municipalityCode == draft.city, let recovered = draft.review else {
            recoveryOffer = nil
            notice = String(localized: "community.photo.grantInvalid")
            return
        }
        selectStation(station)
        checkpointID = draft.id
        recoveredDraft = draft
        recoveryOwner = viewModel.identity.signedTransport.ownerScope()
        review = recovered
        condition = draft.condition
        recoveryOffer = nil
    }

    private func checkpoint() {
        guard !analyzing, saved.isEmpty, let target, !viewModel.isAuthWorking, viewModel.hasAcceptedTerms,
              target.municipalityCode == viewModel.snapshot.selectedMunicipalityCode else { return }
        let captured: Int64
        let deadline: Int64
        if let evidence, evidence.owner == viewModel.identity.signedTransport.ownerScope(),
           evidence.origin == viewModel.snapshot.apiEnvironment.origin {
            captured = evidence.capturedAt
            deadline = evidence.grant.expiresAtMillis
        } else if let recoveredDraft, let recoveryOwner, recoveryOwner == viewModel.identity.signedTransport.ownerScope() {
            captured = recoveredDraft.captured
            deadline = recoveredDraft.expires
        } else { return }
        guard let item = CaptureRecovery(
            id: checkpointID, stationId: target.id, city: target.municipalityCode, captured: captured,
            expires: deadline, review: review, condition: condition
        ) else {
            discardCheckpoint()
            return
        }
        if !viewModel.identity.saveCapture(item) {
            notice = String(localized: "capture.recover_unavailable")
        } else if notice == String(localized: "capture.recover_unavailable") {
            notice = nil
        }
    }

    private func discardCheckpoint() {
        if !viewModel.identity.discardCapture(checkpointID) {
            notice = String(localized: "capture.recover_unavailable")
        }
    }

    private func expireRecoveredDraft() {
        guard let item = recoveryOffer ?? recoveredDraft, !item.valid(at: IdentityCoordinator.nowMillis()) else { return }
        changeStation()
        notice = String(localized: "community.photo.grantInvalid")
    }

    private func expireEvidenceIfNeeded() {
        guard let evidence else { return }
        let now = Int64(Date().timeIntervalSince1970 * 1_000)
        guard now >= evidence.grant.expiresAtMillis || PortablePhoto.isTransientExpired(
            capturedAtMillis: evidence.capturedAt, nowMillis: now
        ) else { return }
        showReview = false
        showCrop = false
        clearReading(keepPrice: true)
        evidenceExpired = true
    }

    private func clearReading(keepPrice: Bool = false) {
        discardCheckpoint()
        checkpointID = UUID()
        recoveredDraft = nil
        recoveryOwner = nil
        generation = UUID()
        if !keepPrice {
            review = CapturePriceReview(initial: viewModel.snapshot.selectedFuel)
            condition = .standard
        } else {
            review.confirmOrdinary(false)
        }
        evidence = nil
        evidenceExpired = false
        suggestions = nil
        notice = nil
        analyzing = false
        #if canImport(ImageIO)
        preview = nil
        #endif
    }

    private func analyze(_ data: Data, replacement: Evidence?) {
        generation = UUID()
        let token = generation
        analyzing = true
        Task {
            #if canImport(Vision) && canImport(ImageIO)
            let reading = await Task.detached(priority: .userInitiated) { BoardVision.read(data) }.value
            guard token == generation else { return }
            #if os(iOS) && canImport(AVFoundation)
            guard AVCaptureDevice.authorizationStatus(for: .video) == .authorized else {
                analyzing = false
                notice = String(localized: "capture.camera_unavailable")
                return
            }
            #endif
            replaceReading(reading, evidence: replacement)
            #else
            notice = String(localized: "capture.read_failed")
            analyzing = false
            #endif
        }
    }

    #if canImport(Vision) && canImport(ImageIO)
    /// The previous draft remains valid until a replacement frame has decoded successfully.
    private func replaceReading(_ reading: BoardVision.Reading?, evidence replacement: Evidence?) {
        analyzing = false
        guard let reading else {
            notice = String(localized: "capture.read_failed")
            return
        }
        let previous = recoveredDraft == nil ? nil : review
        let previousCondition = condition
        if let recoveredDraft {
            guard let replacement, replacement.owner == recoveryOwner,
                  recoveredDraft.valid(at: IdentityCoordinator.nowMillis()) else {
                notice = String(localized: "capture.recover_body")
                return
            }
        }
        clearReading()
        if let previous {
            review = previous
            condition = previousCondition
        }
        evidence = replacement
        preview = reading.preview
        suggestions = reading.result
        review.recordReading(conditional: reading.result.conditional)
        checkpoint()
    }

    private func reread(_ image: CGImage) {
        guard !analyzing else { return }
        let token = generation
        analyzing = true
        Task {
            let next = await Task.detached(priority: .userInitiated) { BoardVision.recognize(image) }.value
            guard token == generation else { return }
            analyzing = false
            suggestions = next.result
            review.recordReading(conditional: next.result.conditional)
        }
    }
    #endif

    private func input(_ milli: Int64) -> String {
        (Decimal(milli) / 1_000).formatted(.number.precision(.fractionLength(3)).grouping(.never))
    }

    private func priceValidationLabel(_ code: String) -> String {
        switch code {
        case "ok": return String(localized: "capture.valid_price")
        case "missing-price": return String(localized: "capture.money_missing")
        case "negative-price", "zero-price": return String(localized: "capture.money_positive")
        case "over-precision": return String(localized: "capture.money_precision")
        case "over-range": return String(localized: "capture.money_range")
        default: return String(localized: "capture.money_invalid")
        }
    }

    private func locationLabel(_ code: String) -> String {
        switch code {
        case PortableLocation.verified: return String(localized: "capture.verdict_verified")
        case PortableLocation.degraded: return String(localized: "capture.verdict_degraded")
        case PortableLocation.manual: return String(localized: "capture.verdict_manual")
        case PortableLocation.denied: return String(localized: "capture.verdict_denied")
        case PortableLocation.simulated: return String(localized: "capture.verdict_simulated")
        case PortableLocation.accuracyAccurate: return String(localized: "capture.accuracy_accurate")
        case PortableLocation.accuracyCoarse: return String(localized: "capture.accuracy_coarse")
        case PortableLocation.freshnessFresh: return String(localized: "capture.freshness_fresh")
        case PortableLocation.freshnessStale: return String(localized: "capture.freshness_stale")
        default: return String(localized: "capture.location_unknown")
        }
    }
}

private struct CaptureStationLabel: View {
    let station: StationRecord

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(station.name).font(.titleMedium)
            if !station.address.isEmpty { Text(station.address).font(.bodyMedium) }
            if !station.neighborhood.isEmpty { Text(station.neighborhood).font(.bodySmall) }
            if let cnpj = BrazilianCNPJ.normalized(station.cnpj) {
                Text(String(localized: "station.price.tax_id", defaultValue: "CNPJ: \(cnpj)")).font(.bodySmall)
            }
        }
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

@MainActor
private struct ResumeCaptureSheet: View {
    @ObservedObject var viewModel: AppStateViewModel
    let draft: CaptureRecovery
    let resume: (StationRecord) -> Void
    let discard: () -> Void
    @State private var station: StationRecord?
    @State private var loading = true
    @State private var retry = UUID()

    var body: some View {
        NavigationStack {
            CardPage {
                PageSection {
                    Text(String(localized: "capture.recover_body"))
                    if let station {
                        CaptureStationLabel(station: station)
                    } else if loading {
                        ProgressView()
                    } else {
                        Text(String(localized: "station.dossier.not_found"))
                        Button(String(localized: "android.feed_retry")) { retry = UUID() }
                    }
                }
                if let review = draft.review {
                    PageSection(String(localized: "android.capture_review_prices")) {
                        ForEach(review.products, id: \.self) { product in
                            if !review.text(product).isEmpty {
                                LabeledContent(product.localizedName, value: review.text(product))
                            }
                        }
                    }
                }
                PageSection {
                    if let station {
                        Button(String(localized: "capture.recover_action")) { resume(station) }
                            .buttonStyle(.abastevoWideFilled)
                    }
                    Button(String(localized: "capture.discard"), role: .destructive, action: discard)
                        .buttonStyle(.abastevoWideOutlined)
                }
            }
            .privacySensitive()
            .rootPageTitle(String(localized: "capture.recover_title"))
            .interactiveDismissDisabled()
            .task(id: retry) {
                loading = true
                defer { loading = false }
                guard draft.valid(at: IdentityCoordinator.nowMillis()) else { return }
                let origin = viewModel.snapshot.apiEnvironment.origin
                let seed = viewModel.stations.first { $0.id.lowercased() == draft.stationId && $0.municipalityCode == draft.city }
                let candidate: StationRecord?
                if let seed { candidate = seed }
                else {
                    candidate = try? await viewModel.socialReadClient().fetchStationDossier(.canonical(draft.stationId)).station
                }
                guard !Task.isCancelled, viewModel.snapshot.apiEnvironment.origin == origin,
                      candidate?.id.lowercased() == draft.stationId, candidate?.municipalityCode == draft.city else { return }
                station = candidate
            }
        }
    }
}

@MainActor
private struct CaptureReviewReceipts: View {
    @ObservedObject var identity: IdentityCoordinator
    let items: [CommunityOutboxItem]

    var body: some View {
        PageSection(String(localized: "android.capture_review_prices")) {
            ForEach(items) { item in
                let latest = identity.outboxItems.first { $0.id == item.id } ?? item
                VStack(alignment: .leading) {
                    if let price = latest.price {
                        Text(price.product.localizedName + " · " + AbastevoTheme.formatBrlMilli(price.amountMilli))
                    }
                    Text(IdentityCoordinator.statusLabel(for: latest)).font(.titleMedium)
                }
                .accessibilityElement(children: .combine)
            }
        }
    }
}

/// Changes the station of a price already being reported.
@MainActor
private struct CaptureStationPicker: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let current: StationRecord?
    let select: (StationRecord) -> Void
    @State private var nearby = false
    @State private var nearbyRows: [NearbyStationMatch] = []
    @State private var locationBusy = false
    @State private var locationFailed = false
    @State private var retry = UUID()

    private struct Request: Equatable {
        let nearby: Bool
        let retry: UUID
    }

    var body: some View {
        let lookup = Request(nearby: nearby, retry: retry)
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                if let current {
                    GroupTitle(text: String(localized: "android.capture_station_ready"))
                    CaptureStationCard(station: current, selected: true) { dismiss() }
                    NavigationLink(String(localized: "android.capture_station_details")) {
                        CaptureStationDetails(viewModel: viewModel, station: current)
                    }
                    .buttonStyle(.abastevoText)
                }
                SegmentedChoice(
                    label: String(localized: "android.capture_choose_title"),
                    options: [
                        (value: false, title: String(localized: "android.capture_by_name")),
                        (value: true, title: String(localized: "android.capture_around")),
                    ],
                    selection: $nearby
                )
                if nearby { around } else {
                    CaptureStationDirectory(viewModel: viewModel) { choose($0) }
                }
            }
            .padding(16)
        }
        .rootPageTitle(String(localized: "android.capture_choose_title"))
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button(String(localized: "android.action_cancel")) { dismiss() }
            }
        }
        .task(id: lookup) {
            nearbyRows = []
            locationFailed = false
            locationBusy = lookup.nearby
            guard lookup.nearby else { return }
            let choices = await viewModel.captureStationChoices(followDeviceCity: false)
            guard !Task.isCancelled, lookup == Request(nearby: nearby, retry: retry) else { return }
            nearbyRows = choices?.candidates ?? []
            locationFailed = choices == nil
            locationBusy = false
        }
    }

    private func choose(_ station: StationRecord) {
        select(station)
        dismiss()
    }

    @ViewBuilder
    private var around: some View {
        if locationBusy {
            ProgressView(String(localized: "android.capture_locating_station"))
        } else if locationFailed || nearbyRows.isEmpty {
            EmptyStateCard(
                message: locationFailed ? String(localized: "android.capture_location_unavailable") : String(localized: "android.capture_station_none"),
                actionLabel: String(localized: "android.feed_retry")
            ) { retry = UUID() }
        }
        ForEach(nearbyRows, id: \.stationId) { match in
            VStack(alignment: .leading, spacing: 6) {
                Text(String(format: String(localized: "android.capture_near_you_distance"), max(0, Int(match.distanceMeters.rounded()))))
                    .font(.labelLarge)
                CaptureStationCard(station: match.station) { choose(match.station) }
            }
        }
    }
}

/// The city's stations by name, read from the server's directory.
@MainActor
private struct CaptureStationDirectory: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let select: (StationRecord) -> Void
    @StateObject private var search = StationCatalogSearchModel()
    @State private var query = ""

    private var scope: StationCatalogSearchModel.Scope { search.activeScope(for: query, on: viewModel) }

    var body: some View {
        let lookup = scope
        VStack(alignment: .leading, spacing: 14) {
            SearchField(placeholder: String(localized: "android.capture_station_name"), text: $query)
            directory(lookup)
        }
        .task(id: lookup) {
            if lookup.query.isEmpty { search.cancel() } else {
                await search.load(lookup, host: viewModel, reset: true, debounce: true)
            }
        }
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
    }

    @ViewBuilder
    private func directory(_ scope: StationCatalogSearchModel.Scope) -> some View {
        let searching = !scope.query.isEmpty
        let tooShort = query.trimmingCharacters(in: .whitespacesAndNewlines).count == 1
        let fresh = search.isCurrent(scope)
        let rows = searching ? (fresh ? search.rows : []) : viewModel.stations
        let stations = rows.filter { CommunityWire.isUuid($0.id) && $0.municipalityCode == scope.municipalityCode }
        if tooShort {
            note(String(localized: "capture.search_short"))
        } else if searching {
            if !fresh || search.isLoading {
                ProgressView().frame(maxWidth: .infinity)
            } else if let error = search.failure {
                note(search.showsLoadedFallback ? String(localized: "station.directory.loaded_matches") :
                        String(localized: "explore.stations.unavailable"))
                Button(String(localized: "android.feed_retry")) {
                    let restart = error == .httpStatus(400, "station.bad-cursor") || search.cursor == nil
                    Task { await search.load(scope, host: viewModel, reset: restart) }
                }
                .buttonStyle(.abastevoOutlined)
            } else if stations.isEmpty {
                note(String(localized: "explore.stations.no_match"))
            }
        } else if viewModel.stationReadState == .loading {
            ProgressView().frame(maxWidth: .infinity)
        } else if viewModel.stationReadState == .unavailable {
            note(String(localized: "explore.stations.unavailable"))
            Button(String(localized: "android.feed_retry")) { viewModel.reloadCityData() }
                .buttonStyle(.abastevoOutlined)
        } else if stations.isEmpty {
            note(String(localized: "explore.stations.no_match"))
        } else if let cached = viewModel.directoryCachedAt {
            note(viewModel.cachedLabel(cached))
        }
        ForEach(tooShort ? [] : stations) { station in
            CaptureStationCard(station: station) {
                guard self.scope == scope, station.municipalityCode == scope.municipalityCode else { return }
                select(station)
            }
        }
        if searching, !tooShort, fresh, !search.isLoading, search.failure == nil, search.cursor != nil {
            more { await search.load(scope, host: viewModel, reset: false) }
        } else if !searching && !tooShort {
            if viewModel.stationPageUnavailable { note(String(localized: "explore.stations.next_failed")) }
            if viewModel.isLoadingMoreStations {
                ProgressView().frame(maxWidth: .infinity)
            } else if viewModel.nextStationCursor != nil {
                more { await viewModel.loadMoreStations() }
            }
        }
    }

    private func more(_ load: @escaping @MainActor () async -> Void) -> some View {
        Button { Task { await load() } } label: {
            Text(String(localized: "explore.stations.load_more")).frame(maxWidth: .infinity)
        }
        .buttonStyle(.abastevoOutlined)
    }
}

/// One station choice: pump badge, name, address and what a tap does.
private struct CaptureStationCard: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isEnabled) private var isEnabled
    let station: StationRecord
    var selected = false
    var trailing: String?
    let action: () -> Void

    private var detail: String {
        let address = [station.address, station.neighborhood].filter { !$0.isEmpty }.joined(separator: " – ")
        return address.isEmpty ? BrazilianCNPJ.normalized(station.cnpj) ?? "" : address
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 12) {
                AbIcon("local_gas_station", size: 20)
                    .foregroundStyle(selected ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.primary(scheme))
                    .padding(10)
                    .background(selected ? AbastevoTheme.primary(scheme) : .clear, in: Circle())
                    .overlay { if !selected { Circle().strokeBorder(AbastevoTheme.divider(scheme)) } }
                VStack(alignment: .leading, spacing: 2) {
                    Text(station.name).font(.titleSmall).lineLimit(2)
                    if !detail.isEmpty {
                        Text(detail).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme)).lineLimit(2)
                    }
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                if let trailing {
                    Text(trailing)
                        .font(.labelLarge)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .overlay { Capsule().strokeBorder(AbastevoTheme.primary(scheme)) }
                } else if selected {
                    AbIcon("check_circle")
                } else {
                    AbIcon("chevron_right").foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(selected ? AbastevoTheme.primary(scheme) : AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
            .opacity(isEnabled ? 1 : 0.5)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
    }
}

@MainActor
private struct CaptureStationDetails: View {
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    @StateObject private var dossier = StationDossierModel()

    var body: some View {
        CardPage {
            CaptureStationLabel(station: dossier.canonicalStation ?? station)
            if let identity = dossier.identity {
                StationDirectorySourcesCard(dossier: identity)
            } else if dossier.identityState == .loading {
                ProgressView()
            } else {
                Text(String(localized: "station.dossier.not_found"))
            }
        }
        .pageTitle(String(localized: "android.capture_station_details"))
        .task(id: station.id) { await dossier.load(station, on: viewModel) }
    }
}

#if canImport(Vision) && canImport(ImageIO)
@MainActor
private struct CaptureCropSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    let image: CGImage
    let read: (CGImage) -> Void
    @State private var left = 0.0
    @State private var right = 1.0
    @State private var top = 0.0
    @State private var bottom = 1.0

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 12) {
                    Image(image, scale: 1, label: Text(String(localized: "capture.board_photo")))
                        .resizable().scaledToFit()
                        .overlay {
                            GeometryReader { proxy in
                                Rectangle().stroke(.yellow, lineWidth: 3)
                                    .frame(width: proxy.size.width * (right - left), height: proxy.size.height * (bottom - top))
                                    .offset(x: proxy.size.width * left, y: proxy.size.height * top)
                            }
                        }
                        .opacity(phase == .active ? 1 : 0)
                    Text(String(localized: "capture.crop_note")).font(.bodySmall)
                    edge(String(localized: "capture.crop_left"), value: $left, range: 0...max(0, right - 0.10))
                    edge(String(localized: "capture.crop_right"), value: $right, range: min(1, left + 0.10)...1)
                    edge(String(localized: "capture.crop_top"), value: $top, range: 0...max(0, bottom - 0.10))
                    edge(String(localized: "capture.crop_bottom"), value: $bottom, range: min(1, top + 0.10)...1)
                    Button(String(localized: "android.capture_read_again")) {
                        let w = Double(image.width)
                        let h = Double(image.height)
                        let rect = CGRect(x: left * w, y: top * h, width: (right - left) * w, height: (bottom - top) * h)
                        guard let crop = image.cropping(to: rect.integral) else { return }
                        read(crop)
                        dismiss()
                    }
                    .buttonStyle(.abastevoFilled)
                }
                .padding()
            }
            .privacySensitive()
            .rootPageTitle(String(localized: "capture.crop"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.action_cancel")) { dismiss() }
                }
            }
        }
    }

    private func edge(_ name: String, value: Binding<Double>, range: ClosedRange<Double>) -> some View {
        VStack(alignment: .leading) {
            Text(name).font(.bodySmall)
            Slider(value: Binding(
                get: { value.wrappedValue },
                set: { value.wrappedValue = min(max($0, range.lowerBound), range.upperBound) }
            ), in: 0...1) { Text(name) }
                .accessibilityValue(value.wrappedValue.formatted(.percent.precision(.fractionLength(0))))
        }
    }
}
#endif

#if canImport(Vision) && canImport(ImageIO)
private enum BoardVision {
    struct Reading: Sendable {
        let preview: CGImage
        let result: FuelBoardOcr.Result
    }

    static func read(_ data: Data) -> Reading? {
        guard !data.isEmpty, Int64(data.count) <= PortablePhoto.workingMemoryHypothesisBytes,
              let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        return read(source)
    }

    static func read(_ source: CGImageSource) -> Reading? {
        guard CGImageSourceGetCount(source) == 1,
              let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
              let width = properties[kCGImagePropertyPixelWidth] as? Int,
              let height = properties[kCGImagePropertyPixelHeight] as? Int,
              width > 0, height > 0, width <= 100_000_000 / height else { return nil }
        let longSide = max(width, height)
        let shortSide = min(width, height)
        // Leave one pixel for ImageIO's short-side rounding and bound the size even for a square photo.
        let fit = sqrt(Double(PortablePhoto.maxPixels) * Double(longSide) / Double(shortSide))
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: min(longSide, PortablePhoto.maxEdgePixels, Int(fit) - 1)
        ]
        guard let image = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary),
              Int64(image.width) * Int64(image.height) <= PortablePhoto.maxPixels else { return nil }
        return recognize(image)
    }

    static func recognize(_ image: CGImage) -> Reading {
        let handler = VNImageRequestHandler(cgImage: image, options: [:])
        let tokens = scan(handler, width: image.width, height: image.height, live: false)
        var views = [FuelBoardOcr.associate(tokens: tokens)]
        if let frame = FuelBoardFraming.locate(tokens: tokens, width: image.width, height: image.height),
           frame.labeled, frame.width > 0, frame.height > 0,
           frame.width < image.width || frame.height < image.height,
           let crop = image.cropping(to: CGRect(x: frame.left, y: frame.top, width: frame.width, height: frame.height)) {
            let second = VNImageRequestHandler(cgImage: crop, options: [:])
            views.append(FuelBoardOcr.associate(tokens: scan(second, width: crop.width, height: crop.height, live: false)))
        }
        return Reading(preview: image, result: FuelBoardOcr.reconcile(views))
    }

    /// Vision coordinates have their origin at the bottom left. Use pixel units for angles and row spacing.
    static func scan(_ handler: VNImageRequestHandler, width: Int, height: Int, live: Bool) -> [FuelBoardOcr.Token] {
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = live ? .fast : .accurate
        request.usesLanguageCorrection = false
        if !live { request.recognitionLanguages = ["pt-BR", "en-US"] }
        do {
            try handler.perform([request])
        } catch {
            return []
        }
        let w = Double(width)
        let h = Double(height)
        return (request.results ?? []).prefix(512).compactMap { observation in
            guard let text = observation.topCandidates(1).first?.string, text.count <= 256 else { return nil }
            let rect = observation.boundingBox.intersection(CGRect(x: 0, y: 0, width: 1, height: 1))
            guard !rect.isNull, !rect.isEmpty else { return nil }
            let dx = Double(observation.bottomRight.x - observation.bottomLeft.x) * w
            let dy = Double(observation.bottomLeft.y - observation.bottomRight.y) * h
            return FuelBoardOcr.Token(
                text: text, left: Int(Double(rect.minX) * w), top: Int((1 - Double(rect.maxY)) * h),
                right: Int(Double(rect.maxX) * w), bottom: Int((1 - Double(rect.minY)) * h),
                angle: atan2(dy, dx) * 180 / .pi
            )
        }
    }
}

#if canImport(PhotosUI)
extension BoardVision.Reading: Transferable {
    // Decode a bounded thumbnail while the system-owned file is valid. Never retain an original library file.
    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation<Self>(importedContentType: .image) { item in
            guard let source = CGImageSourceCreateWithURL(item.file as CFURL, nil),
                  let reading = BoardVision.read(source) else { throw CocoaError(.fileReadCorruptFile) }
            return reading
        }
    }
}
#endif
#endif

#if os(iOS) && canImport(AVFoundation)
@MainActor
private struct BoardCameraView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    let allowsLocal: Bool
    let accept: (Data, Int64, PhotoCaptureGrant?, String?, String) -> Void
    @StateObject private var camera = BoardCameraSession()
    @State private var busy = false
    @State private var generation = UUID()
    @State private var localOption = false
    @State private var error: String?

    var body: some View {
        VStack(spacing: 12) {
            HStack {
                Text(station.name).font(.titleMedium)
                Spacer()
                Button(String(localized: "android.action_cancel")) {
                    invalidate()
                    dismiss()
                }
                .buttonStyle(.abastevoOutlined)
            }
            switch camera.state {
            case .preparing:
                ProgressView().frame(maxHeight: .infinity)
            case .denied, .unavailable:
                ContentUnavailableView(String(localized: "capture.camera_unavailable"), systemImage: "camera")
                if camera.state == .denied, let settings = URL(string: UIApplication.openSettingsURLString) {
                    Link(String(localized: "map.active.open_settings"), destination: settings)
                        .buttonStyle(.abastevoOutlined)
                }
            case .ready:
                BoardCameraPreview(camera: camera)
                    .opacity(phase == .active ? 1 : 0)
                    .privacySensitive()
                    .accessibilityLabel(String(localized: "capture.photo_tip"))
                ScrollView {
                    VStack(spacing: 8) {
                        if let error { Text(error).font(.bodySmall) }
                        Button {
                            takePhoto(localOnly: false)
                        } label: {
                            Label(busy ? String(localized: "capture.authorizing") : String(localized: "android.capture_take_photo"), systemImage: "camera.fill")
                                .frame(maxWidth: .infinity, minHeight: 44)
                        }
                        .buttonStyle(.abastevoFilled)
                        if localOption {
                            Button(String(localized: "capture.local_only")) { takePhoto(localOnly: true) }
                                .buttonStyle(.abastevoOutlined)
                        }
                    }
                    .disabled(busy)
                }
                .frame(maxHeight: localOption ? 205 : 128)
            }
        }
        .padding()
        .interactiveDismissDisabled(busy)
        .task(id: phase) {
            if phase == .active { await camera.start() }
            else { invalidate() }
        }
        .onDisappear { invalidate() }
    }

    private func invalidate() {
        generation = UUID()
        busy = false
        camera.stop()
    }

    /// Authorize a single shutter action. An unavailable grant never silently downgrades an upload.
    private func takePhoto(localOnly: Bool) {
        guard !busy, !viewModel.isAuthWorking, phase == .active else { return }
        let token = generation
        let origin = viewModel.snapshot.apiEnvironment.origin
        let owner = viewModel.identity.signedTransport.ownerScope()
        busy = true
        error = nil
        Task {
            let grant = localOnly ? nil : await viewModel.identity.authorizePhotoCapture(stationId: station.id)
            guard token == generation else { return }
            guard phase == .active, origin == viewModel.snapshot.apiEnvironment.origin,
                  !viewModel.isAuthWorking, owner == viewModel.identity.signedTransport.ownerScope() else {
                invalidate()
                dismiss()
                return
            }
            if !localOnly && (owner == nil || grant == nil) {
                localOption = allowsLocal
                error = allowsLocal ? String(localized: "capture.no_grant") : String(localized: "capture.recover_body")
                busy = false
                return
            }
            camera.capture { data, instant in
                guard token == generation else { return }
                busy = false
                guard phase == .active, AVCaptureDevice.authorizationStatus(for: .video) == .authorized,
                      viewModel.identity.signedTransport.ownerScope() == owner,
                      viewModel.snapshot.apiEnvironment.origin == origin, !viewModel.isAuthWorking else {
                    invalidate()
                    dismiss()
                    return
                }
                guard let data, let instant else {
                    error = String(localized: "capture.retry_shot")
                    return
                }
                guard localOnly || grant?.admits(stationId: station.id, capturedAtMillis: instant) == true else {
                    error = String(localized: "community.photo.grantInvalid")
                    return
                }
                accept(data, instant, grant, owner, origin)
                dismiss()
            }
        }
    }
}

private struct BoardCameraPreview: UIViewRepresentable {
    let camera: BoardCameraSession

    func makeUIView(context: Context) -> Preview {
        let view = Preview()
        view.previewLayer?.videoGravity = .resizeAspect
        view.previewLayer?.session = camera.session
        view.camera = camera
        return view
    }

    func updateUIView(_ uiView: Preview, context: Context) {}

    final class Preview: UIView {
        override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
        var previewLayer: AVCaptureVideoPreviewLayer? { layer as? AVCaptureVideoPreviewLayer }
        weak var camera: BoardCameraSession?
        private var lastAngle: CGFloat?

        override func layoutSubviews() {
            super.layoutSubviews()
            guard let orientation = window?.windowScene?.interfaceOrientation else { return }
            let angle: CGFloat
            switch orientation {
            case .landscapeLeft: angle = 180
            case .landscapeRight: angle = 0
            case .portraitUpsideDown: angle = 270
            default: angle = 90
            }
            guard lastAngle != angle, let connection = previewLayer?.connection,
                  connection.isVideoRotationAngleSupported(angle) else { return }
            lastAngle = angle
            if connection.videoRotationAngle != angle { connection.videoRotationAngle = angle }
            camera?.rotate(to: angle)
        }
    }
}

/// The main actor owns the current presentation. AVFoundation work stays on its own serial queue.
@MainActor
private final class BoardCameraSession: ObservableObject {
    enum State { case preparing, ready, denied, unavailable }
    @Published private(set) var state = State.preparing
    private let worker = BoardCameraWorker()
    private var presentation = UUID()
    var session: AVCaptureSession { worker.session }

    func start() async {
        let token = UUID()
        presentation = token
        state = .preparing
        let status = AVCaptureDevice.authorizationStatus(for: .video)
        let granted = status == .notDetermined ? await AVCaptureDevice.requestAccess(for: .video) : status == .authorized
        guard !Task.isCancelled, presentation == token else { return }
        guard granted else { state = .denied; return }
        worker.start { [weak self] ready in
            guard let self, self.presentation == token else { return }
            self.state = ready ? .ready : .unavailable
        }
    }

    func stop() {
        presentation = UUID()
        state = .preparing
        worker.stop()
    }

    func rotate(to angle: CGFloat) { worker.rotate(to: angle) }

    func capture(_ handler: @escaping @MainActor (Data?, Int64?) -> Void) {
        let token = presentation
        worker.capture { [weak self] data, time in
            guard self?.presentation == token else { return }
            handler(data, time)
        }
    }
}

private final class BoardCameraWorker: NSObject, AVCaptureVideoDataOutputSampleBufferDelegate, AVCapturePhotoCaptureDelegate {
    let session = AVCaptureSession()
    private let queue = DispatchQueue(label: "com.anpfuel.board.camera", qos: .userInitiated)
    private let video = AVCaptureVideoDataOutput()
    private let photo = AVCapturePhotoOutput()
    private var device: AVCaptureDevice?
    private var lastFrame = 0.0
    private var zoom = LiveBoardZoom.State(ratio: 1)
    private var shutterMillis: Int64?
    private var processedJPEG: Data?
    private var rotation: CGFloat?
    private var shotId: Int64?
    private var completion: (@MainActor (Data?, Int64?) -> Void)?

    func start(_ completion: @escaping @MainActor (Bool) -> Void) {
        queue.async {
            if self.device == nil { self.configure() }
            if self.device != nil && !self.session.isRunning {
                self.applyRotation(self.rotation ?? 90)
                self.session.startRunning()
            }
            let ready = self.session.isRunning
            DispatchQueue.main.async { completion(ready) }
        }
    }

    private func configure() {
        guard let lens = AVCaptureDevice.default(.builtInWideAngleCamera, for: .video, position: .back),
              let input = try? AVCaptureDeviceInput(device: lens), session.canAddInput(input) else { return }
        session.beginConfiguration()
        defer { session.commitConfiguration() }
        session.addInput(input)
        if session.canSetSessionPreset(.hd1920x1080) { session.sessionPreset = .hd1920x1080 }
        guard session.canAddOutput(photo) else {
            session.removeInput(input)
            return
        }
        session.addOutput(photo)
        if session.canAddOutput(video) {
            video.alwaysDiscardsLateVideoFrames = true
            video.setSampleBufferDelegate(self, queue: queue)
            session.addOutput(video)
        }
        device = lens
    }

    func rotate(to angle: CGFloat) {
        queue.async { self.applyRotation(angle) }
    }

    private func applyRotation(_ angle: CGFloat) {
        guard rotation != angle else { return }
        rotation = angle
        zoom = .init(ratio: zoom.ratio)
        for connection in [video.connection(with: .video), photo.connection(with: .video)].compactMap({ $0 }) {
            if connection.isVideoRotationAngleSupported(angle), connection.videoRotationAngle != angle {
                connection.videoRotationAngle = angle
            }
        }
    }

    func stop() {
        queue.async {
            self.resetShot()
            if self.session.isRunning { self.session.stopRunning() }
        }
    }

    private func resetShot() {
        completion = nil
        processedJPEG = nil
        shutterMillis = nil
        shotId = nil
    }

    func capture(_ handler: @escaping @MainActor (Data?, Int64?) -> Void) {
        queue.async {
            guard self.session.isRunning, self.completion == nil, self.photo.connection(with: .video)?.isActive == true,
                  self.photo.availablePhotoCodecTypes.contains(.jpeg) else {
                DispatchQueue.main.async { handler(nil, nil) }
                return
            }
            let settings = AVCapturePhotoSettings(format: [AVVideoCodecKey: AVVideoCodecType.jpeg])
            self.shotId = settings.uniqueID
            self.shutterMillis = nil
            self.processedJPEG = nil
            self.completion = handler
            self.photo.capturePhoto(with: settings, delegate: self)
        }
    }

    func photoOutput(_ output: AVCapturePhotoOutput, willCapturePhotoFor resolvedSettings: AVCaptureResolvedPhotoSettings) {
        let now = Int64(Date().timeIntervalSince1970 * 1000)
        let id = resolvedSettings.uniqueID
        queue.async {
            if self.shotId == id { self.shutterMillis = now }
        }
    }

    func photoOutput(_ output: AVCapturePhotoOutput, didFinishProcessingPhoto photo: AVCapturePhoto, error: Error?) {
        let id = photo.resolvedSettings.uniqueID
        let bytes = error == nil ? photo.fileDataRepresentation() : nil
        queue.async {
            guard id == self.shotId, let bytes, !bytes.isEmpty,
                  Int64(bytes.count) <= PortablePhoto.workingMemoryHypothesisBytes else { return }
            self.processedJPEG = bytes
        }
    }

    func photoOutput(_ output: AVCapturePhotoOutput, didFinishCaptureFor resolvedSettings: AVCaptureResolvedPhotoSettings, error: Error?) {
        let id = resolvedSettings.uniqueID
        let succeeded = error == nil
        queue.async {
            guard id == self.shotId, let handler = self.completion else { return }
            let instant = self.shutterMillis
            let bytes = succeeded ? self.processedJPEG : nil
            self.resetShot()
            DispatchQueue.main.async { handler(bytes, instant) }
        }
    }

    func captureOutput(_ output: AVCaptureOutput, didOutput sampleBuffer: CMSampleBuffer, from connection: AVCaptureConnection) {
        let now = ProcessInfo.processInfo.systemUptime
        guard now - lastFrame >= 0.6, completion == nil, let device, !device.isRampingVideoZoom,
              let buffer = CMSampleBufferGetImageBuffer(sampleBuffer) else { return }
        lastFrame = now
        let width = CVPixelBufferGetWidth(buffer)
        let height = CVPixelBufferGetHeight(buffer)
        let handler = VNImageRequestHandler(cvPixelBuffer: buffer, options: [:])
        let tokens = BoardVision.scan(handler, width: width, height: height, live: true)
        let board = FuelBoardFraming.locate(tokens: tokens, width: width, height: height).flatMap {
            LiveBoardZoom.Board(left: Double($0.left) / Double(width), top: Double($0.top) / Double(height),
                                right: Double($0.right) / Double(width), bottom: Double($0.bottom) / Double(height))
        }
        let next = LiveBoardZoom.next(state: zoom, board: board, minRatio: Double(device.minAvailableVideoZoomFactor),
                                      maxRatio: Double(device.maxAvailableVideoZoomFactor))
        if next.ratio != zoom.ratio {
            do {
                try device.lockForConfiguration()
                defer { device.unlockForConfiguration() }
                device.ramp(toVideoZoomFactor: CGFloat(next.ratio), withRate: 2)
            } catch { return }
        }
        zoom = next
    }
}
#endif

@MainActor
public struct ForumFeedSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var safety: CommunitySafetyViewModel
    @State private var selectedCategory: String?
    @State private var showNewDraft = false
    @State private var categories: [ForumPublicCategory] = []
    @State private var feed = ForumPageAccumulator<ForumPublicPost>()
    @State private var hidden: Set<CommunitySafetyReference> = []
    @State private var isRefreshing = true
    @State private var isPaging = false
    @State private var issue: String?
    @State private var restartCursor = false
    @State private var generation = UUID()
    @State private var loadedQuery: Query?
    @State private var categoryScope: ForumScreenScope?
    @State private var searchText = ""
    @State private var searchQuery = ""
    @State private var filters = ForumFeedFilters()
    @State private var showFilters = false

    private struct Query: Hashable {
        let scope: ForumScreenScope
        let category: String?
        let filters: ForumFeedFilters
    }

    public init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        self.safety = viewModel.communitySafety
    }

    private var query: Query {
        Query(scope: viewModel.forumScreenScope, category: selectedCategory, filters: filters)
    }

    private var visiblePosts: [ForumPublicPost] {
        let admitted = feed.items.filter { post in
            guard post.kind == .topic else { return true }
            let ref = ForumDiscussionModel.postReference(post.id)
            return !hidden.contains(ref) && !safety.isLocallyHidden(ref)
        }
        return ForumReadWire.filteredPosts(admitted, query: searchQuery)
    }

    public var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                ForumCategoryTabs(categories: categories, selected: $selectedCategory)
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) { posts }
                        .padding(.bottom, 96)
                }
                .scrollDismissesKeyboard(.immediately)
                .refreshable { await loadPage(reset: true) }
            }
            .background(AbastevoTheme.cardBackground(scheme))
            .overlay(alignment: .bottomTrailing) {
                if !categories.isEmpty {
                    Button { showNewDraft = true } label: {
                        AbIcon("edit")
                            .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                            .padding(16)
                            .background(AbastevoTheme.primary(scheme), in: Circle())
                            .shadow(color: .black.opacity(0.25), radius: 5, y: 3)
                    }
                    .buttonStyle(.plain)
                    .padding(16)
                    .accessibilityLabel(String(localized: "android.forum_new_topic"))
                }
            }
            .rootPageTitle(String(localized: "android.forum_screen_title"))
            .searchable(text: $searchText, prompt: Text(String(localized: "forum.search.loaded_posts")))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
                ToolbarItemGroup(placement: .primaryAction) {
                    Button { showFilters = true } label: {
                        AbIcon("tune").overlay(alignment: .topTrailing) {
                            if filters.narrowsFeed { Circle().fill(AbastevoTheme.accentDark).frame(width: 8, height: 8) }
                        }
                    }
                    .accessibilityLabel(String(localized: "android.map_filters"))
                    .accessibilityAddTraits(filters.narrowsFeed ? .isSelected : [])
                    Button { Task { await loadPage(reset: true) } } label: { AbIcon("refresh") }
                        .disabled(isRefreshing || isPaging)
                        .accessibilityLabel(String(localized: "android.feed_refresh"))
                }
            }
            .pageCover(isPresented: $showNewDraft) {
                ForumNewTopicSheetView(viewModel: viewModel, categories: categories)
            }
            .sheet(isPresented: $showFilters) {
                ForumFeedFilterSheet(current: filters, city: viewModel.selectedMunicipality) { applied in
                    filters = applied
                }
            }
            .task(id: query.scope) {
                let scope = query.scope
                if categoryScope != scope {
                    categoryScope = scope
                    categories = []
                    searchText = ""
                    searchQuery = ""
                    showNewDraft = false
                }
                guard categories.isEmpty else { return }
                guard let client = try? viewModel.socialReadClient(),
                      let loaded = try? await client.fetchForumCategories(),
                      !Task.isCancelled, query.scope == scope else { return }
                categories = loaded
            }
            .task(id: query) {
                guard loadedQuery != query else { return }
                loadedQuery = nil
                feed = ForumPageAccumulator()
                hidden = []
                await loadPage(reset: true)
            }
            .task(id: searchText) {
                do {
                    try await Task.sleep(for: .milliseconds(400))
                    guard !Task.isCancelled else { return }
                    searchQuery = searchText.trimmingCharacters(in: .whitespacesAndNewlines)
                } catch {}
            }
            .task(id: safety.revision) {
                await refilter()
            }
            .onDisappear {
                generation = UUID()
                isPaging = false
                isRefreshing = false
            }
        }
    }

    @ViewBuilder
    private var posts: some View {
        if filters.narrowsFeed {
            FlowRow {
                PillButton(title: String(localized: "android.map_filters"), icon: "tune", selected: true) { showFilters = true }
                Button(String(localized: "android.occurrence_clear")) { filters = ForumFeedFilters() }
                    .buttonStyle(.abastevoText)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            RowDivider()
        }
        mine
        if feed.items.isEmpty && isRefreshing {
            ProgressView().frame(maxWidth: .infinity).padding(32)
        } else if feed.items.isEmpty, let issue {
            EmptyStateCard(
                icon: "cloud_off_outlined", message: String(localized: "android.forum_unavailable_title"), hint: issue,
                actionLabel: String(localized: "android.forum_retry")
            ) { Task { await loadPage(reset: true) } }
            .padding(16)
        } else if visiblePosts.isEmpty, issue == nil {
            EmptyStateCard(
                icon: "forum_outlined", message: String(localized: "android.forum_feed_empty_title"), hint: emptyFeedText,
                actionLabel: categories.isEmpty ? nil : String(localized: "android.forum_new_topic")
            ) { showNewDraft = true }
            .padding(16)
        }
        ForEach(visiblePosts) { post in
            ForumPostRow(post: post, label: rowLabel(post)) { ForumPostDetailView(viewModel: viewModel, post: post) }
            RowDivider()
        }
        if !feed.items.isEmpty { pageEnd }
    }

    private var pageEnd: some View {
        VStack(spacing: 12) {
            if let issue {
                Text(issue).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme)).multilineTextAlignment(.center)
            }
            if isPaging {
                ProgressView()
            } else if feed.nextCursor != nil && !restartCursor {
                Button(issue == nil ? String(localized: "android.forum_load_more") : String(localized: "android.forum_retry")) {
                    Task { await loadPage(reset: false) }
                }
                .buttonStyle(.abastevoWideOutlined)
                .disabled(isRefreshing)
            } else if issue != nil {
                Button(String(localized: "android.forum_retry")) { Task { await loadPage(reset: true) } }
                    .buttonStyle(.abastevoWideOutlined)
                    .disabled(isRefreshing)
            }
        }
        .frame(maxWidth: .infinity)
        .padding(16)
    }

    /// The person's own topics and older drafts, only when there are any.
    @ViewBuilder
    private var mine: some View {
        let topics = viewModel.identity.items(of: .forumTopic)
        if !topics.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                GroupTitle(text: String(localized: "forum.my_topics"))
                ForEach(topics) { CommunityOutboxRow(viewModel: viewModel, item: $0) }
            }
            .padding(16)
            RowDivider()
        }
        if !viewModel.snapshot.forumTopics.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                GroupTitle(text: String(localized: "forum.local_drafts"))
                ForEach(viewModel.snapshot.forumTopics) { draft in
                    NavigationLink(draft.title.isEmpty ? String(localized: "forum.comment_drafts") : draft.title) {
                        CardPage {
                            if !draft.body.isEmpty { Text(draft.body) }
                            ForEach(draft.comments.filter(\.isOwn)) { Text($0.body) }
                        }
                        .pageTitle(String(localized: "forum.local_draft"))
                    }
                    .buttonStyle(.abastevoText)
                }
            }
            .padding(16)
            RowDivider()
        }
    }

    private func rowLabel(_ post: ForumPublicPost) -> String {
        let category = categories.first { $0.code == post.category }?.name
        return [post.kind.label, category].compactMap { $0 }.joined(separator: " · ")
    }

    private func loadPage(reset: Bool) async {
        let request = query
        let cursor = reset ? nil : feed.nextCursor
        if reset {
            generation = UUID()
            isRefreshing = true
            isPaging = false
            restartCursor = false
        } else {
            guard cursor != nil, !isPaging, !isRefreshing else { return }
            isPaging = true
        }
        let token = generation
        issue = nil
        defer {
            if generation == token {
                isRefreshing = false
                isPaging = false
            }
        }
        do {
            var filters = request.filters
            filters.category = request.category
            let page = try await viewModel.socialReadClient().fetchForumFeed(filters: filters, cursor: cursor)
            guard !Task.isCancelled, generation == token, query == request else { return }
            let refs = topicReferences(page.items)
            guard let result = await safety.filterHidden(refs),
                  !Task.isCancelled, generation == token, query == request else { return }
            hidden.subtract(refs)
            hidden.formUnion(result)
            if let cursor {
                try feed.append(page.items, after: cursor, nextCursor: page.nextCursor)
            } else {
                try feed.replace(page.items, nextCursor: page.nextCursor)
                loadedQuery = request
            }
        } catch {
            guard !Task.isCancelled, generation == token, query == request else { return }
            if let read = error as? HttpClientError {
                if case .httpStatus(400, "forum.bad-cursor") = read {
                    restartCursor = true
                } else if read == .invalidJson, !reset {
                    restartCursor = true
                }
                if case .httpStatus(404, _) = read { feed = ForumPageAccumulator() }
            }
            issue = restartCursor ? String(localized: "forum.cursor_invalid") : ForumFeedback.describe(error)
        }
    }

    private func refilter() async {
        let request = query
        let token = generation
        let refs = topicReferences(feed.items)
        guard let checked = await safety.filterHidden(refs),
              !Task.isCancelled, generation == token, query == request else { return }
        hidden.subtract(refs)
        hidden.formUnion(checked)
    }

    private var emptyFeedText: String {
        if !searchQuery.isEmpty { return String(localized: "forum.search.no_matches") }
        if filters.narrowsFeed {
            return String(
                localized: "android.forum_feed_empty_filtered_hint",
                defaultValue: "No publications match these filters. Try changing or clearing them."
            )
        }
        return String(localized: "android.forum_feed_empty_hint")
    }

    private func topicReferences(_ posts: [ForumPublicPost]) -> [CommunitySafetyReference] {
        posts.filter { $0.kind == .topic }.map { ForumDiscussionModel.postReference($0.id) }
    }
}

@MainActor
public struct ForumPostDetailView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var safety: CommunitySafetyViewModel
    @StateObject private var discussion: ForumDiscussionModel
    @State private var editing: ForumPublicComment?
    @State private var removing: ForumPublicComment?
    @State private var editingTopic: ForumOwnerTopic?
    @State private var removingTopic = false
    @State private var commentRequests = 0
    let post: ForumPublicPost

    public init(viewModel: AppStateViewModel, post: ForumPublicPost) {
        self.viewModel = viewModel
        self.post = post
        self.safety = viewModel.communitySafety
        _discussion = StateObject(wrappedValue: ForumDiscussionModel(post: post))
    }

    private var hidePost: Bool {
        if discussion.hidePost { return true }
        return post.kind == .topic && safety.isLocallyHidden(ForumDiscussionModel.postReference(post.id))
    }

    /// Live updates only while the conversation is on screen (B-BR-FOR-18).
    private struct LiveConversation: Equatable {
        let scope: ForumScreenScope
        let isOnScreen: Bool
    }

    private var live: LiveConversation {
        LiveConversation(
            scope: viewModel.forumScreenScope,
            isOnScreen: discussion.detail != nil && !hidePost && scenePhase != .background
        )
    }

    private var conversation: some View {
        List {
            if hidePost {
                Section {
                    Text(String(localized: "android.safety_topic_hidden_title")).font(.titleMedium)
                    Text(String(localized: "android.safety_topic_hidden_message")).foregroundStyle(.secondary)
                }
            } else {
                postSection
                if let detail = discussion.detail {
                    if detail.commentsEnabled == false {
                        Text(String(localized: "android.forum_comments_disabled")).foregroundStyle(.secondary)
                    } else {
                        discussionSection
                    }
                }
            }
            CommunitySafetyNoticeLine(model: safety)
            if let notice = discussion.actionNotice {
                Section {
                    Text(notice).foregroundStyle(.secondary)
                    if discussion.pendingNeedsReview {
                        Button(String(localized: "android.forum_retry")) {
                            Task { await discussion.refreshAfterConflict(viewModel) }
                        }
                        .buttonStyle(.abastevoText)
                    } else if discussion.pending != nil {
                        Button(String(localized: "android.forum_retry")) {
                            Task { await discussion.retry(viewModel) }
                        }
                        .buttonStyle(.abastevoText)
                        .disabled(discussion.isWriting)
                    }
                }
            }
        }
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .background(AbastevoTheme.cardBackground(scheme))
    }

    public var body: some View {
        ScrollViewReader { scroll in
            conversation.overlay(alignment: .top) { newRepliesButton(scroll) }
        }
        .pageTitle(String(localized: "android.forum_detail_title"))
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                if post.kind == .topic, let owned = discussion.ownTopic {
                    Button { editingTopic = owned } label: { AbIcon("edit") }
                        .disabled(changesLocked)
                        .accessibilityLabel(String(localized: "android.forum_edit_topic", defaultValue: "Edit topic"))
                }
                Button { Task { await discussion.open(viewModel, reset: false) } } label: { AbIcon("refresh") }
                    .disabled(discussion.isLoadingDetail)
                    .accessibilityLabel(String(localized: "android.feed_refresh"))
                if post.kind == .topic, !discussion.ownsTopic, !hidePost {
                    CommunitySafetyActions(
                        model: safety, reference: ForumDiscussionModel.postReference(post.id),
                        onSignIn: { viewModel.activeSheet = .auth }
                    )
                }
            }
        }
        .task(id: viewModel.forumScreenScope) {
            editing = nil
            removing = nil
            editingTopic = nil
            removingTopic = false
            await discussion.open(viewModel, reset: true)
        }
        .onChange(of: discussion.topicRemoved) { _, removed in
            if removed { dismiss() }
        }
        .task(id: safety.revision) {
            await discussion.refilter(viewModel)
        }
        .task(id: discussion.sort) {
            if discussion.detail != nil && !discussion.isLoadingDetail {
                await discussion.loadComments(viewModel, reset: true)
            }
        }
        .task(id: live) {
            if live.isOnScreen { await discussion.follow(viewModel) }
        }
        .refreshable { await discussion.open(viewModel, reset: false) }
        .onDisappear { discussion.closeScreen() }
        .sheet(item: $editing) { comment in
            ForumEditCommentSheet(viewModel: viewModel, discussion: discussion, comment: comment)
        }
        .sheet(item: $editingTopic) { topic in
            ForumTopicEditSheet(viewModel: viewModel, discussion: discussion, topic: topic)
        }
        .alert(
            String(localized: "android.forum_delete_topic_dialog_title", defaultValue: "Delete topic?"),
            isPresented: $removingTopic
        ) {
            Button(String(localized: "android.forum_delete_confirm"), role: .destructive) {
                Task { _ = await discussion.removeTopic(host: viewModel) }
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(
                localized: "android.forum_delete_topic_dialog_message",
                defaultValue: "Are you sure you want to delete this topic? This action cannot be undone."
            ))
        }
        .alert(
            String(localized: "android.forum_delete_dialog_title"),
            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }),
            presenting: removing
        ) { comment in
            Button(String(localized: "android.forum_delete_confirm"), role: .destructive) {
                Task { await discussion.remove(comment, host: viewModel) }
                removing = nil
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) { removing = nil }
        } message: { _ in
            Text(String(localized: "android.forum_delete_dialog_message"))
        }
    }

    private func isUpdated(_ detail: ForumPublicDetail) -> Bool {
        detail.updatedAt.map { $0 != post.firstPublishedAt } ?? false
    }

    private var changesLocked: Bool {
        discussion.isWriting || discussion.pendingNeedsReview || discussion.pending != nil
    }

    private var postSection: some View {
        VStack(alignment: .leading, spacing: 16) {
            if let detail = discussion.detail {
                let author = ForumAuthor(post: post)
                HStack(spacing: 12) {
                    ForumAvatar(author: author)
                    VStack(alignment: .leading, spacing: 2) {
                        ForumAuthorLine(author: author, publishedAt: post.firstPublishedAt)
                        Text(isUpdated(detail) ? post.kind.label + " · " + String(localized: "android.forum_updated_label") : post.kind.label)
                            .font(.labelMedium)
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                }
                .accessibilityElement(children: .combine)
                Text(post.title).font(.headlineSmall).accessibilityAddTraits(.isHeader)
                if let excerpt = post.excerpt, !excerpt.isEmpty {
                    Text(excerpt).font(.bodyLarge).fontWeight(.semibold)
                }
                if let body = detail.bodyText { ForumBodyText(text: body) }
                if let bulletin = detail.bulletin {
                    ForumBulletinCard(bulletin: bulletin, isCorrection: detail.supersedesPostId != nil)
                }
                if let source = detail.source { ForumSourceButton(source: source) }
                RowDivider()
                HStack {
                    if detail.commentsEnabled != false {
                        Button { commentRequests += 1 } label: {
                            ForumActionIcon(name: "chat_bubble_outline", count: Int64(discussion.comments.content.items.count))
                        }
                        .buttonStyle(.borderless)
                        .frame(maxWidth: .infinity)
                        .accessibilityLabel(String(localized: "android.forum_action_comment"))
                    }
                    reactionBar(to: .post(post.id), counts: detail.reactionCounts, spread: true)
                    if detail.id == post.id { ForumPublicShare(post: post).frame(maxWidth: .infinity) }
                }
                RowDivider()
                if post.kind == .topic, discussion.ownTopic != nil {
                    Button(String(localized: "android.forum_delete_topic", defaultValue: "Delete topic"), role: .destructive) {
                        removingTopic = true
                    }
                    .buttonStyle(.abastevoText)
                    .disabled(changesLocked)
                }
            } else if discussion.isLoadingDetail {
                ProgressView().frame(maxWidth: .infinity)
            }
            if let issue = discussion.detailIssue {
                EmptyStateCard(
                    icon: "cloud_off_outlined", message: String(localized: "android.forum_unavailable_title"), hint: issue,
                    actionLabel: String(localized: "android.forum_retry")
                ) { Task { await discussion.open(viewModel, reset: false) } }
            }
        }
        .forumRow(scheme)
    }

    private static let repliesAnchor = "replies"

    /// New replies wait behind this button instead of moving the list.
    private func newRepliesButton(_ scroll: ScrollViewProxy) -> some View {
        let count = discussion.newReplies.filter(commentIsVisible).count
        return Group {
            if count > 0 {
                Button {
                    discussion.showNewReplies()
                    withAnimation { scroll.scrollTo(Self.repliesAnchor, anchor: .top) }
                } label: {
                    HStack(spacing: 6) {
                        AbIcon("arrow_upward", size: 16)
                        Text(String(localized: "android.forum_new_replies", defaultValue: "\(count) new replies"))
                            .font(.labelLarge)
                            .fontWeight(.bold)
                    }
                    .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                    .padding(.horizontal, 16)
                    .padding(.vertical, 8)
                    .background(AbastevoTheme.primary(scheme), in: Capsule())
                    .shadow(color: .black.opacity(0.25), radius: 6, y: 3)
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.top, 8)
                .transition(.move(edge: .top).combined(with: .opacity))
            }
        }
        .animation(.snappy, value: count > 0)
    }

    private var discussionSection: some View {
        Group {
            HStack(spacing: 8) {
                Text(String(localized: "android.forum_comments_title"))
                    .font(.titleMediumBold)
                    .accessibilityAddTraits(.isHeader)
                if discussion.isLive {
                    Circle().fill(likeColor).frame(width: 8, height: 8).accessibilityHidden(true)
                    Text(String(localized: "android.forum_live"))
                        .font(.labelMedium)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                Spacer(minLength: 0)
                Menu {
                    Picker(String(localized: "android.forum_sort_label"), selection: $discussion.sort) {
                        Text(String(localized: "android.forum_sort_relevant")).tag(ForumReplySort.relevant)
                        Text(String(localized: "android.forum_sort_recent")).tag(ForumReplySort.recent)
                        Text(String(localized: "android.forum_sort_liked")).tag(ForumReplySort.liked)
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text(sortTitle).font(.labelLarge)
                        AbIcon("arrow_drop_down", size: 20)
                    }
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.forum_sort_label"))
                .accessibilityValue(sortTitle)
                .disabled(discussion.comments.isLoading)
            }
            .id(Self.repliesAnchor)
            ForumCommentComposer(
                viewModel: viewModel, postId: post.id, replyingTo: $discussion.replyingTo, requests: commentRequests
            )
            let visible = discussion.comments.content.items.filter(commentIsVisible)
            if visible.isEmpty, !discussion.comments.isLoading, discussion.comments.issue == nil {
                Text(String(localized: "forum.no_comments")).foregroundStyle(.secondary)
            }
            ForEach(visible) { comment in
                commentRow(comment, continues: hasReplies(below: comment))
                if comment.replyCount > 0 {
                    repliesSection(for: comment)
                }
            }
            if discussion.comments.isLoading { ProgressView() }
            if let issue = discussion.comments.issue {
                Text(issue).foregroundStyle(.secondary)
                Button(String(localized: "android.forum_retry")) {
                    Task { await discussion.loadComments(viewModel, reset: true) }
                }
                .buttonStyle(.abastevoText)
            } else if !discussion.comments.isLoading, discussion.comments.content.nextCursor != nil {
                Button(String(localized: "android.forum_load_more")) {
                    Task { await discussion.loadComments(viewModel, reset: false) }
                }
                .buttonStyle(.abastevoText)
            }
        }
        .forumRow(scheme)
    }

    private var sortTitle: String {
        switch discussion.sort {
        case .relevant: return String(localized: "android.forum_sort_relevant")
        case .recent: return String(localized: "android.forum_sort_recent")
        case .liked: return String(localized: "android.forum_sort_liked")
        }
    }

    private func topReply(of parent: ForumPublicComment) -> ForumPublicComment? {
        guard !discussion.expanded.contains(parent.id), let reply = parent.topReply?.comment, commentIsVisible(reply) else { return nil }
        return reply
    }

    private func shownReplies(to parent: ForumPublicComment) -> [ForumPublicComment] {
        guard discussion.expanded.contains(parent.id) else { return [] }
        return discussion.replies[parent.id]?.content.items.filter(commentIsVisible) ?? []
    }

    private func hasReplies(below parent: ForumPublicComment) -> Bool {
        topReply(of: parent) != nil || !shownReplies(to: parent).isEmpty
    }

    @ViewBuilder
    private func repliesSection(for parent: ForumPublicComment) -> some View {
        let isExpanded = discussion.expanded.contains(parent.id)
        let preview = topReply(of: parent)
        if let preview { replyRow(preview) }
        if isExpanded {
            let page = discussion.replies[parent.id]
            let shown = shownReplies(to: parent)
            ForEach(shown) { reply in
                replyRow(reply, continues: reply.id != shown.last?.id)
            }
            if page?.isLoading == true {
                ProgressView().padding(.leading, 52)
            } else if let issue = page?.issue {
                Text(issue).foregroundStyle(.secondary)
                Button(String(localized: "android.forum_retry")) {
                    Task { await discussion.loadReplies(for: parent, host: viewModel, first: true) }
                }
                .buttonStyle(.abastevoText)
            } else if page?.content.nextCursor != nil {
                Button(String(localized: "android.forum_show_more_replies")) {
                    Task { await discussion.loadReplies(for: parent, host: viewModel, first: false) }
                }
                .buttonStyle(.abastevoText)
                .padding(.leading, 44)
            }
        }
        // The button only promises replies that are not on screen yet.
        if isExpanded || parent.replyCount > (preview == nil ? 0 : 1) {
            Button(isExpanded
                   ? String(localized: "android.forum_hide_replies")
                   : String(localized: "android.forum_replies_count", defaultValue: "Replies (\(parent.replyCount))")) {
                Task { await discussion.toggleReplies(for: parent, host: viewModel) }
            }
            .buttonStyle(.abastevoText)
            .padding(.leading, 44)
        }
    }

    private func replyRow(_ reply: ForumPublicComment, continues: Bool = false) -> some View {
        commentRow(reply, continues: continues).padding(.leading, 52)
    }

    private func commentIsVisible(_ comment: ForumPublicComment) -> Bool {
        let ref = ForumDiscussionModel.commentReference(comment.id)
        return !discussion.hidden.contains(ref) && !safety.isLocallyHidden(ref)
            && !discussion.submittedCommentIds.contains(comment.id.lowercased())
    }

    /// `continues` draws Android's line from the avatar to the next reply of the conversation.
    private func commentRow(_ comment: ForumPublicComment, continues: Bool = false) -> some View {
        let author = ForumAuthor(alias: comment.publicAlias)
        let portrait: CGFloat = comment.depth == 0 ? 40 : 32
        return HStack(alignment: .top, spacing: 12) {
            ForumAvatar(author: author, size: portrait)
            VStack(alignment: .leading, spacing: 4) {
                ForumAuthorLine(author: author, publishedAt: comment.createdAt)
                Text(comment.bodyText).font(.bodyMedium)
                HStack(spacing: 8) {
                    if comment.depth == 0 {
                        Button { discussion.replyingTo = comment } label: { ForumActionIcon(name: "chat_bubble_outline") }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(String(localized: "android.forum_reply_button"))
                    }
                    reactionBar(to: .comment(comment.id), counts: comment.reactionCounts)
                    Spacer(minLength: 0)
                    if discussion.owns(comment) {
                        Button { editing = comment } label: { ForumActionIcon(name: "edit") }
                            .buttonStyle(.borderless)
                            .disabled(discussion.isWriting)
                            .accessibilityLabel(String(localized: "android.forum_edit_comment"))
                        Button { removing = comment } label: { ForumActionIcon(name: "delete_outline") }
                            .buttonStyle(.borderless)
                            .disabled(discussion.isWriting)
                            .accessibilityLabel(String(localized: "android.forum_delete_comment"))
                    } else {
                        CommunitySafetyActions(
                            model: safety, reference: ForumDiscussionModel.commentReference(comment.id),
                            onSignIn: { viewModel.activeSheet = .auth }
                        )
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                }
                .padding(.leading, -12)
            }
        }
        .background(alignment: .topLeading) {
            if continues {
                Rectangle()
                    .fill(AbastevoTheme.cardBorder(scheme))
                    .frame(width: 2)
                    .frame(maxHeight: .infinity)
                    .padding(.top, portrait + 4)
                    .padding(.leading, portrait / 2 - 1)
                    .padding(.bottom, -8)
            }
        }
    }

    private func reactionBar(to target: ForumReactionTarget, counts base: ForumReactionCounts?, spread: Bool = false) -> some View {
        let counts = discussion.counts(for: target, base: base)
        return Group {
            reactionButton(.like, target: target, title: String(localized: "android.forum_like"),
                           symbol: "favorite", plain: "favorite_border", count: counts?.likes, base: base)
                .frame(maxWidth: spread ? .infinity : nil)
            reactionButton(.dislike, target: target, title: String(localized: "android.forum_dislike"),
                           symbol: "thumb_down", plain: "thumb_down_outlined", count: counts?.dislikes, base: base)
                .frame(maxWidth: spread ? .infinity : nil)
        }
    }

    private var likeColor: Color {
        scheme == .dark ? Color(red: 0.976, green: 0.094, blue: 0.502) : Color(red: 0.784, green: 0.063, blue: 0.373)
    }

    private func reactionButton(
        _ reaction: ForumReaction, target: ForumReactionTarget, title: String,
        symbol: String, plain: String, count: Int64?, base: ForumReactionCounts?
    ) -> some View {
        let selected = discussion.reaction(to: target) == reaction
        let selection: String
        if discussion.ownReactionsKnown {
            selection = selected ? String(localized: "android.forum_reaction_on")
                : String(localized: "android.forum_reaction_off")
        } else {
            selection = ""
        }
        let tint: Color? = selected ? (reaction == .like ? likeColor : AbastevoTheme.primary(scheme)) : nil
        return Button {
            Task { await discussion.react(reaction, target: target, base: base, host: viewModel) }
        } label: {
            ForumActionIcon(name: selected ? symbol : plain, count: count, tint: tint)
        }
        .buttonStyle(.borderless)
        .disabled(discussion.isWriting || discussion.isLoadingDetail)
        .accessibilityLabel(title)
        .accessibilityValue([selection, count.map { $0.formatted() } ?? ""].filter { !$0.isEmpty }.joined(separator: ", "))
    }
}

@MainActor
private struct ForumEditCommentSheet: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let comment: ForumPublicComment
    @State private var text: String
    @State private var refreshed = false
    @State private var refreshedTarget: ForumPublicComment?

    init(viewModel: AppStateViewModel, discussion: ForumDiscussionModel, comment: ForumPublicComment) {
        self.viewModel = viewModel
        self.discussion = discussion
        self.comment = comment
        _text = State(initialValue: comment.bodyText)
    }

    var body: some View {
        NavigationStack {
            CardPage {
                TextField(
                    String(localized: "android.forum_comment_composer_hint"), text: $text,
                    prompt: Text(String(localized: "android.forum_comment_composer_hint")).foregroundStyle(AbastevoTheme.muted(scheme)), axis: .vertical
                )
                .lineLimit(3...8)
                if let notice = discussion.actionNotice {
                    Text(notice).foregroundStyle(.secondary)
                }
                if discussion.pendingNeedsReview {
                    Button(String(localized: "android.forum_retry")) {
                        Task {
                            await discussion.refreshAfterConflict(viewModel)
                            refreshedTarget = discussion.freshEditTarget(comment)
                            refreshed = true
                        }
                    }
                    .disabled(discussion.isLoadingDetail)
                }
                if refreshed {
                    if let latest = refreshedTarget {
                        PageSection(String(localized: "android.forum_updated_label")) {
                            Text(latest.bodyText)
                        }
                    } else {
                        Text(String(localized: "android.forum_post_not_found_hint")).foregroundStyle(.secondary)
                    }
                }
                let target = refreshed ? refreshedTarget : comment
                Button(String(localized: "android.forum_edit_save")) {
                    guard let target else { return }
                    Task {
                        if await discussion.edit(target, text: text, host: viewModel) { dismiss() }
                    }
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(target == nil || discussion.isWriting || discussion.pendingNeedsReview
                          || !PortableText.isValidComment(text))
            }
            .rootPageTitle(String(localized: "android.forum_edit_dialog_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.action_cancel")) { dismiss() }
                }
            }
        }
    }
}

public struct ForumNewTopicSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let categories: [ForumPublicCategory]
    @State private var categoryCode = ""
    @State private var title = ""
    @State private var bodyText = ""
    @State private var uf: String?
    @State private var municipality = ""
    @State private var fuel: ForumFuelProduct?
    @State private var alias = ""
    @State private var errorText: String?
    @State private var confirmsDiscard = false

    private var hasDraft: Bool {
        [title, bodyText, alias].contains { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    }

    public var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                if let errorText { PageNotice(text: errorText, isError: true) }
                VStack(spacing: 4) {
                    FormField(
                        String(localized: "android.forum_topic_title_label"), text: $title,
                        prompt: String(localized: "android.forum_topic_title_hint")
                    )
                    TextCounter(text: title, limit: CommunityWire.maxTopicTitleScalars)
                }
                ChipPicker(
                    title: String(localized: "android.forum_topic_category_label"),
                    values: categories.map(\.code), selection: $categoryCode
                ) { code in categories.first { $0.code == code }?.name ?? code }
                VStack(spacing: 4) {
                    FormField(
                        String(localized: "android.forum_topic_body_label"), text: $bodyText,
                        prompt: String(localized: "android.forum_topic_body_hint"), axis: .vertical
                    )
                    .lineLimit(5...15)
                    TextCounter(text: bodyText, limit: CommunityWire.maxTopicBodyScalars)
                }
                ForumRegionFields(uf: $uf, municipality: $municipality)
                ForumFuelChips(fuel: $fuel)
                FormField(
                    String(localized: "android.forum_topic_alias_label"), text: $alias,
                    prompt: String(localized: "android.forum_topic_alias_hint")
                )
                .textInputAutocapitalization(.words)
                Text(String(localized: "forum.moderation_notice"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                if viewModel.currentAccountIdOrNil == nil {
                    Text(String(localized: "forum.topic_draft"))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                Button(String(localized: "android.forum_topic_publish"), action: publish)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(categoryCode.isEmpty)
            }
            .onAppear {
                guard categoryCode.isEmpty else { return }
                categoryCode = categories.first?.code ?? ""
                uf = viewModel.selectedMunicipality?.state.rawValue
                municipality = viewModel.selectedMunicipality?.ibgeCode ?? ""
            }
            .rootPageTitle(String(localized: "android.forum_new_topic"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { if hasDraft { confirmsDiscard = true } else { dismiss() } }
                }
            }
            .interactiveDismissDisabled(hasDraft)
            .discardDraftAlert(isPresented: $confirmsDiscard) { dismiss() }
        }
    }

    private func publish() {
        let code: Int?
        do {
            code = try ForumRegionRules.municipality(municipality)
        } catch {
            errorText = ForumFilterLabels.issue(.municipality)
            return
        }
        guard ForumRegionRules.issue(uf: uf, municipalityIbge: code) == nil else {
            errorText = ForumFilterLabels.issue(.municipality)
            return
        }
        switch viewModel.publishForumTopic(
            categoryCode: categoryCode, title: title, body: bodyText, uf: uf, municipalityIbge: code, fuel: fuel, alias: alias
        ) {
        case .success:
            dismiss()
        case .failure(let error):
            errorText = error.localizedDescription
        }
    }
}

public struct MyContributionsSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        let items = viewModel.identity.items(of: .priceObservation)
        NavigationStack {
            CardPage(spacing: 16) {
                hero(items)
                if items.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        Text(String(localized: "community.device_submissions_empty"))
                        Button(String(localized: "android.community_action_contribute")) { viewModel.activeSheet = .capturePrice }
                    }
                }
                ForEach(items) { item in
                    FormCard { CommunityOutboxRow(viewModel: viewModel, item: item) }
                }
                OwnObservationHistorySection(viewModel: viewModel)
                if !viewModel.snapshot.myContributions.isEmpty {
                    PageSection(String(localized: "community.old_drafts")) {
                        ForEach(viewModel.snapshot.myContributions) { entry in
                            VStack(alignment: .leading, spacing: 4) {
                                Text(entry.stationName).font(.titleMedium)
                                Text("\(entry.product.localizedName) · \(AbastevoTheme.formatBrlMilli(entry.amountMilli))")
                                    .font(.bodySmall)
                                    .foregroundStyle(AbastevoTheme.muted(scheme))
                            }
                        }
                    }
                }
            }
            .rootPageTitle(String(localized: "android.profile_contributions_section"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .task {
                viewModel.identity.dispatchPending()
                await viewModel.identity.refreshAcceptedStatuses()
            }
        }
    }

    private func hero(_ items: [CommunityOutboxItem]) -> some View {
        FormCard {
            HStack(spacing: 12) {
                AbIcon("assignment_turned_in", size: 32)
                VStack(alignment: .leading, spacing: 2) {
                    Text(String(localized: "android.profile_contributions_section"))
                        .font(.titleLarge)
                        .accessibilityAddTraits(.isHeader)
                    Text(String(localized: "android.contributions_screen_subtitle")).font(.bodySmall)
                }
            }
            if !items.isEmpty {
                let queued = items.filter { !$0.status.isTerminal }.count
                FlowRow(lineSpacing: 8) {
                    summary(String(format: String(localized: "android.contributions_summary_total"), items.count), icon: "history")
                    summary(String(format: String(localized: "android.contributions_summary_queued"), queued), icon: "sync")
                }
            }
            Button { viewModel.activeSheet = .capturePrice } label: {
                HStack(spacing: 8) {
                    AbIcon("add", size: 20)
                    Text(String(localized: "android.community_action_contribute"))
                }
            }
            .buttonStyle(.abastevoWideFilled)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
    }

    private func summary(_ text: String, icon: String) -> some View {
        HStack(spacing: 6) {
            AbIcon(icon, size: 16)
            Text(text).font(.labelLarge)
        }
        .padding(.horizontal, 12)
        .frame(minHeight: 32)
        .overlay { RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(AbastevoTheme.outline(scheme)) }
    }
}
