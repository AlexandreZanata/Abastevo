import SwiftUI
import AnpFuelCore

/// What the person writes in a topic. The public name is fixed when the topic is created.
struct ForumTopicDraftFields: Equatable {
    var title = ""
    var text = ""
    var category: String?
    var uf: String?
    var municipality = ""
    var fuel: ForumFuelProduct?
    var alias = ""

    init() {}

    init(_ draft: ForumTopicDraft) {
        title = draft.title
        text = draft.bodyText
        category = draft.category
        uf = draft.regionUf
        municipality = draft.regionMunicipalityIbge.map { String($0) } ?? ""
        fuel = draft.fuelProduct
    }

    var issue: ForumTopicIssue? {
        ForumTopicIssue.first(title: title, body: text, category: category, uf: uf, municipality: municipality)
    }

    var municipalityCode: Int? {
        do { return try ForumRegionRules.municipality(municipality) } catch { return nil }
    }
}

/// A category chip of the form.
private struct ForumTopicChoice: Identifiable {
    let code: String
    let name: String
    var id: String { code }
}

/// The fields of Android's topic form, shared by a new topic and an edit.
private struct ForumTopicFields: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var fields: ForumTopicDraftFields
    @Binding var issue: ForumTopicIssue?
    let categories: [ForumTopicChoice]
    var showsAlias = true

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            FormField(
                String(localized: "android.forum_topic_title_label"), text: $fields.title,
                prompt: String(localized: "android.forum_topic_title_hint")
            )
            .textInputAutocapitalization(.sentences)
            below(titleProblem, text: fields.title, limit: CommunityWire.maxTopicTitleScalars)
        }
        .onChange(of: fields.title) { _, _ in clear(.titleEmpty, .titleTooLong) }
        chips(
            String(localized: "android.forum_topic_category_label"),
            problem: issue == .categoryMissing ? String(localized: "android.forum_topic_validation_category") : nil
        ) {
            ForEach(categories) { category in
                PillButton(title: category.name, selected: fields.category == category.code) {
                    fields.category = fields.category == category.code ? nil : category.code
                    clear(.categoryMissing)
                }
            }
        }
        VStack(alignment: .leading, spacing: 4) {
            FormField(
                String(localized: "android.forum_topic_body_label"), text: $fields.text,
                prompt: String(localized: "android.forum_topic_body_hint"), axis: .vertical
            )
            .lineLimit(5...15)
            .textInputAutocapitalization(.sentences)
            below(textProblem, text: fields.text, limit: CommunityWire.maxTopicBodyScalars)
        }
        .onChange(of: fields.text) { _, _ in clear(.bodyEmpty, .bodyTooLong) }
        VStack(alignment: .leading, spacing: 4) {
            ForumRegionFields(uf: $fields.uf, municipality: $fields.municipality)
            if issue == .region { problemText(ForumFilterLabels.issue(.municipality)) }
        }
        .onChange(of: fields.municipality + (fields.uf ?? "")) { _, _ in clear(.region) }
        chips(String(localized: "android.forum_topic_fuel_label")) {
            ForEach(ForumFuelProduct.allCases) { fuel in
                PillButton(title: fuel.fuel.localizedName, selected: fields.fuel == fuel) {
                    fields.fuel = fields.fuel == fuel ? nil : fuel
                }
            }
        }
        if showsAlias {
            FormField(
                String(localized: "android.forum_topic_alias_label"), text: $fields.alias,
                prompt: String(localized: "android.forum_topic_alias_hint")
            )
            .textInputAutocapitalization(.words)
        }
    }

    private var titleProblem: String? {
        switch issue {
        case .titleEmpty: return String(localized: "android.forum_topic_validation_title_empty")
        case .titleTooLong: return String(localized: "android.forum_topic_validation_title_too_long")
        default: return nil
        }
    }

    private var textProblem: String? {
        switch issue {
        case .bodyEmpty: return String(localized: "android.forum_topic_validation_body_empty")
        case .bodyTooLong: return String(localized: "android.forum_topic_validation_body_too_long")
        default: return nil
        }
    }

    private func clear(_ solved: ForumTopicIssue...) {
        if let issue, solved.contains(issue) { self.issue = nil }
    }

    private func below(_ problem: String?, text: String, limit: Int) -> some View {
        HStack(alignment: .top, spacing: 8) {
            if let problem { problemText(problem).padding(.leading, 16) }
            TextCounter(text: text, limit: limit, topicFormat: limit == CommunityWire.maxTopicTitleScalars
                        ? String(localized: "android.forum_topic_title_counter")
                        : String(localized: "android.forum_topic_body_counter"))
        }
    }

    private func problemText(_ text: String) -> some View {
        Text(text).font(.bodySmall).foregroundStyle(AbastevoTheme.error(scheme))
    }

    /// One line of chips that scrolls sideways. A second tap takes the choice back.
    private func chips<Chips: View>(
        _ title: String, problem: String? = nil, @ViewBuilder content: () -> Chips
    ) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.labelMedium).foregroundStyle(AbastevoTheme.primary(scheme))
            if let problem { problemText(problem) }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8, content: content)
            }
            .scrollClipDisabled()
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(title)
    }
}

