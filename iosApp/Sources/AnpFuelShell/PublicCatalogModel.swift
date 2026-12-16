import AnpFuelCore
import Combine
import Foundation
import SwiftUI

/// Keeps the optional offline directory current while the app is in use.
@MainActor
public final class PublicCatalogModel: ObservableObject {
    @Published private(set) var savedAt: Date?
    @Published private(set) var storedBytes: Int64 = 0
    @Published private(set) var isSyncing = false
    @Published private(set) var wasCleared = false
    private let store: PublicCatalogStore
    private weak var host: AppStateViewModel?
    private var task: Task<Void, Never>?
    private var running: Scope?
    private var lastAttempt: (scope: Scope, uptime: TimeInterval)?

    private struct Scope: Equatable {
        let environment: ApiEnvironment
        let city: Municipality
        let wifiOnly: Bool
    }

    init(store: PublicCatalogStore = PublicCatalogStore()) {
        self.store = store
    }

    func attach(_ host: AppStateViewModel) {
        self.host = host
        reload()
    }

    /// nil while the copy is off, the terms are pending or no city is selected.
    private var scope: Scope? {
        guard let host, host.hasAcceptedTerms, !host.isOfflineSimulation,
              host.snapshot.surveyPreferences.keepsOfflineDirectory, let city = host.selectedMunicipality else { return nil }
        return Scope(environment: host.snapshot.apiEnvironment, city: city, wifiOnly: host.snapshot.surveyPreferences.wifiOnly)
    }

    func directory(origin: String, municipalityCode: String) -> CachedDirectory? {
        store.directory(origin: origin, municipalityCode: municipalityCode)
    }

    func syncIfDue() {
        guard let wanted = scope else {
            stop()
            return
        }
        guard running != wanted else { return }
        stop()
        reload()
        let uptime = ProcessInfo.processInfo.systemUptime
        if let lastAttempt, lastAttempt.scope == wanted, uptime - lastAttempt.uptime < PublicCatalogRule.retrySeconds { return }
        guard PublicCatalogRule.isDue(
            savedAt: savedAt.map { Int64($0.timeIntervalSince1970) }, now: Int64(Date().timeIntervalSince1970)
        ) else { return }
        lastAttempt = (wanted, uptime)
        running = wanted
        isSyncing = true
        let client = AbastevoHttpClient(environment: wanted.environment, wifiOnly: wanted.wifiOnly)
        task = Task { [weak self] in
            let stations = try? await PublicCatalogRule.collect(
                page: { try await client.fetchStations(in: wanted.city, after: $0) },
                current: { self?.scope == wanted }
            )
            guard let self, !Task.isCancelled, self.running == wanted else { return }
            if let stations, self.scope == wanted {
                try? self.store.save(origin: wanted.environment.origin, municipalityCode: wanted.city.ibgeCode, stations: stations)
            }
            self.running = nil
            self.isSyncing = false
            self.reload()
        }
    }

    func choiceChanged() {
        lastAttempt = nil
        wasCleared = false
        syncIfDue()
    }

    func clear() {
        stop()
        store.clear()
        host?.publicReadCache.clearDirectories()
        reload()
        wasCleared = true
    }

    private func stop() {
        task?.cancel()
        task = nil
        running = nil
        isSyncing = false
    }

    private func reload() {
        storedBytes = store.storedBytes()
        guard let host, let city = host.selectedMunicipality else {
            savedAt = nil
            return
        }
        savedAt = store.directory(origin: host.snapshot.apiEnvironment.origin, municipalityCode: city.ibgeCode)
            .map { Date(timeIntervalSince1970: TimeInterval($0.savedAtEpochSeconds)) }
    }
}

struct PublicCatalogSettingsSection: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var catalog: PublicCatalogModel
    @State private var failed = false

    private var enabled: Bool { app.snapshot.surveyPreferences.keepsOfflineDirectory }

    private var status: String {
        guard enabled else { return String(localized: "android.settings_public_catalog_off_note") }
        guard let savedAt = catalog.savedAt else { return String(localized: "android.settings_public_catalog_never_synced") }
        return String(
            format: String(localized: "android.settings_public_catalog_last_sync"),
            savedAt.formatted(date: .abbreviated, time: .shortened)
        )
    }

    var body: some View {
        SettingsGroup(title: String(localized: "android.settings_public_catalog_section")) {
            SettingsSwitchRow(
                icon: "location_city", title: String(localized: "android.settings_public_catalog_toggle"),
                subtitle: String(localized: "android.settings_public_catalog_description"),
                isOn: Binding(
                    get: { enabled },
                    set: { value in
                        var next = app.snapshot
                        var settings = next.surveyPreferences
                        settings.keepsOfflineDirectory = value
                        next.anpPreferences = settings
                        failed = !app.saveSelection(next)
                        catalog.choiceChanged()
                    }
                )
            )
            VStack(alignment: .leading, spacing: 2) {
                if catalog.isSyncing { ProgressView() }
                Text(status)
                Text(String(
                    format: String(localized: "android.settings_public_catalog_size"),
                    catalog.storedBytes.formatted(.byteCount(style: .file))
                ))
                if catalog.wasCleared { Text(String(localized: "android.public_catalog_cleared")).bold() }
                if failed { Text(String(localized: "anp.error.save")) }
            }
            .font(.bodySmall)
            .foregroundStyle(.secondary)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.leading, 54)
            .padding(.trailing, 16)
            .padding(.bottom, 12)
            SettingsDivider()
            SettingsRow(icon: "storage_outlined", title: String(localized: "android.settings_clear_public_catalog")) {
                catalog.clear()
            }
        }
    }
}
