import SwiftUI
import AnpFuelCore
#if canImport(PhotosUI)
import PhotosUI
#endif
#if canImport(UIKit)
import UIKit
#endif

/// "Report price" in Android's three steps: the station, its photo, then the prices.
@MainActor
public struct CapturePriceSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.tabOpener) private var opener
    @Environment(\.dynamicTypeSize) private var typeSize
    @ObservedObject var viewModel: AppStateViewModel
    @StateObject private var flow: ContributionFlowModel
    @State private var showsCamera = false
    @State private var showsCity = false
    @State private var showsGallery = false
    @State private var asksToChange = false
    @State private var asksToClose = false
    #if canImport(PhotosUI)
    @State private var galleryItem: PhotosPickerItem?
    #endif

    /// `fuel` is the first one of a price typed by hand; the page of a station brings its own.
    public init(viewModel: AppStateViewModel, station: StationRecord? = nil, fuel: FuelProduct? = nil) {
        self.viewModel = viewModel
        _flow = StateObject(wrappedValue: ContributionFlowModel(host: viewModel, station: station, fuel: fuel))
    }

    public var body: some View {
        NavigationStack {
            if let sent = flow.celebration.sent {
                PriceSentView(sent: sent, goToNext: { viewModel.coins.goToNextMission(after: sent.stationId) }, done: { finish() }) {
                    viewModel.activeSheet = .coinsJoin
                }
            } else {
                page
            }
        }
            .preference(key: HidesTabBar.self, value: flow.isReviewing)
            .interactiveDismissDisabled(flow.hasDraft)
            .modifier(ContributionLifecycle(viewModel: viewModel, flow: flow))
            .modifier(ContributionResult(identity: viewModel.identity, flow: flow, done: { finish() }))
            .alert(String(localized: "capture.close_draft"), isPresented: $asksToClose) {
                Button(String(localized: "capture.discard"), role: .destructive) {
                    flow.changeStation()
                    dismiss()
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            }
            .sheet(isPresented: $asksToChange) {
                DiscardSheet {
                    asksToChange = false
                    flow.changeStation()
                }
            }
            .sheet(item: Binding(get: { flow.recovery }, set: { _ in })) { draft in
                ResumeCaptureSheet(viewModel: viewModel, draft: draft) { flow.resume($0, from: draft) } discard: {
                    flow.discardRecovery()
                }
            }
            .pageCover(isPresented: $showsCity) { LocationPickerSheetView(viewModel: viewModel) }
            .modifier(ContributionCameraCover(viewModel: viewModel, flow: flow, isPresented: $showsCamera))
            #if canImport(PhotosUI) && canImport(Vision) && canImport(ImageIO)
            .photosPicker(isPresented: $showsGallery, selection: $galleryItem, matching: .images)
            .onChange(of: galleryItem) { _, item in
                guard let item else { return }
                galleryItem = nil
                flow.openLocal { (try? await item.loadTransferable(type: LocalBoardPhoto.self))?.image }
            }
            #endif
    }

    // MARK: Page

    private var page: some View {
        ScrollViewReader { reader in
            CardPage {
                if let problem = flow.stationProblem, !flow.isReviewing { ContributionProblem(text: problem) }
                if flow.isReviewing, let station = flow.target {
                    ContributionReview(flow: flow, station: station, openCamera: { showsCamera = true }, changeStation: { requestChange() })
                        .id("top")
                } else {
                    ContributionStationPicker(
                        viewModel: viewModel, flow: flow, useLocation: { useLocation() }, openCamera: { showsCamera = true },
                        openGallery: { showsGallery = true }, scrollUp: { withAnimation { reader.scrollTo("top", anchor: .top) } }
                    )
                    .id("top")
                }
            }
            .onChange(of: flow.isReviewing) { _, _ in reader.scrollTo("top", anchor: .top) }
        }
        .privacySensitive()
        .safeAreaInset(edge: .top, spacing: 0) { header }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if flow.isReviewing { ContributionSubmitBar(viewModel: viewModel, flow: flow) }
        }
        .rootPageTitle(flow.isReviewing ? String(localized: "android.capture_review_prices") : String(localized: "android.capture_screen_title"))
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { PageBackButton { back() } }
            if showsCityChip && !typeSize.isContributionStacked {
                ToolbarItem(placement: .primaryAction) { cityChip.frame(maxWidth: 190) }
            }
        }
    }

    /// Android lets the driver change the city only while a station is being chosen here.
    private var showsCityChip: Bool { !flow.isReviewing && !flow.isBound }

    private var header: some View {
        VStack(alignment: .leading, spacing: 8) {
            if showsCityChip && typeSize.isContributionStacked { cityChip.padding(.horizontal, 16) }
            ContributionStepsBar(current: flow.isReviewing ? .review : .station)
        }
        .background(Color.black)
    }

    private var cityChip: some View {
        ContributionCityChip(city: viewModel.selectedMunicipality.map { StationText.display($0.name) + ", " + $0.state.rawValue }) {
            flow.changeStation()
            showsCity = true
        }
    }

    // MARK: Actions

    private func back() {
        if flow.hasDraft {
            asksToClose = true
        } else if flow.isManual && flow.submitted.isEmpty {
            flow.leaveReview()
        } else {
            if flow.submitted.isEmpty && flow.isReviewing { flow.changeStation() }
            dismiss()
        }
    }

    private func requestChange() {
        if flow.hasDraft { asksToChange = true } else { flow.changeStation() }
    }

    private func useLocation() {
        guard flow.useMyLocation() else { return }
        #if canImport(UIKit)
        if let settings = URL(string: UIApplication.openSettingsURLString) { openURL(settings) }
        #endif
    }

    /// The sent review leads back to the community, where the prices will appear.
    private func finish() {
        guard let opener else {
            dismiss()
            return
        }
        if !opener.closesPages { dismiss() }
        opener.open(.community)
    }
}

