import AnpFuelCore
import SwiftUI

/// Android's `ArcadeScene` shape by shape: the vector scenery shared by play and by the cards of the list.
/// Everything is drawn in a world of 1000 × 1600 units.
struct ArcadeScene {
    let context: GraphicsContext

    static let navy = rgb(11, 24, 48)
    private static let panel = rgb(17, 35, 61)
    private static let ocean = rgb(33, 95, 115)
    private static let mist = rgb(192, 230, 214)
    private static let indigo = rgb(58, 64, 111)
    private static let road = rgb(55, 78, 103)
    private static let pump = rgb(40, 124, 144)
    private static let hillFar = rgb(53, 120, 137)
    private static let hillNear = rgb(27, 83, 92)
    private static let cyan = rgb(83, 223, 227)
    private static let mint = rgb(163, 237, 206)
    private static let gold = rgb(255, 215, 115)
    private static let orange = rgb(250, 137, 83)
    private static let white = rgb(245, 250, 255)
    private static let cloud = rgb(245, 250, 255, 25)
    private static let star = rgb(245, 250, 255, 130)
    private static let halo = rgb(255, 215, 115, 30)
    private static let stripe = rgb(163, 237, 206, 180)
    private static let shade = rgb(0, 0, 0, 70)

    private static func rgb(_ red: Double, _ green: Double, _ blue: Double, _ alpha: Double = 255) -> Color {
        Color(.sRGB, red: red / 255, green: green / 255, blue: blue / 255, opacity: alpha / 255)
    }

    // MARK: Play

    func draw(_ picture: ArcadePicture, reducedMotion: Bool) {
        if let game = picture.simulation as? FuelFlight {
            flight(game, picture: picture, reduced: reducedMotion)
        } else if let game = picture.simulation as? FuelRun {
            runner(game, picture: picture, reduced: reducedMotion)
        }
        let age = picture.simulation.tick - picture.pickupTick
        if !reducedMotion, (0...16).contains(age) {
            box(24, 24, 976, 152, 32, Self.rgb(255, 215, 115, Double(16 - age) * 6))
        }
    }

    func hud(_ text: String, tick: Int) {
        box(28, 28, 972, 144, 28, Self.panel)
        box(48, 52, 56, 116, 4, Self.cyan)
        let room = CGSize(width: 2_000, height: 200)
        var line = context.resolve(Text(verbatim: text).font(.system(size: 42, weight: .medium)))
        let width = line.measure(in: room).width
        if width > 830 {
            // A long translation shrinks to fit instead of being cut.
            line = context.resolve(Text(verbatim: text).font(.system(size: 42 * 830 / width, weight: .medium)))
        }
        line.shading = .color(Self.white)
        context.draw(line, at: CGPoint(x: 80, y: 99 - line.firstBaseline(in: room)), anchor: .topLeading)
        let progress = Double(tick) / Double(ArcadeRules.maxTicks)
        box(60, 124, 940, 129, 2, Self.road)
        box(60, 124, 60 + 880 * progress, 129, 2, Self.gold)
    }

    /// Still picture for the list, 1000 × 520.
    func preview(_ game: ArcadeGame) {
        switch game {
        case .flight:
            background(day: true, drift: 0)
            pump(690, -250, 160)
            pump(690, 390, 900)
            collectible(755, 275, 30)
            trail(295, 270, 50)
            mascot(330, 270, 59)
            cloud(90, 120, 1.2)
        case .run:
            background(day: false, drift: 0)
            road(horizon: 170, bottom: 600, drift: 0)
            station(150, 240, 0.7)
            obstacle(.cone, 730, 415, 46)
            collectible(505, 260, 22)
            shadow(400, 485, 65, 16)
            mascot(400, 414, 53)
        }
    }

