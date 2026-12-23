import SwiftUI
import AnpFuelCore
#if canImport(UIKit)
import UIKit
#endif

// Android's visual language for SwiftUI: the same fonts, sizes and containers with native symbols
// (`docs/android/design-system.md`). Navigation, menus, switches and gestures stay native.

// MARK: - Typography

/// Android's type roles. Manrope carries titles, prices and buttons; Source Sans 3 carries text.
/// Every size follows the reader's text size.
extension Font {
    private static func manrope(_ weight: String, _ size: CGFloat, _ style: TextStyle) -> Font {
        .custom("ManropeExtraLight-" + weight, size: size, relativeTo: style)
    }

    private static func sourceSans(_ size: CGFloat, _ style: TextStyle) -> Font {
        .custom("SourceSans3ExtraLight-Regular", size: size, relativeTo: style)
    }

    enum DisplayWeight: String { case medium = "Medium", semiBold = "SemiBold", bold = "Bold", extraBold = "ExtraBold" }

    /// Title font in a size that is not one of the roles below, as some Android cards ask for.
    static func display(_ size: CGFloat, _ weight: DisplayWeight = .extraBold) -> Font {
        manrope(weight.rawValue, size, size >= 21 ? .title2 : size >= 17 ? .title3 : .subheadline)
    }

    /// Text font in a size that is not one of the roles below.
    static func text(_ size: CGFloat, bold: Bool = false) -> Font {
        .custom("SourceSans3ExtraLight-" + (bold ? "Bold" : "Regular"), size: size, relativeTo: size >= 16 ? .body : .subheadline)
    }

    static let displaySmall = manrope("ExtraBold", 34, .largeTitle)
    static let headlineMedium = manrope("Bold", 26, .title)
    static let headlineSmall = manrope("Bold", 22, .title2)
    static let brandTitle = manrope("ExtraBold", 22, .title2)
    static let titleLarge = manrope("Bold", 20, .title3)
    static let titleMedium = manrope("SemiBold", 16, .headline)
    static let titleMediumBold = manrope("Bold", 16, .headline)
    static let titleSmall = manrope("SemiBold", 14, .subheadline)
    static let titleSmallBold = manrope("Bold", 14, .subheadline)
    static let bodyLarge = sourceSans(17, .body)
    static let bodyMedium = sourceSans(15, .subheadline)
    static let bodySmall = sourceSans(13, .footnote)
    static let labelLarge = manrope("Bold", 15, .callout)
    static let labelMedium = manrope("SemiBold", 12, .caption)
    static let labelMediumBold = manrope("Bold", 12, .caption)
    static let labelSmall = manrope("SemiBold", 11, .caption2)
}

// MARK: - Color roles

extension AbastevoTheme {
    static func primary(_ scheme: ColorScheme) -> Color { scheme == .dark ? mist : ink }
    static func onPrimary(_ scheme: ColorScheme) -> Color { scheme == .dark ? ink : paper }
    static func muted(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.702, green: 0.706, blue: 0.714) : Color(red: 0.361, green: 0.365, blue: 0.353)
    }
    /// Soft green of the cards that ask for a step.
    static func accentContainer(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.071, green: 0.200, blue: 0.122) : Color(red: 0.867, green: 0.961, blue: 0.902)
    }
    static func onAccentContainer(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.733, green: 0.969, blue: 0.816) : Color(red: 0.024, green: 0.271, blue: 0.165)
    }
    static func errorContainer(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.549, green: 0.114, blue: 0.094) : Color(red: 0.976, green: 0.871, blue: 0.863)
    }
    static func onErrorContainer(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.976, green: 0.871, blue: 0.863) : Color(red: 0.255, green: 0.055, blue: 0.043)
    }
    /// Boundary of chips, fields and text actions.
    static func outline(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.545, green: 0.549, blue: 0.561) : Color(red: 0.522, green: 0.522, blue: 0.506)
    }
    static func divider(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.204, green: 0.208, blue: 0.227) : Color(red: 0.871, green: 0.871, blue: 0.847)
    }
    static func error(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0xF2B8B5) : errorRed }
    /// Tracks and placeholders, the only gray fill.
    static func placeholder(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0x2F3033) : Color(hex: 0xEDEDE9) }
    static func hero(_ scheme: ColorScheme) -> Color { scheme == .dark ? darkElevated : ink }
    static func goldAccent(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 1, green: 0.835, blue: 0.31) : Color(red: 0.478, green: 0.353, blue: 0)
    }
    /// The native thumb is always white, so the dark theme needs a colored track.
    static func switchTrack(_ scheme: ColorScheme) -> Color { scheme == .dark ? accentLight : ink }
    static let chromeMuted = Color(red: 0.725, green: 0.729, blue: 0.737)
    static let heroNavy = Color(red: 0.024, green: 0.118, blue: 0.173)
    static let heroMint = Color(red: 0.388, green: 0.906, blue: 0.643)
    static let heroOnMint = Color(red: 0.024, green: 0.231, blue: 0.169)
}

