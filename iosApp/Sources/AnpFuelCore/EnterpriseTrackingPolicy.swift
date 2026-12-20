import Foundation

/// EMP-GPS-002. A dated policy is information for the member, never authority to collect location.
public struct EnterpriseTrackingPolicy: Codable, Equatable, Sendable, CustomStringConvertible {
    public enum Mode: String, Codable, Sendable {
        case off = "OFF", optional = "OPTIONAL", expected = "EXPECTED"
    }

    public let mode: Mode
    public let revision: Int64
    public let noticeVersion: String?
    public let inForceAt: String?
    public let readAtMillis: Int64
    private let membershipId: String
    private let enrollmentId: String

    public var description: String { "EnterpriseTrackingPolicy(redacted)" }

    /// This check also applies to the cached representation when the protected company book reopens.
    public func matches(membershipId: String, enrollmentId: String) -> Bool {
        guard membershipId == self.membershipId, enrollmentId == self.enrollmentId,
              EnterpriseValues.isId(membershipId), EnterpriseValues.isId(enrollmentId),
              readAtMillis > 0, (0...(Int64.max / 2)).contains(revision) else { return false }
        if mode == .off { return noticeVersion == nil && inForceAt == nil }
        guard revision > 0, let noticeVersion, let inForceAt, EnterpriseValues.isCanonicalInstant(inForceAt),
              (1...64).contains(noticeVersion.utf8.count) else { return false }
        return noticeVersion.utf8.enumerated().allSatisfy { index, byte in
            (97...122).contains(byte) || (48...57).contains(byte) ||
            (index > 0 && (byte == 46 || byte == 95 || byte == 45))
        }
    }

    static func parse(_ bytes: Data, readAtMillis: Int64, membershipId: String, enrollmentId: String) throws -> Self {
        guard let fields = try EnterpriseCanonicalJson.parse(bytes).objectValue,
              Set(fields.keys) == ["revision", "policy", "notice_version", "notice_in_force_at", "data_mode"],
              fields["data_mode"] == .text("SYNTHETIC"),
              let raw = fields["revision"]?.integerLexeme, let revision = Int64(raw),
              let name = fields["policy"]?.textValue, let mode = Mode(rawValue: name),
              let version = fields["notice_version"], let instant = fields["notice_in_force_at"],
              version.isNull || version.textValue != nil,
              instant.isNull || instant.textValue != nil else { throw EnterpriseProtocolFailure.invalid }
        let answer = Self(mode: mode, revision: revision, noticeVersion: version.textValue,
                          inForceAt: instant.textValue, readAtMillis: readAtMillis,
                          membershipId: membershipId, enrollmentId: enrollmentId)
        guard answer.matches(membershipId: membershipId, enrollmentId: enrollmentId) else {
            throw EnterpriseProtocolFailure.invalid
        }
        return answer
    }
}