/// What changes the visit from outside: the screen, the phone, the city, the account and the expiry of the photo.
@MainActor
private struct ContributionLifecycle: ViewModifier {
    @Environment(\.scenePhase) private var phase
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var flow: ContributionFlowModel

    func body(content: Content) -> some View {
        content
            .onAppear { flow.appear() }
            .onDisappear { flow.leave() }
            .task { await flow.celebration.captureOpened() }
            .onChange(of: flow.isReviewing ? flow.target?.id : nil, initial: true) { _, _ in flow.prepareCelebration() }
            .task(id: phase) {
                if phase == .active { await flow.watchStations() }
            }
            .task(id: flow.nextExpiry) {
                guard let deadline = flow.nextExpiry else { return }
                let remaining = deadline - IdentityCoordinator.nowMillis()
                if remaining > 0 {
                    do { try await Task.sleep(for: .milliseconds(remaining)) } catch { return }
                }
                if !Task.isCancelled { flow.expire() }
            }
            .onChange(of: phase) { _, next in
                if next == .active { flow.expire() } else if next == .inactive { flow.checkpoint() }
            }
            .onChange(of: viewModel.snapshot.selectedMunicipalityCode) { _, code in flow.cityChanged(to: code) }
            .onChange(of: viewModel.snapshot.apiEnvironment.origin) { _, _ in flow.accountOrOriginChanged() }
            .onChange(of: viewModel.currentAccountIdOrNil) { _, _ in flow.accountOrOriginChanged() }
    }
}

/// Step 2 over the page. The photo belongs to the station that opened the camera.
@MainActor
private struct ContributionCameraCover: ViewModifier {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var flow: ContributionFlowModel
    @Binding var isPresented: Bool

    func body(content: Content) -> some View {
        #if os(iOS) && canImport(AVFoundation) && canImport(Vision)
        content.fullScreenCover(isPresented: $isPresented) {
            if let station = flow.target {
                BoardCameraView(
                    viewModel: viewModel, station: station, allowsLocal: flow.recoveredDraft == nil,
                    changeStation: flow.isReviewing ? nil : { flow.changeStation() },
                    refused: { flow.cameraRefused($0) }, accept: { flow.accept($0, for: station) }
                )
            } else {
                Color.clear.onAppear {
                    flow.requestStation()
                    isPresented = false
                }
            }
        }
        #else
        content
        #endif
    }
}

// MARK: - Step bar

/// Black band shared by the steps: one bar for each step, lit up to the current one.
struct ContributionStepsBar: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    let current: ContributionStep

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            ForEach(ContributionStep.allCases, id: \.self) { step in
                let isReached = step.reached(from: current)
                VStack(alignment: .leading, spacing: 6) {
                    Capsule()
                        .fill(isReached ? AbastevoTheme.accentDark : AbastevoTheme.chromeMuted.opacity(0.3))
                        .frame(height: 4)
                    // Large text needs the whole width for the name; the bars already show the order.
                    Text(typeSize.isContributionStacked ? step.title : "\(step.number). " + step.title)
                        .font(.labelMedium)
                        .foregroundStyle(isReached ? Color.white : AbastevoTheme.chromeMuted)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(EdgeInsets(top: 4, leading: 16, bottom: 12, trailing: 16))
        .frame(maxWidth: .infinity)
        .background(Color.black)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(String(format: String(localized: "android.capture_step_progress"), current.number, current.title))
        .accessibilityIdentifier("contribution-steps")
    }
}