/// UIKit bars and segmented controls take their look once, before the first screen.
enum AbastevoAppearance {
    @MainActor
    static func install() {
        #if os(iOS) && canImport(UIKit)
        let bar = UINavigationBarAppearance()
        bar.configureWithOpaqueBackground()
        bar.backgroundColor = UIColor(AbastevoTheme.ink)
        bar.shadowColor = .clear
        bar.titleTextAttributes = [.foregroundColor: UIColor.white, .font: scaled("Bold", 18, .headline)]
        bar.largeTitleTextAttributes = [.foregroundColor: UIColor.white, .font: scaled("Bold", 26, .title1)]
        let proxy = UINavigationBar.appearance()
        proxy.standardAppearance = bar
        proxy.compactAppearance = bar
        proxy.scrollEdgeAppearance = bar
        proxy.compactScrollEdgeAppearance = bar
        proxy.tintColor = .white

        let ink = UIColor { $0.userInterfaceStyle == .dark ? UIColor(AbastevoTheme.mist) : .black }
        let onInk = UIColor { $0.userInterfaceStyle == .dark ? .black : .white }
        let segmented = UISegmentedControl.appearance()
        segmented.selectedSegmentTintColor = ink
        segmented.setTitleTextAttributes([.foregroundColor: onInk, .font: scaled("Bold", 14, .subheadline)], for: .selected)
        segmented.setTitleTextAttributes([.foregroundColor: ink, .font: scaled("SemiBold", 14, .subheadline)], for: .normal)
        #endif
    }

    #if os(iOS) && canImport(UIKit)
    @MainActor
    private static func scaled(_ weight: String, _ size: CGFloat, _ style: UIFont.TextStyle) -> UIFont {
        guard let font = UIFont(name: "ManropeExtraLight-" + weight, size: size) else {
            return .preferredFont(forTextStyle: style)
        }
        return UIFontMetrics(forTextStyle: style).scaledFont(for: font, maximumPointSize: size * 1.6)
    }
    #endif
}

// MARK: - Pages

extension View {
    /// An inner page: black top bar with a white title over the neutral page color.
    func pageTitle(_ title: String) -> some View { modifier(PageTitle(title: title)) }

    /// The same bar for a page that covers others and brings its own `PageBackButton`.
    func rootPageTitle(_ title: String) -> some View { pageTitle(title).environment(\.isRootPage, true) }

    /// Defaults every window and page shares.
    func abastevoDefaults() -> some View { modifier(AbastevoDefaults()) }
}

private struct RootPageKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    /// The first page of a stack that covers other pages. It leaves by its own button, not by a pushed page's arrow.
    var isRootPage: Bool {
        get { self[RootPageKey.self] }
        set { self[RootPageKey.self] = newValue }
    }
}

private struct PageTitle: ViewModifier {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isRootPage) private var isRootPage
    let title: String

    func body(content: Content) -> some View {
        content
            // Links and plain buttons in the page take the green of Android's text buttons; the bar stays white.
            .tint(AbastevoTheme.accent(scheme))
            .scrollContentBackground(.hidden)
            .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            // The editor role shows the arrow of a pushed page alone, as on Android. A page that covers others would get a
            // second arrow next to its own.
            .toolbarRole(isRootPage ? .automatic : .editor)
            // Without a color of its own SwiftUI draws a translucent bar here, and the page shows through it as gray.
            // With one it keeps the system's chevron on pushed pages, in place of Android's arrow.
            .toolbarBackground(AbastevoTheme.ink, for: .navigationBar)
            .toolbarBackground(.visible, for: .navigationBar)
            .toolbarColorScheme(.dark, for: .navigationBar)
            .toolbar { ToolbarItem(placement: .principal) { PageBarTitle(text: title) } }
    }
}

