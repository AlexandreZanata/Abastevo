import AnpFuelCore
import CoreTransferable
import Foundation
import SwiftUI
import UniformTypeIdentifiers

@MainActor
struct LedgerEstimateEditor: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var ledger: LedgerCoordinator
    let vehicleId: String
    let scope: LedgerEstimateScope

    @State private var input = ""
    @State private var errorText: String?
    @State private var configured: LedgerEstimatedEfficiency?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 12) {
                TonalBadge(icon: "speed")
                VStack(alignment: .leading, spacing: 0) {
                    Text(String(localized: "android.ledger_entry_estimate_label")).font(.titleSmall)
                    if let configured {
                        let value = configured.formatted(locale: .current)
                        Text(String(localized: "android.ledger_entry_estimate_saved", defaultValue: "Using \(value) km/L for estimates"))
                            .font(.bodySmall)
                            .foregroundStyle(.secondary)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if configured != nil {
                    Button(String(localized: "android.ledger_entry_estimate_clear"), action: clear)
                        .buttonStyle(.abastevoText)
                }
            }
            HStack(spacing: 8) {
                TextField(
                    String(localized: "android.ledger_entry_estimate_label"),
                    text: $input,
                    prompt: Text(String(localized: "android.ledger_entry_estimate_hint")).foregroundStyle(AbastevoTheme.muted(scheme))
                )
                .textFieldStyle(.plain)
                #if os(iOS)
                .keyboardType(.decimalPad)
                #endif
                .onChange(of: input) { _, _ in errorText = nil }
                Text(String(localized: "ledger.efficiency_unit"))
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                    .accessibilityHidden(true)
                Button(action: save) { IconBadge(icon: "check", size: 44) }
                    .buttonStyle(.plain)
                    .accessibilityLabel(String(localized: "android.vehicle_save"))
            }
            .font(.bodyLarge)
            .padding(.leading, 16)
            .padding(.trailing, 6)
            .frame(minHeight: 56)
            .overlay {
                RoundedRectangle(cornerRadius: 16, style: .continuous)
                    .strokeBorder(errorText == nil ? AbastevoTheme.outline(scheme) : danger, lineWidth: 1)
                    .allowsHitTesting(false)
            }
            if let errorText {
                Text(errorText).font(.bodySmall).foregroundStyle(danger)
            }
        }
        .onAppear {
            setControls(ledger.estimatedEfficiency(for: vehicleId, in: scope))
        }
    }

    private var danger: Color { AbastevoTheme.error(scheme) }

    private func save() {
        guard let estimate = LedgerEstimatedEfficiency(input) else {
            errorText = String(localized: "android.ledger_entry_estimate_invalid")
            return
        }
        update(estimate)
    }

    private func clear() { update(nil) }

    private func update(_ estimate: LedgerEstimatedEfficiency?) {
        do {
            try ledger.setEstimatedEfficiency(estimate, for: vehicleId, in: scope)
            setControls(estimate)
        } catch {
            errorText = String(localized: "ledger.estimate.unavailable")
        }
    }

    private func setControls(_ estimate: LedgerEstimatedEfficiency?) {
        configured = estimate
        input = estimate.map {
            LedgerUnits.formatScaled($0.hundredths, fractionDigits: 2, separator: Locale.current.decimalSeparator ?? ".")
        } ?? ""
        errorText = nil
    }
}

struct LedgerMonthlyExportLink: View {
    let report: LedgerMonthlyIndicators

    var body: some View {
        let file = LedgerMonthlyCSVFile(
            bytes: Data(LedgerMonthlyCSV.build(report).utf8),
            filename: String(format: "abastevo-monthly-%04d-%02d.csv", report.year, report.month)
        )
        ShareLink(item: file, preview: SharePreview(String(localized: "android.monthly_export_subject"))) {
            Text(String(localized: "android.monthly_export"))
        }
    }
}

private struct LedgerMonthlyCSVFile: Transferable {
    let bytes: Data
    let filename: String

    static var transferRepresentation: some TransferRepresentation {
        DataRepresentation(exportedContentType: .commaSeparatedText) { (file: LedgerMonthlyCSVFile) in
            file.bytes
        }
        .suggestedFileName { $0.filename }
    }
}