/// What went wrong with a send, in a card with a way to close it.
private struct ForumFormProblem: View {
    @Environment(\.colorScheme) private var scheme
    let text: String
    var retry: (() -> Void)?
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.onErrorContainer(scheme))
            HStack(spacing: 8) {
                if let retry { Button(String(localized: "android.forum_retry"), action: retry) }
                Button(String(localized: "android.forum_external_link_dialog_cancel"), action: close)
            }
            .font(.labelLarge)
            .foregroundStyle(AbastevoTheme.onErrorContainer(scheme))
            .buttonStyle(.plain)
            .frame(minHeight: 44)
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AbastevoTheme.errorContainer(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
    }
}

/// Send button with its waiting state.
private struct ForumSubmitLabel: View {
    let title: String
    let isSending: Bool

    var body: some View {
        if isSending {
            HStack(spacing: 8) {
                ProgressView()
                Text(String(localized: "android.forum_topic_submitting"))
            }
        } else {
            Text(title)
        }
    }
}

/// Starts a topic. The form stays until the server takes it, so a refused text is never lost. Without an account it asks
/// for sign-in and keeps the text.
public struct ForumNewTopicSheetView: View {
    /// The topic of the last press, in the queue that signs and sends it.
    private struct Sent {
        let id: String
        let fields: ForumTopicDraftFields
        let attemptsBefore: Int
    }

    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    let categories: [ForumPublicCategory]
    @State private var loadedCategories: [ForumPublicCategory] = []
    @State private var fields = ForumTopicDraftFields()
    @State private var issue: ForumTopicIssue?
    @State private var failure: String?
    @State private var confirmsDiscard = false
    @State private var showsReceipt = false
    @State private var aliasOffer = ForumAliasOffer()
    @State private var sent: Sent?

    /// The name proposed from the account is not something the person wrote.
    private var hasDraft: Bool {
        var untouched = ForumTopicDraftFields()
        untouched.alias = aliasOffer.offered
        return fields != untouched
    }

    private var progress: ForumTopicProgress? { sent.flatMap { progress(of: $0) } }

    private var isSending: Bool { progress == .sending }

    private var choices: [ForumTopicChoice] {
        (categories.isEmpty ? loadedCategories : categories).map { ForumTopicChoice(code: $0.code, name: $0.name) }
    }