/// Title right after the arrow, as Android's page bars. The system would center it.
private struct PageBarTitle: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.titleLarge)
            .foregroundStyle(.white)
            .lineLimit(1)
            .minimumScaleFactor(0.75)
            // The bar centers a title of its own width, so this one asks for more than there is.
            .frame(idealWidth: 2_000, maxWidth: .infinity, alignment: .leading)
            // The bar keeps its height, so larger text would be cut.
            .dynamicTypeSize(...DynamicTypeSize.xxLarge)
            .accessibilityAddTraits(.isHeader)
    }
}

/// Android's outlined field. Fields with their own frame, such as the searches, ask for `.plain`.
struct AbastevoFieldStyle: @MainActor TextFieldStyle {
    @MainActor
    func _body(configuration: TextField<Self._Label>) -> some View {
        configuration.modifier(OutlinedField())
    }
}

private struct OutlinedField: ViewModifier {
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        content
            .textFieldStyle(.plain)
            .padding(.horizontal, 16)
            .padding(.vertical, 14)
            .frame(minHeight: 52)
            .overlay {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .strokeBorder(AbastevoTheme.outline(scheme))
                    .allowsHitTesting(false)
            }
            .listRowSeparator(.hidden)
    }
}

/// Android's labeled field: the label fills an empty field and moves onto the border when it is used,
/// so a filled field still says what it holds.
struct FormField: View {
    @Environment(\.colorScheme) private var scheme
    @FocusState private var isFocused: Bool
    @Binding private var text: String
    private let label: String
    private let spokenLabel: String
    private let prompt: String
    private let axis: Axis
    private let isSecure: Bool
    private let prefix: String?
    private let suffix: String?

    /// `prompt` is the example shown while an empty field is being edited. `prefix` and `suffix` are a unit the
    /// label already names, so only the eye needs them. `spokenLabel` tells apart two fields with the same label.
    init(
        _ label: String, text: Binding<String>, prompt: String = "", axis: Axis = .horizontal, isSecure: Bool = false,
        prefix: String? = nil, suffix: String? = nil, spokenLabel: String? = nil
    ) {
        self.label = label
        self.spokenLabel = spokenLabel ?? label
        _text = text
        self.prompt = prompt
        self.axis = axis
        self.isSecure = isSecure
        self.prefix = prefix
        self.suffix = suffix
    }

    var body: some View {
        let floats = isFocused || !text.isEmpty
        let hint: Text = Text(verbatim: floats ? prompt : label).foregroundStyle(AbastevoTheme.muted(scheme))
        Group {
            if isSecure {
                SecureField(text: $text, prompt: hint) { Text(label) }
            } else {
                TextField(text: $text, prompt: hint, axis: axis) { Text(label) }
            }
        }
        .focused($isFocused)
        // The placeholder is empty once the label sits on the border, and VoiceOver would say no name.
        .accessibilityLabel(spokenLabel)
        .textFieldStyle(.plain)
        .modifier(FieldUnits(prefix: floats ? prefix : nil, suffix: floats ? suffix : nil))
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .frame(minHeight: 52)
        .overlay { border(cut: floats) }
        .overlay(alignment: .topLeading) {
            if floats {
                onBorder(caption.foregroundStyle(isFocused ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme)))
            }
        }
        .padding(.top, 6)
    }

    /// The label opens a gap in the line, whatever surface is behind the field.
    private func border(cut: Bool) -> some View {
        RoundedRectangle(cornerRadius: 12, style: .continuous)
            .strokeBorder(isFocused ? AbastevoTheme.primary(scheme) : AbastevoTheme.outline(scheme), lineWidth: isFocused ? 2 : 1)
            .overlay(alignment: .topLeading) {
                if cut { onBorder(caption.hidden().background(Color.black)).blendMode(.destinationOut) }
            }
            .compositingGroup()
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }

    private var caption: some View {
        Text(label)
            .font(.bodySmall)
            .lineLimit(1)
            .padding(.horizontal, 4)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }

    private func onBorder<Caption: View>(_ caption: Caption) -> some View {
        caption
            .padding(.horizontal, 12)
            .alignmentGuide(.top) { $0[VerticalAlignment.center] }
    }
}

private struct FieldUnits: ViewModifier {
    @Environment(\.colorScheme) private var scheme
    let prefix: String?
    let suffix: String?

    func body(content: Content) -> some View {
        HStack(spacing: 4) {
            if let prefix { unit(prefix) }
            content
            if let suffix { unit(suffix) }
        }
    }

    private func unit(_ text: String) -> some View {
        Text(verbatim: text).foregroundStyle(AbastevoTheme.muted(scheme)).accessibilityHidden(true)
    }
}

