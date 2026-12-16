import AVFoundation
import AnpFuelCore
import QuartzCore
import SwiftUI

/// What one frame shows.
struct ArcadePicture {
    var simulation: any ArcadeSimulation
    var interpolation = 1.0
    var actionAge = 100
    var pickupTick = -100
}

/// The frame is published apart from the phase, so a tick redraws the scene and nothing else.
@MainActor
final class ArcadeScreen: ObservableObject {
    @Published fileprivate(set) var picture: ArcadePicture

    fileprivate init(_ simulation: any ArcadeSimulation) { picture = ArcadePicture(simulation: simulation) }
}

/// B-BR-GME-M04: runs one game from the display's own clock, as Android's `ArcadeView` does.
@MainActor
final class ArcadePlay: ObservableObject {
    let session: ArcadeSession
    let screen: ArcadeScreen
    @Published private(set) var phase = ArcadePhase.ready
    var muted = true {
        didSet { if muted { sounds.stop() } }
    }
    var lowPower = false {
        didSet { link?.preferredFrameRateRange = frameRate }
    }
    private let sounds = ArcadeSounds()
    private var link: CADisplayLink?
    private var lastActionTick = -100
    private var pickupTick = -100

    init(game: ArcadeGame) {
        session = ArcadeSession(game: game, seed: UInt32(truncatingIfNeeded: DispatchTime.now().uptimeNanoseconds))
        screen = ArcadeScreen(session.simulation)
    }

    func start() {
        session.start()
        run()
    }

    func resume() {
        session.resume()
        run()
    }

    func restart() {
        lastActionTick = -100
        pickupTick = -100
        session.restart()
        run()
    }

    /// Leaving the app, the page or the running game always pauses. Only the player resumes it.
    func pause() {
        session.pause()
        stop()
        sounds.stop()
        publish()
    }

    func act(_ action: ArcadeAction) {
        guard session.phase == .running, action != .none else { return }
        session.enqueue(action)
        lastActionTick = session.simulation.tick
        IosHaptics.lightTap()
    }

    private var frameRate: CAFrameRateRange {
        lowPower
            ? CAFrameRateRange(minimum: 15, maximum: 30, preferred: 30)
            : CAFrameRateRange(minimum: 30, maximum: 60, preferred: 60)
    }

    private func run() {
        publish()
        guard session.phase == .running, link == nil else { return }
        // The display link keeps its target alive, so the target holds this game weakly.
        let ticker = ArcadeTicker { [weak self] now in self?.advance(now) ?? false }
        let link = CADisplayLink(target: ticker, selector: #selector(ArcadeTicker.fire(_:)))
        link.preferredFrameRateRange = frameRate
        link.add(to: .main, forMode: .common)
        self.link = link
    }

    private func stop() {
        link?.invalidate()
        link = nil
    }

    private func advance(_ now: Int64) -> Bool {
        let score = session.simulation.score
        session.frame(at: now)
        let scored = session.simulation.score > score
        if scored { pickupTick = session.simulation.tick }
        if !muted {
            if session.phase == .finished {
                sounds.play(.end)
            } else if scored {
                sounds.play(.point)
            }
        }
        if session.phase != .running { stop() }
        publish()
        return session.phase == .running
    }

    private func publish() {
        let running = session.phase == .running
        screen.picture = ArcadePicture(
            simulation: session.simulation, interpolation: running ? session.interpolation : 1,
            actionAge: session.simulation.tick - lastActionTick, pickupTick: pickupTick
        )
        if phase != session.phase { phase = session.phase }
    }
}

@MainActor
private final class ArcadeTicker: NSObject {
    private let action: @MainActor (Int64) -> Bool

    init(action: @escaping @MainActor (Int64) -> Bool) {
        self.action = action
        super.init()
    }

    @objc func fire(_ link: CADisplayLink) {
        if !action(Int64(link.timestamp * 1_000_000_000)) { link.invalidate() }
    }
}

/// Two short synthesized cues, only when the player turned the sound on. They follow the silent switch.
@MainActor
private final class ArcadeSounds {
    enum Cue { case point, end }
    private var players: [Cue: AVAudioPlayer] = [:]

    func play(_ cue: Cue) {
        let session = AVAudioSession.sharedInstance()
        // Voice guidance owns the session while it uses its own category.
        if session.category == .soloAmbient { try? session.setCategory(.ambient) }
        let player = players[cue] ?? Self.player(cue == .point ? [400, 1_200] : [300, 400, 500])
        players[cue] = player
        player?.currentTime = 0
        player?.play()
    }

    func stop() {
        players.values.forEach { $0.stop() }
    }

    private static func player(_ frequencies: [Double]) -> AVAudioPlayer? {
        let player = try? AVAudioPlayer(data: tone(frequencies), fileTypeHint: AVFileType.wav.rawValue)
        player?.volume = 0.25
        return player
    }

    /// 65 ms of mono 16-bit sound in a WAV file.
    private static func tone(_ frequencies: [Double]) -> Data {
        let rate = 22_050
        let count = rate * 65 / 1_000
        var samples = Data()
        for index in 0..<count {
            let time = Double(index) / Double(rate)
            var wave = 0.0
            for frequency in frequencies { wave += sin(2 * Double.pi * frequency * time) }
            let fade = min(1, Double(count - index) / 220)
            let level = wave / Double(frequencies.count) * fade * 16_000
            append(Int16(level), to: &samples)
        }
        var file = Data("RIFF".utf8)
        append(UInt32(36 + samples.count), to: &file)
        file.append(Data("WAVEfmt ".utf8))
        append(UInt32(16), to: &file)
        append(UInt16(1), to: &file)
        append(UInt16(1), to: &file)
        append(UInt32(rate), to: &file)
        append(UInt32(rate * 2), to: &file)
        append(UInt16(2), to: &file)
        append(UInt16(16), to: &file)
        file.append(Data("data".utf8))
        append(UInt32(samples.count), to: &file)
        file.append(samples)
        return file
    }

    private static func append<Value: FixedWidthInteger>(_ value: Value, to data: inout Data) {
        withUnsafeBytes(of: value.littleEndian) { data.append(contentsOf: $0) }
    }
}
