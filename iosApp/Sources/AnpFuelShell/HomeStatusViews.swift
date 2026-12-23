import Network
import SwiftUI
import AnpFuelCore

// Messages of the price pages: colored banners, the bar that passes by at the bottom, offers and the download dialog.

/// Full-width message in the color of what it reports.
struct StatusBanner: View {
    enum Tone { case neutral, warning, error }
    @Environment(\.colorScheme) private var scheme
    let text: String
    var tone = Tone.neutral

    private var colors: (fill: Color, text: Color) {
        switch tone {
        case .neutral: return (AbastevoTheme.primaryContainer(scheme), AbastevoTheme.primary(scheme))
        case .warning: return (WarningColors.fill(scheme), WarningColors.text(scheme))
        case .error: return (AbastevoTheme.errorContainer(scheme), AbastevoTheme.onErrorContainer(scheme))
        }
    }

    var body: some View {
        Text(text)
            .font(.bodyMedium)
            .foregroundStyle(colors.text)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .background(colors.fill)
    }
}

extension AbastevoTheme {
    /// Android's quiet highlight: white on the light page, a lighter gray on the dark one.
    static func primaryContainer(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0x2F3033) : paper }
}

enum WarningColors {
    /// Warning text straight on the page.
    static func accent(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0xF5C56B) : Color(hex: 0x7A4B00) }
    static func fill(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0x3D2F0E) : Color(hex: 0xFFF3DC) }
    static func text(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0xFFE2A6) : Color(hex: 0x5C3900) }
}

/// What ANP warned about a week, closed until the person opens it.
struct OperationalNoteBanner: View {
    @Environment(\.colorScheme) private var scheme
    let note: String
    @State private var expanded = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button { withAnimation { expanded.toggle() } } label: {
                HStack {
                    Text(String(localized: "android.week_picker_operational_note_banner"))
                        .font(.titleSmall)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    AbIcon(expanded ? "keyboard_arrow_up" : "keyboard_arrow_down")
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint(expanded ? String(localized: "android.week_picker_operational_note_collapse")
                : String(localized: "android.week_picker_operational_note_expand"))
            if expanded {
                Text(String(localized: "android.week_picker_operational_note", defaultValue: "Note: \(note)")).font(.bodyMedium)
            }
        }
        .foregroundStyle(WarningColors.text(scheme))
        .multilineTextAlignment(.leading)
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(WarningColors.fill(scheme), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
    }
}

// MARK: - Passing message

/// A message that leaves by itself, with at most one action.
struct PassingMessage: Identifiable {
    let id: String
    let text: String
    var actionLabel: String?
    var action: () -> Void = {}
    /// Runs once the message is gone, whether it was used or not.
    let shown: () -> Void
}

extension View {
    /// Android's snackbar over the end of the page.
    func passingMessage(_ message: PassingMessage?) -> some View { modifier(PassingMessageBar(message: message)) }
}

private struct PassingMessageBar: ViewModifier {
    @Environment(\.colorScheme) private var scheme
    let message: PassingMessage?

    func body(content: Content) -> some View {
        content
            .overlay(alignment: .bottom) {
                if let message { bar(message).transition(.move(edge: .bottom).combined(with: .opacity)) }
            }
            .animation(.default, value: message?.id)
            .task(id: message?.id) {
                guard let message else { return }
                UIAccessibility.post(notification: .announcement, argument: message.text)
                try? await Task.sleep(for: .seconds(10))
                guard !Task.isCancelled else { return }
                message.shown()
            }
    }

