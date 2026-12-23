import SwiftUI
import AnpFuelCore

// The forum reads as a social feed: posts edge to edge on white with hairlines between them.

extension ForumPublicPost.Kind {
    var label: String {
        switch self {
        case .editorial: return String(localized: "android.forum_kind_editorial")
        case .news: return String(localized: "android.forum_kind_news")
        case .topic: return String(localized: "android.forum_kind_topic")
        case .bulletin: return String(localized: "android.forum_kind_bulletin")
        }
    }
}

/// The public name on a post or comment, or the official account.
struct ForumAuthor {
    let name: String
    let official: Bool

    init(post: ForumPublicPost) {
        official = post.kind != .topic
        name = official ? String(localized: "brand.name").capitalized : Self.known(post.publicAlias)
    }

    init(alias: String?) {
        official = false
        name = Self.known(alias)
    }

    private static func known(_ alias: String?) -> String {
        let text = alias?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return text.isEmpty ? String(localized: "android.forum_author_driver") : text
    }

    var initials: String {
        let letters = name.split(whereSeparator: { " _-.".contains($0) }).prefix(2).compactMap(\.first)
        return letters.isEmpty ? "?" : String(letters).uppercased()
    }
}

struct ForumAvatar: View {
    @Environment(\.colorScheme) private var scheme
    let author: ForumAuthor
    var size: CGFloat = 44

    var body: some View {
        Circle()
            .fill(AbastevoTheme.primary(scheme))
            .frame(width: size, height: size)
            .overlay {
                if author.official {
                    AbastevoMark(size: size * 0.6)
                } else {
                    Text(author.initials)
                        .font(size >= 40 ? .titleMediumBold : .labelLarge)
                        .foregroundStyle(AbastevoTheme.onPrimary(scheme))
                        .minimumScaleFactor(0.5)
                        .padding(4)
                }
            }
            .accessibilityHidden(true)
    }
}

/// "Name ✓ · há 2 h" in one line; the name keeps priority over the time.
struct ForumAuthorLine: View {
    @Environment(\.colorScheme) private var scheme
    let author: ForumAuthor
    let publishedAt: String

    var body: some View {
        HStack(spacing: 4) {
            Text(author.name).font(.titleSmallBold).lineLimit(1)
            if author.official {
                AbIcon("verified", size: 16)
                    .accessibilityElement()
                    .accessibilityLabel(String(localized: "android.forum_official_account"))
            }
            if let time = Self.time(publishedAt) {
                Text("· " + time)
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                    .lineLimit(1)
                    .layoutPriority(1)
            }
        }
    }

    /// Relative for a week, then the date.
    private static func time(_ raw: String) -> String? {
        let precise = ISO8601DateFormatter()
        precise.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        guard let date = precise.date(from: raw) ?? ISO8601DateFormatter().date(from: raw) else { return nil }
        guard date.timeIntervalSinceNow > -604_800 else { return date.formatted(date: .abbreviated, time: .omitted) }
        return min(date, .now).formatted(.relative(presentation: .numeric, unitsStyle: .abbreviated))
    }
}

/// "All" plus each category, underlined when selected.
struct ForumCategoryTabs: View {
    @Environment(\.colorScheme) private var scheme
    let categories: [ForumPublicCategory]
    @Binding var selected: String?

