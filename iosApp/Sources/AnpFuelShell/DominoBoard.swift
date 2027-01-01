import AnpFuelCore
import SwiftUI

/// What a finger does on the table: a tap on a tile, the start of a drag, a tile that goes to an open end.
struct DominoTouches {
    let onTouch: (DominoTile) -> Void
    let onHold: (DominoTile) -> Void
    let onPlay: (DominoTile, DominoEnd) -> Void
}

/// The approved table. All its places come from `DominoTable`.
struct DominoBoard: View {
    let game: DominoGame
    let pick: DominoPick?
    let words: DominoWords
    let still: Bool
    let touches: DominoTouches

    var body: some View {
        GameTable(title: DominoTable.title, board: DominoTable.board) { space in
            let places = DominoPlaces(game, pick, lift: space.top)
            DominoSurface(space: space, places: places, words: words, still: still, touches: touches)
        }
        .background(DominoWood())
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("game_table")
    }
}

/// What lies where, for the picture and for the finger, in units from the first row that is on the screen. The tray stands
/// `lift` higher when the lettering left.
private struct DominoPlaces {
    let game: DominoGame
    let layout: DominoLayout
    let figures: [DominoFigure]
    /// The ends that count now.
    let open: [DominoEnd]
    private let chosen: DominoTile?
    private let lift: CGFloat

    init(_ game: DominoGame, _ pick: DominoPick?, lift: CGFloat) {
        self.game = game
        self.lift = lift
        layout = DominoTable.layout(game.chain, start: game.start)
        figures = DominoFigure.all(game, layout, pick, lift: lift)
        if let pick, !pick.ends.isEmpty {
            chosen = pick.tile
            open = pick.ends
        } else {
            chosen = nil
            open = DominoEnd.allCases.filter { end in game.player.hand.contains { game.fits($0, at: end) } }
        }
    }

    var isChosen: Bool { chosen != nil }

    func box(_ end: DominoEnd) -> CGRect { layout.places[end]?.rect ?? .zero }

    /// The open number at this end; none on the empty table.
    func number(_ end: DominoEnd) -> Int? { game.ends.isEmpty ? nil : game.ends[end == .left ? 0 : 1] }

    /// The one tile that a touch on this end can mean.
    func tile(for end: DominoEnd) -> DominoTile? {
        guard open.contains(end) else { return nil }
        if let chosen { return chosen }
        let tiles = game.player.hand.filter { game.fits($0, at: end) }
        return tiles.count == 1 ? tiles[0] : nil
    }

    func tile(at point: CGPoint) -> DominoTile? {
        let hand = game.player.hand
        return DominoTable.handAt(hand.count, x: Float(point.x), y: Float(point.y + lift)).map { hand[$0] }
    }

    func end(at point: CGPoint) -> DominoEnd? { DominoTable.placeAt(layout, x: Float(point.x), y: Float(point.y)) }
}

/// One finger from its first touch, in units of the table.
private struct DominoFinger {
    /// A finger that moves less than this only touches.
    static let slop: CGFloat = 12

    let tile: DominoTile?
    /// The end whose free place it touched.
    let place: DominoEnd?
    /// Of the tile, before the finger took it.
    let pose: DominoPose?

    func pose(moved way: CGSize) -> DominoPose? {
        guard var pose else { return nil }
        pose.x += way.width
        pose.y += way.height
        return pose
    }
}

private struct DominoSurface: View {
    let space: GameSpace
    let places: DominoPlaces
    let words: DominoWords
    let still: Bool
    let touches: DominoTouches
    @State private var motion = DominoMotion()

