#if os(iOS)
import SwiftUI
import AnpFuelCore

@MainActor
struct ReminderControls: View {
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var model: PersonalInboxModel
    let input: PersonalInboxModel.Context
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
        Button {
            monthly = model.settings.monthly
            compare = model.settings.mileage != nil
            ethanol = model.settings.mileage?.ethanol ?? ""
            gasoline = model.settings.mileage?.gasoline ?? ""
            failed = false
            editing = true
        } label: {
            Label(String(localized: "android.reminder_title"), systemImage: "bell.badge")
                .frame(maxWidth: .infinity, minHeight: 44)
        }
        .disabled(model.storageError)
        .sheet(isPresented: $editing) {
            NavigationStack {
                Form {
                    Toggle(String(localized: "android.reminder_monthly"), isOn: $monthly)
                        .accessibilityIdentifier("reminders.monthly")
                    Section {
                        Toggle(String(localized: "android.reminder_compare"), isOn: $compare)
                            .accessibilityIdentifier("reminders.compare")
                        if compare {
                            ReminderInput(label: String(localized: "android.reminder_ethanol"), amount: $ethanol)
                            ReminderInput(label: String(localized: "android.reminder_gasoline"), amount: $gasoline)
                        }
                    }
                    if failed {
                        Text(String(localized: "anp.alert.settings_permission")).foregroundStyle(.red)
                        if let url = URL(string: UIApplication.openSettingsURLString) {
                            Link(String(localized: "android.notifications_settings"), destination: url)
                        }
                    }
                    if model.storageError { Text(String(localized: "inbox.storage_error")) }
                    Button(String(localized: "android.reminder_save")) {
                        guard !saving, let choice = selection else { return }
                        saving = true
                        Task {
                            let saved = await model.save(on: host, input: input, monthly: choice.monthly, mileage: choice.mileage)
                            saving = false
                            failed = !saved
                            if saved { editing = false }
                        }
                    }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(selection == nil || saving)
                    if saving { ProgressView() }
                }
                .toggleStyle(.switch)
                .disabled(saving)
                .interactiveDismissDisabled(saving)
                .navigationTitle(String(localized: "android.reminder_title"))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(String(localized: "android.action_cancel")) { editing = false }.disabled(saving)
                    }
                }
            }
        }
    }
}

private struct ReminderInput: View {
    let label: String
    @Binding var amount: String

    var body: some View {
        VStack(alignment: .leading) {
            Text(label).font(.subheadline)
            TextField(label, text: $amount)
                .keyboardType(.decimalPad)
                .textFieldStyle(.roundedBorder)
                .accessibilityLabel(label)
        }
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

    private var active: DriverReminders.Watch? {
        guard model.context == input, let item = model.settings.watches[place.id], item.station == station else { return nil }
        return item
    }

    private var candidate: DriverReminders.Watch? {
        DriverReminders.Watch(station: station, product: product, amount: amount)
    }

    var body: some View {
        Button {
            let selected = host.snapshot.selectedFuel
            product = active?.product ?? (selected.unitWire == "L" ? selected : .gasolineRegular)
            amount = active?.amount ?? ""
            failed = false
            editing = true
        } label: {
            Label(active == nil ? String(localized: "android.watch_title") : String(localized: "android.watch_active"),
                  systemImage: active == nil ? "bell" : "bell.badge.fill")
                .frame(minHeight: 44)
        }
        .buttonStyle(.borderless)
        .accessibilityHint(place.name)
        .disabled(model.context != input)
        .onAppear { model.loadSettings(on: host) }
        .sheet(isPresented: $editing) {
            NavigationStack {
                Form {
                    Section {
                        Picker(String(localized: "android.history_fuel_product_label"), selection: $product) {
                            ForEach(FuelProduct.allCases.filter { $0.unitWire == "L" }) { fuel in
                                Text(fuel.localizedName).tag(fuel)
                            }
                        }
                        ReminderInput(label: String(localized: "android.watch_amount"), amount: $amount)
                    } header: {
                        Text(place.name)
                    } footer: {
                        Text(String(localized: "android.watch_hint"))
                    }
                    if model.storageError { Text(String(localized: "inbox.storage_error")) }
                    if failed { Text(String(localized: "android.watch_failed")).foregroundStyle(.red) }
                    Button(String(localized: "android.watch_enable")) {
                        if let candidate { update(candidate) }
                    }.disabled(candidate == nil)
                    if active != nil {
                        Button(String(localized: "android.watch_disable"), role: .destructive) { update(nil) }
                    }
                    if saving { ProgressView() }
                }
                .disabled(saving)
                .interactiveDismissDisabled(saving)
                .navigationTitle(String(localized: "android.watch_title"))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(String(localized: "android.action_cancel")) { editing = false }.disabled(saving)
                    }
                }
            }
        }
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