    var body: some View {
        VStack(spacing: 0) {
            ScrollViewReader { reader in
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 0) {
                        tab(String(localized: "android.forum_category_all"), code: nil)
                        ForEach(categories) { tab($0.name, code: $0.code) }
                    }
                    .padding(.horizontal, 8)
                }
                .onChange(of: selected) { _, code in withAnimation { reader.scrollTo(code ?? "", anchor: .center) } }
            }
            RowDivider()
        }
        .background(AbastevoTheme.cardBackground(scheme))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(String(localized: "android.forum_topic_category_label"))
    }

    private func tab(_ title: String, code: String?) -> some View {
        let active = selected == code
        return Button { selected = code } label: {
            Text(title)
                .font(.titleSmall)
                .fontWeight(active ? .bold : .medium)
                .foregroundStyle(active ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
                .padding(.horizontal, 16)
                .frame(minHeight: 48)
                .overlay(alignment: .bottom) {
                    if active {
                        UnevenRoundedRectangle(topLeadingRadius: 4, topTrailingRadius: 4)
                            .fill(AbastevoTheme.primary(scheme))
                            .frame(width: 48, height: 4)
                    }
                }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .id(code ?? "")
        .accessibilityAddTraits(active ? .isSelected : [])
    }
}

/// One post of the feed: avatar, author, kind and category, title, excerpt and actions.
struct ForumPostRow<Destination: View>: View {
    @Environment(\.colorScheme) private var scheme
    let post: ForumPublicPost
    let label: String
    @ViewBuilder let destination: () -> Destination

    var body: some View {
        let author = ForumAuthor(post: post)
        HStack(alignment: .top, spacing: 12) {
            // The text beside it names the same page to VoiceOver.
            NavigationLink(destination: destination) { ForumAvatar(author: author) }
                .buttonStyle(.plain)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                NavigationLink(destination: destination) {
                    VStack(alignment: .leading, spacing: 4) {
                        ForumAuthorLine(author: author, publishedAt: post.firstPublishedAt)
                        Text(label).font(.labelMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                        Text(post.title).font(.titleMediumBold).padding(.top, 2)
                        if let excerpt = post.excerpt, !excerpt.isEmpty {
                            Text(excerpt).font(.bodyMedium).lineLimit(4)
                        }
                        if let source = post.source?.name {
                            HStack(spacing: 4) {
                                AbIcon("link", size: 16)
                                Text(source).font(.labelMedium).lineLimit(1)
                            }
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                        }
                    }
                    .foregroundStyle(AbastevoTheme.primary(scheme))
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityElement(children: .combine)
                HStack {
                    if post.commentsEnabled != false {
                        NavigationLink(destination: destination) { ForumActionIcon(name: "chat_bubble_outline") }
                            .buttonStyle(.plain)
                            .accessibilityLabel(String(localized: "android.forum_action_comment"))
                    }
                    Spacer()
                    ForumPublicShare(post: post)
                }
                // The first glyph lines up with the text, not with its touch area.
                .padding(.leading, -12.5)
            }
        }
        .padding(.leading, 16)
        .padding(.trailing, 8)
        .padding(.top, 12)
    }
}

/// A vote with its count. The icon grows when it turns on and the count rolls, so the change reads at a glance.
struct ReactionToggle: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let icon: String
    let outline: String
    let isOn: Bool
    /// False while the server has not said what this account chose.
    var isKnown = true
    let count: Int64
    var activeColor: Color?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                AbIcon(isOn ? icon : outline, size: 19)
                    .scaleEffect(isOn ? 1 : 0.92)
                    .animation(.spring(response: 0.3, dampingFraction: 0.5), value: isOn)
                if count > 0 {
                    Text(count.formatted(.number.notation(.compactName)))
                        .font(.labelMedium)
                        .contentTransition(.numericText(value: Double(count)))
                        .animation(.snappy, value: count)
                }
            }
            .foregroundStyle(isOn ? activeColor ?? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
            .padding(.horizontal, 8)
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .accessibilityLabel(title)
        .accessibilityValue(value)
        .accessibilityAddTraits(isOn ? .isSelected : [])
    }

    private var value: String {
        let choice = isOn ? String(localized: "android.forum_reaction_on") : String(localized: "android.forum_reaction_off")
        return isKnown ? choice + ", " + count.formatted() : count.formatted()
    }
}

/// Icon of the post and comment action rows, with an optional count.
struct ForumActionIcon: View {
    @Environment(\.colorScheme) private var scheme
    let name: String
    var count: Int64?
    var tint: Color?

    var body: some View {
        HStack(spacing: 6) {
            AbIcon(name, size: 19)
            if let count, count > 0 { Text(count.formatted(.number.notation(.compactName))).font(.labelMedium) }
        }
        .foregroundStyle(tint ?? AbastevoTheme.muted(scheme))
        .frame(minWidth: 44, minHeight: 44)
        .contentShape(Rectangle())
    }
}

struct ForumPublicShare: View {
    let post: ForumPublicPost

    var body: some View {
        ShareLink(item: post.shareText(forumName: String(localized: "android.forum_screen_title"))) {
            ForumActionIcon(name: "share_outlined")
        }
        .buttonStyle(.borderless)
        .accessibilityLabel(String(localized: "android.forum_action_share"))
        .accessibilityHint(Text(verbatim: post.title))
    }
}

/// A plain-text body: a short line without final punctuation reads as a heading and "- " lines as bullets.
/// The text itself never changes.
struct ForumBodyText: View {
    private enum Block {
        case heading(String)
        case paragraph(String)
        case bullets([String])
    }

    let text: String

