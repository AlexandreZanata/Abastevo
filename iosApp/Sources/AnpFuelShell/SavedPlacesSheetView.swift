import AnpFuelCore
import Foundation
import SwiftUI
import UniformTypeIdentifiers

private struct SavedMapDocument: FileDocument {
    static let gpx = UTType(filenameExtension: "gpx", conformingTo: .xml) ?? .xml
    static let kml = UTType(filenameExtension: "kml", conformingTo: .xml) ?? .xml
    static let kmz = UTType(filenameExtension: "kmz", conformingTo: .data) ?? .data
    static var readableContentTypes: [UTType] { [gpx, kml, kmz, .xml] }

    let bytes: Data

    init(bytes: Data) { self.bytes = bytes }

    init(configuration: ReadConfiguration) throws {
        guard let data = configuration.file.regularFileContents,
              data.count <= SavedMapBounds.fileBytes else { throw SavedMapError.fileTooLarge }
        bytes = data
    }

    func fileWrapper(configuration: WriteConfiguration) throws -> FileWrapper {
        FileWrapper(regularFileWithContents: bytes)
    }
}

@MainActor
public struct SavedPlacesSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel

    @State private var showImporter = false
    @State private var pickerScope: SavedMapScope?
    @State private var showExporter = false
    @State private var confirmRestore = false
    @State private var document: SavedMapDocument?
    @State private var format = SavedMapFile.Format.gpx
    @State private var pendingImport: (scope: SavedMapScope, content: SavedMapFileContent)?
    @State private var operation: Task<Void, Never>?
    @State private var generation = UUID()
    @State private var message: String?
    @State private var route: NavigationDestination?

    public var body: some View {
        let inventory = viewModel.visibleSavedMap
        NavigationStack {
            CardPage {
                Text(String(localized: "android.map25_privacy")).font(.bodySmall)
                if let status = message ?? viewModel.tripRecording.problem?.message ?? viewModel.savedMapMessage {
                    Text(status).accessibilityAddTraits(.updatesFrequently).accessibilityIdentifier("saved.message")
                }
                recording
                files(canExport: inventory.hasExportableRecords)
                places(inventory)
                trips(inventory)
                Button(String(localized: "android.map_downloads_ok")) { dismiss() }
                    .buttonStyle(.abastevoWideFilled)
                    .accessibilityIdentifier("saved.back")
            }
            .rootPageTitle(String(localized: "android.map25_title"))
            .lightsTab(.map)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .fileImporter(isPresented: $showImporter, allowedContentTypes: SavedMapDocument.readableContentTypes) { result in
            let scope = pickerScope
            pickerScope = nil
            guard let scope, viewModel.currentSavedMapScope == scope else { return }
            switch result {
            case .success(let url): readImport(url, scope: scope)
            case .failure(let error): show(error)
            }
        }
        .fileExporter(isPresented: $showExporter, document: document,
                      contentType: format == .gpx ? SavedMapDocument.gpx : SavedMapDocument.kml,
                      defaultFilename: "abastevo-saved." + format.rawValue) { result in
            document = nil
            switch result {
            case .success: message = String(localized: "android.map25_msg_export_done")
            case .failure(let error): show(error)
            }
        }
        .alert(String(localized: "android.map25_reimport_title"), isPresented: $confirmRestore) {
            Button(String(localized: "android.action_cancel"), role: .cancel) { pendingImport = nil }
            Button(String(localized: "android.map25_reimport_confirm")) { restoreImport() }
        } message: {
            Text(String(localized: "android.map25_reimport_body"))
        }
        .fullScreenCover(item: $route) { destination in
            ActiveNavigationSheetView(viewModel: viewModel, destination: destination).abastevoDefaults()
        }
        .onChange(of: viewModel.currentSavedMapScope) { _, _ in clearPending() }
        .onDisappear { clearPending() }
    }

    private func heading(_ text: String) -> some View {
        Text(text).font(.titleMedium).accessibilityAddTraits(.isHeader)
    }

    private var nothingSaved: some View {
        Text(String(localized: "android.map25_empty")).font(.bodySmall)
    }

    @ViewBuilder private var recording: some View {
        heading(String(localized: "android.map25_recording_title"))
        Text(String(localized: "map.recording.notice")).font(.bodySmall)
        if let points = viewModel.tripRecording.keptPoints {
            Text(String(format: String(localized: "android.map25_recording_active"), locale: Locale.current, Int64(points)))
                .monospacedDigit()
            FlowRow(spacing: 8, lineSpacing: 8) {
                Button(String(localized: "android.map25_record_stop_save")) { finishRecording(save: true) }
                    .buttonStyle(.abastevoFilled)
                Button(String(localized: "android.map25_record_discard")) { finishRecording(save: false) }
                    .buttonStyle(.abastevoOutlined)
            }
        } else {
            Button(String(localized: "android.map25_record_start")) {
                message = nil
                viewModel.startTripRecording(name: recordingName())
            }
            .buttonStyle(.abastevoFilled)
            .disabled(viewModel.currentSavedMapScope == nil)
        }
    }

    private func files(canExport: Bool) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            FlowRow(spacing: 8, lineSpacing: 8) {
                Button(String(localized: "android.map25_import")) {
                    pickerScope = viewModel.currentSavedMapScope
                    showImporter = pickerScope != nil
                }
                .buttonStyle(.abastevoFilled)
                .disabled(viewModel.currentSavedMapScope == nil || operation != nil)
                Button(String(localized: "android.map25_export_gpx")) { export(.everything, as: .gpx) }
                    .buttonStyle(.abastevoOutlined)
                    .disabled(!canExport || operation != nil)
                Button(String(localized: "android.map25_export_kml")) { export(.everything, as: .kml) }
                    .buttonStyle(.abastevoOutlined)
                    .disabled(!canExport || operation != nil)
            }
            if operation != nil { ProgressView().progressViewStyle(.linear) }
        }
    }

    @ViewBuilder private func places(_ inventory: SavedMapInventory) -> some View {
        heading(String(localized: "android.map25_places"))
        if inventory.places.isEmpty, inventory.legacyPlaces.isEmpty { nothingSaved }
        ForEach(inventory.places) { place in
            row(title: place.name, detail: place.note, selection: .place(place.id))
            #if os(iOS)
            if let station = place.stationId, CommunityWire.isUuid(station) {
                if let input = PersonalInboxModel.Context(viewModel), input.owner != nil {
                    FavoriteAlertButton(host: viewModel, model: viewModel.personalInbox, input: input, place: place, station: station)
                        .id(input.owner?.sessionFamilyId)
                } else if viewModel.currentAccountIdOrNil == nil {
                    // Without an account nothing can be watched, so the way to Premium is one tap away.
                    Button(String(localized: "android.watch_title")) { viewModel.activeSheet = .premium }
                        .buttonStyle(.abastevoWideOutlined)
                        .accessibilityHint(place.name)
                }
            }
            #endif
        }
        ForEach(inventory.legacyPlaces) { place in
            row(title: place.title, detail: place.subtitle, selection: .legacyPlace(place.id))
        }
    }

    @ViewBuilder private func trips(_ inventory: SavedMapInventory) -> some View {
        heading(String(localized: "android.map25_trips"))
        if inventory.trips.isEmpty, inventory.legacyTrips.isEmpty { nothingSaved }
        ForEach(inventory.trips) { trip in
            row(title: trip.name, detail: summary(trip), selection: .trip(trip.id), plan: NavigationDestination(plan: trip))
        }
        ForEach(inventory.legacyTrips) { trip in
            row(title: trip.title, detail: legacyTripSummary(trip), selection: .legacyTrip(trip.id))
        }
    }

    private func recordingName() -> String {
        String(localized: "android.map25_recording_channel") + " " + Date().formatted(date: .numeric, time: .shortened)
    }

    private func finishRecording(save: Bool) {
        do {
            message = try viewModel.finishTripRecording(save: save)
                ? String(localized: "android.map25_msg_recording_saved") : String(localized: "android.map25_msg_recording_discarded")
        } catch {
            show(error)
        }
    }

    private func row(
        title: String, detail: String?, selection: SavedMapStore.Selection, plan: NavigationDestination? = nil
    ) -> some View {
        SavedRecordRow(
            title: title, detail: detail, isBusy: operation != nil,
            open: plan.map { plan in { route = plan } },
            export: isLegacyTrip(selection) ? nil : { export(selection, as: .gpx) }
        ) {
            do {
                try viewModel.deleteSavedMap(selection)
                message = nil
            } catch {
                show(error)
            }
        }
    }

    /// A trip of the first versions has no points to export.
    private func isLegacyTrip(_ selection: SavedMapStore.Selection) -> Bool {
        if case .legacyTrip = selection { return true }
        return false
    }

    private func summary(_ trip: SavedMapTrip) -> String {
        let kind: String
        switch trip.kind {
        case .routePlan: kind = String(localized: "android.map25_kind_plan")
        case .recordedTrack: kind = String(localized: "android.map25_kind_recorded")
        case .importedTrack: kind = String(localized: "android.map25_kind_imported")
        }
        let points = String(format: String(localized: "android.map25_points"), locale: Locale.current, Int64(trip.points.count))
        return [kind, points, trip.note ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func legacyTripSummary(_ trip: SavedTripRecord) -> String {
        let distance = Measurement(value: trip.distanceKm, unit: UnitLength.kilometers)
            .formatted(.measurement(width: .abbreviated, usage: .asProvided, numberFormatStyle: .number.precision(.fractionLength(0))))
        return String(localized: "map.saved.trip_summary", defaultValue: "\(trip.originLabel) → \(trip.destinationLabel) (\(distance))")
    }

    private func export(_ selection: SavedMapStore.Selection, as format: SavedMapFile.Format) {
        guard operation == nil, let scope = viewModel.currentSavedMapScope else { return }
        self.format = format
        message = nil
        let store = viewModel.savedMapStore
        let unnamedPlace = String(localized: "map.saved.unnamed_place")
        let attempt = generation
        operation = Task {
            defer {
                if generation == attempt { operation = nil }
            }
            do {
                let data = try await Task.detached(priority: .userInitiated) {
                    try store.export(selection, as: format, unnamedPlace: unnamedPlace, in: scope)
                }.value
                guard !Task.isCancelled, generation == attempt, viewModel.currentSavedMapScope == scope else { return }
                document = SavedMapDocument(bytes: data)
                showExporter = true
            } catch {
                guard !Task.isCancelled, generation == attempt, viewModel.currentSavedMapScope == scope else { return }
                show(error)
            }
        }
    }

    private func readImport(_ url: URL, scope: SavedMapScope) {
        guard operation == nil, viewModel.currentSavedMapScope == scope else { return }
        let unnamedPlace = String(localized: "map.saved.unnamed_place")
        let unnamedTrip = String(localized: "map.saved.unnamed_trip")
        let now = Int64(Date().timeIntervalSince1970 * 1_000)
        let attempt = generation
        operation = Task {
            defer {
                if generation == attempt { operation = nil }
            }
            do {
                let content = try await Task.detached(priority: .userInitiated) {
                    let data = try Self.readFile(url)
                    return try SavedMapFile.parse(data, nowMillis: now, unnamedPlace: unnamedPlace, unnamedTrip: unnamedTrip)
                }.value
                guard !Task.isCancelled, generation == attempt, viewModel.currentSavedMapScope == scope else { return }
                applyImport(content, scope: scope, confirmed: false)
            } catch {
                guard !Task.isCancelled, generation == attempt, viewModel.currentSavedMapScope == scope else { return }
                show(error)
            }
        }
    }

    private nonisolated static func readFile(_ url: URL) throws -> Data {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        var data = Data()
        while let chunk = try handle.read(upToCount: min(65_536, SavedMapBounds.fileBytes + 1 - data.count)), !chunk.isEmpty {
            data.append(chunk)
            guard data.count <= SavedMapBounds.fileBytes else { throw SavedMapError.fileTooLarge }
        }
        return data
    }

    private func applyImport(_ content: SavedMapFileContent, scope: SavedMapScope, confirmed: Bool) {
        do {
            let result = try viewModel.importSavedMapFile(content, confirmed: confirmed, scope: scope)
            if result.alreadyImported {
                message = String(localized: "android.map25_msg_import_already")
            } else if result.importedPlaces + result.importedTrips == 0 {
                message = String(localized: "android.map25_msg_import_nothing_new")
            } else if result.skippedUnsupported != 0 || result.truncatedFields != 0 {
                message = String(localized: "map.saved.imported_with_adjustments")
            } else {
                message = String(localized: "android.map25_msg_import_done")
            }
        } catch SavedMapError.restoreConfirmationRequired {
            message = SavedMapError.restoreConfirmationRequired.savedMessage
            pendingImport = (scope, content)
            confirmRestore = true
        } catch {
            show(error)
        }
    }

    private func restoreImport() {
        guard let pendingImport, viewModel.currentSavedMapScope == pendingImport.scope else { return }
        self.pendingImport = nil
        applyImport(pendingImport.content, scope: pendingImport.scope, confirmed: true)
    }

    private func show(_ error: Error) {
        if let cocoa = error as? CocoaError, cocoa.code == .userCancelled { return }
        message = (error as? SavedMapError ?? .localStorage).savedMessage
    }

    private func clearPending() {
        generation = UUID()
        operation?.cancel()
        operation = nil
        showImporter = false
        pickerScope = nil
        showExporter = false
        confirmRestore = false
        pendingImport = nil
        document = nil
        message = nil
    }
}

/// A saved place or trip with Android's text buttons. They go below the name when the text is large.
private struct SavedRecordRow: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    let title: String
    let detail: String?
    let isBusy: Bool
    let open: (() -> Void)?
    let export: (() -> Void)?
    let delete: () -> Void

    private var text: String {
        [title, detail ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    var body: some View {
        let layout = typeSize > .xxLarge
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 0)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 0))
        layout {
            Text(text).font(.bodyLarge).frame(maxWidth: .infinity, alignment: .leading)
            HStack(spacing: 0) {
                if let open { action(String(localized: "android.map25_open"), perform: open) }
                if let export { action(String(localized: "android.map25_export_one"), perform: export).disabled(isBusy) }
                action(String(localized: "android.map25_delete"), perform: delete)
            }
            .fixedSize(horizontal: typeSize <= .xxLarge, vertical: false)
        }
    }

    private func action(_ name: String, perform: @escaping () -> Void) -> some View {
        Button(name, action: perform)
            .buttonStyle(.abastevoText)
            .accessibilityLabel(name + " · " + title)
    }
}

extension SavedMapError {
    var savedMessage: String {
        switch self {
        case .nothingToExport:
            return String(localized: "android.map25_msg_nothing_to_export")
        case .placeQuota, .tripQuota:
            return String(format: String(localized: "android.map25_msg_quota"), locale: Locale.current,
                          Int64(SavedMapBounds.places), Int64(SavedMapBounds.trips))
        case .localStorage:
            return String(localized: "map.saved.storage_failed")
        case .scopeChanged:
            return String(localized: "map.saved.owner_changed")
        case .fileTooLarge, .fileEmpty, .noRecords, .tooManyRecords, .tooManyPoints, .xmlTooDeep, .xmlTooLarge, .archiveRefused,
             .unsupportedFormat, .xmlMalformed, .xmlEncodingUnsupported, .xmlPIRefused, .xmlDoctypeRefused,
             .xmlEntityRefused, .coordinateMalformed, .coordinateOutOfRange, .invalidRecord, .duplicateRecordID:
            return String(localized: "android.map25_msg_file_refused")
        case .restoreConfirmationRequired:
            return String(localized: "android.map25_msg_deleted_present")
        }
    }
}
