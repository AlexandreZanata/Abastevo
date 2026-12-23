import Foundation

/// Who has to act after a decision of the company (B-BR-EMP-781, Android `ReviewNextStep`). Only a decision that the company
/// gave reaches it; a delivery receipt never does. `canCorrect` says whether this screen offers the correction now.
public enum EnterpriseReviewNextStep: Equatable, Sendable {
    case company
    case author
    case tripAuthor
    case blocked
    case closed
    case approved

    public static func of(_ state: EnterpriseTripAuthorReview.State, canCorrect: Bool) -> EnterpriseReviewNextStep? {
        switch state {
        case .submitted, .inReview: return .company
        case .returned: return canCorrect ? .tripAuthor : .blocked
        case .rejected: return .closed
        case .approved: return .approved
        }
    }

    public static func of(_ state: EnterpriseExpenseAuthorReview.State, canCorrect: Bool) -> EnterpriseReviewNextStep? {
        switch state {
        case .submitted, .inReview: return .company
        case .returned: return canCorrect ? .author : .blocked
        case .rejected: return .closed
        case .approved: return .approved
        }
    }

    public static func of(_ state: EnterpriseFuelingAuthorReview.State, canCorrect: Bool) -> EnterpriseReviewNextStep? {
        switch state {
        case .submitted, .inReview: return .company
        case .returned: return canCorrect ? .author : .blocked
        case .rejected: return .closed
        case .approved: return .approved
        case .cancelled: return nil
        }
    }
}
