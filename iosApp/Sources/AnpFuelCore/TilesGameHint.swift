import Foundation

/// The hint of 2048: tries the moves and the plates that can enter after them, and keeps the best average.
enum TilesHint {
    /// Shared out between the branches, so few empty places are searched deeper. At most four times this many boards are judged.
    private static let work = 1_000

    /// Below any judged board, and small enough for the sums in 32 bits.
    private static let lost = -2_000_000

    static func best(_ board: [Int]) -> TilesMove? {
        var best: (move: TilesMove, worth: Int)?
        for move in TilesMove.allCases where TilesRules.canMove(board, move) {
            let worth = worthOf(board, move, work / 4)
            if worth > best?.worth ?? .min { best = (move, worth) }
        }
        return best?.move
    }

    /// The average over every plate that can enter after `move`.
    private static func worthOf(_ board: [Int], _ move: TilesMove, _ work: Int) -> Int {
        var next = board
        guard TilesRules.slide(&next, move) >= 0 else { return lost }
        var empty = 0
        for value in next where value == 0 { empty += 1 }
        let share = work / (2 * empty)
        if share == 0 { return judge(next) }
        var sum = 0
        for cell in 0..<TilesRules.cells where next[cell] == 0 {
            next[cell] = 2
            let two = bestWorth(next, share)
            next[cell] = 4
            let four = bestWorth(next, share)
            next[cell] = 0
            sum += (9 * two + four) / 10
        }
        return sum / empty
    }

    private static func bestWorth(_ board: [Int], _ work: Int) -> Int {
        var best = lost
        for move in TilesMove.allCases { best = max(best, worthOf(board, move, work / 4)) }
        return best
    }

    private static func judge(_ board: [Int]) -> Int {
        var worth = 0
        for i in 0..<TilesRules.side { worth += judgeLine(board, i * TilesRules.side, 1) + judgeLine(board, i, TilesRules.side) }
        return worth
    }

    /// Good lines have room, equal neighbours, few large plates and values that only rise or only fall.
    private static func judgeLine(_ board: [Int], _ start: Int, _ step: Int) -> Int {
        var worth = 0
        var rises = 0
        var falls = 0
        var before = 0
        for i in 0..<TilesRules.side {
            let value = board[start + i * step]
            let rank = value == 0 ? 0 : value.trailingZeroBitCount
            if rank == 0 { worth += 6 }
            worth -= rank * rank * rank
            if i > 0 {
                if rank != 0 && rank == before { worth += 15 }
                let change = rank * rank * rank * rank - before * before * before * before
                if change > 0 { rises += change } else { falls -= change }
            }
            before = rank
        }
        return worth - min(rises, falls)
    }
}
