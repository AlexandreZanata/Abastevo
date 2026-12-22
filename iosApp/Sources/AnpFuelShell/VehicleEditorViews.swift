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
    @State private var loaded = false
    @State private var loadingPhoto = false
    @State private var showPermissionsHint = false
    @State private var saving = false
    @State private var saveTask: Task<Void, Never>?

    var body: some View {
        CardPage(spacing: 16) {
            if loaded {
                FormField(String(localized: "android.vehicle_name_hint"), text: $draft.name)
                titled(String(localized: "android.vehicle_propulsion_label")) {
                    FlowRow {
                        // A change clears the inputs it cannot use, as Android's editor does.
                        ForEach(Propulsion.allCases) { propulsion in
                            PillButton(title: propulsion.localizedLabel, selected: draft.propulsion == propulsion) {
                                draft.selectPropulsion(propulsion)
                            }
                        }
                    }
                }
                if draft.propulsion.supportsFuel {
                    FormField(String(localized: "android.vehicle_tank_capacity_hint"), text: $draft.tankLiters).decimalKeyboard()
                }
                if draft.propulsion.supportsElectric { batteryFields }
                photoSection
                if draft.propulsion.supportsFuel {
                    titled(String(localized: "android.vehicle_fuel_product_label")) {
                        FuelSelectorMenu(selected: draft.fuel) { draft.fuel = $0 }
                    }
                    alertPreferences
                }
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
        .pageTitle(existing == nil ? String(localized: "android.vehicle_add") : String(localized: "android.vehicle_edit"))
        .task { load() }
        .task(id: pickerItem) { await preparePhoto(pickerItem) }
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

    @ViewBuilder
    private var batteryFields: some View {
        FormField(String(localized: "android.vehicle_battery_capacity_hint"), text: $draft.batteryKwh).decimalKeyboard()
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
        if draft.priceMode == .specific {
            let choices = stationChoices
            CardPicker(String(localized: "android.vehicle_select_station"), selection: $draft.stationCNPJ) {
                Text(String(localized: "android.vehicle_select_station")).tag(nil as String?)
                if let chosen = draft.stationCNPJ, !choices.contains(where: { $0.id == chosen }) {
                    Text(chosen).tag(Optional(chosen))
                }
                ForEach(choices) { station in
                    Text(station.name + " · " + station.id).tag(Optional(station.id))
                }
            }
            if choices.isEmpty && draft.stationCNPJ == nil {
                Text(String(localized: "android.map_no_results")).foregroundStyle(.secondary)
            }
        }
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
                .foregroundStyle(AbastevoTheme.errorRed)
        }
    }

    private struct StationChoice: Identifiable {
        let id: String
        let name: String
    }

    private var stationChoices: [StationChoice] {
        guard let city = viewModel.selectedMunicipality else { return [] }
        var seen = Set<String>()
        var choices: [StationChoice] = []
        for row in anp.displayStations where row.product == draft.fuel && row.matches(city) {
            guard let cnpj = BrazilianCNPJ.normalized(row.cnpj), seen.insert(cnpj).inserted else { continue }
            choices.append(StationChoice(id: cnpj, name: row.displayName))
        }
        for station in viewModel.sortedStations where station.municipalityCode == city.ibgeCode {
            guard let cnpj = BrazilianCNPJ.normalized(station.cnpj), seen.insert(cnpj).inserted else { continue }
            choices.append(StationChoice(id: cnpj, name: station.name))
        }
        return choices.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    private var photoSection: some View {
        titled(String(localized: "android.vehicle_photo_label")) {
            HStack(spacing: 12) {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(AbastevoTheme.cardBackground(scheme))
                    .frame(width: 96, height: 96)
                    .overlay {
                        if loadingPhoto {
                            ProgressView().accessibilityLabel(String(localized: "android.vehicle_photo_label"))
                        } else if let photo = displayedPhoto {
                            VehiclePhotoPreview(data: photo)
                        } else {
                            AbIcon("directions_car", size: 36).foregroundStyle(AbastevoTheme.muted(scheme))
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
                        Button(String(localized: "android.vehicle_remove_photo"), role: .destructive) {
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
            var next = VehicleEditorDraft(existing: existing, preference: details?.preference)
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
        guard existing == nil, !viewModel.snapshot.vehicles.isEmpty else {
            commit(context)
            return
        }
        saving = true
        saveTask = Task {
            defer { saving = false }
            await viewModel.ledger.refreshPremiumProof()
            guard !Task.isCancelled, context == viewModel.vehicleEditorContext else { return }
            commit(context)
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

/// The vehicle's photo, or a car on the neutral tile.
struct VehicleThumbnail: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let vehicleId: String
    @State private var photo: Data?

    var body: some View {
        RoundedRectangle(cornerRadius: 12, style: .continuous)
            .fill(AbastevoTheme.screenBackground(scheme))
            .frame(width: 88, height: 88)
            .overlay {
                if let photo {
                    VehiclePhotoPreview(data: photo)
                } else {
                    AbIcon("directions_car", size: 36).foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            .task(id: vehicleId) {
                photo = (try? viewModel.vehicleDetails.load(id: vehicleId, scope: viewModel.vehicleEditorContext.scope))?.jpeg
            }
    }
}

struct VehiclePhotoPreview: View {
    let data: Data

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
            .scaledToFit()
            .frame(maxHeight: 200)
            .clipShape(.rect(cornerRadius: 10))
            .accessibilityLabel(String(localized: "android.vehicle_photo_content"))
    }
}
