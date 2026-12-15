import SwiftUI
import AnpFuelCore

// The forum reads as a social feed: posts edge to edge on white with hairlines between them.

extension ForumPublicPost.Kind {
    var label: String {
        switch self {
        case .editorial: return String(localized: "android.forum_kind_editorial")
        case .news: return String(localized: "android.forum_kind_news")
        case .topic: return String(localized: "android.source_badge_community")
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

/// "Name ✓ · 2 h ago" in one line; the name keeps priority over the time.
struct ForumAuthorLine: View {
    @Environment(\.colorScheme) private var scheme
    let author: ForumAuthor
    let publishedAt: String

    var body: some View {
        HStack(spacing: 4) {
            Text(author.name).font(.titleSmall).lineLimit(1)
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
        return min(date, .now).formatted(.relative(presentation: .numeric, unitsStyle: .wide))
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
            ForumAvatar(author: author)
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
                .padding(.leading, -12)
            }
        }
        .padding(.leading, 16)
        .padding(.trailing, 8)
        .padding(.top, 12)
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

    /// A selectable text in a list row measures one line; it has to take the height its width needs.
    private func wrapped(_ text: String) -> some View {
        Text(text).fixedSize(horizontal: false, vertical: true)
    }
}

extension View {
    /// A row of the white forum page, without list chrome.
    func forumRow(_ scheme: ColorScheme) -> some View {
        listRowBackground(AbastevoTheme.cardBackground(scheme))
            .listRowSeparator(.hidden)
            .listRowInsets(EdgeInsets(top: 8, leading: 16, bottom: 8, trailing: 16))
    }
}