    private func flight(_ game: FuelFlight, picture: ArcadePicture, reduced: Bool) {
        let drift: Double = reduced ? 0 : Double(game.tick % 900) * 0.25
        let rest = 1 - picture.interpolation
        background(day: true, drift: drift)

        var far = Path()
        far.move(to: CGPoint(x: 0, y: 1_250))
        far.addCurve(to: CGPoint(x: 700, y: 1_030), control1: CGPoint(x: 250, y: 900), control2: CGPoint(x: 400, y: 1_400))
        far.addCurve(to: CGPoint(x: 1_100, y: 1_280), control1: CGPoint(x: 900, y: 850), control2: CGPoint(x: 1_100, y: 1_200))
        far.addLine(to: CGPoint(x: 1_100, y: 1_500))
        far.addLine(to: CGPoint(x: 0, y: 1_500))
        far.closeSubpath()
        context.fill(far, with: .color(Self.hillFar))
        var near = Path()
        near.move(to: CGPoint(x: 0, y: 1_390))
        near.addCurve(to: CGPoint(x: 1_000, y: 1_270), control1: CGPoint(x: 320, y: 1_130), control2: CGPoint(x: 580, y: 1_510))
        near.addLine(to: CGPoint(x: 1_000, y: 1_500))
        near.addLine(to: CGPoint(x: 0, y: 1_500))
        near.closeSubpath()
        context.fill(near, with: .color(Self.hillNear))

        for gate in game.gates {
            let x = Double(gate.x) + 6 * rest
            let center = Double(gate.center)
            pump(x, 0, center - 240)
            pump(x, center + 240, 1_500)
            if !gate.collected { collectible(x + 65, center, 28) }
        }
        box(0, 1_500, 1_000, 1_600, 0, Self.navy)
        box(0, 1_500, 1_000, 1_512, 0, Self.cyan)
        let shift = drift.truncatingRemainder(dividingBy: 120)
        for index in 0..<10 {
            let x = Double(index) * 120 - shift
            box(x, 1_544, x + 65, 1_552, 3, Self.gold)
        }
        let y = Double(game.y) - Double(game.velocity) * rest
        if !reduced { trail(188, y, 34) }
        feedback(220, y, age: picture.actionAge, reduced: reduced)
        mascot(220, y, 42)
    }

    private func runner(_ game: FuelRun, picture: ArcadePicture, reduced: Bool) {
        background(day: false, drift: 0)
        box(0, 480, 1_000, 1_600, 0, Self.hillNear)
        station(85, 570, 0.7)
        station(880, 510, 0.45)
        road(horizon: 340, bottom: 1_520, drift: reduced ? 0 : Double(game.tick % 75) / 75)
        let rest = Double(game.speed) * (1 - picture.interpolation)
        for entity in game.entities.reversed() {
            let depth = Double(entity.depth) + rest
            let near = min(max(1 - depth / 1_800, 0), 1)
            let x = 500 + Double(entity.lane) * (100 + 220 * near)
            let y = 340 + 1_040 * near
            let size = 20 + 84 * near
            if entity.kind != .fuel {
                obstacle(entity.kind, x, y, size)
            } else if !entity.crossed {
                collectible(x, y, size * 0.55)
            }
        }

        let x = 500 + Double(game.lane) * 300
        let arc = Double(game.jumpTicks) / 24 - 1
        let jump: Double = game.jumpTicks > 0 ? 180 * (1 - arc * arc) : 0
        let y = 1_380 - jump
        shadow(x, 1_442, 80 - jump * 0.15, 18)
        feedback(x, y - 28, age: picture.actionAge, reduced: reduced)
        if game.slideTicks > 0 {
            box(x - 68, y - 30, x + 68, y + 30, 30, Self.cyan)
            box(x - 35, y - 14, x + 52, y + 5, 9, Self.navy)
            box(x - 70, y + 36, x + 70, y + 44, 4, Self.gold)
        } else {
            let still = reduced || game.jumpTicks > 0
            let stride: Double = still ? 0 : (game.tick % 20 < 10 ? 12 : -12)
            let left = y + stride
            let right = y - stride
            box(x - 35, y + 16, x - 10, left + 64, 10, Self.white)
            box(x + 10, y + 16, x + 35, right + 64, 10, Self.white)
            box(x - 45, left + 53, x - 8, left + 67, 6, Self.gold)
            box(x + 8, right + 53, x + 45, right + 67, 6, Self.gold)
            mascot(x, y - 28, 56)
        }
    }

