import Foundation

/// B-BR-GME-M02: the practice rules of Android's `domain/games`, tick by tick. These scores are never a verified ranking.
public enum ArcadeRules {
    public static let version = "mobile-v1"
    public static let ticksPerSecond = 60
    public static let maxTicks = 10_800
    public static let maxEntities = 8
    public static let maxScore = 20_000
}

public enum ArcadeGame: String, CaseIterable, Identifiable, Sendable {
    case flight = "FLIGHT"
    case run = "RUN"

    public var id: String { rawValue }
}

public enum ArcadeAction: Sendable { case none, impulse, left, right, jump, slide }
public enum ArcadeEnd: Sendable { case collision, timeLimit }
public enum ArcadePhase: Sendable { case ready, running, paused, finished }

public protocol ArcadeSimulation {
    var tick: Int { get }
    var score: Int { get }
    var end: ArcadeEnd? { get }
    mutating func step(_ action: ArcadeAction)
}

/// xorshift32 over 32 bits with a logical right shift. Zero starts as 1.
public struct ArcadeRandom {
    private var state: UInt32

    public init(seed: UInt32) { state = seed == 0 ? 1 : seed }

    public mutating func next(_ bound: Int) -> Int {
        precondition(bound > 0)
        state ^= state << 13
        state ^= state >> 17
        state ^= state << 5
        return Int(state) % bound
    }
}

// MARK: - Fuel Flight

public struct FuelFlight: ArcadeSimulation {
    public struct Gate: Equatable {
        public let center: Int
        public fileprivate(set) var x: Int
        public fileprivate(set) var collected = false
        public fileprivate(set) var passed = false
    }

    public static let playerX = 220
    public static let radius = 42

    public private(set) var tick = 0
    public private(set) var score = 0
    public private(set) var end: ArcadeEnd?
    public private(set) var y = 800
    public private(set) var velocity = 0
    public private(set) var gates: [Gate] = []
    private var random: ArcadeRandom

    public init(seed: UInt32) { random = ArcadeRandom(seed: seed) }

    public mutating func step(_ action: ArcadeAction) {
        if end != nil { return }
        tick += 1
        if action == .impulse { velocity = -22 }
        velocity = min(velocity + 2, 30)
        y += velocity
        if tick >= 120, (tick - 120) % 110 == 0, gates.count < ArcadeRules.maxEntities {
            gates.append(Gate(center: 480 + random.next(641), x: 1_120))
        }
        for index in gates.indices { gates[index].x -= 6 }
        // A collision comes before every pickup and pass of the same tick.
        let outside = y - Self.radius <= 0 || y + Self.radius >= 1_500
        if outside || gates.contains(where: { Self.hitsGate(y: y, x: $0.x, center: $0.center) }) {
            end = .collision
            return
        }
        let reach = Self.radius + 28
        for index in gates.indices {
            let gate = gates[index]
            if !gate.collected, abs(gate.x + 65 - Self.playerX) <= reach, abs(y - gate.center) <= reach {
                gates[index].collected = true
                score += 5
            }
            if !gate.passed, gate.x + 130 < Self.playerX - Self.radius {
                gates[index].passed = true
                score += 1
            }
        }
        gates.removeAll { $0.x < -172 }
        if tick == ArcadeRules.maxTicks { end = .timeLimit }
    }

    static func hitsGate(y: Int, x: Int, center: Int) -> Bool {
        guard playerX + radius >= x, playerX - radius <= x + 130 else { return false }
        return y - radius <= center - 240 || y + radius >= center + 240
    }
}

// MARK: - Fuel Run

public struct FuelRun: ArcadeSimulation {
    public enum Kind: CaseIterable, Sendable { case fuel, cone, beam, truck }

    public struct Entity: Equatable {
        public let lane: Int
        public let kind: Kind
        public fileprivate(set) var depth: Int
        public fileprivate(set) var crossed = false
    }

    public private(set) var tick = 0
    public private(set) var score = 0
    public private(set) var end: ArcadeEnd?
    public private(set) var lane = 0
    public private(set) var jumpTicks = 0
    public private(set) var slideTicks = 0
    public private(set) var entities: [Entity] = []
    private var random: ArcadeRandom

    public init(seed: UInt32) { random = ArcadeRandom(seed: seed) }

    public var speed: Int { min(10 + tick / 900, 20) }

    public mutating func step(_ action: ArcadeAction) {
        if end != nil { return }
        tick += 1
        jumpTicks = max(jumpTicks - 1, 0)
        slideTicks = max(slideTicks - 1, 0)
        switch action {
        case .left: lane = max(lane - 1, -1)
        case .right: lane = min(lane + 1, 1)
        case .jump: if jumpTicks == 0, slideTicks == 0 { jumpTicks = 48 }
        case .slide: if jumpTicks == 0, slideTicks == 0 { slideTicks = 36 }
        case .none, .impulse: break
        }
        if tick >= 90, (tick - 90) % 75 == 0, entities.count < ArcadeRules.maxEntities {
            // The lane is drawn before the kind, as on Android.
            let lane = random.next(3) - 1
            entities.append(Entity(lane: lane, kind: Kind.allCases[random.next(4)], depth: 1_800))
        }
        for index in entities.indices { entities[index].depth -= speed }
        if entities.contains(where: hits) {
            end = .collision
            return
        }
        for index in entities.indices where !entities[index].crossed && entities[index].depth <= 80 {
            if entities[index].lane == lane, entities[index].kind == .fuel { score += 5 }
            entities[index].crossed = true
        }
        if tick % 60 == 0 { score += 1 }
        entities.removeAll { $0.depth <= 0 }
        if tick == ArcadeRules.maxTicks { end = .timeLimit }
    }

