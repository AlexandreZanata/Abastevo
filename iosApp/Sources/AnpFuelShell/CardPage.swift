import SwiftUI

// MARK: - Card pages

/// Scrolling inner page with white cards over the neutral background, the shape of Android's inner screens.
/// Loose text and buttons sit directly on the page; `PageSection` groups them in a card.
struct CardPage<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    var spacing: CGFloat = 12
    @ViewBuilder let content: () -> Content

    var body: some View {
        ScrollView {
            // Built at once. A lazy column guesses the height of what is out of sight, and at the end of a short page
            // of unequal blocks it can guess for ever and freeze the app. Long lists use `LongRows` for their rows.
            VStack(alignment: .leading, spacing: spacing, content: content)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
                .buttonStyle(.abastevoWideOutlined)
                .labeledContentStyle(CardLabeledContentStyle())
                // Page text and its `.secondary` level take Android's two text colors.
                .foregroundStyle(AbastevoTheme.primary(scheme), AbastevoTheme.muted(scheme))
        }
        .scrollDismissesKeyboard(.interactively)
    }
}

/// Rows of one kind that are built when they come into sight, for lists without a small limit.
/// Only the rows go in here: what stands above and below them belongs to the page's own column.
struct LongRows<Content: View>: View {
    var spacing: CGFloat = 12
    @ViewBuilder let content: () -> Content

    var body: some View { LazyVStack(alignment: .leading, spacing: spacing, content: content) }
}

/// Optional title above a white card, and an optional note below it.
struct PageSection<Header: View, Content: View, Footer: View>: View {
    @Environment(\.colorScheme) private var scheme
    private let content: () -> Content
    private let header: () -> Header
    private let footer: () -> Footer

    init(
        @ViewBuilder content: @escaping () -> Content, @ViewBuilder header: @escaping () -> Header,
        @ViewBuilder footer: @escaping () -> Footer
    ) {
        self.content = content
        self.header = header
        self.footer = footer
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            header()
                .font(.titleSmall)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(.horizontal, 4)
                .accessibilityAddTraits(.isHeader)
            FormCard(content: content)
            footer()
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .padding(.horizontal, 4)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

extension PageSection where Header == Text, Footer == EmptyView {
    init(_ title: String, @ViewBuilder content: @escaping () -> Content) {
        self.init(content: content, header: { Text(title) }, footer: { EmptyView() })
    }
}

extension PageSection where Header == EmptyView, Footer == EmptyView {
    init(@ViewBuilder content: @escaping () -> Content) {
        self.init(content: content, header: { EmptyView() }, footer: { EmptyView() })
    }
}

extension PageSection where Header == EmptyView {
    init(@ViewBuilder content: @escaping () -> Content, @ViewBuilder footer: @escaping () -> Footer) {
        self.init(content: content, header: { EmptyView() }, footer: footer)
    }
}

extension PageSection where Footer == EmptyView {
    init(@ViewBuilder content: @escaping () -> Content, @ViewBuilder header: @escaping () -> Header) {
        self.init(content: content, header: header, footer: { EmptyView() })
    }
}

/// Label on the left and value on the right, wrapping under large text.
private struct CardLabeledContentStyle: LabeledContentStyle {
    func makeBody(configuration: Configuration) -> some View {
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                configuration.label
                Spacer(minLength: 12)
                configuration.content.font(.labelLarge).multilineTextAlignment(.trailing)
            }
            VStack(alignment: .leading, spacing: 2) {
                configuration.label
                configuration.content.font(.labelLarge)
            }
        }
        .font(.bodyMedium)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

/// One message in its own card. Errors take Android's error container.
struct PageNotice: View {
    @Environment(\.colorScheme) private var scheme
    let text: String
    var isError = false

    var body: some View {
        Text(text)
            .font(.bodyMedium)
            .foregroundStyle(isError ? AbastevoTheme.onErrorContainer(scheme) : AbastevoTheme.primary(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(16)
            .background(isError ? AbastevoTheme.errorContainer(scheme) : AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(isError ? AbastevoTheme.errorContainer(scheme) : AbastevoTheme.cardBorder(scheme))
    }
}

/// A message and its way out on one line, as Android's notice rows.
struct NoticeRow: View {
    let text: String
    let actionLabel: String
    let action: () -> Void

    var body: some View {
        RowsCard {
            HStack(spacing: 12) {
                Text(text).font(.bodyMedium).frame(maxWidth: .infinity, alignment: .leading)
                Button(actionLabel, action: action).buttonStyle(.abastevoText)
            }
            .padding(.leading, 16)
            .padding([.trailing, .vertical], 8)
        }
    }
}

/// Opens another page from a row of a `SettingsGroup` or `RowsCard`.
struct SettingsLink<Destination: View>: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let title: String
    var subtitle: String?
    @ViewBuilder let destination: () -> Destination

    var body: some View {
        NavigationLink(destination: destination) {
            SettingsRowLabel(icon: icon, title: title, subtitle: subtitle) {
                AbIcon("chevron_right").foregroundStyle(AbastevoTheme.primary(scheme))
            }
        }
        .buttonStyle(DisabledAsAndroidStyle())
    }
}

/// Characters used and allowed, at the end of the line below a field.
struct TextCounter: View {
    @Environment(\.colorScheme) private var scheme
    let text: String
    let limit: Int
    /// Topic fields mirror Android's raw UTF-16 count. Other forms keep their trimmed scalar count.
    var topicFormat: String?

    var body: some View {
        let used = topicFormat == nil ? text.trimmingCharacters(in: .whitespacesAndNewlines).unicodeScalars.count : text.utf16.count
        let counter = topicFormat.map { String(format: $0, Int64(used)) } ?? "\(used.formatted())/\(limit.formatted())"
        Text(verbatim: counter)
            .font(.bodySmall)
            .foregroundStyle(used > limit ? AbastevoTheme.errorRed : AbastevoTheme.muted(scheme))
            .frame(maxWidth: .infinity, alignment: .trailing)
            .padding(.horizontal, 16)
    }
}

// MARK: - Controls

/// Labeled outlined field that opens the native menu. Android opens a selection dialog from the same field.
struct CardPicker<Value: Hashable, Options: View>: View {
    @Environment(\.colorScheme) private var scheme
    private let title: String
    @Binding private var selection: Value
    private let options: () -> Options

    init(_ title: String, selection: Binding<Value>, @ViewBuilder options: @escaping () -> Options) {
        self.title = title
        _selection = selection
        self.options = options
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title)
                .font(.labelLarge)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .accessibilityHidden(true)
            HStack(spacing: 0) {
                Picker(title, selection: $selection, content: options)
                    .pickerStyle(.menu)
                    .labelsHidden()
                    .buttonStyle(.borderless)
                    .tint(AbastevoTheme.primary(scheme))
                    .accessibilityLabel(title)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 4)
            .frame(maxWidth: .infinity, minHeight: 52)
            .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .strokeBorder(AbastevoTheme.outline(scheme))
                    .allowsHitTesting(false)
            }
        }
    }
}

/// Titled choice between a few options, shown as Android's chips.
struct ChipPicker<Value: Hashable>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let values: [Value]
    @Binding var selection: Value
    let label: (Value) -> String

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.labelLarge)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            FlowRow {
                ForEach(values, id: \.self) { value in
                    PillButton(title: label(value), selected: value == selection) {
                        IosHaptics.lightTap()
                        selection = value
                    }
                }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(title)
    }
}