/// A white group without a line around it, as the cards of Android's records page.
struct PlainCard<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    var padding: CGFloat = 16
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: padding == 0 ? 0 : 12, content: content)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(padding)
            .background(scheme == .dark ? Color(hex: 0x1F2023) : AbastevoTheme.paper, in: shape)
            .clipShape(shape)
    }

    private var shape: RoundedRectangle { RoundedRectangle(cornerRadius: 20, style: .continuous) }
}

/// White card with even spacing, the shape of Android's account and driver forms.
struct FormCard<Content: View>: View {
    var spacing: CGFloat = 12
    var padding: CGFloat = 16
    @ViewBuilder let content: () -> Content

    var body: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: spacing, content: content)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(padding)
        }
    }
}

private struct AbastevoDefaults: ViewModifier {
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        content
            .font(.bodyLarge)
            .environment(\.isRootPage, false)
            .textFieldStyle(AbastevoFieldStyle())
            .toggleStyle(SwitchRowStyle())
    }
}

/// The text on the left and the native switch centered at the right edge, as Android's rows.
private struct SwitchRowStyle: ToggleStyle {
    @Environment(\.colorScheme) private var scheme

    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 12) {
            configuration.label
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityHidden(true)
            Toggle(isOn: configuration.$isOn) { configuration.label }
                .labelsHidden()
                .toggleStyle(SwitchToggleStyle(tint: AbastevoTheme.switchTrack(scheme)))
        }
    }
}

/// Leaves a page, as Android's back arrow does.
struct PageBackButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            AbIcon("arrow_back").frame(minWidth: 32, minHeight: 44).contentShape(Rectangle())
        }
        .tint(.white)
        .accessibilityLabel(String(localized: "android.action_back"))
    }
}

/// How a page leaves for one of the tabs.
struct TabOpener {
    /// Also leaves the pages already open. The tabs themselves have none to leave.
    var closesPages = true
    let open: (AppTab) -> Void
}

private struct TabOpenerKey: EnvironmentKey {
    static let defaultValue: TabOpener? = nil
}

extension EnvironmentValues {
    var tabOpener: TabOpener? {
        get { self[TabOpenerKey.self] }
        set { self[TabOpenerKey.self] = newValue }
    }
}

/// The tab that an inner page belongs to. The bar of the page keeps it lit; most pages belong to none.
@MainActor
final class LitTab: ObservableObject {
    @Published private(set) var tab: AppTab?
    private var pages: [(id: UUID, tab: AppTab)] = []

    /// A page that comes and the one that leaves are both on the screen for a moment. The newest one counts.
    func enter(_ id: UUID, _ tab: AppTab) {
        pages.removeAll { $0.id == id }
        pages.append((id, tab))
        self.tab = tab
    }

    func leave(_ id: UUID) {
        pages.removeAll { $0.id == id }
        tab = pages.last?.tab
    }
}

private struct LitTabKey: EnvironmentKey {
    static let defaultValue: LitTab? = nil
}

extension EnvironmentValues {
    var litTab: LitTab? {
        get { self[LitTabKey.self] }
        set { self[LitTabKey.self] = newValue }
    }
}

extension View {
    /// Keeps a tab lit while this page is on top, as Android's `NavigationTab.fromRoute` does for its routes.
    func lightsTab(_ tab: AppTab?) -> some View { modifier(LightsTab(tab: tab)) }
}

private struct LightsTab: ViewModifier {
    @Environment(\.litTab) private var lit
    @State private var id = UUID()
    let tab: AppTab?

    func body(content: Content) -> some View {
        content
            .onAppear { if let tab { lit?.enter(id, tab) } }
            .onDisappear { lit?.leave(id) }
    }
}

private struct PageTabBar: View {
    @ObservedObject var lit: LitTab
    let onSelectTab: (AppTab) -> Void

    var body: some View { AbastevoBottomTabBar(selectedTab: lit.tab, onSelectTab: onSelectTab) }
}

/// A page whose own fixed button takes the place of the bottom bar, as the price review.
struct HidesTabBar: PreferenceKey {
    static let defaultValue = false
    static func reduce(value: inout Bool, nextValue: () -> Bool) { value = value || nextValue() }
}

/// Android keeps the bottom bar on inner pages. A page covers the shell, so it carries its own.
struct AbastevoPage<Content: View>: View {
    /// Nil on a page that takes the whole screen. Its content stays the same when the bar comes or goes.
    let onSelectTab: ((AppTab) -> Void)?
    var place: PagePlace?
    @ViewBuilder let content: () -> Content
    @State private var hidesTabBar = false
    @State private var lit = LitTab()

