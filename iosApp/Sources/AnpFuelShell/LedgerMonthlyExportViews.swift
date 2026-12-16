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

    private var danger: Color { scheme == .dark ? .red : AbastevoTheme.errorRed }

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
            Label(String(localized: "android.monthly_export"), systemImage: "square.and.arrow.up")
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