    public var body: some View {
        NavigationStack {
            form
                .rootPageTitle(String(localized: "android.forum_new_topic"))
                .lightsTab(.community)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { if hasDraft { confirmsDiscard = true } else { dismiss() } }
                    }
                }
                .interactiveDismissDisabled(hasDraft)
                .discardDraftAlert(isPresented: $confirmsDiscard) {
                    withdraw()
                    dismiss()
                }
                .forumTopicReceipt(isPresented: $showsReceipt) { dismiss() }
                .onChange(of: progress) { _, reached in follow(reached) }
                .onChange(of: fields) { _, written in
                    // The queue must not send later a text that the person has already changed.
                    if let sent, sent.fields != written { withdraw() }
                }
                .onReceive(viewModel.profileHeader.$publicName) { name in
                    guard sent == nil else { return }
                    fields.alias = aliasOffer.text(replacing: fields.alias, with: name)
                }
                .task(id: viewModel.currentAccountIdOrNil) { await viewModel.profileHeader.open(on: viewModel) }
                .task {
                    guard categories.isEmpty, let client = try? viewModel.socialReadClient(),
                          let loaded = try? await client.fetchForumCategories(), !Task.isCancelled else { return }
                    loadedCategories = loaded
                }
        }
    }

    private var form: some View {
        CardPage(spacing: 16) {
            if let failure { ForumFormProblem(text: failure, close: { self.failure = nil }) }
            ForumTopicFields(fields: $fields, issue: $issue, categories: choices).disabled(isSending)
            Text(String(localized: "forum.moderation_notice"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            Button(action: publish) {
                ForumSubmitLabel(title: String(localized: "android.forum_topic_publish"), isSending: isSending)
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(isSending)
        }
    }

    // MARK: - Sending

    private func queued(_ id: String) -> CommunityOutboxItem? {
        viewModel.identity.items(of: .forumTopic).first { $0.id == id }
    }

    private func progress(of topic: Sent) -> ForumTopicProgress? {
        ForumTopicProgress(
            queued(topic.id), attemptsBefore: topic.attemptsBefore, isDispatching: viewModel.identity.isDispatching
        )
    }

    private func publish() {
        issue = fields.issue
        guard issue == nil, let category = fields.category else { return }
        guard viewModel.currentAccountIdOrNil != nil else {
            askForSignIn()
            return
        }
        failure = nil
        if let held = sent, let item = queued(held.id), ForumTopicProgress.sendsAgain(item, sameText: held.fields == fields) {
            let again = Sent(id: held.id, fields: fields, attemptsBefore: item.attempts)
            sent = again
            viewModel.identity.retryNow(held.id)
            follow(progress(of: again))
            return
        }
        withdraw()
        switch viewModel.publishForumTopic(
            categoryCode: category, title: fields.title, body: fields.text, uf: fields.uf,
            municipalityIbge: fields.municipalityCode, fuel: fields.fuel, alias: fields.alias
        ) {
        case .success(let item):
            let first = Sent(id: item.id, fields: fields, attemptsBefore: 0)
            sent = first
            follow(progress(of: first))
        case .failure(let error):
            failure = error.localizedDescription
        }
    }

    private func follow(_ reached: ForumTopicProgress?) {
        switch reached {
        case .received:
            failure = nil
            showsReceipt = true
        case .signInRequired:
            withdraw()
            askForSignIn()
        case .failed(let problem):
            failure = ForumFeedback.describe(problem)
        case .sending, nil:
            break
        }
    }

    /// The text stays in the form. Publishing after the sign-in is another press, as on Android.
    private func askForSignIn() { viewModel.activeSheet = .auth }

    /// Takes a topic that the server has not accepted out of the queue.
    private func withdraw() {
        guard let topic = sent else { return }
        sent = nil
        if queued(topic.id)?.status != .accepted { viewModel.identity.discard(topic.id) }
    }
}

/// Android `ForumTopicFormViewModel` in edit mode: the owner changes category, title, text, region and fuel
/// at the revision it last read, or deletes the topic. The station link is kept.
@MainActor
struct ForumTopicEditSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let topic: ForumOwnerTopic
    @State private var categories: [ForumPublicCategory] = []
    @State private var fields: ForumTopicDraftFields
    @State private var issue: ForumTopicIssue?
    @State private var confirmsDiscard = false
    @State private var confirmsRemoval = false
    @State private var showsReceipt = false

    init(viewModel: AppStateViewModel, discussion: ForumDiscussionModel, topic: ForumOwnerTopic) {
        self.viewModel = viewModel
        self.discussion = discussion
        self.topic = topic
        _fields = State(initialValue: ForumTopicDraftFields(topic.draft))
    }

    private var isChanged: Bool { fields != ForumTopicDraftFields(topic.draft) }

    private var isLocked: Bool { discussion.isWriting || discussion.pendingNeedsReview }

    /// The saved category stays available even when the public list no longer has it.
    private var choices: [ForumTopicChoice] {
        let known = categories.map { ForumTopicChoice(code: $0.code, name: $0.name) }
        let saved = topic.draft.category
        return known.contains { $0.code == saved } ? known : [ForumTopicChoice(code: saved, name: saved)] + known
    }

    var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                problem
                ForumTopicFields(fields: $fields, issue: $issue, categories: choices, showsAlias: false)
                Text(String(localized: "forum.moderation_notice"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                VStack(spacing: 12) {
                    Button(action: save) {
                        ForumSubmitLabel(
                            title: String(localized: "android.forum_topic_save_changes"), isSending: discussion.isWriting
                        )
                    }
                    .buttonStyle(.abastevoWideFilled)
                    Button(String(localized: "android.forum_delete_topic"), role: .destructive) { confirmsRemoval = true }
                        .buttonStyle(.abastevoWideOutlined)
                }
                .disabled(isLocked)
            }
            .rootPageTitle(String(localized: "android.forum_edit_topic"))
            .lightsTab(.community)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { if isChanged { confirmsDiscard = true } else { dismiss() } }
                }
            }
            .interactiveDismissDisabled(isChanged)
            .discardDraftAlert(isPresented: $confirmsDiscard) { dismiss() }
            .forumTopicReceipt(isPresented: $showsReceipt) {
                discussion.dismissNotice()
                dismiss()
            }
            .alert(String(localized: "android.forum_delete_topic_dialog_title"), isPresented: $confirmsRemoval) {
                Button(String(localized: "android.forum_delete_topic"), role: .destructive, action: remove)
                Button(String(localized: "android.forum_external_link_dialog_cancel"), role: .cancel) {}
            } message: {
                Text(String(localized: "android.forum_delete_topic_dialog_message"))
            }
            .task {
                guard categories.isEmpty, let client = try? viewModel.socialReadClient(),
                      let loaded = try? await client.fetchForumCategories(), !Task.isCancelled else { return }
                categories = loaded
            }
        }
    }

    @ViewBuilder
    private var problem: some View {
        if let notice = discussion.actionNotice {
            if discussion.pendingNeedsReview {
                ForumFormProblem(text: notice, retry: { Task { await discussion.refreshAfterConflict(viewModel) } }, close: { dismiss() })
            } else {
                ForumFormProblem(text: notice, close: { discussion.dismissNotice() })
            }
        }
    }

    private func save() {
        issue = fields.issue
        guard issue == nil, let category = fields.category else { return }
        let draft = ForumTopicDraft(
            category: category, title: fields.title, bodyText: fields.text, regionUf: fields.uf,
            regionMunicipalityIbge: fields.municipalityCode, fuelProduct: fields.fuel, stationId: topic.draft.stationId
        )
        Task {
            guard await discussion.editTopic(draft, host: viewModel) else { return }
            if discussion.receipt == nil { dismiss() } else { showsReceipt = true }
        }
    }

    private func remove() {
        Task { if await discussion.removeTopic(host: viewModel) { dismiss() } }
    }
}

extension View {
    /// Asks before a topic with unsaved text is closed.
    func discardDraftAlert(isPresented: Binding<Bool>, discard: @escaping () -> Void) -> some View {
        alert(String(localized: "android.forum_topic_discard_dialog_title"), isPresented: isPresented) {
            Button(String(localized: "android.forum_topic_discard_confirm"), role: .destructive, action: discard)
            Button(String(localized: "android.forum_topic_discard_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "android.forum_topic_discard_dialog_message"))
        }
    }

    /// Says that a topic waits for moderation before it appears.
    func forumTopicReceipt(isPresented: Binding<Bool>, close: @escaping () -> Void) -> some View {
        alert(String(localized: "android.forum_detail_title"), isPresented: isPresented) {
            Button(String(localized: "android.feed_close"), role: .cancel, action: close)
        } message: {
            Text(String(localized: "android.forum_topic_pending_receipt"))
        }
    }
}
