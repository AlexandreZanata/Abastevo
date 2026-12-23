import AnpFuelCore
import PhotosUI
import SwiftUI
#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

struct VehicleEditorContext: Equatable, Sendable {
    let scope: VehicleLocalScope
    let generation: UUID
}

extension VehicleEditorError {
    var message: String {
        switch self {
        case .nameRequired: return String(localized: "android.vehicle_validation_name_required")
        case .invalidTank: return String(localized: "android.vehicle_validation_tank_capacity")
        case .invalidBattery: return String(localized: "android.vehicle_validation_battery_capacity")
        case .invalidConsumption: return ConsumptionText.invalid(RoadEfficiency.tenthsRange)
        case .stationRequired: return String(localized: "android.vehicle_validation_station_required")
        case .photoInvalid: return String(localized: "vehicle.photo_invalid")
        case .storageUnavailable: return String(localized: "vehicle.storage_unavailable")
        }
    }
}

@MainActor
struct VehicleEditorView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let existing: VehicleRecord?
    @ObservedObject private var anp: AnpSurveyModel

    init(viewModel: AppStateViewModel, existing: VehicleRecord?) {
        self.viewModel = viewModel
        self.existing = existing
        self.anp = viewModel.anpSurvey
    }

    @State private var draft = VehicleEditorDraft()
    @State private var photoChoice = VehiclePhotoChange.keep
    @State private var pickerItem: PhotosPickerItem?
    @State private var processedItem: PhotosPickerItem?
    @State private var savedPhoto: Data?
    @State private var context: VehicleEditorContext?
    @State private var issue: String?
    /// The refused field. Typing clears it, as on Android.
    @State private var refused: VehicleEditorError?
    @State private var searchesModel = false
    @State private var loaded = false
    @State private var loadingPhoto = false
    @State private var showPermissionsHint = false
    @State private var saving = false
    @State private var saveTask: Task<Void, Never>?
    @State private var asksPremium = false
    @State private var showPremium = false
    @State private var signsIn = false
    @State private var teaser: PlanTeaser?

    var body: some View {
        CardPage(spacing: 16, isForm: true) {
            if loaded {
                identityFields
                if draft.propulsion.supportsElectric { batteryFields }
                photoSection
                if draft.propulsion.supportsFuel {
                    titled(String(localized: "android.vehicle_fuel_product_label")) {
                        FuelSelectorMenu(selected: draft.fuel) { draft.selectFuel($0) }
                    }
                }
                ConsumptionSection(
                    form: $draft.consumption, groups: draft.consumptionGroups, isElectric: draft.propulsion == .electric,
                    showsInvalid: refused == .invalidConsumption
                ) { searchesModel = true }
                if draft.propulsion.supportsFuel { alertPreferences }
                ActionCardButton(title: String(localized: "android.vehicle_save"), icon: "check", kind: .primary, action: save)
                    .disabled(saving || loadingPhoto || pickerItem != processedItem || context != viewModel.vehicleEditorContext)
                ActionCardButton(title: String(localized: "android.action_cancel"), icon: "close", kind: .destructive) { dismiss() }
            } else if issue == nil {
                ProgressView().frame(maxWidth: .infinity)
            }

            if let issue {
                PageNotice(text: issue, isError: true)
                if !loaded { Button(String(localized: "android.action_retry"), action: load) }
            }
        }
        .disabled(saving)
        .onDisappear { saveTask?.cancel() }
        .onChange(of: draft) { _, _ in refused = nil }
        .sheet(isPresented: $searchesModel) {
            ModelSearchSheet(
                client: viewModel.vehicleReferences.fuelEconomy, isOffline: viewModel.isOfflineSimulation,
                propulsion: draft.propulsion, fuel: draft.fuel
            ) { model, edition in
                draft.consumption.pick(model, edition: edition, fields: draft.consumptionGroups.flatMap { $0 }, locale: locale)
            }
        }
        .pageTitle(existing == nil ? String(localized: "android.vehicle_add") : String(localized: "android.vehicle_edit"))
        .task { load() }
        .task(id: loaded) { await hintDeniedNotices() }
        .task(id: pickerItem) { await preparePhoto(pickerItem) }
        .modifier(GaragePremiumOffer(
            viewModel: viewModel, isAsking: $asksPremium, isOpen: $showPremium, signsIn: $signsIn, teaser: teaser,
            open: {}, returned: returnedFromPremium
        ))
        .onChange(of: viewModel.vehicleEditorContext) { _, _ in
            dismiss()
        }
    }

    private func titled<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.titleSmall).accessibilityAddTraits(.isHeader)
            content()
        }
    }

    private func message(_ error: VehicleEditorError) -> String? { refused == error ? error.message : nil }

    @ViewBuilder
    private var identityFields: some View {
        CheckedField(label: String(localized: "android.vehicle_name_hint"), text: $draft.name, error: message(.nameRequired))
        titled(String(localized: "android.vehicle_propulsion_label")) {
            FlowRow {
                // A change clears the inputs it cannot use, as Android's editor does.
                ForEach(Propulsion.formChoices) { propulsion in
                    PillButton(title: propulsion.localizedLabel, selected: draft.propulsion.isSameChoice(as: propulsion)) {
                        draft.selectPropulsion(propulsion)
                    }
                }
            }
        }
        if draft.propulsion.supportsFuel {
            CheckedField(
                label: String(localized: "android.vehicle_tank_capacity_hint"), text: $draft.tankLiters, error: message(.invalidTank)
            )
            .decimalKeyboard()
        }
    }

    @ViewBuilder
    private var batteryFields: some View {
        CheckedField(
            label: String(localized: "android.vehicle_battery_capacity_hint"), text: $draft.batteryKwh, error: message(.invalidBattery)
        )
        .decimalKeyboard()
        titled(String(localized: "android.vehicle_charge_connector_label")) {
            FlowRow {
                ForEach(ChargingConnector.vehicleChoices, id: \.self) { option in
                    PillButton(title: option.label, selected: draft.connector == option) {
                        draft.connector = draft.connector == option ? nil : option
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var alertPreferences: some View {
        titled(String(localized: "android.vehicle_price_source_label")) {
            FlowRow {
                PillButton(title: String(localized: "android.vehicle_price_source_cheapest"), selected: draft.priceMode == .cheapest) {
                    draft.priceMode = .cheapest
                }
                PillButton(title: String(localized: "android.vehicle_price_source_specific"), selected: draft.priceMode == .specific) {
                    draft.priceMode = .specific
                }
            }
        }
        if draft.priceMode == .specific { stationPicker }
        FormCard {
            Toggle(isOn: $draft.priceDropAlertEnabled) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(String(localized: "android.vehicle_price_drop_alert_label")).font(.bodyLarge)
                    Text(String(localized: "android.vehicle_price_drop_alert_description"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .onChange(of: draft.priceDropAlertEnabled) { _, enabled in
            showPermissionsHint = false
            if enabled {
                Task {
                    let allowed = await viewModel.anpSurvey.requestPriceDropAuthorization()
                    if draft.priceDropAlertEnabled, context == viewModel.vehicleEditorContext {
                        showPermissionsHint = !allowed
                    }
                }
            }
        }
        if showPermissionsHint {
            Text(String(localized: "android.notification_permission_denied_hint"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.error(scheme))
        }
    }

    private struct StationChoice: Identifiable {
        let id: String
        let title: String
    }

    private var stationPicker: some View {
        let choices = stationChoices
        return VStack(alignment: .leading, spacing: 8) {
            Text(String(localized: "android.vehicle_select_station")).font(.titleSmall).accessibilityAddTraits(.isHeader)
            if anp.readingStations {
                SkeletonGroup { SkeletonBlock() }
            } else if choices.isEmpty {
                Text(String(localized: "android.stations_empty")).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            } else {
                ForEach(choices) { station in
                    VehicleStationRow(title: station.title, selected: draft.stationCNPJ == station.id) {
                        draft.stationCNPJ = station.id
                    }
                }
            }
            if let error = message(.stationRequired) {
                Text(error).font(.bodySmall).foregroundStyle(AbastevoTheme.error(scheme))
            }
        }
    }

    /// The city's stations with this week's official price. A station saved before stays in the list without a price.
    private var stationChoices: [StationChoice] {
        guard let city = viewModel.selectedMunicipality else { return [] }
        var seen = Set<String>()
        var choices: [StationChoice] = []
        let rows = anp.displayStations.filter { $0.product == draft.fuel && $0.matches(city) }
        for row in rows.sorted(by: { ($0.priceMilli, $0.displayName) < ($1.priceMilli, $1.displayName) }) {
            guard let cnpj = BrazilianCNPJ.normalized(row.cnpj), seen.insert(cnpj).inserted else { continue }
            choices.append(StationChoice(id: cnpj, title: String(
                format: String(localized: "android.vehicle_station_option_format"),
                row.displayName, AbastevoTheme.formatBrlMilli(row.priceMilli)
            )))
        }
        if let chosen = draft.stationCNPJ, !seen.contains(chosen) {
            let known = viewModel.sortedStations.first { BrazilianCNPJ.normalized($0.cnpj) == chosen }
            choices.insert(StationChoice(id: chosen, title: known?.name ?? chosen), at: 0)
        }
        return choices
    }

    private var photoSection: some View {
        titled(String(localized: "android.vehicle_photo_label")) {
            HStack(spacing: 12) {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(AbastevoTheme.placeholder(scheme))
                    .frame(width: 96, height: 96)
                    .overlay {
                        if loadingPhoto {
                            ProgressView().accessibilityLabel(String(localized: "android.vehicle_photo_label"))
                        } else if let photo = displayedPhoto {
                            VehiclePhotoPreview(data: photo, fills: true)
                        } else {
                            AbIcon("directions_car").foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                    }
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                VStack(alignment: .leading, spacing: 8) {
                    let choice = displayedPhoto == nil ? String(localized: "android.vehicle_add_photo") : String(localized: "android.vehicle_change_photo")
                    PhotosPicker(selection: $pickerItem, matching: .images, preferredItemEncoding: .automatic) {
                        Text(choice)
                    }
                    .buttonStyle(.abastevoOutlined)
                    if displayedPhoto != nil {
                        Button(String(localized: "android.vehicle_remove_photo")) {
                            pickerItem = nil
                            photoChoice = .remove
                        }
                        .buttonStyle(.abastevoText)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private var displayedPhoto: Data? {
        switch photoChoice {
        case .keep: return savedPhoto
        case .remove: return nil
        case .replace(let photo): return photo.jpeg
        }
    }

    private func load() {
        guard !loaded else { return }
        let current = viewModel.vehicleEditorContext
        do {
            let details = try existing.map { try viewModel.vehicleDetails.load(id: $0.id, scope: current.scope) }
            var next = VehicleEditorDraft(existing: existing, preference: details?.preference, locale: locale)
            let separator = locale.decimalSeparator == "." ? "." : ","
            next.tankLiters = next.tankLiters.replacingOccurrences(of: ",", with: separator)
            next.batteryKwh = next.batteryKwh.replacingOccurrences(of: ",", with: separator)
            draft = next
            savedPhoto = details?.jpeg
            context = current
            issue = nil
            loaded = true
        } catch {
            issue = VehicleEditorError.storageUnavailable.message
        }
    }

    /// An alert that is on looks active, although the phone refuses its notices.
    private func hintDeniedNotices() async {
        guard loaded, draft.priceDropAlertEnabled else { return }
        let denied = await viewModel.anpSurvey.priceDropNoticesAreDenied()
        if denied, draft.priceDropAlertEnabled, context == viewModel.vehicleEditorContext { showPermissionsHint = true }
    }

    private func preparePhoto(_ choice: PhotosPickerItem?) async {
        guard let choice else {
            loadingPhoto = false
            processedItem = nil
            return
        }
        loadingPhoto = true
        defer {
            if pickerItem == choice {
                loadingPhoto = false
                processedItem = choice
            }
        }
        do {
            guard let bytes = try await choice.loadTransferable(type: Data.self) else {
                throw VehicleEditorError.photoInvalid
            }
            let photo = try await Task.detached(priority: .userInitiated) {
                try VehicleLocalPhoto(sanitizing: bytes)
            }.value
            guard !Task.isCancelled, pickerItem == choice, context == viewModel.vehicleEditorContext else { return }
            photoChoice = .replace(photo)
            issue = nil
        } catch {
            guard !Task.isCancelled, pickerItem == choice else { return }
            issue = VehicleEditorError.photoInvalid.message
        }
    }

    private func save() {
        guard let context, !saving, !loadingPhoto, pickerItem == processedItem else { return }
        do {
            _ = try draft.build(existing: existing)
        } catch {
            refused = error as? VehicleEditorError
            IosHaptics.warning()
            return
        }
        guard existing == nil, !viewModel.snapshot.vehicles.isEmpty else {
            commit(context)
            return
        }
        saving = true
        saveTask = Task {
            defer { saving = false }
            await viewModel.ledger.refreshPremiumProof()
            guard !Task.isCancelled, context == viewModel.vehicleEditorContext else { return }
            guard !needsPremium else {
                teaser = await PlanPreview.teaser(viewModel)
                asksPremium = !Task.isCancelled && context == viewModel.vehicleEditorContext
                return
            }
            commit(context)
        }
    }

    /// The slot can be lost while the form is open. The offer then covers the form, and what was typed stays.
    private var needsPremium: Bool {
        switch viewModel.ledger.admissionForNewVehicle() {
        case .premiumRequired, .hostedAuthorityRequired: return true
        case .accept, .capacityExceeded: return false
        }
    }

    private func returnedFromPremium() {
        if signsIn {
            signsIn = false
            viewModel.activeSheet = .auth
        } else {
            Task { await viewModel.ledger.refreshPremiumProof() }
        }
    }

    private func commit(_ context: VehicleEditorContext) {
        switch viewModel.saveVehicle(draft, editing: existing?.id, photo: photoChoice, context: context) {
        case .success:
            dismiss()
        case .failure(let error):
            issue = error.localizedDescription
        }
    }
}

/// One station and its price; the chosen one has a thicker, dark border.
private struct VehicleStationRow: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let selected: Bool
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        Button(action: action) {
            Text(title)
                .font(.bodyMedium)
                .multilineTextAlignment(.leading)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .background(AbastevoTheme.cardBackground(scheme), in: shape)
                .overlay {
                    shape.strokeBorder(selected ? AbastevoTheme.primary(scheme) : AbastevoTheme.divider(scheme), lineWidth: selected ? 2 : 1)
                }
                .contentShape(shape)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// The vehicle's photo, or a car on the neutral tile.
struct VehicleThumbnail: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let vehicleId: String
    var size: CGFloat = 88
    @State private var photo: Data?

    private struct Request: Equatable {
        let vehicleId: String
        let revision: UUID
    }

    var body: some View {
        RoundedRectangle(cornerRadius: 12, style: .continuous)
            .fill(AbastevoTheme.placeholder(scheme))
            .frame(width: size, height: size)
            .overlay {
                if let photo {
                    VehiclePhotoPreview(data: photo, fills: true)
                } else {
                    AbIcon("directions_car").foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            .task(id: Request(vehicleId: vehicleId, revision: viewModel.vehicleDetailsRevision)) {
                photo = (try? viewModel.vehicleDetails.load(id: vehicleId, scope: viewModel.vehicleEditorContext.scope))?.jpeg
            }
    }
}

struct VehiclePhotoPreview: View {
    let data: Data
    /// The square of a vehicle crops the photo. Other places show it whole.
    var fills = false

    var body: some View {
        #if canImport(UIKit)
        if let image = UIImage(data: data) {
            preview(Image(uiImage: image))
        }
        #elseif canImport(AppKit)
        if let image = NSImage(data: data) {
            preview(Image(nsImage: image))
        }
        #endif
    }

    private func preview(_ image: Image) -> some View {
        image.resizable()
            .aspectRatio(contentMode: fills ? .fill : .fit)
            .frame(maxHeight: fills ? nil : 200)
            .clipShape(.rect(cornerRadius: 10))
            .accessibilityLabel(String(localized: "android.vehicle_photo_content"))
    }
}
