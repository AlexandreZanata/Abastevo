import AnpFuelCore
import SwiftUI

@MainActor
struct VehicleBackupSection: View {
    @ObservedObject var host: AppStateViewModel
    let scope: AccountDataExportScope
    @Environment(\.scenePhase) private var phase
    @State private var choices: [VehicleBackup.Choice] = []
    @State private var withdrawing = false
    @State private var operation: Task<Void, Never>?
    @State private var request = UUID()
    @State private var notice: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if withdrawing || !choices.isEmpty {
                FormCard { decision }
            } else {
                Button(String(localized: "android.carcloud_review")) { run(.preview) }
                Button(String(localized: "android.carcloud_stop")) {
                    notice = nil
                    withdrawing = true
                }
            }
            if operation != nil { DownloadBar(fraction: nil) }
            if let notice { Text(notice).font(.bodyLarge) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .disabled(operation != nil)
        .onChange(of: phase) { _, value in if value != .active { clear() } }
        .onChange(of: host.accountDataExportScope) { _, value in if value != scope { clear() } }
        .onDisappear { clear() }
    }

    /// Which vehicle to copy, or whether to stop. Nothing is sent before one of these buttons.
    @ViewBuilder
    private var decision: some View {
        Text(String(localized: "android.carcloud_title")).font(.titleLarge).accessibilityAddTraits(.isHeader)
        Text(withdrawing ? String(localized: "android.carcloud_keep") : String(localized: "android.carcloud_scope")).font(.bodyMedium)
        if withdrawing {
            Button(String(localized: "android.carcloud_stop")) { run(.withdraw) }.buttonStyle(.abastevoWideFilled)
        } else {
            ForEach(choices) { item in
                let format = item.download ? String(localized: "android.carcloud_restore") : String(localized: "android.carcloud_send")
                Button(String(format: format, item.car.vehicle.name)) { run(.confirm(item)) }.buttonStyle(.abastevoWideFilled)
            }
        }
        Button(String(localized: "android.action_cancel"), role: .cancel) { clear() }
    }

    private func clear() {
        request = UUID()
        operation?.cancel()
        operation = nil
        choices = []
        withdrawing = false
        notice = nil
    }

    private enum Action {
        case preview, withdraw, confirm(VehicleBackup.Choice)
    }

    private func run(_ action: Action) {
        guard operation == nil, host.accountDataExportScope == scope else { return }
        clear()
        let token = request
        operation = Task { @MainActor in
            defer { if token == request { operation = nil } }
            do {
                guard token == request, !Task.isCancelled, host.accountDataExportScope == scope else { return }
                let client = host.communityGateway
                if case .withdraw = action {
                    try await client.withdrawVehicleBackup(scope: scope)
                } else {
                    var required: Set<String> = ["cloud.sync"]
                    if case .confirm(let item) = action {
                        required.insert(item.download ? "cloud.restore" : "cloud.backup")
                    }
                    guard let proof = await host.premiumStore.verifiedAccess(required, for: scope),
                          token == request, host.accountDataExportScope == scope else { throw CommunityWriteError.invalidReceipt }
                    let cars = try host.vehicleBackupInventory()
                    let current: @MainActor @Sendable () -> Bool = { [host, scope, required] in
                        !Task.isCancelled && host.accountDataExportScope == scope &&
                            host.premiumStore.status == proof && proof.permits(required, at: LedgerCoordinator.nowMillis()) &&
                            (try? host.vehicleBackupInventory()) == cars
                    }
                    guard current() else { throw CommunityWriteError.invalidReceipt }
                    if case .confirm(let item) = action {
                        try await client.confirmVehicleBackup(item, local: cars, scope: scope, current: current)
                        guard token == request, current() else { throw CommunityWriteError.invalidReceipt }
                        if item.download { try host.restoreMissingVehicle(item.car, owner: scope, proof: proof) }
                    } else {
                        let items = try await client.vehicleBackupChoices(local: cars, scope: scope)
                        guard token == request, current() else { throw CommunityWriteError.invalidReceipt }
                        choices = items
                        if items.isEmpty { notice = String(localized: "android.carcloud_empty") }
                        return
                    }
                }
                guard token == request, !Task.isCancelled, host.accountDataExportScope == scope else { return }
                notice = String(localized: "android.carcloud_done")
            } catch {
                guard token == request, !Task.isCancelled, host.accountDataExportScope == scope else { return }
                notice = String(localized: "android.carcloud_failed")
            }
        }
    }
}
