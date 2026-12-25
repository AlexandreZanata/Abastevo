import Foundation

/// Checks what a person typed before it is sent (Android `AccountInput`, B-BR-FORM-01).
///
/// They only spare a round trip and explain the mistake: the server still decides.
public enum AccountInput {
    /// The server's key alphabet leaves out i, l, o, 0 and 1.
    private static let keyAlphabet = Set("abcdefghjkmnpqrstuvwxyz23456789")
    public static let keyLength = 32
    private static let emailLimit = 254
    private static let emailLocalLimit = 64
    private static let emailForbidden = Set(",;:<>()[]\\\"")

    /// A key as the server reads it: case, spaces, dashes and underscores do not matter.
    public static func isAccountKey(_ raw: String) -> Bool {
        let key = raw.lowercased().filter { !$0.isWhitespace && $0 != "-" && $0 != "_" }
        return key.count == keyLength && key.allSatisfy(keyAlphabet.contains)
    }

    public static func isEmail(_ raw: String) -> Bool {
        let address = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let sides = address.split(separator: "@", omittingEmptySubsequences: false)
        guard address.count <= emailLimit, sides.count == 2 else { return false }
        guard !address.contains(where: { $0.isWhitespace || emailForbidden.contains($0) }),
              !address.unicodeScalars.contains(where: { $0.properties.generalCategory == .control }) else { return false }
        let labels = sides[1].split(separator: ".", omittingEmptySubsequences: false)
        return (1...emailLocalLimit).contains(sides[0].count)
            && !sides[0].split(separator: ".", omittingEmptySubsequences: false).contains(where: \.isEmpty)
            && labels.count >= 2
            && !labels.contains { $0.isEmpty || $0.hasPrefix("-") || $0.hasSuffix("-") }
            && (labels.last?.count ?? 0) >= 2
    }
}