    private var blocks: [Block] {
        var groups: [[String]] = [[]]
        for line in text.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n") {
            let line = line.trimmingCharacters(in: .whitespaces)
            if line.isEmpty { groups.append([]) } else { groups[groups.count - 1].append(line) }
        }
        return groups.filter { !$0.isEmpty }.map { lines in
            if lines.allSatisfy({ $0.hasPrefix("- ") }) {
                return .bullets(lines.map { String($0.dropFirst(2)).trimmingCharacters(in: .whitespaces) })
            }
            let block = lines.joined(separator: "\n")
            if lines.count == 1, block.count <= 80, let last = block.last, !".:;,!?…".contains(last) { return .heading(block) }
            return .paragraph(block)
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                switch block {
                case .heading(let text):
                    wrapped(text).font(.titleMediumBold).padding(.top, 8).accessibilityAddTraits(.isHeader)
                case .paragraph(let text):
                    wrapped(text).font(.bodyLarge)
                case .bullets(let items):
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                            HStack(alignment: .firstTextBaseline, spacing: 10) {
                                Text(verbatim: "•")
                                wrapped(item)
                            }
                        }
                    }
                    .font(.bodyLarge)
                }
            }
        }
        .textSelection(.enabled)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// A selectable text may measure one line; it has to take the height its width needs.
    private func wrapped(_ text: String) -> some View {
        Text(text).fixedSize(horizontal: false, vertical: true)
    }
}

/// Where a price bulletin comes from: method, fuel, survey periods and samples.
struct ForumBulletinCard: View {
    let bulletin: ForumBulletinProvenance
    let isCorrection: Bool

    var body: some View {
        FormCard(spacing: 6) {
            Text(String(localized: "android.forum_bulletin_provenance_title"))
                .font(.titleSmall)
                .accessibilityAddTraits(.isHeader)
            if isCorrection {
                Text(String(localized: "android.forum_bulletin_correction_notice")).font(.labelMedium)
            }
            Group {
                Text(text(String(localized: "android.forum_bulletin_methodology"), bulletin.methodologyVersion, bulletin.templateVersion))
                Text(text(
                    String(localized: "android.forum_bulletin_fuel_unit"),
                    FuelProduct.fromWireCode(bulletin.fuel)?.localizedName ?? bulletin.fuel, unit
                ))
                Text(text(
                    String(localized: "android.forum_bulletin_current_period"),
                    QualityDisplay.date(bulletin.current.surveyStart), QualityDisplay.date(bulletin.current.surveyEnd)
                ))
                Text(text(
                    String(localized: "android.forum_bulletin_previous_period"),
                    QualityDisplay.date(bulletin.previous.surveyStart), QualityDisplay.date(bulletin.previous.surveyEnd)
                ))
                Text(sample(String(localized: "android.forum_bulletin_current_sample"), bulletin.current))
                Text(sample(String(localized: "android.forum_bulletin_previous_sample"), bulletin.previous))
            }
            .font(.bodySmall)
        }
    }

    private var unit: String {
        switch bulletin.unit {
        case "M3": return "m³"
        case "KG_13": return "13 kg"
        default: return bulletin.unit
        }
    }

    private func text(_ format: String, _ first: String, _ second: String) -> String {
        String(format: format, locale: Locale.current, first, second)
    }

    private func sample(_ format: String, _ revision: ForumBulletinProvenance.Revision) -> String {
        String(
            format: format, locale: Locale.current,
            revision.observationCount, revision.sampledStations, revision.sourceStations
        )
    }
}

/// Opens the source after saying which site it is. Anything that is not a plain HTTPS address is refused.
struct ForumSourceButton: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    let source: ForumPublicDetail.Source
    @State private var confirming: URL?
    @State private var isRefused = false

    var body: some View {
        Button(action: open) {
            HStack(spacing: 8) {
                AbIcon("open_in_new", size: 20)
                Text(String(format: String(localized: "android.forum_read_source"), URL(string: source.url)?.host() ?? source.url))
            }
        }
        .buttonStyle(.abastevoWideOutlined)
        .alert(
            String(localized: "android.forum_external_link_dialog_title"),
            isPresented: Binding(get: { confirming != nil }, set: { if !$0 { confirming = nil } }), presenting: confirming
        ) { url in
            Button(String(localized: "android.forum_external_link_dialog_confirm")) { openURL(url) }
            Button(String(localized: "android.forum_external_link_dialog_cancel"), role: .cancel) {}
        } message: { url in
            Text(String(
                format: String(localized: "android.forum_external_link_dialog_message"), locale: Locale.current,
                url.host() ?? url.absoluteString
            ))
        }
        if isRefused {
            Text(String(localized: "android.forum_external_link_invalid"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.error(scheme))
        }
    }

    private func open() {
        guard ForumSafeLinks.isAllowedHttpsLink(source.url), let url = URL(string: source.url) else {
            isRefused = true
            return
        }
        confirming = url
    }
}