    var body: some View {
        let slide = motion.slide
        let held = motion.held
        ZStack(alignment: .topLeading) {
            DominoLayer(space: space, slide: slide) { pen, progress in
                Self.draw(.phone, slide, progress, held, pen)
                Self.draw(.chain, slide, progress, held, pen)
                for end in places.open {
                    pen.place(places.box(end), number: places.number(end), isLit: places.isChosen, opacity: progress)
                }
            }
            DominoLettering(space: space, words: words)
            rack("domino_rack")
            DominoLayer(space: space, slide: slide) { pen, progress in Self.draw(.hand, slide, progress, held, pen) }
            rack("domino_lip")
            DominoFlights(space: space, motion: motion)
            DominoNodes(space: space, places: places, touches: touches)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        #if canImport(UIKit)
        .overlay {
            GameTouches<DominoFinger>(
                unit: space.u, begin: { at, _ in take(at) }, move: follow, lift: lift,
                cancel: { motion.release(still: still) }
            )
            .id([space.u, space.top])
            .accessibilityHidden(true)
        }
        #endif
        .onChange(of: places.figures, initial: true) { _, figures in motion.show(figures, still: still) }
        .task(id: slide.start) { await land(slide) }
        // One announcement for all, because a second one would cut the first.
        .onChange(of: [DominoWords.chain(places.game), words.spoken]) { before, now in
            let news = zip(before, now).filter { $0 != $1 && !$1.isEmpty }.map { $1 }
            if !news.isEmpty { AccessibilityNotification.Announcement(news.joined(separator: ". ")).post() }
        }
    }

    /// Both pictures of the tray, the back and the front board, have the same place.
    private func rack(_ name: String) -> some View { GameSprite(space, name, 0, 430, CGFloat(GameTableFit.width), 196) }

    /// The tiles of one part of the table that are not over everything else.
    private static func draw(_ zone: DominoZone, _ slide: DominoSlide, _ progress: CGFloat, _ held: DominoKey?, _ pen: DominoPen) {
        let figures = slide.figures.filter { $0.zone == zone && $0.key != held && !slide.isTravelling($0, progress) }
        for figure in figures { pen.shadow(figure, slide.pose(figure, progress)) }
        for figure in figures {
            let pose = slide.pose(figure, progress)
            if figure.isMarked, zone == .hand { pen.edge(figure, pose) }
            pen.tile(figure, pose)
            if figure.isMarked, zone == .chain { pen.lastMark(figure, pose) }
        }
    }

    private func land(_ slide: DominoSlide) async {
        guard let start = slide.start, let end = slide.end,
              (try? await Task.sleep(for: .seconds(max(end.timeIntervalSinceNow, 0)))) != nil else { return }
        motion.land(start)
    }

    // MARK: - The finger

    #if canImport(UIKit)
    private func take(_ point: CGPoint) -> DominoFinger? {
        let tile = places.tile(at: point)
        let place = places.end(at: point)
        guard tile != nil || place != nil else { return nil }
        let figure = tile.flatMap { tile in motion.slide.figures.first { $0.key == .tile(tile) } }
        return DominoFinger(tile: tile, place: place, pose: figure.map(motion.pose))
    }

    private func follow(_ finger: inout DominoFinger, _ step: GameTouch) -> GameTouchMove {
        guard let tile = finger.tile, let pose = finger.pose(moved: step.way) else { return .waiting }
        if !step.dragging {
            guard hypot(step.way.width, step.way.height) > DominoFinger.slop, places.game.fits(tile) else { return .waiting }
            touches.onHold(tile)
        }
        motion.hold(tile, pose)
        return .dragging
    }

    private func lift(_ finger: DominoFinger, _ step: GameTouch) {
        let point = step.point
        if step.dragging, let tile = finger.tile, let pose = finger.pose(moved: step.way) {
            motion.release(still: still)
            drop(tile, at: point, middle: CGPoint(x: pose.x, y: pose.y))
        } else if let tile = finger.tile {
            // Also one that does not fit and was dragged to a place: no other tile goes there instead.
            touches.onTouch(tile)
        } else if let end = finger.place, end == places.end(at: point), let tile = places.tile(for: end) {
            touches.onPlay(tile, end)
        }
    }

    /// The finger or the middle of the tile counts: who holds a tile at its lower half aims with the tile.
    private func drop(_ tile: DominoTile, at point: CGPoint, middle: CGPoint) {
        if let end = places.end(at: point) ?? places.end(at: middle), places.game.fits(tile, at: end) {
            touches.onPlay(tile, end)
        } else if places.tile(at: point) == tile {
            // A hand that shakes.
            touches.onTouch(tile)
        }
    }
    #endif
}

/// A part of the picture, drawn again in each frame of a slide.
private struct DominoLayer: View {
    let space: GameSpace
    let slide: DominoSlide
    let draw: (DominoPen, CGFloat) -> Void