    private func bar(_ message: PassingMessage) -> some View {
        HStack(spacing: 8) {
            Text(message.text)
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                .frame(maxWidth: .infinity, alignment: .leading)
            if let label = message.actionLabel {
                Button {
                    message.action()
                    message.shown()
                } label: {
                    Text(label)
                        .font(.labelLarge)
                        .foregroundStyle(scheme == .dark ? AbastevoTheme.accentLight : AbastevoTheme.accentDark)
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, message.actionLabel == nil ? 14 : 4)
        .background(AbastevoTheme.primary(scheme), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .shadow(color: .black.opacity(0.25), radius: 6, y: 2)
        .padding(12)
    }
}

// MARK: - Offers

/// White card with one offer: a black round icon, a title, a way to close it and one action.
struct OfferCard: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let title: String
    let text: String
    /// Price of the offer, when it has one.
    var price: String?
    let actionLabel: String
    let closeLabel: String
    let action: () -> Void
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 12) {
                AbIcon(icon)
                    .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                    .padding(8)
                    .background(AbastevoTheme.primary(scheme), in: Circle())
                Text(title)
                    .font(.titleMediumBold)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityAddTraits(.isHeader)
                Button(action: close) {
                    AbIcon("close", size: 20)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        .frame(minWidth: 48, minHeight: 48)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(closeLabel)
            }
            VStack(alignment: .leading, spacing: 12) {
                Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                if let price { Text(price).font(.text(15, bold: true)) }
                Button(action: action) { Text(actionLabel).multilineTextAlignment(.center) }.buttonStyle(.abastevoWideFilled)
            }
            .padding(.trailing, 12)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.leading, 16)
        .padding(.top, 8)
        .padding(.trailing, 4)
        .padding(.bottom, 16)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }
}

// MARK: - Download dialog

/// A week being downloaded, over a dimmed page. Only Cancel leaves it.
private struct WeekDownloadDialog: View {
    @Environment(\.colorScheme) private var scheme
    let week: String
    let progress: AnpDownloadProgress?
    let cancel: () -> Void

    var body: some View {
        VStack(spacing: 16) {
            AbIcon("download", size: 32)
                .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                .padding(16)
                .background(AbastevoTheme.primary(scheme), in: Circle())
            Text(String(localized: "android.week_picker_downloading_title"))
                .font(.titleLarge)
                .accessibilityAddTraits(.isHeader)
            Text(String(format: String(localized: "android.week_picker_downloading_message"), week))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            DownloadBar(fraction: progress?.fraction)
                .accessibilityLabel(String(localized: "android.a11y_loading"))
            Button(String(localized: "android.action_cancel"), action: cancel).buttonStyle(.abastevoText)
        }
        .multilineTextAlignment(.center)
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(24)
        .frame(maxWidth: 480)
        .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 28, style: .continuous))
        .padding(.horizontal, 24)
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.isModal)
    }
}

/// Thin line that fills with the download, or moves along while its size is unknown.
struct DownloadBar: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    let fraction: Double?
    @State private var moved = false

    var body: some View {
        GeometryReader { box in
            ZStack(alignment: .leading) {
                Capsule().fill(AbastevoTheme.placeholder(scheme))
                Capsule()
                    .fill(AbastevoTheme.primary(scheme))
                    .frame(width: box.size.width * CGFloat(min(max(fraction ?? 0.35, 0.02), 1)))
                    .offset(x: fraction == nil && moved ? box.size.width : fraction == nil && !reduceMotion ? -box.size.width * 0.35 : 0)
            }
            .clipShape(Capsule())
        }
        .frame(height: 4)
        .animation(.default, value: fraction)
        .onAppear {
            guard !reduceMotion, fraction == nil else { return }
            withAnimation(.linear(duration: 1.4).repeatForever(autoreverses: false)) { moved = true }
        }
        .accessibilityElement()
        .accessibilityValue(fraction.map { $0.formatted(.percent.precision(.fractionLength(0))) } ?? "")
    }
}

extension View {
    /// Dims the page and shows the download of one week while it runs.
    func weekDownloadDialog(_ anp: AnpSurveyModel) -> some View { modifier(WeekDownloadOverlay(anp: anp)) }
}

private struct WeekDownloadOverlay: ViewModifier {
    @ObservedObject var anp: AnpSurveyModel

    func body(content: Content) -> some View {
        let running = anp.newWeekInTransfer
        content
            .accessibilityHidden(running != nil)
            .overlay {
                if let running {
                    ZStack {
                        Color.black.opacity(0.4).ignoresSafeArea()
                        WeekDownloadDialog(week: AnpWeekText.range(running), progress: anp.progress) { anp.cancelSync() }
                    }
                    .transition(.opacity)
                }
            }
            .animation(.default, value: running != nil)
    }
}

// MARK: - Connection

/// Whether the device has any network path, watched only while a page asks.
@MainActor
final class ConnectionWatch: ObservableObject {
    @Published private(set) var isOnline = true
    private var monitor: NWPathMonitor?

    func start() {
        guard monitor == nil else { return }
        let next = NWPathMonitor()
        monitor = next
        next.pathUpdateHandler = { [weak self] path in
            let online = path.status != .unsatisfied
            Task { @MainActor [weak self] in
                guard let self, self.monitor != nil, self.isOnline != online else { return }
                self.isOnline = online
            }
        }
        next.start(queue: DispatchQueue(label: "com.anpfuel.connection"))
    }

    func stop() {
        monitor?.cancel()
        monitor = nil
    }
}