    private func hits(_ entity: Entity) -> Bool {
        guard !entity.crossed, entity.depth <= 80, entity.lane == lane else { return false }
        switch entity.kind {
        case .fuel: return false
        case .cone: return jumpTicks == 0
        case .beam: return slideTicks == 0
        case .truck: return true
        }
    }
}

// MARK: - Session

/// Turns display times into whole ticks, in nanoseconds × 60 so that no part of a tick is lost.
public struct ArcadeClock {
    private var previous: Int64?
    private var accumulated: Int64 = 0

    public init() {}

    /// Share of the next tick already elapsed, to draw between two ticks.
    public var interpolation: Double { Double(accumulated) / 1_000_000_000 }

    public mutating func reset() {
        previous = nil
        accumulated = 0
    }

    /// Ticks due at this time. A stall owes at most five, and a clock that goes back starts again.
    public mutating func ticks(at now: Int64) -> Int {
        guard now >= 0 else { return 0 }
        let last = previous
        previous = now
        guard let last, now >= last else {
            accumulated = 0
            return 0
        }
        let elapsed = min(now - last, 100_000_000)
        accumulated = min(accumulated + elapsed * Int64(ArcadeRules.ticksPerSecond), 5_000_000_000)
        let due = accumulated / 1_000_000_000
        accumulated %= 1_000_000_000
        return Int(due)
    }
}

/// B-BR-GME-M03: ready, running, paused and finished. Leaving the screen abandons an unfinished game.
public final class ArcadeSession {
    public let game: ArcadeGame
    public private(set) var simulation: any ArcadeSimulation
    public private(set) var phase = ArcadePhase.ready
    private let seed: UInt32
    private var clock = ArcadeClock()
    private var pending = ArcadeAction.none

    public init(game: ArcadeGame, seed: UInt32) {
        self.game = game
        self.seed = seed
        simulation = Self.simulation(game, seed)
    }

    public var interpolation: Double { clock.interpolation }

    public func start() {
        guard phase == .ready else { return }
        clock.reset()
        phase = .running
    }

    public func pause() {
        guard phase == .running else { return }
        phase = .paused
        pending = .none
        clock.reset()
    }

    public func resume() {
        guard phase == .paused else { return }
        clock.reset()
        phase = .running
    }

    public func restart() {
        simulation = Self.simulation(game, seed)
        pending = .none
        clock.reset()
        phase = .running
    }

    /// One action per tick: the first one waits, later ones are dropped.
    public func enqueue(_ action: ArcadeAction) {
        if phase == .running, pending == .none { pending = action }
    }

    public func frame(at now: Int64) {
        guard phase == .running else { return }
        for _ in 0..<clock.ticks(at: now) {
            simulation.step(pending)
            pending = .none
            if simulation.end != nil { phase = .finished }
        }
    }

    private static func simulation(_ game: ArcadeGame, _ seed: UInt32) -> any ArcadeSimulation {
        switch game {
        case .flight: return FuelFlight(seed: seed)
        case .run: return FuelRun(seed: seed)
        }
    }
}

public enum ArcadeInput {
    /// One action per swipe. A short touch never moves the runner.
    public static func swipe(dx: Double, dy: Double, threshold: Double) -> ArcadeAction {
        guard dx.isFinite, dy.isFinite, threshold.isFinite, threshold > 0,
              max(abs(dx), abs(dy)) >= threshold else { return .none }
        if abs(dx) >= abs(dy) { return dx < 0 ? .left : .right }
        return dy < 0 ? .jump : .slide
    }
}

// MARK: - Records

/// Two bounded records and three switches. No history, account or unfinished game is kept.
public struct ArcadeRecords: Codable, Equatable, Sendable {
    public var muted = true
    public var reducedMotion = false
    public var lowPower = false
    private var bests: [String: Int] = [:]

    public init() {}

    public func best(_ game: ArcadeGame) -> Int { Self.sanitize(bests[Self.key(game)] ?? 0) }

    /// Only a finished game with a possible score can raise the record.
    public mutating func record(_ game: ArcadeGame, phase: ArcadePhase, score: Int) {
        guard phase == .finished, (0...ArcadeRules.maxScore).contains(score) else { return }
        bests[Self.key(game)] = max(best(game), score)
    }

    static func sanitize(_ value: Int) -> Int { (0...ArcadeRules.maxScore).contains(value) ? value : 0 }

    /// The record belongs to one version of the rules.
    private static func key(_ game: ArcadeGame) -> String { game.rawValue + "_" + ArcadeRules.version + "_best" }
}