    var body: some View {
        TimelineView(.animation(paused: slide.start == nil)) { frame in
            let progress = slide.progress(at: frame.date)
            Canvas { context, _ in draw(DominoPen(context, space.u), progress) }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// The tiles on their way between two parts of the table and the one under the finger. Each has its own small drawing, which
/// can also leave the table where the screen is wider.
private struct DominoFlights: View {
    let space: GameSpace
    let motion: DominoMotion

    var body: some View {
        let slide = motion.slide
        let held = motion.held
        let heldPose = motion.heldPose
        TimelineView(.animation(paused: slide.start == nil)) { frame in
            let progress = slide.progress(at: frame.date)
            ZStack(alignment: .topLeading) {
                ForEach(slide.figures.filter { $0.key == held || slide.isTravelling($0, progress) }) { figure in
                    tile(figure, (figure.key == held ? heldPose : nil) ?? slide.pose(figure, progress))
                }
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }

    private func tile(_ figure: DominoFigure, _ pose: DominoPose) -> some View {
        // As far as the shadow reaches from the middle, whatever the turn.
        let reach = 1.8 * pose.half
        let corner = CGPoint(x: pose.x - reach, y: pose.y - reach)
        return Canvas { context, _ in
            let pen = DominoPen(context, space.u, corner: corner)
            pen.shadow(figure, pose)
            pen.tile(figure, pose)
        }
        .frame(width: 2 * reach * space.u, height: 2 * reach * space.u)
        .offset(x: corner.x * space.u, y: corner.y * space.u)
    }
}

private struct DominoLettering: View {
    let space: GameSpace
    let words: DominoWords

    var body: some View {
        GameStatus(
            space: space, text: words.phone, y: CGFloat(DominoTable.phoneTextTop) + space.top, height: 20, size: 16, color: GameColors.cream
        )
        .shadow(color: .black, radius: space.u, y: space.u)
        GameHeading(
            space: space, text: words.heading, y: CGFloat(DominoTable.titleTop), height: CGFloat(DominoTable.title),
            size: 40, edge: Color(hex: 0x8D1C10)
        )
        // Without the lettering an empty line says whose turn it is.
        let line = space.showsTitle ? words.line : words.now
        GameStatus(
            space: space, text: line, y: CGFloat(DominoTable.lineTop), height: CGFloat(DominoTable.lineHeight), size: 18
        )
        .shadow(color: .black, radius: 1.5 * space.u, y: space.u)
        .accessibilityHidden(line.isEmpty)
        .accessibilityIdentifier("domino_line")
    }
}

/// The table for VoiceOver, over a picture that has no elements. The finger goes to the table itself.
private struct DominoNodes: View {
    let space: GameSpace
    let places: DominoPlaces
    let touches: DominoTouches

    var body: some View {
        ZStack(alignment: .topLeading) {
            chain
            ForEach(places.open, id: \.self) { place($0) }
            ForEach(places.figures.filter { $0.zone == .hand }) { hand($0) }
        }
        .allowsHitTesting(false)
    }

    private func node(_ words: String, _ box: CGRect) -> some View {
        Color.clear.accessibilityElement().accessibilityLabel(words)
            .at(space, box.minX, box.minY + space.top, box.width, box.height)
    }

    private var chain: some View {
        let top = CGFloat(DominoTable.top), height = CGFloat(DominoTable.bottom) - top
        return node(DominoWords.chain(places.game), CGRect(x: 10, y: top, width: CGFloat(GameTableFit.width) - 20, height: height))
    }

    /// Only where it is clear which tile goes there.
    @ViewBuilder private func place(_ end: DominoEnd) -> some View {
        if let number = places.number(end), let tile = places.tile(for: end) {
            node(GameText.format("android.game_dominoes_end", number), places.box(end))
                .accessibilityAddTraits(.isButton)
                .accessibilityAction { touches.onPlay(tile, end) }
                .accessibilityIdentifier("domino_place_" + end.rawValue)
        }
    }

    @ViewBuilder private func hand(_ figure: DominoFigure) -> some View {
        if case let .tile(tile) = figure.key {
            let name = DominoWords.name(tile)
            node(places.game.fits(tile) ? GameText.format("android.game_dominoes_tile_fits", name) : name, figure.box)
                .accessibilityAddTraits(places.game.isPlayerTurn ? .isButton : [])
                .accessibilityAction { touches.onTouch(tile) }
        }
    }
}
