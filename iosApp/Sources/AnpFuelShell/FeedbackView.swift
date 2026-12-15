import SwiftUI
import AnpFuelCore

/// Thin iPhone feedback view (P17-T03).
///
/// Renders the same fixed copy as Android `FeedbackDisplay`: 280-scalar
/// counter, floor-truncated agreement line ("No votes", never 0%
/// certainty) and fixed rejection labels. Text is plain `Text` only —
/// HTML is never rendered. No network IO happens here; writes flow
/// through `FeedbackFlow` guards and the transport binding verified on
/// macOS against a synthetic server.
///
/// NOT COMPILED: no Swift/Xcode toolchain on this Linux host. First real
/// simulator/device run happens on macOS (Xcode 26.4); see iosApp/README.md.
public struct FeedbackView: View {
    public let commentsRemaining: Int
    public let agreementText: String
    public let state: FeedbackUiState

    public init(commentsRemaining: Int, agreementText: String, state: FeedbackUiState) {
        self.commentsRemaining = commentsRemaining
        self.agreementText = agreementText
        self.state = state
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(String(localized: "feedback.remaining", defaultValue: "\(commentsRemaining.formatted()) characters left"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
            Text(agreementText)
                .font(.bodyMedium)
            switch state {
            case .disabled:
                Text(String(localized: "feedback.unavailable")).foregroundStyle(.secondary)
            case .signInRequired:
                Text(String(localized: "android.forum_sign_in_to_participate")).font(.titleMedium)
            case .submitting:
                ProgressView()
            case .rejected(let kindLabel, let message):
                Text("\(kindLabel): \(message)").foregroundStyle(.red)
            case .queued(let opId):
                Text(String(localized: "feedback.queued", defaultValue: "Queued \(opId)")).foregroundStyle(.secondary)
            case .saved(let commentId, let revision):
                Text(String(localized: "feedback.saved", defaultValue: "Saved \(commentId), revision \(revision.formatted())"))
            case .voted(let valid, let invalid):
                Text(FeedbackDisplay.agreementLine(valid: valid, invalid: invalid))
            case .voteRemoved:
                Text(String(localized: "feedback.vote_removed"))
            case .reported:
                Text(String(localized: "feedback.reported"))
            case .commentDeleted:
                Text(String(localized: "feedback.deleted"))
            case .idle:
                Text(String(localized: "feedback.invitation")).foregroundStyle(.secondary)
            }
        }
        .padding()
    }
}