/// B-BR-PR26: every vehicle of the month in words, or as a spreadsheet. An explicit request produces
/// a short-lived, in-memory attachment, never an automatic upload.
@MainActor
struct GarageMonthlyExport: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var store: PremiumStoreModel
    let year: Int
    let month: Int
    @Environment(\.scenePhase) private var phase
    @State private var attachment: Attachment?
    @State private var request: Request?
    @State private var unavailable = false

    private struct Request: Equatable {
        enum Form { case words, spreadsheet }

        let id = UUID()
        let form: Form
    }

    private struct Attachment: Identifiable {
        let id = UUID()
        let owner: AccountDataExportScope
        let status: PremiumStatusWire
        let generated: Date
        let zone: String
        let content: GarageShareSheet.Content
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(String(localized: "android.garage_hint")).font(.bodySmall)
            Button(String(localized: "android.garage_action")) { start(.words) }
                .buttonStyle(.abastevoWideText)
                .disabled(request != nil)
            Button(String(localized: "android.garage_sheet")) { start(.spreadsheet) }
                .buttonStyle(.abastevoWideText)
                .disabled(request != nil)
            if request != nil { ProgressView() }
            if unavailable { Text(String(localized: "android.garage_unavailable")).font(.bodyLarge) }
        }
        .task(id: request) { if let request { await prepare(request) } }
        #if os(iOS)
        .sheet(item: $attachment) { ready in
            GarageShareSheet(content: ready.content, title: String(localized: "android.garage_name"))
                .presentationDetents([.medium, .large])
        }
        #endif
        .onChange(of: app.accountDataExportScope) { _, _ in clear() }
        .onChange(of: app.snapshot.vehicles) { _, _ in clear() }
        .onChange(of: app.snapshot.ledgerEntries) { _, _ in clear() }
        .onChange(of: phase) { _, next in if next == .background { clear() } }
        .onDisappear { clear() }
    }

    private func start(_ form: Request.Form) {
        unavailable = false
        attachment = nil
        request = Request(form: form)
    }

    private func clear() {
        request = nil
        unavailable = false
        attachment = nil
    }

    private func valid(_ value: Attachment, at now: Date) -> Bool {
        let age = now.timeIntervalSince(value.generated)
        return app.accountDataExportScope == value.owner && store.status == value.status
            && TimeZone.current.identifier == value.zone && age >= 0 && age <= 60
            && value.status.permits(["professional.report"], at: Int64(now.timeIntervalSince1970 * 1_000))
    }

    private func prepare(_ token: Request) async {
        defer {
            if token == request {
                request = nil
                unavailable = attachment == nil
            }
        }
        guard let scope = app.accountDataExportScope,
              let status = await store.verifiedAccess(["professional.report"], for: scope),
              token == request, !Task.isCancelled, app.accountDataExportScope == scope else { return }
        let zone = TimeZone.current.identifier
        let records = app.snapshot.ledgerEntries
        guard let rows = try? app.snapshot.vehicles.map({ vehicle in
            try LedgerIndicators.monthly(vehicle: vehicle, records: records, year: year, month: month, timezone: zone)
        }), let csv = LedgerMonthlyCSV.garage(rows, year: year, month: month, timezone: zone) else { return }
        let content: GarageShareSheet.Content
        switch token.form {
        case .words:
            content = .words(MonthlySentences.report(year: year, month: month, vehicles: rows.map(sentences)))
        case .spreadsheet:
            content = .file(LedgerMonthlyCSVFile(
                bytes: Data(csv.utf8), filename: String(format: "abastevo-%04d-%02d.csv", year, month)
            ))
        }
        let result = Attachment(owner: scope, status: status, generated: Date(), zone: zone, content: content)
        // The share sheet opens at once, so this is the last look at the access before the file is offered.
        guard valid(result, at: Date()) else { return }
        attachment = result
    }

    private func sentences(_ row: LedgerMonthlyIndicators) -> MonthlySentences {
        let ledger = app.ledger
        let saved = ledger.estimateScope.flatMap { ledger.estimatedEfficiency(for: row.vehicleId, in: $0) }
        return MonthlySentences(result: row, estimate: saved?.fallback(for: row))
    }
}

/// Offers the report from memory: text for a message, or a file under its own name. Nothing is written to the device.
private struct GarageShareSheet {
    enum Content {
        case words(String)
        case file(LedgerMonthlyCSVFile)
    }

    let content: Content
    let title: String
}

#if os(iOS)
extension GarageShareSheet: UIViewControllerRepresentable {
    func makeUIViewController(context: Context) -> UIActivityViewController {
        switch content {
        case .words(let text):
            return UIActivityViewController(activityItems: [text], applicationActivities: nil)
        case .file(let file):
            let bytes = file.bytes
            let provider = NSItemProvider()
            provider.suggestedName = file.filename
            provider.registerDataRepresentation(
                forTypeIdentifier: UTType.commaSeparatedText.identifier, visibility: .all
            ) { completion in
                completion(bytes, nil)
                return nil
            }
            let title = self.title
            let items = UIActivityItemsConfiguration(itemProviders: [provider])
            items.metadataProvider = { key in key == .title ? title : nil }
            return UIActivityViewController(activityItemsConfiguration: items)
        }
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}
#endif