private extension ContributionStep {
    var title: String {
        switch self {
        case .station: return String(localized: "android.capture_step_station")
        case .photo: return String(localized: "android.capture_step_photo")
        case .review: return String(localized: "android.capture_step_review")
        }
    }
}

/// The city whose stations are listed; a tap opens the city picker.
private struct ContributionCityChip: View {
    let city: String?
    let choose: () -> Void

    private var change: String { String(localized: "android.capture_choose_city") }

    var body: some View {
        Button(action: choose) {
            HStack(spacing: 4) {
                AbIcon("location_on", size: 18).foregroundStyle(AbastevoTheme.accentDark)
                Text(city ?? change).font(.labelLarge).lineLimit(1)
                AbIcon("keyboard_arrow_down", size: 18)
            }
            .foregroundStyle(Color.white)
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .frame(minHeight: 40)
            .background(AbastevoTheme.chromeControl, in: Capsule())
            .frame(minHeight: 44)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(city ?? change)
        .accessibilityHint(city == nil ? "" : change)
        .accessibilityIdentifier("contribution-city")
    }
}

private struct ContributionProblem: View {
    @Environment(\.colorScheme) private var scheme
    let text: String

    var body: some View {
        Text(text).font(.bodyLarge).foregroundStyle(AbastevoTheme.error(scheme))
    }
}

// MARK: - Sheets

struct ContributionSheetHeader: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let close: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Text(title)
                .font(.display(22, .bold))
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.isHeader)
            Button(action: close) {
                AbIcon("close").foregroundStyle(AbastevoTheme.primary(scheme)).frame(width: 48, height: 48).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(String(localized: "android.feed_close"))
        }
    }
}

/// Bottom sheet of the contribution: a bold title, a close button and its content.
struct ContributionSheet<Content: View>: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    let title: String
    @ViewBuilder let content: () -> Content

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                ContributionSheetHeader(title: title) { dismiss() }
                content()
            }
            .padding(EdgeInsets(top: 20, leading: 20, bottom: 20, trailing: 20))
        }
        .scrollBounceBehavior(.basedOnSize)
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .abastevoDefaults()
        .accessibilityIdentifier("contribution-sheet")
    }
}

/// Another station means another photo: says it before anything is lost.
private struct DiscardSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    let discard: () -> Void

    var body: some View {
        ContributionSheet(title: String(localized: "android.capture_discard_title")) {
            Text(String(localized: "android.capture_discard_body")).font(.bodyLarge).foregroundStyle(AbastevoTheme.muted(scheme))
            Button(String(localized: "android.action_cancel")) { dismiss() }.buttonStyle(.abastevoWideFilled)
            Button(role: .destructive, action: discard) {
                Text(String(localized: "android.capture_discard_change_station")).multilineTextAlignment(.center)
            }
                .buttonStyle(.abastevoWideOutlined)
                .accessibilityIdentifier("discard-draft")
        }
    }
}

