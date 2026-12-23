import Foundation

/// A public read gets one more attempt after a passing failure, so a busy server receives at most two requests.
/// A write is never repeated: its answer may have been lost after the server applied it.
enum PublicReadRepetition {
    /// A longer `Retry-After` gives the refusal to the screen, which offers "try again".
    static let longestAsked: Int64 = 5
    private static let statuses: Set<Int> = [502, 503, 504]
    /// The random part keeps phones refused together from coming back together.
    private static let backoff = 300...1_500

    /// Milliseconds before the second attempt; nil when the refusal stands.
    static func wait(
        status: Int, retryAfterSeconds: Int64?, random: (ClosedRange<Int>) -> Int = { Int.random(in: $0) }
    ) -> Int? {
        let asked = max(0, retryAfterSeconds ?? 0)
        guard statuses.contains(status), asked <= longestAsked else { return nil }
        return Int(asked) * 1_000 + random(backoff)
    }

    /// Without a network the stored data shows at once; only a connection that broke is tried again.
    static func wait(after error: Error, random: (ClosedRange<Int>) -> Int = { Int.random(in: $0) }) -> Int? {
        guard let code = (error as? URLError)?.code, code == .networkConnectionLost || code == .cannotConnectToHost else { return nil }
        return random(backoff)
    }
}
