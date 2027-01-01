import AnpFuelCore
import SwiftUI

/// The cards on their cloth. `spoken` is the `status` for VoiceOver. `onTouch` is a touch of a place and tells if a card left
/// it; `onMove` is a card that was taken to another place.
struct SolitaireTray: View {
    /// The time of a double tap, as on Android.
    private static let again = 0.3

    let game: SolitaireGame
    let motion: SolitaireMotion
    let pictures: SolitairePictures
    let hint: SolitaireAction?
    let status: String
    let spoken: String
    let still: Bool
    let onTouch: (SolitairePlace, Int) -> Bool
    let onMove: (SolitaireAction) -> Void
    /// The place that a card left by the last touch, and when.
    @State private var left: (place: SolitairePlace, at: TimeInterval)?

    var body: some View {
        GameTable(title: SolitaireTable.title, board: SolitaireTable.board) { space in
            lettering(space)
            GameSprite(
                space, "solitaire_tray", 0, CGFloat(SolitaireTable.pictureTop),
                CGFloat(GameTableFit.width), CGFloat(SolitaireTable.pictureHeight)
            )
            labels(space)
            SolitaireCards(space: space, game: game, hint: hint, motion: motion, pictures: pictures)
                #if canImport(UIKit)
                .overlay { touches(space).accessibilityHidden(true) }
                #endif
            SolitaireMoving(space: space, game: game, motion: motion, pictures: pictures)
            SolitaireNodes(space: space, game: game, hint: hint, onTouch: { _ = onTouch($0, $1) }, onMove: onMove)
        }
        .background(GameLight((0, 0x1A7A55), (0.48, 0x0E5B3E), (1, 0x083A28)))
        // The end is told by its panel.
        .onChange(of: spoken) { _, spoken in
            if !spoken.isEmpty, !game.isOver { AccessibilityNotification.Announcement(spoken).post() }
        }
    }

    @ViewBuilder private func lettering(_ space: GameSpace) -> some View {
        GameHeading(
            space: space, text: GameText.plain("android.game_solitaire_heading"), y: CGFloat(SolitaireTable.letteringTop),
            height: 44, size: 42, edge: Color(hex: 0x03261A), width: 372
        )
        GameStatus(
            space: space, text: status, y: CGFloat(SolitaireTable.instructionTop), height: 22, color: Color(hex: 0xFFF1CC)
        )
    }

    @ViewBuilder private func labels(_ space: GameSpace) -> some View {
        let half = SolitaireTable.cardWidth / 2
        label(space, GameText.plain("android.game_solitaire_stock"), SolitaireTable.left(.stock) + half, 55)
        label(space, GameText.plain("android.game_solitaire_waste"), SolitaireTable.left(.waste) + half, 55)
        label(space, GameText.plain("android.game_solitaire_piles"), SolitaireTable.pilesCenter, 220)
    }

    private func label(_ space: GameSpace, _ text: String, _ center: Float, _ width: CGFloat) -> some View {
        Text(text).font(.custom("ManropeExtraLight-Bold", fixedSize: 14 * space.u)).foregroundStyle(Color(hex: 0xFBEFD0))
            .line(space, CGFloat(center) - width / 2, CGFloat(SolitaireTable.labelTop), width, 18, size: 14)
            .accessibilityHidden(true)
    }

    // MARK: - The finger

    #if canImport(UIKit)
    /// A tap at any speed is a touch. A finger that goes on takes the card and all those on it.
    private func touches(_ space: GameSpace) -> some View {
        GameTouches<SolitaireSpot>(
            unit: space.u,
            begin: { point, time in
                guard let spot = SolitaireTable.hit(game, x: Float(point.x), y: Float(point.y + space.top)) else { return nil }
                // A second tap would play the card that comes to light under the first one.
                if let left, left.place == spot.place, time - left.at < Self.again { return nil }
                return spot
            },
            move: { spot, step in
                if !step.dragging {
                    guard game.canTake(from: spot.place, index: spot.index) else {
                        return isOnTable(step.point, space) ? .waiting : .ignored
                    }
                    guard hypot(step.way.width, step.way.height) > CGFloat(SolitaireTable.slip) else { return .waiting }
                    take(spot)
                }
                motion.heldBy = step.way
                return .dragging
            },
            lift: { spot, step in
                if step.dragging { drop(spot) }
                else { left = onTouch(spot.place, spot.index) ? (spot.place, step.time) : nil }
            },
            cancel: { motion.letGo(game, still: still) }
        )
        .id([space.u, space.top])
    }

