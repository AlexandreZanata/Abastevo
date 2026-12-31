import AnpFuelCore
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

enum GameColors {
    static let cream = Color(hex: 0xF7EBCF)
    static let text = Color(hex: 0xFFE9C9)
    static let ink = Color(hex: 0x14110F)
    static let yellow = Color(hex: 0xF4B223)
    /// What the player can touch now, a hint and the last move.
    static let mark = Color(hex: 0x4ADE80)
    static let markEdge = Color(hex: 0x04150D)
}

extension Font {
    /// Lettering of the games, like the hand-painted signs of trucks. Titles, plates and cards only, never running text.
    static func sign(_ size: CGFloat, italic: Bool = true) -> Font {
        .custom(italic ? "TeXGyreBonum-BoldItalic" : "TeXGyreBonum-Bold", fixedSize: size)
    }
}

/// The pictures of the games: the same files as Android, `res/drawable-nodpi/game_NAME.webp`, copied into the bundle by project.yml.
enum GameArt {
    #if canImport(UIKit)
    private static let cache = NSCache<NSString, UIImage>()

    static func picture(_ name: String) -> UIImage? {
        if let known = cache.object(forKey: name as NSString) { return known }
        guard let path = Bundle.main.path(forResource: "game_" + name, ofType: "webp"),
              let picture = UIImage(contentsOfFile: path) else { return nil }
        cache.setObject(picture, forKey: name as NSString)
        return picture
    }

    static func image(_ name: String) -> Image { picture(name).map(Image.init(uiImage:)) ?? Image(decorative: "game_" + name) }
    #else
    static func image(_ name: String) -> Image { Image(decorative: "game_" + name) }
    #endif
}

/// A soft light from the top left, as in the pictures: CSS `radial-gradient(120% 80% at 30% 0)`.
struct GameLight: View {
    let stops: [Gradient.Stop]

    init(_ stops: (CGFloat, UInt32)...) { self.stops = stops.map { Gradient.Stop(color: Color(hex: $0.1), location: $0.0) } }

    var body: some View {
        GeometryReader { room in
            RadialGradient(
                gradient: Gradient(stops: stops), center: UnitPoint(x: 0.3, y: 0),
                startRadius: 0, endRadius: max(room.size.width * 1.2, room.size.height * 0.8, 1)
            )
        }
    }
}

/// The table of a game in units of the drawing. `u` is one unit in points; `top` is the first row of the drawing
/// that is on the screen: 0, or the height of the title that left.
struct GameSpace {
    let u: CGFloat
    let top: CGFloat
    let showsTitle: Bool

    /// From a touch on the table to units of the drawing.
    func units(_ point: CGPoint) -> CGPoint { CGPoint(x: point.x / u, y: point.y / u + top) }
}

extension View {
    /// A place in units of the drawing.
    func at(_ space: GameSpace, _ x: CGFloat, _ y: CGFloat, _ width: CGFloat, _ height: CGFloat) -> some View {
        frame(width: width * space.u, height: height * space.u)
            .offset(x: x * space.u, y: (y - space.top) * space.u)
    }

    /// Letters of `size` on one line in the middle of a place, smaller when they are too wide. SwiftUI also makes them smaller
    /// in a box that is lower than a line of the font, so the box is never that low.
    func line(_ space: GameSpace, _ x: CGFloat, _ y: CGFloat, _ width: CGFloat, _ height: CGFloat, size: CGFloat) -> some View {
        let tall = max(height, size * 1.5)
        return lineLimit(1).minimumScaleFactor(0.5).at(space, x, y - (tall - height) / 2, width, tall).allowsHitTesting(false)
    }
}

/// B-BR-GAME-07: every number comes from the shared rules, 412 units wide, whatever the screen and the font size. The drawing
/// stands in the middle; up to `below` units of spare height stay under it, for a page that starts at the top.
struct GameTable<Content: View>: View {
    let title: Float
    let board: Float
    var below: Float = 0
    @ViewBuilder let content: (GameSpace) -> Content

    var body: some View {
        GeometryReader { room in
            let fit = GameTableFit(width: Float(room.size.width), height: Float(room.size.height), title: title, board: board)
            let space = GameSpace(u: max(CGFloat(fit.scale), 0.01), top: fit.showsTitle ? 0 : CGFloat(title), showsTitle: fit.showsTitle)
            let height = CGFloat(fit.showsTitle ? title + board : board) * space.u
            ZStack(alignment: .topLeading) { content(space) }
                .frame(width: CGFloat(GameTableFit.width) * space.u, height: height, alignment: .topLeading)
                .frame(width: room.size.width, height: room.size.height)
                .offset(y: -min(max(room.size.height - height, 0), CGFloat(below) * space.u) / 2)
        }
        .clipped()
    }
}

struct GameSprite: View {
    let space: GameSpace
    let name: String
    let x, y, width, height: CGFloat

    init(_ space: GameSpace, _ name: String, _ x: CGFloat, _ y: CGFloat, _ width: CGFloat, _ height: CGFloat) {
        (self.space, self.name, self.x, self.y, self.width, self.height) = (space, name, x, y, width, height)
    }

    var body: some View {
        GameArt.image(name).resizable().at(space, x, y, width, height).accessibilityHidden(true).allowsHitTesting(false)
    }
}

/// The big lettering. It leaves when the screen is short; the line of instruction stays.
struct GameHeading: View {
    let space: GameSpace
    let text: String
    let y, height, size: CGFloat
    let edge: Color
    var width = CGFloat(GameTableFit.width)