    var body: some View {
        VStack(spacing: 0) {
            content()
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .onPreferenceChange(HidesTabBar.self) { [$hidesTabBar] in $hidesTabBar.wrappedValue = $0 }
            if let onSelectTab, !hidesTabBar { PageTabBar(lit: lit, onSelectTab: onSelectTab) }
        }
        .background((onSelectTab == nil ? Color.clear : AbastevoTheme.ink).ignoresSafeArea())
        .holdsPages(at: place)
        .environment(\.tabOpener, onSelectTab.map { TabOpener(open: $0) })
        .environment(\.litTab, lit)
        .abastevoDefaults()
    }
}

/// A cover starts without the styles of the page under it, so it takes them, and the tab bar, again.
struct CoverPage<Content: View>: View {
    @Environment(\.dismiss) private var dismiss
    let opener: TabOpener?
    let place: PagePlace?
    @ViewBuilder let content: () -> Content

    var body: some View {
        AbastevoPage(onSelectTab: selectTab, place: place, content: content)
    }

    private var selectTab: ((AppTab) -> Void)? {
        guard let opener else { return nil }
        return { tab in
            if !opener.closesPages { dismiss() }
            opener.open(tab)
        }
    }
}

private struct FlagPageCover<Page: View>: ViewModifier {
    @Environment(\.tabOpener) private var opener
    @Environment(\.pagePlace) private var place
    @Binding var isPresented: Bool
    let onDismiss: (() -> Void)?
    let page: () -> Page

    func body(content: Content) -> some View {
        content.fullScreenCover(isPresented: $isPresented, onDismiss: {
            place?.pageLeft()
            onDismiss?()
        }) {
            CoverPage(opener: opener, place: place?.above, content: page)
        }
    }
}

private struct ItemPageCover<Item: Identifiable, Page: View>: ViewModifier {
    @Environment(\.tabOpener) private var opener
    @Environment(\.pagePlace) private var place
    @Binding var item: Item?
    let onDismiss: (() -> Void)?
    let page: (Item) -> Page

    func body(content: Content) -> some View {
        content.fullScreenCover(item: $item, onDismiss: {
            place?.pageLeft()
            onDismiss?()
        }) { value in
            CoverPage(opener: opener, place: place?.above) { page(value) }
        }
    }
}

extension View {
    /// Opens a page over another one, with the bottom bar Android keeps there.
    func pageCover<Page: View>(
        isPresented: Binding<Bool>, onDismiss: (() -> Void)? = nil, @ViewBuilder content: @escaping () -> Page
    ) -> some View {
        modifier(FlagPageCover(isPresented: isPresented, onDismiss: onDismiss, page: content))
    }

    func pageCover<Item: Identifiable, Page: View>(
        item: Binding<Item?>, onDismiss: (() -> Void)? = nil, @ViewBuilder content: @escaping (Item) -> Page
    ) -> some View {
        modifier(ItemPageCover(item: item, onDismiss: onDismiss, page: content))
    }
}

extension FuelProduct {
    /// What one community price buys.
    var communityUnitLabel: String {
        switch self {
        case .lpgP13: return String(localized: "android.feed_unit_cylinder")
        case .cng: return String(localized: "android.feed_unit_m3")
        default: return String(localized: "android.feed_unit_litre")
        }
    }
}

// MARK: - Icons

/// Android's icon shape. It grows with Dynamic Type; a name without artwork takes the system symbol.
struct AbIcon: View {
    let name: String
    @ScaledMetric private var side: CGFloat

    init(_ name: String, size: CGFloat = 24) {
        self.name = name
        _side = ScaledMetric(wrappedValue: size)
    }

    var body: some View {
        Group {
            #if canImport(UIKit)
            if UIImage(named: "ic_" + name) == nil, let symbol = NativeSymbol.actions[name] {
                Image(systemName: symbol)
                    .font(.system(size: side * 0.88, weight: .medium))
                    .symbolRenderingMode(.monochrome)
            } else {
                artwork
            }
            #else
            artwork
            #endif
        }
        .frame(width: side, height: side)
        .accessibilityHidden(true)
    }

    private var artwork: some View {
        Image(decorative: "ic_" + name)
            .renderingMode(.template)
            .resizable()
            .scaledToFit()
    }
}

struct FuelIcon: View {
    let product: FuelProduct
    @ScaledMetric private var side: CGFloat

    init(_ product: FuelProduct, size: CGFloat = 24) {
        self.product = product
        _side = ScaledMetric(wrappedValue: size)
    }