    private func isOnTable(_ point: CGPoint, _ space: GameSpace) -> Bool {
        let bottom = CGFloat(SolitaireTable.title + SolitaireTable.board) - space.top
        return (0...CGFloat(GameTableFit.width)).contains(point.x) && (0...bottom).contains(point.y)
    }

    private func take(_ spot: SolitaireSpot) {
        let seats = SolitaireSeats(game)
        let cards = Array(game.cards(at: spot.place).dropFirst(spot.index))
        let targets = game.targets(from: spot.place, index: spot.index).map { seats.outline($0) }
        motion.take(SolitaireHeld(cards: cards, targets: targets))
    }

    private func drop(_ spot: SolitaireSpot) {
        // An action from elsewhere, such as "Desfazer" with another finger, takes the cards out of the hand.
        guard let cards = motion.held?.cards, let first = cards.first else { return }
        let seat = SolitaireSeats(game)[first].at
        let to = SolitaireTable.drop(
            game, from: spot.place, index: spot.index,
            left: Float(seat.x + motion.heldBy.width), top: Float(seat.y + motion.heldBy.height)
        )
        motion.letGo(game, still: still)
        if let to { onMove(.move(from: spot.place, count: cards.count, to: to)) }
    }
    #endif
}

/// The cards at their seats, with the marks of a hint or of the places that take the cards of the hand.
private struct SolitaireCards: View {
    let space: GameSpace
    let game: SolitaireGame
    let hint: SolitaireAction?
    let motion: SolitaireMotion
    let pictures: SolitairePictures

    var body: some View {
        let seats = SolitaireSeats(game)
        let away = motion.away
        let marks = hint.map { SolitaireMarks($0, seats) }
        let lit = motion.held?.targets ?? marks?.places ?? []
        let arrow = motion.held == nil ? marks?.arrow : nil
        Canvas { context, _ in
            let pen = SolitairePen(context, space, pictures)
            lit.forEach(pen.glow)
            drawHeaps(seats, away, pen)
            drawColumns(seats, away, pen)
            lit.forEach(pen.ring)
            if let arrow { pen.arrow(arrow) }
        }
        .accessibilityHidden(true)
    }

    private func drawHeaps(_ seats: SolitaireSeats, _ away: Set<SolitaireCard>, _ pen: SolitairePen) {
        for (place, cards) in zip(SolitaireTable.heaps, seats.heaps) {
            let outline = seats.outline(place)
            let top = cards.last { !away.contains($0) }
            if let top {
                pen.edges(SolitaireTable.edges(game, place), outline)
                pen.card(top, seats[top])
            } else {
                pen.emptyPlace(place)
            }
            if place == .stock, top != nil || !game.waste.isEmpty { pen.disc(game.stock.count, outline) }
        }
    }

    private func drawColumns(_ seats: SolitaireSeats, _ away: Set<SolitaireCard>, _ pen: SolitairePen) {
        for (index, cards) in seats.columns.enumerated() {
            let here = cards.filter { !away.contains($0) }
            if here.isEmpty { pen.emptyPlace(.column(index)) }
            for card in here { pen.card(card, seats[card]) }
        }
    }
}

/// The cards on their way and, over them, those under the finger. They are views of their own, so that a frame of a
/// movement moves only them.
private struct SolitaireMoving: View {
    let space: GameSpace
    let game: SolitaireGame
    let motion: SolitaireMotion
    let pictures: SolitairePictures

    var body: some View {
        let slides = motion.slides
        ZStack(alignment: .topLeading) {
            TimelineView(.animation(paused: slides.isEmpty)) { frame in
                ZStack(alignment: .topLeading) {
                    ForEach(slides) { slide in
                        let now = slide.state(at: frame.date)
                        card(slide.card, isOpen: now.isOpen, SolitairePictures.frame(now.at, width: now.width))
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            if let held = motion.held { hand(held.cards) }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
        .task(id: motion.nextEnd) {
            guard let end = motion.nextEnd,
                  (try? await Task.sleep(for: .seconds(max(end.timeIntervalSinceNow, 0)))) != nil else { return }
            motion.land(end)
        }
    }

    private func hand(_ cards: [SolitaireCard]) -> some View {
        let seats = SolitaireSeats(game)
        return ZStack(alignment: .topLeading) {
            ForEach(cards, id: \.self) { card($0, isOpen: true, SolitairePictures.frame(seats[$0].at)) }
        }
        .offset(x: motion.heldBy.width * space.u, y: motion.heldBy.height * space.u)
    }

    private func card(_ card: SolitaireCard, isOpen: Bool, _ frame: CGRect) -> some View {
        pictures.card(card, isOpen: isOpen).resizable().at(space, frame.minX, frame.minY, frame.width, frame.height)
    }
}
