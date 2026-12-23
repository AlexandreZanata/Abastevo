import AnpFuelCore
import SwiftUI

/// The people who build the app: commits on GitHub and the public profiles. Anonymous reads only; the private owner
/// client is never used here.
@MainActor
public struct ContributorsSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @State private var stats: GitHubContributorStats?
    @State private var items: [PublicContributor] = []
    @State private var cursor: String?
    @State private var consumed = Set<String>()
    @State private var loading = true
    @State private var paging = false
    @State private var failure: String?
    @State private var generation = UUID()
    @State private var task: Task<Void, Never>?

    private struct Context: Equatable {
        let origin: String
        let offline: Bool
    }

    private var context: Context {
        Context(origin: viewModel.snapshot.apiEnvironment.origin, offline: viewModel.isOfflineSimulation)
    }

    public var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                ContributorsHero()
                    .gesture(DragGesture(minimumDistance: 20).onEnded { drag in
                        if drag.translation.height > 80 { dismiss() }
                    })
                sheet
            }
            .background(HeroLook.contributors.start.ignoresSafeArea())
            .navigationTitle(String(localized: "android.contributors_screen_title"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(ContributorsHero.barFill, for: .navigationBar)
            .toolbarBackground(.visible, for: .navigationBar)
            .toolbarColorScheme(.dark, for: .navigationBar)
            .toolbar { barItems }
            .onAppear { if items.isEmpty && stats == nil { read(reset: true) } }
            .onChange(of: context) { _, _ in read(reset: true) }
        }
        .onDisappear {
            generation = UUID()
            task?.cancel()
        }
    }

    @ToolbarContentBuilder
    private var barItems: some ToolbarContent {
        // Android's handle takes the place of the title, which starts the list below.
        ToolbarItem(placement: .principal) {
            Capsule().fill(Color.white.opacity(0.65)).frame(width: 38, height: 4).accessibilityHidden(true)
        }
        ToolbarItem(placement: .primaryAction) {
            Button { dismiss() } label: {
                AbIcon("close", size: 18)
                    .foregroundStyle(.white)
                    .frame(width: 36, height: 36)
                    .background(Color.white.opacity(0.16), in: Circle())
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(String(localized: "android.feed_close"))
        }
    }

    private var sheet: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if loading {
                    SkeletonGroup {
                        SkeletonBlock(width: 200, height: 22)
                        SkeletonCard(height: 72)
                        SkeletonCard(height: 72)
                    }
                } else if let failure, items.isEmpty, stats == nil {
                    notice(failure).padding(.vertical, 80)
                } else {
                    credits
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(20)
        }
        .refreshable {
            read(reset: true)
            await task?.value
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(AbastevoTheme.cardBackground(scheme))
        .clipShape(UnevenRoundedRectangle(topLeadingRadius: 24, topTrailingRadius: 24, style: .continuous))
        .ignoresSafeArea(edges: .bottom)
    }

    @ViewBuilder
    private var credits: some View {
        let credits = ContributorCredits(stats: stats, profiles: items)
        VStack(alignment: .leading, spacing: 4) {
            Text(String(localized: "android.contributors_screen_title"))
                .font(.display(21, .extraBold))
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .accessibilityAddTraits(.isHeader)
            if credits.totalCommits > 0 {
                Text(String(format: String(localized: "android.contributors_total_commits"), credits.totalCommits.formatted()))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .padding(.bottom, 12)
        ForEach(credits.rows) { row in
            GitHubContributorRow(row: row)
            ContributorDivider()
        }
        LongRows(spacing: 0) {
            ForEach(credits.profiles.indices, id: \.self) { index in
                CommunityContributorRow(item: credits.profiles[index])
                ContributorDivider()
            }
        }
        if let failure {
            notice(failure).padding(.top, 16)
        } else if cursor != nil {
            Button { read(reset: false) } label: {
                if paging { ProgressView() } else { Text(String(localized: "android.contributors_load_more")) }
            }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(paging)
            .padding(.top, 16)
        }
        NavigationLink(String(localized: "android.claim_entry_button")) {
            ContributorSelfView(app: viewModel, editing: false)
        }
        .buttonStyle(.abastevoWideOutlined)
        .padding(.top, 20)
    }

    private func notice(_ text: String) -> some View {
        VStack(spacing: 12) {
            Text(text)
                .font(.bodyLarge)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .multilineTextAlignment(.center)
            Button(String(localized: "android.contributors_retry")) { read(reset: true) }.buttonStyle(.abastevoFilled)
        }
        .frame(maxWidth: .infinity)
    }

    // MARK: - Reads

    private func read(reset: Bool) {
        if !reset, loading || paging || cursor == nil { return }
        task?.cancel()
        let token = UUID()
        generation = token
        let start = context
        if reset {
            stats = nil
            items = []
            consumed = []
            cursor = nil
        }
        let continuation = cursor
        failure = nil
        loading = reset
        paging = !reset
        task = Task {
            defer {
                if generation == token {
                    loading = false
                    paging = false
                }
            }
            do {
                let client = try viewModel.socialReadClient()
                // The numbers are an extra: the profiles still show without them, and they without the profiles.
                async let numbers = Self.numbers(client, wanted: reset)
                let page: Result<ProjectContributorPage, any Error>
                do { page = .success(try await client.projectContributors(cursor: continuation)) } catch { page = .failure(error) }
                let loadedStats = await numbers
                guard !Task.isCancelled, generation == token, context == start else { return }
                if let loadedStats { stats = loadedStats }
                try accept(page.get(), after: continuation)
            } catch {
                guard !Task.isCancelled, generation == token, context == start else { return }
                if !reset || stats == nil { failure = describe(error, offline: start.offline) }
            }
        }
    }

    private static func numbers(_ client: AbastevoHttpClient, wanted: Bool) async -> GitHubContributorStats? {
        guard wanted else { return nil }
        return try? await client.contributorStats()
    }

    private func accept(_ page: ProjectContributorPage, after continuation: String?) throws {
        if let next = page.nextCursor, next == continuation || consumed.contains(next) { throw HttpClientError.invalidJson }
        if let continuation { consumed.insert(continuation) }
        items.append(contentsOf: page.items)
        cursor = page.nextCursor
    }

    private func describe(_ error: any Error, offline: Bool) -> String {
        if let http = error as? HttpClientError, case .httpStatus(let code, _) = http, [400, 401, 403, 404].contains(code) {
            return String(localized: "android.contributors_denied")
        }
        if offline || error as? HttpClientError == .unavailable { return String(localized: "android.contributors_offline") }
        return String(localized: "android.contributors_error")
    }
}

/// The dark top of the page, under a bar with the same colors.
private struct ContributorsHero: View {
    /// The top edge of the hero drawing, so the bar and the drawing read as one surface.
    static var barFill: LinearGradient {
        let look = HeroLook.contributors
        return LinearGradient(
            stops: [
                Gradient.Stop(color: look.start, location: 0),
                Gradient.Stop(color: look.middle, location: look.middleStop),
                Gradient.Stop(color: look.end, location: 1),
            ],
            startPoint: .leading, endPoint: .trailing
        )
    }

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 0) {
                Text(String(localized: "android.contributors_hero_line1")).foregroundStyle(HeroText.main)
                Text(String(localized: "android.contributors_hero_line2")).foregroundStyle(HeroLook.contributors.accent)
            }
            .font(.display(26, .extraBold))
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
            Image(decorative: "ic_contributors_group_3d").resizable().scaledToFit().frame(width: 114, height: 80)
        }
        .padding(.horizontal, 20)
        .padding(.top, 2)
        .padding(.bottom, 22)
        .background { HeroBackground(look: .contributors) }
        .contentShape(Rectangle())
    }
}

