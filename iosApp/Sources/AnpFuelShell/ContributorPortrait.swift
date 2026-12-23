import AnpFuelCore
import CoreGraphics
import Foundation
import ImageIO
import SwiftUI

/// The last photos read from GitHub, kept in memory only.
@MainActor
private final class ContributorPhotos {
    static let shared = ContributorPhotos()
    private static let limit = 24
    private var photos: [URL: CGImage] = [:]
    private var order: [URL] = []

    func cached(_ address: URL) -> CGImage? { photos[address] }

    func photo(_ address: URL) async -> CGImage? {
        if let known = photos[address] { return known }
        guard let data = try? await GitHubAvatar.load(address), !Task.isCancelled, let image = Self.decode(data) else { return nil }
        if photos[address] == nil { order.append(address) }
        photos[address] = image
        while order.count > Self.limit { photos[order.removeFirst()] = nil }
        return image
    }

    /// At most the size the page draws, whatever the file says.
    private static func decode(_ data: Data) -> CGImage? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: 160,
        ]
        return CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary)
    }
}

/// GitHub photo in a circle. The initials stay while it loads and when there is none.
struct ContributorPortrait: View {
    let name: String
    let address: URL?
    var size: CGFloat = 50
    @State private var photo: CGImage?

    var body: some View {
        ZStack {
            Color(hex: 0x0A2E1E)
            if let photo {
                Image(decorative: photo, scale: 1).resizable().scaledToFill()
            } else {
                Text(GitHubAvatar.initials(name))
                    .font(.titleMediumBold)
                    .foregroundStyle(Color(hex: 0x51F898))
                    .minimumScaleFactor(0.5)
                    .padding(4)
            }
        }
        .frame(width: size, height: size)
        .clipShape(Circle())
        .accessibilityHidden(true)
        .task(id: address) {
            photo = address.flatMap { ContributorPhotos.shared.cached($0) }
            guard photo == nil, let address else { return }
            let loaded = await ContributorPhotos.shared.photo(address)
            if !Task.isCancelled { photo = loaded }
        }
    }
}
