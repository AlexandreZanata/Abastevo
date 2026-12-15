import Foundation
import CoreGraphics
import ImageIO

/// B-BR-DRIVER-PHOTO-01. Only a bounded, re-rendered JPEG can be handed to the signed command.
public struct CommunityAvatar: Sendable {
    public static let maxBytes = 512 * 1024
    private static let maxOriginalBytes = 16 * 1024 * 1024
    private static let maxSide = 512
    public let jpeg: Data
    public let quality: Int
    public let score: Double

    private init(jpeg: Data, quality: Int, score: Double) {
        self.jpeg = jpeg
        self.quality = quality
        self.score = score
    }

    /// Read only while the system grants access to the selected file. Never retain its URL or original bytes.
    public static func prepare(file: URL) throws -> CommunityAvatar {
        guard file.isFileURL,
              let size = try file.resourceValues(forKeys: [.fileSizeKey]).fileSize,
              (1...maxOriginalBytes).contains(size) else { throw CommunityWriteError.photoRejected }
        let handle = try FileHandle(forReadingFrom: file)
        defer { try? handle.close() }
        var source = Data()
        while let part = try handle.read(upToCount: 16_384), !part.isEmpty {
            try Task.checkCancellation()
            guard part.count <= maxOriginalBytes - source.count else { throw CommunityWriteError.photoRejected }
            source.append(part)
        }
        guard source.count == size else { throw CommunityWriteError.photoRejected }
        return try optimize(source)
    }

    static func optimize(_ source: Data) throws -> CommunityAvatar {
        guard (1...maxOriginalBytes).contains(source.count) else { throw CommunityWriteError.photoRejected }
        let rendered = try pixels(try thumbnail(source, limit: maxSide))
        for quality in [90, 94, 98, 100] {
            try Task.checkCancellation()
            let raw = NSMutableData()
            guard let destination = CGImageDestinationCreateWithData(raw as CFMutableData, "public.jpeg" as CFString, 1, nil)
            else { throw CommunityWriteError.photoRejected }
            let options: [CFString: Any] = [
                kCGImageDestinationLossyCompressionQuality: Double(quality) / 100,
                kCGImagePropertyJFIFDictionary: [kCGImagePropertyJFIFIsProgressive: false]
            ]
            CGImageDestinationAddImage(destination, rendered.image, options as CFDictionary)
            guard CGImageDestinationFinalize(destination), raw.length <= maxBytes else { continue }
            let jpeg = try stripMetadata(raw as Data)
            let decoded = try pixels(try thumbnail(jpeg, limit: maxSide))
            guard decoded.image.width == rendered.image.width, decoded.image.height == rendered.image.height else {
                throw CommunityWriteError.photoRejected
            }
            let score = try similarity(rendered.bytes, decoded.bytes, width: rendered.image.width, height: rendered.image.height)
            if score >= 0.90 { return CommunityAvatar(jpeg: jpeg, quality: quality, score: score) }
        }
        throw CommunityWriteError.photoRejected
    }

    public static func display(_ jpeg: Data, thumbnail small: Bool) throws -> CGImage {
        try thumbnail(stripMetadata(jpeg), limit: small ? 128 : maxSide)
    }

