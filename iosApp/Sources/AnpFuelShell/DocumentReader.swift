import SwiftUI
import AnpFuelCore

/// This view only reads the bundled edition. It has no reference to consent state.
struct DocumentReader: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    let article: PublishedDocuments.Article

    var body: some View {
        NavigationStack {
            ScrollViewReader { reader in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 14) {
                        ForEach(article.blocks.indices, id: \.self) { index in
                            block(article.blocks[index])
                                .fixedSize(horizontal: false, vertical: true)
                                .id(index)
                        }
                    }
                    .textSelection(.enabled)
                    .environment(\.openURL, OpenURLAction { url in
                        guard let index = article.blocks.firstIndex(where: { $0.anchor == url }) else {
                            return .systemAction
                        }
                        reader.scrollTo(index, anchor: .top)
                        return .handled
                    })
                    .frame(maxWidth: 650, alignment: .leading)
                    .padding(20)
                }
                .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button { dismiss() } label: {
                            Image(systemName: "xmark")
                        }
                        .accessibilityLabel(String(localized: "android.feed_close"))
                        .accessibilityIdentifier("terms.reader.close")
                    }
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        Menu {
                            ForEach(article.blocks.indices, id: \.self) { index in
                                if article.blocks[index].kind == .h2 {
                                    Button(article.blocks[index].text) { reader.scrollTo(index, anchor: .top) }
                                }
                            }
                        } label: {
                            Image(systemName: "list.bullet")
                        }
                        .accessibilityLabel(String(localized: "terms.contents"))
                        Link(destination: article.website) {
                            Image(systemName: "safari")
                        }
                        .accessibilityLabel(String(localized: "terms.website"))
                    }
                }
            }
        }
        .tint(AbastevoTheme.accent(scheme))
    }

    @ViewBuilder private func block(_ item: PublishedDocuments.Block) -> some View {
        switch item.kind {
        case .h1:
            Text(verbatim: item.text)
                .font(.title.bold())
                .accessibilityAddTraits(.isHeader)
        case .h2:
            Text(verbatim: item.text)
                .font(.title2.bold())
                .padding(.top, 10)
                .accessibilityAddTraits(.isHeader)
        case .dt:
            Text(verbatim: item.text)
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
        case .li:
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "smallcircle.filled.circle.fill")
                    .font(.caption2)
                    .foregroundStyle(AbastevoTheme.accent(scheme))
                    .accessibilityHidden(true)
                Text(linkedText(item))
            }
        case .p, .dd:
            Text(linkedText(item))
        }
    }

    private func linkedText(_ item: PublishedDocuments.Block) -> AttributedString {
        var text = AttributedString(item.text)
        for link in item.links {
            if let source = link.range(in: item.text),
               let range = Range(source, in: text) {
                text[range].link = link.url
                text[range].underlineStyle = .single
            }
        }
        return text
    }
}
