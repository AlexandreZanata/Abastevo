import AnpFuelCore
import Network
import SwiftUI

@MainActor
struct EnterpriseModeNotice: View {
    let mode: EnterpriseDataMode

    var body: some View {
        Label {
            Text(mode == .pilot ? String(localized: "android.enterprise_pilot_notice")
                                : String(localized: "android.enterprise_test_environment"))
                .fixedSize(horizontal: false, vertical: true)
        } icon: {
            Image(systemName: mode == .pilot ? "shield.lefthalf.filled" : "testtube.2")
        }
        .font(.bodySmall)
        .accessibilityIdentifier("company.mode." + mode.rawValue)
    }
}

@MainActor
struct EnterprisePanelCard: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let link: EnterprisePanelLink
    let generation: UUID
    @Binding var code: String
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scene
    @State private var monitor: NWPathMonitor?
    @State private var connected = false
    @State private var unavailable: URL?

    private var detail: String {
        switch link {
        case .application: return String(localized: "android.enterprise_pilot_apply_body")
        case .management(.team): return String(localized: "android.enterprise_panel_team")
        case .management(.fleet): return String(localized: "android.enterprise_panel_fleet")
        case .management(.review): return String(localized: "android.enterprise_panel_review")
        }
    }

    private var isConnected: Bool {
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return true }
        #endif
        return connected && monitor?.currentPath.status == .satisfied
    }

    private var destination: URL? {
        enterprise.panelDestination(link, generation: generation,
                                    online: isConnected && scene == .active,
                                    emptyInput: code.isEmpty)
    }

    var body: some View {
        VStack(spacing: 0) {
            if link == .application || destination != nil {
                FormCard {
                    Text(link == .application ? String(localized: "android.enterprise_pilot_apply_title")
                                              : String(localized: "android.enterprise_panel_title"))
                        .font(.titleMedium).accessibilityAddTraits(.isHeader)
                    Text(detail).font(.bodyMedium)
                    Button(action: visit) {
                        Label(link == .application ? String(localized: "android.enterprise_pilot_apply")
                                                  : String(localized: "android.enterprise_panel_open"),
                              systemImage: "arrow.up.right.square")
                    }
                    .buttonStyle(.abastevoWideOutlined)
                    .disabled(destination == nil)
                    .accessibilityIdentifier(link == .application ? "company.pilot.apply" : "company.panel.open")
                    if let unavailable {
                        Text(String(format: String(localized: "android.enterprise_panel_failed"), unavailable.absoluteString))
                            .font(.bodySmall).textSelection(.enabled)
                    }
                }
            }
        }
        .onAppear { watch() }
        .onDisappear { monitor?.cancel(); monitor = nil; connected = false }
        .onChange(of: generation) { _, _ in unavailable = nil }
    }

    private func watch() {
        monitor?.cancel()
        let path = NWPathMonitor()
        monitor = path
        path.pathUpdateHandler = { [weak path] state in
            let ready = state.status == .satisfied
            Task { @MainActor [weak path] in
                guard let path, path === monitor else { return }
                connected = ready
            }
        }
        path.start(queue: DispatchQueue(label: "com.anpfuel.company-panel"))
    }

    private func visit() {
        guard let url = destination else { return }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { unavailable = url; return }
        #endif
        unavailable = nil
        openURL(url) { opened in
            if !opened && destination == url { unavailable = url }
        }
    }
}