    var body: some View {
        Image(decorative: "ic_fuel_" + product.rawValue.lowercased())
            .resizable()
            .scaledToFit()
            .frame(width: side, height: side)
    }
}

/// White icon on a black circle.
struct IconBadge: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    var size: CGFloat = 44

    var body: some View {
        AbIcon(icon, size: size / 2)
            .foregroundStyle(AbastevoTheme.onPrimary(scheme))
            .padding(size / 4)
            .background(AbastevoTheme.primary(scheme), in: Circle())
    }
}

/// Soft green badge of the records and their tools.
struct TonalBadge: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String

    var body: some View {
        AbIcon(icon, size: 22)
            .foregroundStyle(AbastevoTheme.onAccentContainer(scheme))
            .padding(9)
            .background(AbastevoTheme.accentContainer(scheme), in: Circle())
    }
}

// MARK: - Containers and rows

/// One-line selector with the current choice, as Android's filter, sort and fuel fields.
struct SelectorCard<Icon: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    var value: String?
    @ViewBuilder let icon: () -> Icon

    var body: some View {
        HStack(spacing: 14) {
            icon()
            Text(title)
                .font(.bodyLarge)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .frame(maxWidth: .infinity, alignment: .leading)
            if let value {
                Text(value).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            AbIcon("chevron_right").foregroundStyle(AbastevoTheme.outline(scheme))
        }
        .multilineTextAlignment(.leading)
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .frame(minHeight: 48)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .contentShape(Rectangle())
    }
}

/// Fuel choice in a native menu behind Android's selector field.
struct FuelSelectorMenu: View {
    @Environment(\.colorScheme) private var scheme
    let selected: FuelProduct
    let onSelect: (FuelProduct) -> Void

    var body: some View {
        Menu {
            Picker(String(localized: "android.history_fuel_product_label"), selection: Binding(get: { selected }, set: onSelect)) {
                ForEach(FuelProduct.allCases) { Text($0.localizedName).tag($0) }
            }
        } label: {
            SelectorCard(title: selected.localizedName) { FuelIcon(selected) }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(localized: "android.history_fuel_product_label"))
        .accessibilityValue(selected.localizedName)
    }
}

/// A tool or setting: icon, title, one line of help and a chevron.
struct ToolRowLabel: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let title: String
    var subtitle: String?
    var trailing = "chevron_right"
    var isDestructive = false
    /// Gray without one.
    var iconTint: Color?

    var body: some View {
        let danger = AbastevoTheme.error(scheme)
        HStack(spacing: 16) {
            AbIcon(icon).foregroundStyle(isDestructive ? danger : iconTint ?? AbastevoTheme.muted(scheme))
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.bodyLarge).foregroundStyle(isDestructive ? danger : AbastevoTheme.primary(scheme))
                if let subtitle {
                    Text(subtitle).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
            AbIcon(trailing).foregroundStyle(AbastevoTheme.outline(scheme))
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .frame(minHeight: 48)
        .contentShape(Rectangle())
    }
}

struct ToolRow: View {
    let icon: String
    let title: String
    var subtitle: String?
    var locked = false
    var isDestructive = false
    var iconTint: Color?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            ToolRowLabel(
                icon: icon, title: title, subtitle: subtitle, trailing: locked ? "lock" : "chevron_right",
                isDestructive: isDestructive, iconTint: iconTint
            )
        }
        .buttonStyle(DisabledAsAndroidStyle())
        .disabled(locked)
    }
}

/// A plain button with Android's 38 % when it is disabled. `.plain` halves the label by itself, and also on top of
/// an opacity that the label already has.
struct DisabledAsAndroidStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View { Label(configuration: configuration) }

    private struct Label: View {
        @Environment(\.isEnabled) private var isEnabled
        let configuration: Configuration

        var body: some View {
            configuration.label.opacity(!isEnabled ? 0.38 : configuration.isPressed ? 0.7 : 1)
        }
    }
}

// MARK: - Settings groups

/// Titled white card for related settings.
struct SettingsGroup<Content: View>: View {
    var title: String?
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let title { GroupTitle(text: title) }
            RowsCard(content: content)
        }
    }
}

