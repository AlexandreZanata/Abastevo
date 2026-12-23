import SwiftUI
import AnpFuelCore

/// Private backup of the ledger, in Android's order: what it does, the choices, each kind of record, the conflicts
/// and the restore. What only iOS offers comes after them.
struct LedgerSyncView: View {
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var ledger: LedgerCoordinator

    @State private var confirmEnable = false
    @State private var confirmErase = false

    /// Only the state of the account now signed in.
    private var state: LedgerSyncState? {
        ledger.syncState.flatMap { $0.scope == ledger.currentScope ? $0 : nil }
    }

    var body: some View {
        CardPage {
            Text(String(localized: "android.ledger_sync_explanation")).font(.bodyLarge)
            if ledger.isWorking || ledger.isSyncing || ledger.isPulling { DownloadBar(fraction: nil) }
            if let notice = ledger.notice { Text(notice).font(.bodyLarge).accessibilityAddTraits(.updatesFrequently) }
            account
            switches
            ForEach(LedgerDataset.allCases, id: \.self) { datasetCard($0) }
            conflicts
            restore
            uploads
            refusals
            if state != nil { exitSection }
            Button(String(localized: "android.action_retry")) {
                ledger.dismissNotice()
                ledger.refresh()
            }
            .buttonStyle(.abastevoText)
            .disabled(ledger.isWorking)
        }
        .pageTitle(String(localized: "android.ledger_sync_title"))
        .onAppear { ledger.refresh() }
        .onDisappear { ledger.cancelRestore() }
        .onChange(of: scenePhase) { _, phase in
            if phase == .background { ledger.cancelRestore() }
            if phase == .active { ledger.refresh() }
        }
        .onChange(of: viewModel.accountDataExportScope) { _, _ in
            ledger.cancelRestore()
            ledger.refresh()
        }
        .alert(String(localized: "ledger.sync.enable_prompt"), isPresented: $confirmEnable) {
            Button(String(localized: "android.map_activate")) { ledger.setSyncEnabled(true) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "ledger.sync.enable_explanation", defaultValue: "Entries to upload to this account: \(ledger.uploadCountIfEnabled.formatted()). Photos and location are excluded. Premium (professional.write) is required. Deleting and exporting are still free."))
        }
        .alert(String(localized: "ledger.sync.erase_prompt"), isPresented: $confirmErase) {
            Button(String(localized: "ledger.sync.erase_action"), role: .destructive) { ledger.eraseCloudLedger() }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "ledger.sync.erase_explanation"))
        }
    }

    // MARK: Account and choices

    @ViewBuilder
    private var account: some View {
        if let scope = viewModel.accountDataExportScope {
            VehicleBackupSection(host: viewModel, scope: scope).id(scope.sessionFamilyId)
        }
        if viewModel.currentAccountIdOrNil == nil {
            Text(String(localized: "android.ledger_sync_sign_in")).font(.bodyLarge)
            Button(String(localized: "android.profile_action_sign_in")) { viewModel.activeSheet = .auth }
                .buttonStyle(.abastevoWideFilled)
        }
    }

    @ViewBuilder
    private var switches: some View {
        Toggle(
            String(localized: "android.ledger_sync_master"),
            isOn: Binding(
                get: { state?.enabled == true },
                set: { if $0 { confirmEnable = true } else { ledger.setSyncEnabled(false) } }
            )
        )
        .disabled(ledger.isWorking || state == nil)
        Toggle(
            String(localized: "android.ledger_sync_device"),
            isOn: Binding(get: { ledger.participation.deviceEnabled }, set: { ledger.setDeviceEnabled($0) })
        )
        .disabled(ledger.isWorking)
    }

    private func datasetCard(_ dataset: LedgerDataset) -> some View {
        let pending = state?.commands.filter { $0.dataset == dataset && $0.status == .pending }.count ?? 0
        let conflicts = state?.conflicts.filter { $0.dataset == dataset }.count ?? 0
        return FormCard(spacing: 8) {
            Toggle(
                dataset.localizedLabel,
                isOn: Binding(
                    get: { ledger.participation.datasets.contains(dataset) },
                    set: { ledger.setDatasetEnabled(dataset, enabled: $0) }
                )
            )
            .disabled(ledger.isWorking)
            Text(String(format: String(localized: "android.ledger_sync_counts"), Int64(pending), Int64(conflicts))).privacySensitive()
            if let ack = state?.latestAcknowledgement(for: dataset) {
                Text(String(
                    format: String(localized: "android.ledger_sync_last_ack"),
                    ack.revision, LedgerFormat.dateTime(millis: ack.atMillis, timeZone: .current)
                ))
                .privacySensitive()
            } else {
                Text(String(localized: "android.ledger_sync_no_ack"))
            }
        }
    }

    // MARK: Conflicts

    @ViewBuilder
    private var conflicts: some View {
        let open = state?.conflicts ?? []
        if open.isEmpty { Text(String(localized: "android.ledger_sync_no_conflicts")).font(.bodyLarge) }
        ForEach(open) { conflict in
            FormCard(spacing: 8) {
                Text(conflictTitle(conflict)).privacySensitive()
                Button(String(localized: "android.ledger_sync_keep_mine")) { ledger.resolveConflict(conflict, choice: .keepMine) }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(!ledger.canResolve(conflict.dataset) || conflict.current.state != .present || conflict.current.voided)
                Button(String(localized: "android.ledger_sync_take_server")) { ledger.resolveConflict(conflict, choice: .takeServer) }
                    .disabled(!ledger.canResolve(conflict.dataset) || conflict.current.state == .unknown)
                // Both choices replace a version, so the two can be read before deciding.
                NavigationLink {
                    LedgerConflictView(viewModel: viewModel, ledger: ledger, conflictKey: conflict.key)
                } label: {
                    Text(String(localized: "ledger.conflict.compare")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoText)
            }
            .disabled(ledger.isWorking)
        }
    }

    private func conflictTitle(_ conflict: LedgerConflict) -> String {
        let dataset = conflict.dataset.localizedLabel
        guard let record = LedgerWire.decodePayload(json: conflict.proposedPayloadJson, dataset: conflict.dataset) else { return dataset }
        let zone = TimeZone(identifier: record.timezone) ?? .gmt
        return dataset + " · " + LedgerFormat.dateTime(millis: record.occurredAtMillis, timeZone: zone)
    }

    // MARK: Restore

    @ViewBuilder
    private var restore: some View {
        if let preview = ledger.restorePreview, preview.owner == viewModel.accountDataExportScope {
            FormCard(spacing: 8) { restoreSummary(preview) }
            ForEach(preview.items, id: \.id) { item in
                Text(String(
                    format: String(localized: "android.ledger_sync_pull_item"), item.dataset.localizedLabel, item.id, item.revision
                ))
                .privacySensitive()
            }
            Button(String(localized: "android.ledger_sync_confirm")) { ledger.confirmRestore() }
                .buttonStyle(.abastevoWideFilled)
                .disabled(!preview.canConfirm || ledger.isWorking)
            Button(String(localized: "android.action_cancel"), role: .cancel) { ledger.cancelRestore() }.buttonStyle(.abastevoWideText)
        } else if ledger.isPulling {
            Text(String(localized: "ledger.sync.downloading"))
            Button(String(localized: "android.action_cancel"), role: .cancel) { ledger.cancelRestore() }.buttonStyle(.abastevoWideText)
        } else {
            Button(String(localized: "android.ledger_sync_preview")) { ledger.previewRestore() }
                .disabled(ledger.isWorking || blockedRestore != nil || state == nil)
            if state != nil, let blockedRestore { Text(blockedRestore).font(.bodySmall).foregroundStyle(.secondary) }
        }
    }

    private var blockedRestore: String? {
        guard let state else { return nil }
        if !state.enabled { return String(localized: "ledger.restore.participation") }
        if ledger.participation.activeDatasets(in: state).isEmpty || state.consentRevision == nil {
            return String(localized: "ledger.scope.restore_paused")
        }
        return nil
    }

    @ViewBuilder
    private func restoreSummary(_ preview: LedgerRestorePreview) -> some View {
        Text(String(
            format: String(localized: "android.ledger_sync_diff"),
            Int64(preview.items.count), Int64(preview.localCount), Int64(preview.erased), Int64(preview.voided)
        ))
        .privacySensitive()
        if preview.unreadable > 0 {
            Text(String(format: String(localized: "ledger.restore.unreadable"), Int64(preview.unreadable)))
        }
        if preview.truncated {
            Text(String(localized: "android.ledger_sync_truncated"))
        } else if preview.items.isEmpty {
            Text(String(localized: "android.ledger_sync_empty"))
        }
    }

    // MARK: Uploads, refusals and the owner's data

    @ViewBuilder
    private var uploads: some View {
        if let state {
            PageSection {
                if !state.consentedDatasets.isEmpty, state.enabled {
                    Text(String(localized: "ledger.sync.consented_datasets", defaultValue: "Authorized datasets: \(state.consentedDatasets.map(\.localizedLabel).formatted(.list(type: .and)))"))
                        .font(.bodySmall)
                }
                Text(String(localized: "ledger.sync.counts", defaultValue: "Pending: \(state.pendingCount.formatted()) · Conflicts: \(state.conflicts.count.formatted()) · Refused: \(state.refusedCount.formatted())"))
                    .font(.bodySmall)
                if state.paidUploadsPaused {
                    Text(String(localized: "ledger.sync.paused_explanation")).font(.bodySmall).foregroundStyle(WarningColors.accent(scheme))
                    Button(String(localized: "ledger.explore_premium")) { viewModel.activeSheet = .premium }
                }
                if let last = state.lastSuccessAtMillis {
                    Text(String(localized: "ledger.sync.last_upload", defaultValue: "Last confirmed upload: \(LedgerFormat.dateTime(millis: last, timeZone: .current))"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
                Button(ledger.isSyncing ? String(localized: "ledger.sync.syncing") : String(localized: "android.onboarding_action_sync_now")) { ledger.syncNow() }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(ledger.participation.activeDatasets(in: state).isEmpty || ledger.isSyncing || ledger.isWorking)
                Text(String(localized: "ledger.sync.local_markers")).font(.bodySmall).foregroundStyle(.secondary)
            } footer: {
                Text(String(localized: "ledger.scope.local_choices"))
            }
        }
    }

    @ViewBuilder
    private var refusals: some View {
        let refused = state?.commands.filter { $0.status == .refused } ?? []
        if !refused.isEmpty {
            PageSection(String(localized: "ledger.sync.refused_count", defaultValue: "Refused by server (\(refused.count.formatted()))")) {
                ForEach(refused) { command in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(command.isDelete ? String(localized: "ledger.sync.deletion") : command.dataset.localizedLabel).font(.bodyMedium)
                        Text(LedgerCoordinator.codeLabel(command.lastCode)).font(.bodySmall).foregroundStyle(.secondary)
                    }
                }
                Text(String(localized: "ledger.sync.refused_next_steps")).font(.bodySmall).foregroundStyle(.secondary)
            }
        }
    }

    private var exitSection: some View {
        PageSection(String(localized: "ledger.sync.your_data")) {
            ShareLink(item: ledger.exportCsv()) { Text(String(localized: "android.monthly_export")) }
            Button(String(localized: "ledger.sync.erase_ledger_action"), role: .destructive) { confirmErase = true }
                .disabled(ledger.isWorking)
        }
    }
}
