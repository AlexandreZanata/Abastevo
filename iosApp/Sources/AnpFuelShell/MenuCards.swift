import SwiftUI

// Grouped menus, section titles and the loading, error and waiting looks every page shares with Android.

// MARK: - Grouped menus

/// Bold title over a group of cards or rows.
struct SectionTitle: View {
    @Environment(\.colorScheme) private var scheme
    let text: String

    var body: some View {
        Text(text)
            .font(.titleMediumBold)
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityAddTraits(.isHeader)
    }
}

/// Titled white card for `MenuRow`s, as "Minha atividade" and "Preferências" of the profile.
struct MenuGroup<Content: View>: View {
    var title: String?
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let title { SectionTitle(text: title) }
            MenuCard(content: content)
        }
    }
}

/// White card with the wider corners of the profile; its rows reach the edges.
struct MenuCard<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    @ViewBuilder let content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)
        VStack(spacing: 0, content: content)
            .frame(maxWidth: .infinity)
            .background(AbastevoTheme.cardBackground(scheme))
            .clipShape(shape)
            .overlay { shape.strokeBorder(AbastevoTheme.cardBorder(scheme), lineWidth: 1).allowsHitTesting(false) }
    }
}

/// Icon on a soft square tile.
struct IconTile: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String

    var body: some View {
        AbIcon(icon, size: 20)
            .foregroundStyle(scheme == .dark ? Color(hex: 0xE0E3E1) : Color(hex: 0x1F2120))
            .padding(8)
            .background(
                scheme == .dark ? Color(hex: 0x2B2E30) : Color(hex: 0xF0F0EE),
                in: RoundedRectangle(cornerRadius: 10, style: .continuous)
            )
    }
}

/// Look of one row of a `MenuGroup`; what follows the title is up to the caller.
struct MenuRowLabel<Trailing: View>: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let title: String
    @ViewBuilder let trailing: () -> Trailing

    var body: some View {
        HStack(spacing: 14) {
            IconTile(icon: icon)
            Text(title)
                .font(.bodyLarge)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
            trailing()
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .frame(minHeight: 56)
        .contentShape(Rectangle())
    }
}

/// Row that leads to another page.
struct MenuRow: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let title: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            MenuRowLabel(icon: icon, title: title) {
                AbIcon("chevron_right", size: 20).foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .buttonStyle(.plain)
    }
}

/// Row with the native switch.
struct MenuSwitchRow: View {
    let icon: String
    let title: String
    @Binding var isOn: Bool

    var body: some View {
        Toggle(isOn: $isOn) {
            MenuRowLabel(icon: icon, title: title) { EmptyView() }.padding(.trailing, -14)
        }
        .padding(.trailing, 14)
    }
}

// MARK: - Loading and error

/// Something failed: a red title, what happened and the way to try again.
struct ErrorStateView: View {
    @Environment(\.colorScheme) private var scheme
    let message: String
    var retry: (() -> Void)?

    var body: some View {
        VStack(spacing: 16) {
            Text(String(localized: "android.state_error_title"))
                .font(.titleMedium)
                .foregroundStyle(AbastevoTheme.error(scheme))
                .accessibilityAddTraits(.isHeader)
            Text(message).font(.bodyLarge).foregroundStyle(AbastevoTheme.muted(scheme))
            if let retry {
                Button(String(localized: "android.action_retry"), action: retry).buttonStyle(.abastevoFilled)
            }
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(24)
    }
}

struct LoadingStateView: View {
    @Environment(\.colorScheme) private var scheme
    var message: String?

    var body: some View {
        VStack(spacing: 16) {
            ProgressView().controlSize(.large).tint(AbastevoTheme.primary(scheme))
            Text(message ?? String(localized: "android.state_loading"))
                .font(.bodyLarge)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(24)
        .accessibilityElement(children: .combine)
    }
}

/// Gray shape that stands for content still loading. A light band crosses it unless motion is reduced.
struct SkeletonBlock: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    var width: CGFloat?
    var height: CGFloat = 16
    var radius: CGFloat = 8
    @State private var moved = false

    var body: some View {
        let base = AbastevoTheme.placeholder(scheme)
        RoundedRectangle(cornerRadius: radius, style: .continuous)
            .fill(base.opacity(0.55))
            .overlay {
                GeometryReader { box in
                    LinearGradient(colors: [base.opacity(0), base, base.opacity(0)], startPoint: .leading, endPoint: .trailing)
                        .frame(width: 260)
                        .offset(x: moved ? box.size.width : -260)
                }
            }
            .clipShape(RoundedRectangle(cornerRadius: radius, style: .continuous))
            .frame(width: width, height: height)
            .frame(maxWidth: width == nil ? .infinity : nil, alignment: .leading)
            .onAppear {
                guard !reduceMotion else { return }
                withAnimation(.linear(duration: 1.3).repeatForever(autoreverses: false)) { moved = true }
            }
    }
}

/// Placeholders read as one "loading" element.
struct SkeletonGroup<Content: View>: View {
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 12, content: content)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(String(localized: "android.a11y_loading"))
    }
}

/// Placeholder of a card of the given height.
struct SkeletonCard: View {
    var height: CGFloat = 120
    var body: some View { SkeletonBlock(height: height, radius: 12) }
}