/// One option of a single choice, as Android's radio rows.
struct ChoiceRow: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let selected: Bool
    let action: () -> Void

    var body: some View {
        Button {
            IosHaptics.lightTap()
            action()
        } label: {
            HStack(spacing: 12) {
                AbIcon(selected ? "radio_button_checked" : "radio_button_unchecked")
                    .foregroundStyle(selected ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
                Text(title)
                    .font(.bodyLarge)
                    .multilineTextAlignment(.leading)
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// Card that opens another page: its content on the left, Android's chevron on the right.
struct LinkCard<Destination: View, Label: View>: View {
    @Environment(\.colorScheme) private var scheme
    @ViewBuilder let destination: () -> Destination
    @ViewBuilder let label: () -> Label

    var body: some View {
        NavigationLink(destination: destination) {
            RowsCard {
                HStack(spacing: 12) {
                    VStack(alignment: .leading, spacing: 4, content: label)
                        .multilineTextAlignment(.leading)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    AbIcon("chevron_right").foregroundStyle(AbastevoTheme.outline(scheme))
                }
                .padding(16)
                .contentShape(Rectangle())
            }
        }
        .buttonStyle(.plain)
    }
}

/// Android's full-width action card: icon, label and chevron.
struct ActionCardButton: View {
    enum Kind { case primary, outlined, destructive }
    @Environment(\.colorScheme) private var scheme
    let title: String
    let icon: String
    var kind = Kind.outlined
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
        Button(action: action) {
            HStack(spacing: 16) {
                AbIcon(icon)
                Text(title).font(.titleMedium).frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("chevron_right")
            }
            .foregroundStyle(kind == .destructive ? AbastevoTheme.error(scheme) : AbastevoTheme.primary(scheme))
            .padding(.horizontal, 16)
            .padding(.vertical, 14)
            .frame(minHeight: 52)
            .background(kind == .primary ? AbastevoTheme.cardBackground(scheme) : .clear, in: shape)
            .overlay {
                if kind != .primary {
                    shape.strokeBorder(kind == .destructive ? AbastevoTheme.error(scheme) : AbastevoTheme.outline(scheme), lineWidth: 1)
                }
            }
            .contentShape(shape)
        }
        .buttonStyle(DisabledAsAndroidStyle())
    }
}
