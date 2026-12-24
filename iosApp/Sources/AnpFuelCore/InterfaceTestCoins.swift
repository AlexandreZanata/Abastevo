#if DEBUG && targetEnvironment(simulator)
import Foundation

/// Abastevo Coins for the interface tests: invented people around the invented stations, and no server.
extension InterfaceTestData {
    /// With `argument`, the program is on and the person takes part.
    static let coinsArgument = "-AbastevoInterfaceTestCoins"
    /// The program is on and the person did not join yet.
    static let coinsInviteArgument = "-AbastevoInterfaceTestCoinsInvite"
    /// The program is off and the person has a wallet in it.
    static let coinsPausedArgument = "-AbastevoInterfaceTestCoinsPaused"

    /// The program is on and the person already took prices to all stations of the day.
    static let coinsFullDayArgument = "-AbastevoInterfaceTestCoinsFullDay"

    /// Nil leaves the app without the program.
    @MainActor
    public static func coins(arguments: [String] = ProcessInfo.processInfo.arguments, now: Date = Date()) -> InMemoryCoins? {
        let invites = arguments.contains(coinsInviteArgument)
        let isPaused = arguments.contains(coinsPausedArgument)
        let isFull = arguments.contains(coinsFullDayArgument)
        guard arguments.contains(argument), invites || isPaused || isFull || arguments.contains(coinsArgument) else { return nil }
        let example = InMemoryCoins(now: now)
        example.missions = [(1, 350.0, 9), (2, 1_200.0, 12), (3, 2_100.0, nil)].compactMap { number, meters, days in
            place("00000000-0000-4000-8000-00000000000\(number)").map { station in
                CommunityMission(
                    stationId: station.id, stationName: station.name, latitude: station.latitude, longitude: station.longitude,
                    distanceMeters: meters, lastPriceOn: days.map { CoinDay(now - Double($0) * 86_400) }
                )
            }
        }
        example.enabled = !isPaused
        if isFull { example.limits.dayVisits = example.limits.dayLimit }
        if invites {
            example.membership = CoinsMembership(joined: false)
            example.balance = 0
            example.pendingCoins = 0
            example.visits = []
            example.ledger = []
        } else {
            example.balance = 120
        }
        example.standing.guardianOf = place("00000000-0000-4000-8000-000000000001").map {
            [OwnGuardianship(stationId: $0.id, stationName: $0.name, days: 4)]
        } ?? []
        example.guardian = (try? CommunityDriver(alias: "aaaa-bbbb-0001", contributions: 18, hasPhoto: false, publicName: "Ana Modelo"))
            .map { StationGuardian(driver: $0, days: 4) }
        return example
    }
}
#endif