/// Icon, title and an optional second line; anything else goes at the end.
struct SettingsRowLabel<Trailing: View>: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let title: String
    var subtitle: String?
    var destructive = false
    @ViewBuilder let trailing: () -> Trailing

    var body: some View {
        HStack(spacing: 16) {
            AbIcon(icon, size: 22).foregroundStyle(tint)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.bodyLarge).foregroundStyle(tint)
                if let subtitle {
                    Text(subtitle).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                }
            }
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
            trailing()
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .frame(minHeight: 56)
        .contentShape(Rectangle())
    }

    private var tint: Color {
        destructive ? (AbastevoTheme.error(scheme)) : AbastevoTheme.primary(scheme)
    }
}

struct SettingsRow: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let title: String
    var subtitle: String?
    var destructive = false
    let action: () -> Void

    var body: some View {
        Button(role: destructive ? .destructive : nil, action: action) {
            SettingsRowLabel(icon: icon, title: title, subtitle: subtitle, destructive: destructive) {
                AbIcon("chevron_right").foregroundStyle(AbastevoTheme.primary(scheme))
            }
        }
        .buttonStyle(DisabledAsAndroidStyle())
    }
}

struct SettingsSwitchRow: View {
    @Environment(\.isEnabled) private var isEnabled
    let icon: String
    let title: String
    var subtitle: String?
    @Binding var isOn: Bool

    var body: some View {
        Toggle(isOn: $isOn) {
            SettingsRowLabel(icon: icon, title: title, subtitle: subtitle) { EmptyView() }
                .opacity(isEnabled ? 1 : 0.38)
                .padding(.trailing, -16)
        }
        .padding(.trailing, 16)
    }
}

struct SettingsStat: View {
    let icon: String
    let title: String
    let value: String

    var body: some View {
        SettingsRowLabel(icon: icon, title: title) { Text(value).font(.titleMedium) }
            .accessibilityElement(children: .combine)
    }
}

struct SettingsDivider: View {
    var body: some View { RowDivider().padding(.leading, 54) }
}

/// Single choice among few values: a title and pills.
struct SettingsChoice: View {
    let title: String
    let options: [Int]
    let label: (Int) -> String
    @Binding var selection: Int

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.bodyLarge)
            FlowRow {
                ForEach(options, id: \.self) { option in
                    PillButton(title: label(option), selected: option == selection) { selection = option }
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(title)
    }
}

/// Gold entry used by Premium and the project's contributors.
struct GoldEntryCard<Icon: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    var subtitle: String?
    let action: () -> Void
    @ViewBuilder let icon: () -> Icon

    var body: some View {
        Button(action: action) {
            HStack(spacing: 12) {
                icon().foregroundStyle(AbastevoTheme.goldAccent(scheme)).frame(minWidth: 24)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.titleMedium)
                    if let subtitle {
                        Text(subtitle).font(.bodySmall).foregroundStyle(AbastevoTheme.goldAccent(scheme))
                    }
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("chevron_right").foregroundStyle(AbastevoTheme.goldAccent(scheme))
            }
            .foregroundStyle(scheme == .dark ? Color(red: 1, green: 0.902, blue: 0.639) : Color(red: 0.29, green: 0.212, blue: 0))
            .padding(.horizontal, 16)
            .padding(.vertical, 14)
            .frame(minHeight: 48)
            .background(scheme == .dark ? Color(red: 0.227, green: 0.18, blue: 0.039) : Color(red: 1, green: 0.965, blue: 0.839))
            .abastevoCardOutline(scheme == .dark ? Color(red: 0.69, green: 0.541, blue: 0.18) : Color(red: 0.69, green: 0.49, blue: 0))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// White outlined card whose rows reach its edges.
struct RowsCard<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(spacing: 0, content: content)
            .frame(maxWidth: .infinity)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }
}

struct RowDivider: View {
    @Environment(\.colorScheme) private var scheme
    var body: some View { Rectangle().fill(AbastevoTheme.divider(scheme)).frame(height: 1) }
}

struct GroupTitle: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.groupTitleFont) private var font
    let text: String

    var body: some View {
        Text(text)
            .font(font)
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.horizontal, 4)
            .accessibilityAddTraits(.isHeader)
    }
}

private struct GroupTitleFontKey: EnvironmentKey {
    static let defaultValue: Font = .titleSmall
}

extension EnvironmentValues {
    /// Android's driver hub writes its group titles one size larger.
    var groupTitleFont: Font {
        get { self[GroupTitleFontKey.self] }
        set { self[GroupTitleFontKey.self] = newValue }
    }
}

/// Nothing to show: black badge, message, one line of help and the way out.
struct EmptyStateCard: View {
    @Environment(\.colorScheme) private var scheme
    var icon = "inbox_outlined"
    let message: String
    var hint: String?
    var actionLabel: String?
    var action: () -> Void = {}