    // MARK: Scenery

    private func background(day: Bool, drift: Double) {
        let gradient = day
            ? Gradient(stops: [
                .init(color: Self.navy, location: 0), .init(color: Self.ocean, location: 0.48), .init(color: Self.mist, location: 1),
            ])
            : Gradient(stops: [
                .init(color: Self.navy, location: 0), .init(color: Self.indigo, location: 0.42), .init(color: Self.ocean, location: 1),
            ])
        context.fill(
            Path(CGRect(x: 0, y: 0, width: 1_000, height: 1_600)),
            with: .linearGradient(gradient, startPoint: .zero, endPoint: CGPoint(x: 0, y: 1_600))
        )
        circle(805, 235, 115, Self.halo)
        circle(805, 235, 72, Self.gold)
        for index in 0..<11 {
            let x = Double(55 + index * 137 % 910)
            let y = Double(175 + index * 89 % 260)
            circle(x, y, index % 3 == 0 ? 3 : 2, Self.star)
        }
        cloud(110 - drift * 0.3, 400, 1.4)
        cloud(590 - drift * 0.2, 545, 1)
    }

    private func cloud(_ x: Double, _ y: Double, _ scale: Double) {
        oval(x - 90 * scale, y - 15 * scale, x + 160 * scale, y + 25 * scale, Self.cloud)
        oval(x - 25 * scale, y - 48 * scale, x + 85 * scale, y + 20 * scale, Self.cloud)
    }

    private func pump(_ x: Double, _ top: Double, _ bottom: Double) {
        let hangs = top <= 0
        box(x, top, x + 130, bottom, 12, Self.navy)
        box(x + 8, top + 8, x + 110, bottom - 8, 8, Self.pump)
        box(x + 14, top + 10, x + 24, bottom - 10, 4, Self.cyan)
        let panel = hangs ? bottom - 134 : top + 36
        box(x + 34, panel, x + 96, panel + 66, 9, Self.panel)
        for index in 0..<3 {
            let y = panel + 14 + Double(index) * 15
            box(x + 43, y, x + 83, y + 5, 2, Self.mint)
        }
        let lip = hangs ? bottom - 20 : top
        box(x, lip, x + 130, lip + 20, 4, Self.gold)
        for index in 0..<4 {
            let left = x + 10 + Double(index) * 32
            box(left, lip + 4, left + 12, lip + 16, 0, Self.navy)
        }
        circle(x + 44, panel + 90, 6, Self.white)
        circle(x + 84, panel + 90, 6, Self.white)
    }

    private func road(horizon: Double, bottom: Double, drift: Double) {
        var surface = Path()
        surface.move(to: CGPoint(x: 350, y: horizon))
        surface.addLine(to: CGPoint(x: 650, y: horizon))
        surface.addLine(to: CGPoint(x: 980, y: bottom))
        surface.addLine(to: CGPoint(x: 20, y: bottom))
        surface.closeSubpath()
        context.fill(surface, with: .linearGradient(
            Gradient(colors: [Self.road, Self.navy]), startPoint: CGPoint(x: 0, y: 340), endPoint: CGPoint(x: 0, y: 1_600)
        ))
        line(350, horizon, 20, bottom, 8, Self.cyan)
        line(650, horizon, 980, bottom, 8, Self.cyan)
        let length = bottom - horizon
        for index in 0..<9 {
            let start = (Double(index) + drift) / 9
            let end = min(start + 0.045, 1)
            let from = horizon + length * start
            let to = horizon + length * end
            line(450 - 110 * start, from, 450 - 110 * end, to, 2 + 9 * start, Self.stripe)
            line(550 + 110 * start, from, 550 + 110 * end, to, 2 + 9 * start, Self.stripe)
            // Posts beside the road show speed without hiding an obstacle.
            let left = 340 - 330 * start
            let right = 656 + 330 * start
            let top = from - 30 * start
            let base = from + 12 * start
            box(left, top, left + 4, base, 2, Self.gold)
            box(right, top, right + 4, base, 2, Self.gold)
        }
    }

