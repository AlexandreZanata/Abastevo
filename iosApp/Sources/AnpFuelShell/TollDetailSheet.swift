import AnpFuelCore
import SwiftUI

/// Android's toll signs: a barrier for a plaza and a gantry for free flow.
struct TollSymbol: View {
    let kind: TollKind
    var isSelected = false
    @ScaledMetric private var side: CGFloat

    init(kind: TollKind, isSelected: Bool = false, side: CGFloat) {
        self.kind = kind
        self.isSelected = isSelected
        _side = ScaledMetric(wrappedValue: side)
    }

    var body: some View {
        Image(decorative: name)
            .resizable()
            .scaledToFit()
            .frame(width: side, height: side)
    }

    private var name: String {
        let base = kind == .freeFlow ? "ic_map_toll_free_flow" : "ic_map_toll_plaza"
        return isSelected ? base + "_selected" : base
    }
}

/// One toll with everything that is published about it, its source and its date (B-BR-MAP-TOLL-01).
struct TollDetailSheet: View {
    @Environment(\.colorScheme) private var scheme
    let selection: MapTollSelection
    let close: () -> Void

    private var toll: Toll { selection.toll }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                header
                place
                TollPriceCard(toll: toll)
                if toll.kind == .freeFlow {
                    FormCard(spacing: 8) {
                        FreeFlowNotice(
                            dueDays: selection.freeFlowDueDays, operators: selection.roadOperator.map { [$0] } ?? []
                        )
                    }
                }
                if let phone = selection.roadOperator?.phone { TollHelpButton(phone: phone) }
                if let attribution = selection.attribution { RoadNote(text: attribution) }
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.horizontal, 16)
            .padding(.top, 24)
            .padding(.bottom, 16)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("toll-detail")
        }
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
    }

    private var header: some View {
        HStack(spacing: 12) {
            TollSymbol(kind: toll.kind, side: 44)
            VStack(alignment: .leading, spacing: 0) {
                Text(RoadCostText.name(toll))
                    .font(.titleLarge)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityAddTraits(.isHeader)
                RoadNote(text: RoadCostText.kind(toll.kind))
            }
            Button(action: close) {
                AbIcon("close").frame(width: 48, height: 48).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(String(localized: "android.action_dismiss"))
            .accessibilityIdentifier("toll-close")
        }
    }

    @ViewBuilder private var place: some View {
        let road = [toll.road, toll.uf].compactMap { $0 }.joined(separator: " · ")
        let company = selection.roadOperator?.name ?? toll.operatorName
        if !road.isEmpty || company != nil {
            FormCard(spacing: 8) {
                if !road.isEmpty { Text(road).font(.titleMedium) }
                if let company {
                    Text(String(format: String(localized: "android.road_operator"), company)).font(.bodyMedium)
                }
            }
        }
    }
}

private struct TollPriceCard: View {
    let toll: Toll

    var body: some View {
        FormCard(spacing: 8) {
            if toll.byDistance {
                Text(String(localized: "android.road_by_distance")).font(.bodyMedium)
            } else {
                row(String(localized: "android.road_price_car"), toll.prices.car, weekend: toll.weekendPrices.car)
                RowDivider()
                row(String(localized: "android.road_price_moto"), toll.prices.moto, weekend: toll.weekendPrices.moto)
                RowDivider()
                row(String(localized: "android.road_price_axle"), toll.prices.axle, weekend: toll.weekendPrices.axle)
            }
            Text(RoadCostText.status(toll.priceStatus))
                .font(.labelLarge)
                .accessibilityIdentifier("toll-status")
            if let source = RoadCostText.source(toll) { RoadNote(text: source) }
        }
    }

    private func row(_ label: String, _ centavos: Int64?, weekend: Int64?) -> some View {
        RoadValueRow(
            label: label, value: price(centavos),
            detail: weekend.map { String(format: String(localized: "android.road_price_weekend"), price($0)) }
        )
    }

    private func price(_ centavos: Int64?) -> String {
        guard toll.priceStatus != .unknown, let centavos else { return String(localized: "android.road_price_missing") }
        return centavos == 0 ? String(localized: "android.road_price_exempt") : RoadCostText.money(centavos)
    }
}

/// Asks the phone to call the operator; the person confirms the call.
private struct TollHelpButton: View {
    @Environment(\.openURL) private var openURL
    let phone: String
    @State private var openFailed = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: call) {
                HStack(spacing: 8) {
                    AbIcon("call", size: 20)
                    // The number stays in one piece when the text wraps.
                    Text(String(
                        format: String(localized: "android.road_help"), phone.replacingOccurrences(of: " ", with: "\u{00A0}")
                    ))
                    .multilineTextAlignment(.center)
                }
            }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("toll-help")
            if openFailed { RoadOpenFailure() }
        }
    }

    private func call() {
        let number = phone.filter { ("0"..."9").contains($0) || $0 == "+" || $0 == "*" }
        guard !number.isEmpty, let url = URL(string: "tel:" + number) else {
            openFailed = true
            return
        }
        openURL(url) { accepted in openFailed = !accepted }
    }
}
