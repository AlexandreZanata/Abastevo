#if os(iOS)
import SwiftUI
import AnpFuelCore

@MainActor
struct ReminderControls: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var model: PersonalInboxModel
    let input: PersonalInboxModel.Context
    @Environment(\.openURL) private var openURL
    @State private var editing = false
    @State private var monthly = false
    @State private var compare = false
    @State private var ethanol = ""
    @State private var gasoline = ""
    @State private var failed = false
    @State private var saving = false

    private var selection: DriverReminders.Selection? {
        DriverReminders.Selection(monthly: monthly, compare: compare, ethanol: ethanol, gasoline: gasoline)
    }

    var body: some View {
        Button(String(localized: "android.reminder_title"), action: edit)
            .buttonStyle(.abastevoWideOutlined)
            .disabled(model.storageError)
            .sheet(isPresented: $editing) {
                ReminderSheet(title: String(localized: "android.reminder_title"), isBusy: saving) {
                    fields
                    if failed {
                        ReminderError(text: String(localized: "anp.alert.settings_permission"))
                        Button(String(localized: "android.notifications_settings")) { openURL.notificationSettings() }
                            .buttonStyle(.abastevoWideOutlined)
                    }
                    if model.storageError { ReminderError(text: String(localized: "inbox.storage_error")) }
                    Button(String(localized: "android.reminder_save"), action: save)
                        .buttonStyle(.abastevoWideFilled)
                        .disabled(selection == nil || saving)
                    Button(String(localized: "android.action_cancel")) { editing = false }
                        .buttonStyle(.abastevoWideOutlined)
                }
            }
    }

    private var fields: some View {
        FormCard(spacing: 8) {
            Toggle(String(localized: "android.reminder_monthly"), isOn: $monthly)
                .accessibilityIdentifier("reminders.monthly")
                .frame(minHeight: 48)
            RowDivider()
            Toggle(String(localized: "android.reminder_compare"), isOn: $compare)
                .accessibilityIdentifier("reminders.compare")
                .frame(minHeight: 48)
            if compare {
                FormField(String(localized: "android.reminder_ethanol"), text: $ethanol).keyboardType(.decimalPad)
                FormField(String(localized: "android.reminder_gasoline"), text: $gasoline).keyboardType(.decimalPad)
            }
        }
        .toggleStyle(SwitchToggleStyle(tint: AbastevoTheme.switchTrack(scheme)))
    }

    private func edit() {
        monthly = model.settings.monthly
        compare = model.settings.mileage != nil
        ethanol = model.settings.mileage?.ethanol ?? ""
        gasoline = model.settings.mileage?.gasoline ?? ""
        failed = false
        editing = true
    }

    private func save() {
        guard !saving, let choice = selection else { return }
        saving = true
        Task {
            let saved = await model.save(on: host, input: input, monthly: choice.monthly, mileage: choice.mileage)
            saving = false
            failed = !saved
            if saved { editing = false }
        }
    }
}

/// Android's reminder dialogs as a native sheet: a title, white cards and the two buttons at the end.
private struct ReminderSheet<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let isBusy: Bool
    @ViewBuilder let content: () -> Content

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(title).font(.headlineSmall).accessibilityAddTraits(.isHeader)
                content()
                if isBusy { ProgressView().frame(maxWidth: .infinity) }
            }
            .padding(20)
            .padding(.top, 8)
            .foregroundStyle(AbastevoTheme.primary(scheme), AbastevoTheme.muted(scheme))
            .disabled(isBusy)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .abastevoDefaults()
        .interactiveDismissDisabled(isBusy)
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }
}

private struct ReminderError: View {
    let text: String

    var body: some View {
        Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.errorRed)
    }
}

@MainActor
struct FavoriteAlertButton: View {
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var model: PersonalInboxModel
    let input: PersonalInboxModel.Context
    let place: SavedMapPlace
    let station: String
    @State private var product: FuelProduct = .gasolineRegular
    @State private var amount = ""
    @State private var editing = false
    @State private var failed = false
    @State private var saving = false
    @State private var opensPremium = false

    private var active: DriverReminders.Watch? {
        guard model.context == input, let item = model.settings.watches[place.id], item.station == station else { return nil }
        return item
    }

    private var candidate: DriverReminders.Watch? {
        DriverReminders.Watch(station: station, product: product, amount: amount)
    }

    var body: some View {
        Button(
            active == nil ? String(localized: "android.watch_title") : String(localized: "android.watch_active"), action: edit
        )
        .buttonStyle(.abastevoWideOutlined)
        .accessibilityHint(place.name)
        .disabled(model.context != input)
        .onAppear { model.loadSettings(on: host) }
        .sheet(isPresented: $editing, onDismiss: showPremium) {
            ReminderSheet(title: place.name, isBusy: saving) {
                Text(String(localized: "android.watch_hint")).font(.bodyMedium)
                CardPicker(String(localized: "android.history_fuel_product_label"), selection: $product) {
                    ForEach(FuelProduct.allCases.filter { $0.unitWire == "L" }) { fuel in
                        Text(fuel.localizedName).tag(fuel)
                    }
                }
                FormField(String(localized: "android.watch_amount"), text: $amount).keyboardType(.decimalPad)
                if failed { failure }
                if model.storageError { ReminderError(text: String(localized: "inbox.storage_error")) }
                if active != nil {
                    Button(String(localized: "android.watch_disable")) { update(nil) }.buttonStyle(.abastevoWideOutlined)
                }
                Button(String(localized: "android.watch_enable")) {
                    if let candidate { update(candidate) }
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(candidate == nil || saving)
                Button(String(localized: "android.feed_close")) { editing = false }.buttonStyle(.abastevoWideOutlined)
            }
        }
    }

    /// A refusal is usually a missing Premium, so the way to it is right there.
    @ViewBuilder
    private var failure: some View {
        ReminderError(text: String(localized: "android.watch_failed"))
        Button(String(localized: "android.watch_title")) {
            opensPremium = true
            editing = false
        }
        .buttonStyle(.abastevoWideOutlined)
    }

    private func edit() {
        let selected = host.snapshot.selectedFuel
        product = active?.product ?? (selected.unitWire == "L" ? selected : .gasolineRegular)
        amount = active?.amount ?? ""
        failed = false
        editing = true
    }

    private func showPremium() {
        guard opensPremium else { return }
        opensPremium = false
        host.activeSheet = .premium
    }

    private func update(_ target: DriverReminders.Watch?) {
        saving = true
        Task {
            let saved = await model.setWatch(on: host, input: input, key: place.id, watch: target)
            failed = !saved
            saving = false
            if saved { editing = false }
        }
    }
}
#endif