    var body: some View {
        if space.showsTitle {
            let x = (CGFloat(GameTableFit.width) - width) / 2
            letters.foregroundStyle(edge).shadow(color: .black.opacity(0.4), radius: 4 * space.u, y: 3 * space.u)
                .line(space, x, y + 2, width, height, size: size).accessibilityHidden(true)
            letters.foregroundStyle(GameColors.cream).line(space, x, y, width, height, size: size).accessibilityAddTraits(.isHeader)
        }
    }

    /// Tracking, unlike kerning, takes away the ligature of "fi", which would hide the dot of the i.
    private var letters: some View { Text(text).font(.sign(size * space.u)).tracking(-0.5 * space.u) }
}

/// One line that says what happens or what to do now.
struct GameStatus: View {
    let space: GameSpace
    let text: String
    let y: CGFloat
    var height: CGFloat = 24
    var size: CGFloat = 17.5
    var color = GameColors.text

    var body: some View {
        Text(text).font(.custom("SourceSans3ExtraLight-SemiBold", fixedSize: size * space.u)).foregroundStyle(color)
            .line(space, 12, y, CGFloat(GameTableFit.width) - 24, height, size: size)
    }
}

/// True while a `GamePanel` lies over the table.
struct CoversGamePage: PreferenceKey {
    static let defaultValue = false
    static func reduce(value: inout Bool, nextValue: () -> Bool) { value = value || nextValue() }
}

/// What the player sees over the table at the end of a game or in a pause. VoiceOver says its title once.
struct GamePanel<Buttons: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let text: String
    var record = false
    var spoken: String? = nil
    @ViewBuilder let buttons: () -> Buttons

    var body: some View {
        ZStack {
            // The table under it gets no touches.
            Color.black.opacity(0.6).contentShape(Rectangle()).onTapGesture {}.accessibilityHidden(true)
            ViewThatFits(in: .vertical) {
                card(isSmall: false)
                // On a small phone lying down the first button stays in view.
                card(isSmall: true)
                ScrollView { card(isSmall: true) }
            }
            .frame(maxWidth: 380)
            .padding(16)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("game_panel")
        .preference(key: CoversGamePage.self, value: true)
        .onAppear { AccessibilityNotification.Announcement(title).post() }
    }

    private func card(isSmall: Bool) -> some View {
        VStack(spacing: 8) {
            // Tracking takes away the ligature of "fi", which would hide the dot of the i.
            Text(title).font(.sign(isSmall ? 24 : 30)).tracking(-0.1).multilineTextAlignment(.center).accessibilityAddTraits(.isHeader)
            if record {
                Text(GameText.plain("android.games_new_record")).font(.titleMedium)
                    .foregroundStyle(AbastevoTheme.accent(scheme)).multilineTextAlignment(.center)
            }
            Text(text).font(.bodyLarge).multilineTextAlignment(.center)
                .accessibilityLabel(spoken.map { text + " " + $0 } ?? text)
            VStack(spacing: 8, content: buttons).padding(.top, 4)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme), AbastevoTheme.muted(scheme))
        .padding(isSmall ? 12 : 20)
        .frame(maxWidth: .infinity)
        .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 24, style: .continuous))
    }
}

/// The filled button of a panel.
struct GamePanelButton: View {
    @Environment(\.gameHands) private var hands
    let text: String
    let tag: String
    let action: () -> Void

    var body: some View {
        Button(text) {
            hands.rest()
            action()
        }
        .buttonStyle(.abastevoWideFilled).accessibilityIdentifier(tag)
    }
}

/// Two buttons of a panel side by side, or one under the other where their words need more than half of it.
struct PanelPair: Layout {
    private let gap: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.replacingUnspecifiedDimensions().width
        return CGSize(width: width, height: places(width, subviews).last?.maxY ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (view, place) in zip(subviews, places(bounds.width, subviews)) {
            view.place(at: CGPoint(x: bounds.minX + place.minX, y: bounds.minY + place.minY), anchor: .topLeading, proposal: ProposedViewSize(place.size))
        }
    }

    private func places(_ width: CGFloat, _ views: Subviews) -> [CGRect] {
        let half = (width - gap) / 2
        let isBeside = views.allSatisfy { $0.sizeThatFits(.unspecified).width <= half }
        let each = isBeside ? half : width
        let height = views.map { $0.sizeThatFits(ProposedViewSize(width: each, height: nil)).height }.max() ?? 0
        return views.indices.map { index in
            let step = CGFloat(index)
            return CGRect(x: isBeside ? (each + gap) * step : 0, y: isBeside ? 0 : (height + gap) * step, width: each, height: height)
        }
    }
}

/// The end of a game or of a round, with the button `again` that goes on. B-BR-GAME-04: it can come under the finger that
/// still taps the table, so its buttons wait too.
struct GameResult: View {
    @State private var ready = false
    let title: String
    let text: String
    var record = false
    var again = GameText.plain("android.games_play_again")
    let onAgain: () -> Void
    var onBack: (() -> Void)?

    var body: some View {
        GamePanel(title: title, text: text, record: record) {
            GamePanelButton(text: again, tag: "game_result_main") { if ready { onAgain() } }
            if let onBack {
                Button(GameText.plain("android.games_all")) { if ready { onBack() } }.buttonStyle(.abastevoWideOutlined)
            }
        }
        .task {
            guard (try? await Task.sleep(for: .milliseconds(700))) != nil else { return }
            ready = true
        }
    }
}
