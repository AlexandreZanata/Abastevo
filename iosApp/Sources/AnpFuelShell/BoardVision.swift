import CoreGraphics
import Foundation
import AnpFuelCore
#if canImport(Vision) && canImport(ImageIO)
import ImageIO
import Vision
#if canImport(PhotosUI)
import CoreTransferable
import PhotosUI
import UniformTypeIdentifiers
#endif

/// Reads a price board on the device. Neither the photo nor its text leaves the phone here.
///
/// Up to four readings of one photo, as Android, and it stops when two of them agree: the whole photo, the board alone
/// straightened and enlarged, the whole photo with more contrast, and the board again with smaller digits.
enum BoardVision {
    struct Reading: Sendable {
        let result: FuelBoardOcr.Result
        /// Where the prices are in the photo; the review centers on it.
        let board: LiveBoardZoom.Board?
    }

    private static let maxViewSide = 2_048

    /// A bounded, upright copy of the photo for the review and its reading.
    static func decode(_ data: Data) -> CGImage? {
        guard !data.isEmpty, Int64(data.count) <= PortablePhoto.workingMemoryHypothesisBytes,
              let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        return decode(source)
    }

    static func decode(_ source: CGImageSource) -> CGImage? {
        guard CGImageSourceGetCount(source) == 1,
              let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
              let width = properties[kCGImagePropertyPixelWidth] as? Int,
              let height = properties[kCGImagePropertyPixelHeight] as? Int,
              width > 0, height > 0, width <= 100_000_000 / height else { return nil }
        let longSide = max(width, height)
        let shortSide = min(width, height)
        // Leave one pixel for ImageIO's short-side rounding and bound the size even for a square photo.
        let fit = sqrt(Double(PortablePhoto.maxPixels) * Double(longSide) / Double(shortSide))
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: min(longSide, PortablePhoto.maxEdgePixels, Int(fit) - 1)
        ]
        guard let image = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary),
              Int64(image.width) * Int64(image.height) <= PortablePhoto.maxPixels else { return nil }
        return image
    }

    /// The found board, or the whole photo, reduced to what a small square needs.
    static func thumbnail(_ image: CGImage, board: LiveBoardZoom.Board?) -> CGImage {
        guard let board else { return image }
        let width = Double(image.width)
        let height = Double(image.height)
        let area = CGRect(
            x: board.left * width, y: board.top * height,
            width: (board.right - board.left) * width, height: (board.bottom - board.top) * height
        ).integral
        return image.cropping(to: area) ?? image
    }

    static func recognize(_ image: CGImage) -> Reading {
        let width = image.width
        let height = image.height
        let tokens = scan(image)
        var views = [FuelBoardOcr.associate(tokens: tokens)]
        var frame = FuelBoardFraming.locate(tokens: tokens, width: width, height: height)
        func add(_ view: CGImage?) {
            guard let view, views.count < FuelBoardOcr.maxViews else { return }
            views.append(FuelBoardOcr.associate(tokens: scan(view)))
        }
        if let frame { add(board(image, frame: frame, digits: FuelBoardFraming.targetPriceHeight)) }
        if frame == nil || FuelBoardOcr.needsAnotherView(views), let clear = stretchedGray(image, frame: nil) {
            let clearTokens = scan(clear)
            if views.count < FuelBoardOcr.maxViews { views.append(FuelBoardOcr.associate(tokens: clearTokens)) }
            // A scene too dark for the first reading may show its board only now.
            if frame == nil {
                frame = FuelBoardFraming.locate(tokens: clearTokens, width: width, height: height)
                if let found = frame, let lit = stretchedGray(image, frame: found) {
                    add(board(lit, frame: found, digits: FuelBoardFraming.targetPriceHeight))
                }
            }
        }
        if let frame, FuelBoardOcr.needsAnotherView(views) {
            add(board(image, frame: frame, digits: FuelBoardFraming.compactPriceHeight))
        }
        let place = frame.flatMap { share($0, width: width, height: height) }
        return Reading(result: FuelBoardOcr.reconcile(views), board: place)
    }

    static func share(_ frame: FuelBoardFraming.Frame, width: Int, height: Int) -> LiveBoardZoom.Board? {
        LiveBoardZoom.Board(
            left: Double(frame.left) / Double(width), top: Double(frame.top) / Double(height),
            right: Double(frame.right) / Double(width), bottom: Double(frame.bottom) / Double(height)
        )
    }

    /// The board alone, straightened by the tilt of its text and drawn with digits of a readable height.
    private static func board(_ image: CGImage, frame: FuelBoardFraming.Frame, digits: Int) -> CGImage? {
        let scale = FuelBoardFraming.zoomFor(frame: frame, maxSide: maxViewSide, digitHeight: digits)
        let width = min(max(Int((frame.uprightWidth * scale).rounded(.up)), 1), maxViewSide)
        let height = min(max(Int((frame.uprightHeight * scale).rounded(.up)), 1), maxViewSide)
        guard let context = CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue
        ) else { return nil }
        context.interpolationQuality = .high
        context.setFillColor(gray: 0.5, alpha: 1)
        context.fill(CGRect(x: 0, y: 0, width: width, height: height))
        let centerX = Double(frame.left) + Double(frame.width) / 2
        let centerY = Double(image.height) - (Double(frame.top) + Double(frame.height) / 2)
        context.translateBy(x: CGFloat(width) / 2, y: CGFloat(height) / 2)
        // Core Graphics counts angles upward and the tokens count them downward, so the same sign straightens the text.
        context.rotate(by: CGFloat(frame.angleDegrees * .pi / 180))
        context.scaleBy(x: CGFloat(scale), y: CGFloat(scale))
        context.translateBy(x: CGFloat(-centerX), y: CGFloat(-centerY))
        context.draw(image, in: CGRect(x: 0, y: 0, width: image.width, height: image.height))
        return context.makeImage()
    }

    /// Gray photo whose 2nd to 98th percentiles of light, inside the board when it is known, take the full range.
    private static func stretchedGray(_ image: CGImage, frame: FuelBoardFraming.Frame?) -> CGImage? {
        let width = image.width
        let height = image.height
        guard let context = CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width,
            space: CGColorSpaceCreateDeviceGray(), bitmapInfo: CGImageAlphaInfo.none.rawValue
        ) else { return nil }
        context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
        guard let data = context.data else { return nil }
        let pixels = data.bindMemory(to: UInt8.self, capacity: width * height)
        let columns = max(0, frame?.left ?? 0)..<min(width, frame?.right ?? width)
        let rows = max(0, frame?.top ?? 0)..<min(height, frame?.bottom ?? height)
        guard !columns.isEmpty, !rows.isEmpty else { return nil }
        let step = max(1, max(columns.count, rows.count) / 96)
        var histogram = [Int](repeating: 0, count: 256)
        var count = 0
        for row in stride(from: rows.lowerBound, to: rows.upperBound, by: step) {
            for column in stride(from: columns.lowerBound, to: columns.upperBound, by: step) {
                histogram[Int(pixels[row * width + column])] += 1
                count += 1
            }
        }
        func percentile(_ share: Double) -> Int {
            var seen = 0
            for level in 0..<256 {
                seen += histogram[level]
                if Double(seen) >= Double(count) * share { return level }
            }
            return 255
        }
        let low = percentile(0.02)
        let range = percentile(0.98) - low
        if range >= 16 {
            let levels = (0..<256).map { UInt8(min(max(($0 - low) * 255 / range, 0), 255)) }
            for index in 0..<(width * height) { pixels[index] = levels[Int(pixels[index])] }
        }
        return context.makeImage()
    }

    private static func scan(_ image: CGImage) -> [FuelBoardOcr.Token] {
        scan(VNImageRequestHandler(cgImage: image, options: [:]), width: image.width, height: image.height, live: false)
    }

    /// Vision coordinates have their origin at the bottom left. Use pixel units for angles and row spacing.
    static func scan(_ handler: VNImageRequestHandler, width: Int, height: Int, live: Bool) -> [FuelBoardOcr.Token] {
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = live ? .fast : .accurate
        request.usesLanguageCorrection = false
        if !live { request.recognitionLanguages = ["pt-BR", "en-US"] }
        do {
            try handler.perform([request])
        } catch {
            return []
        }
        let w = Double(width)
        let h = Double(height)
        return (request.results ?? []).prefix(512).compactMap { observation in
            guard let text = observation.topCandidates(1).first?.string, text.count <= 256 else { return nil }
            let rect = observation.boundingBox.intersection(CGRect(x: 0, y: 0, width: 1, height: 1))
            guard !rect.isNull, !rect.isEmpty else { return nil }
            let dx = Double(observation.bottomRight.x - observation.bottomLeft.x) * w
            let dy = Double(observation.bottomLeft.y - observation.bottomRight.y) * h
            return FuelBoardOcr.Token(
                text: text, left: Int(Double(rect.minX) * w), top: Int((1 - Double(rect.maxY)) * h),
                right: Int(Double(rect.maxX) * w), bottom: Int((1 - Double(rect.minY)) * h),
                angle: atan2(dy, dx) * 180 / .pi
            )
        }
    }
}

#if canImport(PhotosUI)
/// A gallery photo, read on this device only. It is never evidence and never sent.
struct LocalBoardPhoto: Transferable, Sendable {
    let image: CGImage

    // Decode a bounded copy while the system-owned file is valid. Never retain an original library file.
    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation<LocalBoardPhoto>(importedContentType: .image) { item in
            guard let source = CGImageSourceCreateWithURL(item.file as CFURL, nil),
                  let image = BoardVision.decode(source) else { throw CocoaError(.fileReadCorruptFile) }
            return LocalBoardPhoto(image: image)
        }
    }
}
#endif
#endif
