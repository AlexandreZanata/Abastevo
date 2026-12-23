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
