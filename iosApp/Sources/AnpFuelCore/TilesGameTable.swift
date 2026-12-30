import Foundation

/// B-BR-GAME-07: the approved page of 2048 in units of a table 412 wide. Every y counts from the top of the title.
public enum TilesTable {
    /// The part of the lettering. Without it everything below goes up by this height.
    public static let title: Float = 91

    /// From the air above the line of instruction to the air below the tray.
    public static let board: Float = 484

    public static let letteringY: Float = 51
    public static let letteringHeight: Float = 50
    public static let letteringSize: Float = 46
    public static let lineY: Float = 103
    public static let lineSize: Float = 17

    /// The picture of the tray is as wide as the table and has the frame, the empty places and the shadow.
    public static let trayPictureY: Float = 157
    public static let trayPictureHeight: Float = 440
    public static let trayX: Float = 14
    public static let trayY: Float = 169
    public static let traySize: Float = 384

    /// The picture of a plate is larger than its place of 91 units, because it has the shadow.
    public static let plateSize: Float = 98.6
    public static let numberRise: Float = 3
    private static let place: Float = 91
    private static let firstPlate: Float = 10 - (plateSize - place) / 2

    /// How far a finger goes, anywhere on the table, before it is a move.
    public static let shortestSwipe: Float = 24

    public static func plateX(_ cell: Int) -> Float { trayX + firstPlate + Float(cell % TilesRules.side) * place }

    public static func plateY(_ cell: Int) -> Float { trayY + firstPlate + Float(cell / TilesRules.side) * place }

    public static func numberSize(_ value: Int) -> Float {
        switch value {
        case ..<100: return 46
        case ..<1_000: return 35
        case ..<10_000: return 28
        case ..<100_000: return 22
        default: return 18
        }
    }

    /// The lettering has more air before a 1, so such a number goes a little to the left.
    public static func numberShift(_ value: Int) -> Float { String(value).hasPrefix("1") ? -2.5 : -0.5 }

    /// The move of a finger that went this far, or nil while it is short or exactly diagonal.
    public static func swipe(_ dx: Float, _ dy: Float) -> TilesMove? {
        if max(abs(dx), abs(dy)) < shortestSwipe || abs(dx) == abs(dy) { return nil }
        if abs(dx) > abs(dy) { return dx > 0 ? .right : .left }
        return dy > 0 ? .down : .up
    }
}