private struct ContributorDivider: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Rectangle().fill(AbastevoTheme.divider(scheme).opacity(0.5)).frame(height: 1).accessibilityHidden(true)
    }
}

private enum ContributorColors {
    static func bar(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0x51F898) : Color(hex: 0x0E7A43) }
    static func track(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0x23302A) : Color(hex: 0xE5EAE7) }
    static func pill(_ scheme: ColorScheme) -> Color { scheme == .dark ? Color(hex: 0x262A28) : Color(hex: 0xF1F2F0) }
}

/// Photo, role and share of the commits, with the way to the GitHub page.
private struct GitHubContributorRow: View {
    @Environment(\.colorScheme) private var scheme
    let row: ContributorCredits.Row

    var body: some View {
        HStack(spacing: 14) {
            ContributorPortrait(name: row.name, address: row.avatar)
            VStack(alignment: .leading, spacing: 3) {
                Text(row.name).font(.titleMediumBold).foregroundStyle(AbastevoTheme.primary(scheme))
                Text(role).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                if let commits = row.commits {
                    Text(share(commits)).font(.labelSmall).fontWeight(.semibold).foregroundStyle(ContributorColors.bar(scheme))
                    bar
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
            link
        }
        .padding(.vertical, 14)
    }

    private var role: String {
        switch row.role {
        case .creator: return String(localized: "android.contributors_creator_role")
        case .gitHub: return String(localized: "android.contributors_stats_role_github")
        case .named(let name): return name
        }
    }

    private func share(_ commits: Int) -> String {
        String(
            format: String(localized: "android.contributors_commits_share"), commits.formatted(),
            row.percentage.formatted(.number.precision(.fractionLength(1)))
        )
    }

    private var bar: some View {
        GeometryReader { proxy in
            Capsule()
                .fill(ContributorColors.bar(scheme))
                .frame(width: proxy.size.width * CGFloat(min(1, max(0, row.percentage / 100))))
        }
        .frame(height: 5)
        .background(ContributorColors.track(scheme))
        .clipShape(Capsule())
        .accessibilityHidden(true)
    }

    private var link: some View {
        Link(destination: row.page) {
            HStack(spacing: 6) {
                Image(decorative: "ic_github_mark").renderingMode(.template).resizable().scaledToFit().frame(width: 18, height: 18)
                AbIcon("open_in_new", size: 15)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .frame(minHeight: 38)
            .background(ContributorColors.pill(scheme), in: Capsule())
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(String(format: String(localized: "android.contributors_github_open"), row.name))
    }
}

/// An approved public profile that has no row of its own among the GitHub numbers.
private struct CommunityContributorRow: View {
    @Environment(\.colorScheme) private var scheme
    let item: PublicContributor

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            ContributorPortrait(name: item.displayName, address: GitHubAvatar.address(login: item.githubLogin))
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Text(item.displayName).font(.titleMediumBold)
                    if item.githubLogin != nil {
                        AbIcon("check", size: 16)
                            .foregroundStyle(ContributorColors.bar(scheme))
                            .accessibilityElement()
                            .accessibilityLabel(String(localized: "android.contributors_verified_badge"))
                    }
                }
                if !item.contributorSince.isEmpty {
                    Text(String(format: String(localized: "android.contributors_since"), item.contributorSince))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                roles
                links
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.vertical, 14)
    }

    @ViewBuilder
    private var roles: some View {
        if let roles = item.roles, !roles.isEmpty {
            FlowRow(lineSpacing: 4) {
                ForEach(roles, id: \.self) { role in
                    Text(role)
                        .font(.labelSmall)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 4)
                        .background(ContributorColors.pill(scheme), in: Capsule())
                }
            }
        }
    }

    @ViewBuilder
    private var links: some View {
        let links = (item.links ?? []).filter { $0.safeURL != nil }
        if !links.isEmpty {
            FlowRow {
                ForEach(links.indices, id: \.self) { index in
                    if let url = links[index].safeURL { chip(links[index], url: url) }
                }
            }
        }
    }

    private func chip(_ link: ProjectContributorLink, url: URL) -> some View {
        Link(destination: url) {
            Text(link.handle)
                .font(.labelLarge)
                .padding(.horizontal, 16)
                .frame(minHeight: 32)
                .overlay { Capsule().strokeBorder(AbastevoTheme.outline(scheme)) }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(link.platform + " · " + link.handle)
    }
}