    private static func thumbnail(_ bytes: Data, limit: Int) throws -> CGImage {
        guard let source = CGImageSourceCreateWithData(bytes as CFData, nil),
              let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
              let width = properties[kCGImagePropertyPixelWidth] as? Int, width > 0,
              let height = properties[kCGImagePropertyPixelHeight] as? Int, height > 0, width <= 100_000_000 / height else {
            throw CommunityWriteError.photoRejected
        }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: min(limit, max(width, height)),
            kCGImageSourceShouldCacheImmediately: true
        ]
        guard let image = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary),
              (1...limit).contains(image.width), (1...limit).contains(image.height) else {
            throw CommunityWriteError.photoRejected
        }
        return image
    }

    private static func pixels(_ input: CGImage) throws -> (image: CGImage, bytes: [UInt8]) {
        let width = input.width
        let height = input.height
        guard let color = CGColorSpace(name: CGColorSpace.sRGB),
              let context = CGContext(
                data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
                space: color, bitmapInfo: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.noneSkipLast.rawValue
              ) else { throw CommunityWriteError.photoRejected }
        let bounds = CGRect(x: 0, y: 0, width: CGFloat(width), height: CGFloat(height))
        context.setFillColor(red: 1, green: 1, blue: 1, alpha: 1)
        context.fill(bounds)
        context.interpolationQuality = .high
        context.draw(input, in: bounds)
        guard let image = context.makeImage(), let data = context.data else { throw CommunityWriteError.photoRejected }
        let samples = UnsafeBufferPointer(start: data.assumingMemoryBound(to: UInt8.self), count: width * height * 4)
        return (image, Array(samples))
    }

    /// Match the server's one baseline frame and one scan. APP and comment segments never reach the network.
    private static func stripMetadata(_ input: Data) throws -> Data {
        let invalid = CommunityWriteError.photoRejected
        guard (4...maxBytes).contains(input.count) else { throw invalid }
        let bytes = [UInt8](input)
        guard bytes[0] == 0xff, bytes[1] == 0xd8 else { throw invalid }
        var output = Data(bytes.prefix(2))
        var index = 2
        var frame = false
        while index + 4 <= bytes.count {
            let start = index
            guard bytes[start] == 0xff else { throw invalid }
            let marker = bytes[start + 1]
            let length = Int(bytes[start + 2]) * 256 + Int(bytes[start + 3])
            index += 2 + length
            guard length >= 2, index <= bytes.count else { throw invalid }
            switch marker {
            case 0xe0...0xef, 0xfe: continue
            case 0xc0:
                guard !frame, length >= 8, bytes[start + 4] == 8,
                      bytes[start + 9] == 1 || bytes[start + 9] == 3 else { throw invalid }
                let height = Int(bytes[start + 5]) * 256 + Int(bytes[start + 6])
                let width = Int(bytes[start + 7]) * 256 + Int(bytes[start + 8])
                guard (1...1024).contains(width), (1...1024).contains(height) else { throw invalid }
                frame = true
            case 0xc4, 0xdb, 0xdd: break
            case 0xda:
                guard frame else { throw invalid }
                while index + 1 < bytes.count {
                    guard bytes[index] == 0xff else { index += 1; continue }
                    let code = bytes[index + 1]
                    index += 2
                    if code == 0xd9 && index == bytes.count {
                        output.append(contentsOf: bytes[start..<index])
                        return output
                    }
                    guard code == 0 || (0xd0...0xd7).contains(code) else { throw invalid }
                }
                throw invalid
            default: throw invalid
            }
            output.append(contentsOf: bytes[start..<index])
        }
        throw invalid
    }

    /// Android DriverPhoto.similarity. Weight every RGB block by its pixel count, including partial edges.
    static func similarity(_ source: [UInt8], _ decoded: [UInt8], width: Int, height: Int) throws -> Double {
        guard (1...maxSide).contains(width), (1...maxSide).contains(height),
              source.count == width * height * 4, decoded.count == source.count else {
            throw CommunityWriteError.photoRejected
        }
        var sum = 0.0
        for y in stride(from: 0, to: height, by: 8) {
            try Task.checkCancellation()
            for x in stride(from: 0, to: width, by: 8) {
                let right = min(x + 8, width)
                let bottom = min(y + 8, height)
                let count = Double((right - x) * (bottom - y))
                for channel in 0..<3 {
                    var a = 0.0, b = 0.0, aa = 0.0, bb = 0.0, ab = 0.0
                    for row in y..<bottom {
                        for column in x..<right {
                            let offset = 4 * (row * width + column) + channel
                            let u = Double(source[offset])
                            let v = Double(decoded[offset])
                            a += u
                            b += v
                            aa += u * u
                            bb += v * v
                            ab += u * v
                        }
                    }
                    a /= count
                    b /= count
                    let luminance = (2 * a * b + 6.5025) / (a * a + b * b + 6.5025)
                    let contrast = (2 * (ab / count - a * b) + 58.5225) /
                        ((aa + bb) / count - a * a - b * b + 58.5225)
                    sum += luminance * contrast * count
                }
            }
        }
        return min(1, max(-1, sum / Double(3 * width * height)))
    }
}