/// An interrupted review: only its station and prices were kept, so it needs a new photo.
@MainActor
private struct ResumeCaptureSheet: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let draft: CaptureRecovery
    let resume: (StationRecord) -> Void
    let discard: () -> Void
    @State private var station: StationRecord?
    @State private var isLoading = true
    @State private var retry = UUID()

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(String(localized: "capture.recover_title"))
                    .font(.display(22, .bold))
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .accessibilityAddTraits(.isHeader)
                Text(String(localized: "capture.recover_body")).font(.bodyLarge).foregroundStyle(AbastevoTheme.muted(scheme))
                place
                prices
                if let station {
                    Button(String(localized: "capture.recover_action")) { resume(station) }.buttonStyle(.abastevoWideFilled)
                }
                Button(String(localized: "capture.discard"), role: .destructive, action: discard).buttonStyle(.abastevoWideOutlined)
            }
            .padding(20)
        }
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .privacySensitive()
        .presentationDetents([.medium, .large])
        .interactiveDismissDisabled()
        .abastevoDefaults()
        .task(id: retry) { await findStation() }
    }

    @ViewBuilder
    private var place: some View {
        if let station {
            FormCard(spacing: 4) {
                Text(StationText.display(station.name)).font(.titleMediumBold).foregroundStyle(AbastevoTheme.primary(scheme))
                Text(viewModel.contributionAddress(station, showsCity: true))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        } else if isLoading {
            ProgressView().frame(maxWidth: .infinity)
        } else {
            Text(String(localized: "station.dossier.not_found")).font(.bodyMedium).foregroundStyle(AbastevoTheme.error(scheme))
            Button(String(localized: "android.action_retry")) { retry = UUID() }.buttonStyle(.abastevoWideOutlined)
        }
    }

    @ViewBuilder
    private var prices: some View {
        if let review = draft.review {
            let rows = review.rows.filter { !review.text($0).isEmpty }
            RowsCard {
                ForEach(rows) { product in
                    if product != rows.first { RowDivider() }
                    HStack(spacing: 12) {
                        FuelIcon(product, size: 32)
                        Text(product.localizedName).font(.titleSmallBold).frame(maxWidth: .infinity, alignment: .leading)
                        Text(ReaisField.sign + " " + review.text(product)).font(.titleMediumBold)
                    }
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .padding(12)
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }

    private func findStation() async {
        isLoading = true
        defer { isLoading = false }
        guard draft.valid(at: IdentityCoordinator.nowMillis()) else { return }
        let origin = viewModel.snapshot.apiEnvironment.origin
        var candidate = viewModel.stations.first { $0.id.lowercased() == draft.stationId && $0.municipalityCode == draft.city }
        if candidate == nil {
            candidate = try? await viewModel.socialReadClient().fetchStationDossier(.canonical(draft.stationId)).station
        }
        guard !Task.isCancelled, viewModel.snapshot.apiEnvironment.origin == origin,
              candidate?.id.lowercased() == draft.stationId, candidate?.municipalityCode == draft.city else { return }
        station = candidate
    }
}

// MARK: - Result

/// Says what happened to the sent prices. Keeping them on this device is never presented as a server receipt.
@MainActor
private struct ContributionResult: ViewModifier {
    @ObservedObject var identity: IdentityCoordinator
    @ObservedObject var flow: ContributionFlowModel
    let done: () -> Void
    @State private var isClosed = false

    private var submitted: [String] { flow.submitted }
    private var outcome: ContributionOutcome { ContributionOutcome.resolve(submitted, in: identity.outboxItems) }
    /// The celebration of Abastevo Coins says it instead.
    private var isShown: Bool { !submitted.isEmpty && !isClosed && !flow.celebration.isWaiting && flow.celebration.sent == nil }

    func body(content: Content) -> some View {
        content
            .alert(title, isPresented: Binding(get: { isShown }, set: { if !$0, isShown { isClosed = true } })) {
                Button(String(localized: "android.capture_back_community"), action: done)
            } message: {
                Text(message)
            }
            .onChange(of: outcome) { _, news in if !submitted.isEmpty { flow.celebrate(news) } }
            .task(id: outcome.isFinal && !submitted.isEmpty) {
                // The coordinator sends and retries on its own. Once the server has the prices, ask how they are doing.
                if outcome.isFinal && !submitted.isEmpty { await identity.refreshAcceptedStatuses() }
            }
    }

    private var title: String {
        switch outcome {
        case .queued: return String(localized: "android.capture_saved_title")
        case .sent: return String(localized: "android.capture_sent_title")
        case .partial(let sent, _):
            return sent == 0 ? String(localized: "android.capture_refused_title") : String(localized: "android.capture_partial_title")
        }
    }

    private var message: String {
        switch outcome {
        case .queued(let count, let isRetrying):
            let next = isRetrying ? String(localized: "android.capture_queue_retrying") : String(localized: "android.capture_queue_background")
            return String(format: String(localized: "android.capture_sent_count"), count) + "\n" + next
        case .sent(let count, let isPending):
            let thanks = String(format: String(localized: "android.capture_sent"), count)
            return isPending ? thanks + "\n" + String(localized: "android.capture_sent_pending_validation") : thanks
        case .partial(let sent, let advice):
            let first = sent == 0 ? String(localized: "android.capture_refused_none")
                : String(format: String(localized: "android.capture_partial"), sent)
            return first + "\n" + advice.text
        }
    }
}

extension ContributionRefusalAdvice {
    /// What the driver can do about a refusal; the server's code is never shown.
    var text: String {
        switch self {
        case .photoExpired: return String(localized: "android.capture_refused_photo_expired")
        case .photoRejected: return String(localized: "android.capture_refused_photo_rejected")
        case .check: return String(localized: "android.capture_refused_check")
        }
    }
}