    private func station(_ x: Double, _ y: Double, _ scale: Double) {
        let unit = { (value: Double) in value * scale }
        box(x - unit(100), y, x + unit(100), y + unit(95), 8, Self.navy)
        box(x - unit(110), y - unit(12), x + unit(110), y + unit(6), 6, Self.mint)
        box(x - unit(78), y + unit(22), x + unit(78), y + unit(46), 4, Self.ocean)
        box(x - unit(10), y + unit(54), x + unit(38), y + unit(95), 4, Self.pump)
    }

    private func obstacle(_ kind: FuelRun.Kind, _ x: Double, _ y: Double, _ size: Double) {
        let unit = { (value: Double) in value * size }
        shadow(x, y + size, size, unit(0.2))
        switch kind {
        case .fuel:
            break
        case .cone:
            box(x - size, y + unit(0.72), x + size, y + size, 6, Self.navy)
            var cone = Path()
            cone.move(to: CGPoint(x: x, y: y - size))
            cone.addLine(to: CGPoint(x: x + unit(0.8), y: y + unit(0.8)))
            cone.addLine(to: CGPoint(x: x - unit(0.8), y: y + unit(0.8)))
            cone.closeSubpath()
            context.fill(cone, with: .color(Self.orange))
            box(x - unit(0.35), y - unit(0.05), x + unit(0.35), y + unit(0.22), 0, Self.white)
        case .beam:
            box(x - size, y - size, x - unit(0.8), y + size, 4, Self.white)
            box(x + unit(0.8), y - size, x + size, y + size, 4, Self.white)
            box(x - size, y - unit(1.5), x + size, y - unit(0.75), 6, Self.gold)
            for index in 0..<4 {
                let left = x - unit(0.85) + unit(0.48) * Double(index)
                box(left, y - unit(1.4), left + unit(0.2), y - unit(0.85), 0, Self.navy)
            }
        case .truck:
            box(x - size, y - unit(1.7), x + size, y + size, 12, Self.indigo)
            box(x - unit(0.82), y - unit(1.5), x + unit(0.82), y - unit(0.4), 8, Self.mint)
            box(x - unit(0.62), y - unit(1.35), x + unit(0.62), y - unit(0.62), 5, Self.panel)
            box(x - unit(0.7), y + unit(0.4), x + unit(0.7), y + unit(0.58), 3, Self.white)
            box(x - unit(0.85), y + unit(0.72), x - unit(0.5), y + unit(0.86), 3, Self.gold)
            box(x + unit(0.5), y + unit(0.72), x + unit(0.85), y + unit(0.86), 3, Self.gold)
        }
    }

    // MARK: Characters

    private func collectible(_ x: Double, _ y: Double, _ radius: Double) {
        circle(x, y, radius * 1.6, Self.halo)
        drop(x, y, radius, Self.gold)
        let arm = radius * 0.22
        let middle = y + radius * 0.2
        line(x - arm, middle, x + arm, middle, 3, Self.white)
        line(x, y, x, y + radius * 0.4, 3, Self.white)
    }

    private func mascot(_ x: Double, _ y: Double, _ radius: Double) {
        let unit = { (value: Double) in value * radius }
        drop(x, y, radius, Self.cyan)
        box(x - unit(0.64), y - unit(0.15), x + unit(0.64), y + unit(0.35), unit(0.22), Self.navy)
        circle(x - unit(0.25), y + unit(0.09), unit(0.08), Self.white)
        circle(x + unit(0.25), y + unit(0.09), unit(0.08), Self.white)
        box(x - unit(0.19), y + unit(0.56), x + unit(0.19), y + unit(0.63), 3, Self.navy)
    }

