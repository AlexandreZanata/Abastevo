import AnpFuelCore
import SwiftUI

/// Android's `primaryContainer`: white in light, dark gray in dark. The add button and the quick actions use it.
enum GaragePalette {
    static func container(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(hex: 0x2F3033) : .white
    }
}

/// Photo, name and what the car runs on. Records, charging and removal are icons on the card.
struct VehicleCard: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let vehicle: VehicleRecord
    let edit: () -> Void
    let openRecords: () -> Void
    let openCharging: () -> Void
    let delete: () -> Void
    @State private var usesOneStation = false

    var body: some View {
        HStack(spacing: 12) {
            VehicleThumbnail(viewModel: viewModel, vehicleId: vehicle.id).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                header
                Text(VehicleCapacityText.line(vehicle)).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                Text(source).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .padding(16)
        .frame(minHeight: 112)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .contentShape(Rectangle())
        .onTapGesture(perform: edit)
        .task(id: viewModel.vehicleDetailsRevision) {
            let details = try? viewModel.vehicleDetails.load(id: vehicle.id, scope: viewModel.vehicleEditorContext.scope)
            usesOneStation = details?.preference.stationCNPJ != nil
        }
    }

    private var header: some View {
        HStack(spacing: 0) {
            Text(vehicle.name)
                .font(.titleMedium)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.isButton)
                .accessibilityHint(String(localized: "android.vehicle_edit"))
                .accessibilityAction(.default, edit)
            icon("list", String(localized: "android.ledger_entries_title"), openRecords)
            if vehicle.propulsion.supportsElectric {
                icon("ev_station", String(localized: "android.charging_explore_title"), openCharging)
            }
            icon("delete", String(localized: "android.vehicle_delete"), delete)
        }
        .frame(minHeight: 48)
    }

    private func icon(_ name: String, _ label: String, _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            AbIcon(name).frame(width: 44, height: 44).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    private var source: String {
        if vehicle.propulsion == .electric { return vehicle.propulsion.localizedLabel }
        return usesOneStation
            ? String(localized: "android.vehicle_price_source_specific")
            : String(localized: "android.vehicle_price_source_cheapest")
    }
}

/// "Gasolina (50 L)" or "60 kWh", as every Android vehicle list writes it.
enum VehicleCapacityText {
    static func line(_ vehicle: VehicleRecord) -> String {
        if vehicle.propulsion == .electric {
            let kwh = LedgerUnits.formatScaled(vehicle.batteryCapacityWh, fractionDigits: 3, locale: .current)
            return String(format: String(localized: "android.vehicle_battery_kwh_format"), kwh)
        }
        return String(
            format: String(localized: "android.home_tank_fill_cost_liters_format"),
            vehicle.primaryFuel.localizedName, vehicle.tankCapacityMilliLiters / 1_000
        )
    }
}

/// Round-cornered add button over the list, as Android's floating button.
struct GarageAddButton: View {
    @Environment(\.colorScheme) private var scheme
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            AbIcon("add")
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(16)
                .background(GaragePalette.container(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                .shadow(color: .black.opacity(0.25), radius: 5, y: 3)
        }
        .buttonStyle(.plain)
        .padding(16)
        .accessibilityLabel(String(localized: "android.vehicle_add"))
    }
}

/// Android's "extra vehicles need Premium" dialog and the page behind its button.
struct GaragePremiumOffer: ViewModifier {
    @ObservedObject var viewModel: AppStateViewModel
    @Binding var isAsking: Bool
    @Binding var isOpen: Bool
    @Binding var signsIn: Bool
    let teaser: PlanTeaser?
    let open: () -> Void
    let returned: () -> Void

    func body(content: Content) -> some View {
        content
            .alert(String(localized: "android.vehicle_premium_required_title"), isPresented: $isAsking) {
                Button(actionLabel) {
                    open()
                    isOpen = true
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            } message: {
                Text(message)
            }
            .pageCover(isPresented: $isOpen, onDismiss: returned) {
                if viewModel.currentAccountIdOrNil == nil {
                    PremiumGuestOverview(host: viewModel) {
                        signsIn = true
                        isOpen = false
                    }
                } else {
                    PremiumStoreSheetView(model: viewModel.premiumStore)
                }
            }
    }

    private var actionLabel: String {
        teaser?.freeMonth == true
            ? String(localized: "android.premium_offer_try_free")
            : String(localized: "android.vehicle_view_premium")
    }

    private var message: String {
        let slots = String(localized: "android.vehicle_premium_extra_slots")
        return teaser.map { "\(slots)\n\n\($0.line)" } ?? slots
    }
}

/// The price line of the plan offered first, and whether it starts with a free month.
struct PlanTeaser: Equatable {
    let line: String
    let freeMonth: Bool
}

extension PlanPreview {
    static func teaser(_ host: AppStateViewModel) async -> PlanTeaser? {
        let plan = preferred(await load(host))
        return plan.map { PlanTeaser(line: $0.offer.terms, freeMonth: $0.trial) }
    }
}
