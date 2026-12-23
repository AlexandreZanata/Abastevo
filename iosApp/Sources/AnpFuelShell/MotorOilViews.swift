import AnpFuelCore
import SwiftUI

/// ANP's motor oil samples next to the oil change plan, as information only (B-BR-ROAD-11).
struct MotorOilCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    @State private var isOpen = false

    var body: some View {
        WorkCard(title: String(localized: "android.motor_oil_title"), description: String(localized: "android.motor_oil_intro")) {
            Button(String(localized: "android.motor_oil_open")) { isOpen = true }
                .buttonStyle(.abastevoWideOutlined)
                .accessibilityIdentifier("motor_oil")
        }
        .sheet(isPresented: $isOpen) {
            MotorOilSheet(client: viewModel.vehicleReferences.motorOils, isOffline: viewModel.isOfflineSimulation)
        }
    }
}

struct MotorOilSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    let client: VehicleReferenceClient<MotorOilReport>
    let isOffline: Bool

    @State private var query = ""
    @State private var report: DatedReference<MotorOilReport>?
    @State private var isLoading = true

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.motor_oil_title"))
                .font(.titleLarge)
                .fontWeight(.bold)
                .accessibilityAddTraits(.isHeader)
            if let report {
                FormField(String(localized: "android.motor_oil_search"), text: $query)
                    .autocorrectionDisabled()
                    .accessibilityIdentifier("motor_oil_search")
                list(report.value)
                if let day = report.checkedAt {
                    let text = day.formatted(date: .numeric, time: .omitted)
                    Text(String(format: String(localized: "android.motor_oil_source"), text))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
            } else if isLoading {
                SkeletonGroup { SkeletonBlock() }
                Spacer(minLength: 0)
            } else {
                Text(String(localized: "android.motor_oil_unavailable")).font(.bodyMedium)
                Button(String(localized: "android.action_retry")) { Task { await load() } }.buttonStyle(.abastevoWideFilled)
                Spacer(minLength: 0)
            }
            Button(String(localized: "android.feed_close")) { dismiss() }.buttonStyle(.abastevoWideOutlined)
        }
        .padding(.horizontal, 20)
        .padding(.top, 24)
        .padding(.bottom, 16)
        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
        .abastevoDefaults()
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
        .task { await load() }
    }

    private func list(_ report: MotorOilReport) -> some View {
        let brands = MotorOilRule.find(report, query: query)
        return ScrollView {
            VStack(alignment: .leading, spacing: 8) {
                MotorOilPeriod(report: report)
                if brands.isEmpty { Text(String(localized: "android.motor_oil_empty")) }
                LongRows(spacing: 8) {
                    ForEach(brands) { brand in
                        MotorOilBrandRow(brand: brand, failures: MotorOilRule.failures(of: brand, in: report))
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollDismissesKeyboard(.interactively)
    }

    /// The copy on the phone shows at once; the server's answer replaces it.
    private func load() async {
        isLoading = report == nil
        let local = await client.local()
        if let local { report = local }
        if !isOffline, let fresh = await client.refresh() { report = fresh }
        isLoading = false
    }
}

private struct MotorOilPeriod: View {
    @Environment(\.colorScheme) private var scheme
    let report: MotorOilReport

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let period = report.period {
                Text(String(
                    format: String(localized: "android.motor_oil_period"), String(period.lowerBound), String(period.upperBound)
                ))
                .font(.titleSmall)
            }
            ForEach(report.years, id: \.year) { year in
                Text(verbatim: "\(year.year): \(MotorOilText.samples(year.samples, nonconforming: year.nonconforming))")
                    .font(.bodyMedium)
            }
            Text(String(localized: "android.motor_oil_note"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }
}

private struct MotorOilBrandRow: View {
    @Environment(\.colorScheme) private var scheme
    let brand: MotorOilBrand
    let failures: [NonconformingOil]

    var body: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 2) {
                Text(brand.brand).font(.titleSmallBold)
                if let holder = brand.holder { muted(holder) }
                Text(MotorOilText.samples(brand.samples, nonconforming: brand.nonconforming)).font(.bodyMedium)
                if let year = brand.lastYear {
                    muted(String(format: String(localized: "android.motor_oil_last_year"), String(year)))
                }
                if !failures.isEmpty {
                    Text(String(localized: "android.motor_oil_failures")).font(.labelLarge).padding(.top, 6)
                    ForEach(Array(failures.enumerated()), id: \.offset) { _, oil in
                        Text(MotorOilText.failure(oil)).font(.bodySmall)
                    }
                }
            }
            .frame(maxWidth: .infinity, minHeight: 20, alignment: .leading)
            .padding(14)
        }
        .accessibilityElement(children: .combine)
    }

    private func muted(_ text: String) -> some View {
        Text(text).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
    }
}

private enum MotorOilText {
    /// Counts always; the rate only from five samples on.
    static func samples(_ samples: Int, nonconforming: Int) -> String {
        let bad = nonconforming.formatted()
        let total = samples.formatted()
        guard let tenths = MotorOilRule.nonconformingTenths(samples: samples, nonconforming: nonconforming) else {
            return String(format: String(localized: "android.motor_oil_counts"), bad, total)
        }
        let percent = (Double(tenths) / 1_000).formatted(.percent.precision(.fractionLength(0...1)))
        return String(format: String(localized: "android.motor_oil_rate"), bad, total, percent)
    }

    /// The bulletin is published as "1º BOLETIM": it already names itself.
    static func failure(_ oil: NonconformingOil) -> String {
        let name = [oil.grade, oil.level].compactMap { $0 }.joined(separator: " ")
        let batch = oil.batch.map { String(format: String(localized: "android.motor_oil_batch"), $0) }
        let parts: [String?] = [oil.year.map { String($0) }, name.isEmpty ? nil : name, batch, oil.bulletin, oil.summary]
        return parts.compactMap { $0 }.joined(separator: " · ")
    }
}