    var body: some View {
        VStack(spacing: 8) {
            IconBadge(icon: icon, size: 56).padding(.bottom, 8)
            Text(message)
                .font(.titleMediumBold)
                .accessibilityAddTraits(.isHeader)
            if let hint {
                Text(hint).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            if let actionLabel {
                Button(actionLabel, action: action)
                    .buttonStyle(.abastevoOutlined)
                    .padding(.top, 8)
            }
        }
        .multilineTextAlignment(.center)
        .padding(.horizontal, 24)
        .padding(.vertical, 28)
        .frame(maxWidth: .infinity)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }
}

// MARK: - Selection

/// Full-width segmented choice: the selected part is solid with a check.
struct SegmentedChoice<Value: Hashable>: View {
    @Environment(\.colorScheme) private var scheme
    let label: String
    let options: [(value: Value, title: String)]
    @Binding var selection: Value

    var body: some View {
        HStack(spacing: 0) {
            ForEach(options.indices, id: \.self) { index in
                let option = options[index]
                let selected = option.value == selection
                Button {
                    IosHaptics.lightTap()
                    selection = option.value
                } label: {
                    HStack(spacing: 8) {
                        if selected { AbIcon("check", size: 18) }
                        // A single word gets smaller instead of breaking inside itself.
                        Text(option.title).font(.labelLarge).multilineTextAlignment(.center)
                            .lineLimit(option.title.contains(" ") ? nil : 1).minimumScaleFactor(0.6)
                    }
                    .foregroundStyle(selected ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.primary(scheme))
                    .padding(.horizontal, 8)
                    .frame(maxWidth: .infinity, minHeight: 46)
                    .background(selected ? AbastevoTheme.primary(scheme) : .clear)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(selected ? .isSelected : [])
            }
        }
        .background(AbastevoTheme.cardBackground(scheme))
        .clipShape(Capsule())
        .overlay { Capsule().strokeBorder(AbastevoTheme.outline(scheme)).allowsHitTesting(false) }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(label)
    }
}

/// Pill that is either an action or a choice. A chosen one is solid, and one that can still be chosen has a gray label.
struct PillButton: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    var icon: String?
    var fuel: FuelProduct?
    /// Nil on an action.
    var selected: Bool?
    let action: () -> Void

    var body: some View {
        let selected = self.selected == true
        Button(action: action) {
            HStack(spacing: 8) {
                if let icon { AbIcon(icon, size: 18) }
                if let fuel { FuelIcon(fuel, size: 18) }
                Text(title).font(.labelLarge)
            }
            .foregroundStyle(label)
            .padding(.leading, icon == nil && fuel == nil ? 16 : 8)
            .padding(.trailing, 16)
            .frame(minHeight: 32)
            .background(selected ? AbastevoTheme.primary(scheme) : .clear, in: Capsule())
            .overlay { if !selected { Capsule().strokeBorder(AbastevoTheme.outline(scheme)) } }
            .frame(minHeight: 44)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var label: Color {
        switch selected {
        case true?: return AbastevoTheme.onPrimary(scheme)
        case false?: return AbastevoTheme.muted(scheme)
        case nil: return AbastevoTheme.primary(scheme)
        }
    }
}

/// Places pills side by side and starts a new line when one does not fit.
struct FlowRow: Layout {
    var spacing: CGFloat = 8
    var lineSpacing: CGFloat = 0

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        let frames = arrange(subviews, width: width)
        let used = frames.map(\.maxX).max() ?? 0
        return CGSize(width: width.isFinite ? width : used, height: frames.map(\.maxY).max() ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (view, frame) in zip(subviews, arrange(subviews, width: bounds.width)) {
            view.place(at: CGPoint(x: bounds.minX + frame.minX, y: bounds.minY + frame.minY), proposal: ProposedViewSize(frame.size))
        }
    }

    private func arrange(_ subviews: Subviews, width: CGFloat) -> [CGRect] {
        var origin = CGPoint.zero
        var line: CGFloat = 0
        return subviews.map { view in
            var size = view.sizeThatFits(.unspecified)
            if size.width > width { size = view.sizeThatFits(ProposedViewSize(width: width, height: nil)) }
            if origin.x > 0, origin.x + size.width > width {
                origin = CGPoint(x: 0, y: origin.y + line + lineSpacing)
                line = 0
            }
            defer {
                origin.x += size.width + spacing
                line = max(line, size.height)
            }
            return CGRect(origin: origin, size: size)
        }
    }
}
