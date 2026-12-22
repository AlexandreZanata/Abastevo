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
                Text(String(localized: "android.map25_privacy")).font(.bodySmall).foregroundStyle(.secondary)
                if let status = message ?? viewModel.tripRecording.problem?.message ?? viewModel.savedMapMessage {
                    PageNotice(text: status)
                }
                recording
                Button(String(localized: "android.map25_import")) {
                    pickerScope = viewModel.currentSavedMapScope
                    showImporter = pickerScope != nil
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(viewModel.currentSavedMapScope == nil || operation != nil)
                Button(String(localized: "android.map25_export_gpx")) { export(.everything, as: .gpx) }
                    .disabled(!inventory.hasExportableRecords || operation != nil)
                Button(String(localized: "android.map25_export_kml")) { export(.everything, as: .kml) }
                    .disabled(!inventory.hasExportableRecords || operation != nil)
                if operation != nil { ProgressView().frame(maxWidth: .infinity) }
                PageSection(String(localized: "android.map25_places")) {
                    if inventory.places.isEmpty, inventory.legacyPlaces.isEmpty { nothingSaved }
                    ForEach(inventory.places) { place in
                        row(title: place.name, subtitle: place.note, selection: .place(place.id))
                        #if os(iOS)
                        if let station = place.stationId, CommunityWire.isUuid(station),
                           let input = PersonalInboxModel.Context(viewModel), input.owner != nil {
                            FavoriteAlertButton(host: viewModel, model: viewModel.personalInbox,
                                                input: input, place: place, station: station)
                                .id(input.owner?.sessionFamilyId)
                        }
                        #endif
                    }
                    ForEach(inventory.legacyPlaces) { place in
                        row(title: place.title, subtitle: place.subtitle, selection: .legacyPlace(place.id))
                    }
                }
                PageSection(String(localized: "android.map25_trips")) {
                    if inventory.trips.isEmpty, inventory.legacyTrips.isEmpty { nothingSaved }
                    ForEach(inventory.trips) { trip in
                        row(title: trip.name, subtitle: summary(trip), selection: .trip(trip.id), plan: NavigationDestination(plan: trip))
                    }
                    ForEach(inventory.legacyTrips) { trip in
                        row(title: trip.title, subtitle: legacyTripSummary(trip), selection: .legacyTrip(trip.id))
                    }
                }
            }
            .rootPageTitle(String(localized: "android.map25_title"))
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

    private var nothingSaved: some View {
        Text(String(localized: "android.map25_empty")).foregroundStyle(.secondary)
    }

    private var recording: some View {
        PageSection(String(localized: "android.map25_recording_title")) {
            Text(String(localized: "map.recording.notice")).font(.bodySmall).foregroundStyle(.secondary)
            if let points = viewModel.tripRecording.keptPoints {
                Text(String(format: String(localized: "android.map25_recording_active"), locale: Locale.current, Int64(points)))
                    .font(.titleMedium.monospacedDigit())
                Button(String(localized: "android.map25_record_stop_save")) { finishRecording(save: true) }
                    .buttonStyle(.abastevoWideFilled)
                Button(String(localized: "android.map25_record_discard")) { finishRecording(save: false) }
            } else {
                Button(String(localized: "android.map25_record_start")) {
                    message = nil
                    viewModel.startTripRecording(name: recordingName())
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(viewModel.currentSavedMapScope == nil)
            }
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
        title: String, subtitle: String?, selection: SavedMapStore.Selection, plan: NavigationDestination? = nil
    ) -> some View {
        HStack(spacing: 4) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.titleMedium)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle).font(.bodySmall).foregroundStyle(.secondary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let plan {
                Button { route = plan } label: {
                    Text(String(localized: "android.map25_open")).font(.labelLarge).frame(minWidth: 44, minHeight: 44)
                }
                .accessibilityLabel(String(localized: "android.map25_open") + " · " + title)
            }
            if case .legacyTrip = selection { } else {
                Button { export(selection, as: .gpx) } label: { AbIcon("share_outlined").frame(width: 44, height: 44) }
                    .disabled(operation != nil)
                    .accessibilityLabel(String(localized: "android.map25_export_one") + " · " + title)
            }
            Button(role: .destructive) {
                do {
                    try viewModel.deleteSavedMap(selection)
                    message = nil
                } catch {
                    show(error)
                }
            } label: {
                AbIcon("delete_outline").frame(width: 44, height: 44)
            }
            .accessibilityLabel(String(localized: "android.map25_delete") + " · " + title)
        }
        .buttonStyle(.plain)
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
             .xmlEntityRefused, .coordinateMalformed, .coordinateOutOfRange, .invalidRecord, .duplicateRecordID,
             .restoreConfirmationRequired:
            return String(localized: "android.map25_msg_file_refused")
        }
    }
}