    private func drop(_ x: Double, _ y: Double, _ radius: Double, _ color: Color) {
        let top = CGPoint(x: x, y: y - radius)
        let bottom = CGPoint(x: x, y: y + radius)
        let side = y + radius * 0.35
        var shape = Path()
        shape.move(to: top)
        shape.addCurve(
            to: bottom, control1: CGPoint(x: x + radius * 1.6, y: side), control2: CGPoint(x: x + radius * 0.65, y: y + radius)
        )
        shape.addCurve(
            to: top, control1: CGPoint(x: x - radius * 0.65, y: y + radius), control2: CGPoint(x: x - radius * 1.6, y: side)
        )
        context.stroke(shape, with: .color(Self.navy), lineWidth: 5)
        context.fill(shape, with: .color(color))
        oval(x - radius * 0.35, y - radius * 0.35, x - radius * 0.12, y - radius * 0.02, Self.white)
    }

    private func trail(_ x: Double, _ y: Double, _ radius: Double) {
        for index in 0..<4 {
            let step = Double(index)
            circle(x - step * 34, y + step * 4, radius * (1 - step * 0.17), Self.rgb(83, 223, 227, 75 - step * 16))
        }
    }

    private func feedback(_ x: Double, _ y: Double, age: Int, reduced: Bool) {
        guard !reduced, (0...10).contains(age) else { return }
        let radius = 65 + Double(age) * 5
        let ring = Path(ellipseIn: CGRect(x: x - radius, y: y - radius, width: radius * 2, height: radius * 2))
        context.stroke(ring, with: .color(Self.rgb(255, 255, 255, 150 - Double(age) * 13)), lineWidth: 4)
    }

    // MARK: Shapes

    private func shadow(_ x: Double, _ y: Double, _ width: Double, _ height: Double) {
        oval(x - width, y - height, x + width, y + height, Self.shade)
    }

    private func circle(_ x: Double, _ y: Double, _ radius: Double, _ color: Color) {
        oval(x - radius, y - radius, x + radius, y + radius, color)
    }

    private func oval(_ left: Double, _ top: Double, _ right: Double, _ bottom: Double, _ color: Color) {
        context.fill(Path(ellipseIn: CGRect(x: left, y: top, width: right - left, height: bottom - top)), with: .color(color))
    }

    private func line(_ x1: Double, _ y1: Double, _ x2: Double, _ y2: Double, _ width: Double, _ color: Color) {
        var path = Path()
        path.move(to: CGPoint(x: x1, y: y1))
        path.addLine(to: CGPoint(x: x2, y: y2))
        context.stroke(path, with: .color(color), lineWidth: width)
    }

    private func box(
        _ left: Double, _ top: Double, _ right: Double, _ bottom: Double, _ radius: Double, _ color: Color
    ) {
        let rect = CGRect(x: left, y: top, width: max(right - left, 0), height: max(bottom - top, 0))
        let corner = min(radius, Double(min(rect.width, rect.height)) / 2)
        context.fill(Path(roundedRect: rect, cornerRadius: corner, style: .circular), with: .color(color))
    }
}

/// The scene of one game, cropped to fill a card.
struct ArcadeArtwork: View {
    let game: ArcadeGame

    var body: some View {
        Canvas { context, size in
            let scale = max(size.width / 1_000, size.height / 520)
            context.translateBy(x: (size.width - 1_000 * scale) / 2, y: (size.height - 520 * scale) / 2)
            context.scaleBy(x: scale, y: scale)
            ArcadeScene(context: context).preview(game)
        }
        .clipped()
        .accessibilityHidden(true)
    }
}
