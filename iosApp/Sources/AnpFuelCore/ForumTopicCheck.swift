import Foundation

/// The first thing to fix in a topic, in the order of Android's form.
public enum ForumTopicIssue: Equatable, Sendable {
    case titleEmpty, titleTooLong, bodyEmpty, bodyTooLong, categoryMissing, region

    public static func first(title: String, body: String, category: String?, uf: String?, municipality: String) -> Self? {
        let title = title.trimmingCharacters(in: .whitespacesAndNewlines)
        let body = body.trimmingCharacters(in: .whitespacesAndNewlines)
        if title.isEmpty { return .titleEmpty }
        if title.unicodeScalars.count > CommunityWire.maxTopicTitleScalars { return .titleTooLong }
        if body.isEmpty { return .bodyEmpty }
        if body.unicodeScalars.count > CommunityWire.maxTopicBodyScalars { return .bodyTooLong }
        if category?.isEmpty ?? true { return .categoryMissing }
        do {
            let code = try ForumRegionRules.municipality(municipality)
            return ForumRegionRules.issue(uf: uf, municipalityIbge: code) == nil ? nil : .region
        } catch {
            return .region
        }
    }
}
