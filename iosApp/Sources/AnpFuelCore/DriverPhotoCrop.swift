import Foundation

/// B-BR-DRIVER-PHOTO-05. Fractional pan is relative to the available travel on each axis.
public struct DriverPhotoCrop: Sendable, Equatable {
    private let width: Double
    private let height: Double
    public private(set) var zoom = 1.0
    public private(set) var panX = 0.0
    public private(set) var panY = 0.0

    public init?(width: Int, height: Int) {
        guard width > 0, height > 0 else { return nil }
        self.width = Double(width)
        self.height = Double(height)
    }

    func matches(width: Int, height: Int) -> Bool {
        self.width == Double(width) && self.height == Double(height)
    }

    public var maxZoom: Double { min(4, max(1, min(width, height) / 128)) }
    private var side: Double { min(width, height) / zoom }

    public var pixels: CGRect {
        let size = side.rounded()
        let x = ((width - size) / 2 * (1 + panX)).rounded()
        let y = ((height - size) / 2 * (1 + panY)).rounded()
        return CGRect(x: x, y: y, width: size, height: size)
    }

    public mutating func zoomTo(_ value: Double) {
        guard value.isFinite else { return }
        zoom = min(maxZoom, max(1, value))
    }

    public mutating func adjust(horizontal: Double, vertical: Double) {
        guard horizontal.isFinite, vertical.isFinite else { return }
        panX = width > side ? min(1, max(-1, horizontal)) : 0
        panY = height > side ? min(1, max(-1, vertical)) : 0
    }

    public mutating func move(dx: Double, dy: Double, viewport: Double) {
        guard dx.isFinite, dy.isFinite, viewport.isFinite, viewport > 0 else { return }
        func moved(_ pan: Double, delta: Double, extent: Double) -> Double {
            let travel = (extent - side) / 2
            return travel > 0 ? pan - delta * (side / viewport) / travel : 0
        }
        adjust(horizontal: moved(panX, delta: dx, extent: width), vertical: moved(panY, delta: dy, extent: height))
    }
}

/// A photo between the pick and the publication (Android `CommunityDriversViewModel.back`): the picked image and its frame
/// stay while the encoded picture is reviewed, so back from the preview returns to the same crop.
public struct DriverPhotoEdit<Source, Picture> {
    public private(set) var source: Source
    public private(set) var frame: DriverPhotoCrop
    /// The encoded picture, once it waits for the confirmation.
    public private(set) var picture: Picture?
    /// The picture could not be made from this frame.
    public private(set) var failed = false

    public init(source: Source, frame: DriverPhotoCrop) {
        self.source = source
        self.frame = frame
    }

    /// The person chose this frame of the image, which may have been turned.
    public mutating func use(_ source: Source, _ frame: DriverPhotoCrop) {
        self.source = source
        self.frame = frame
        picture = nil
        failed = false
    }

    public mutating func show(_ picture: Picture) { self.picture = picture }

    public mutating func fail() {
        picture = nil
        failed = true
    }

    /// False on the crop, which leads back to the profile.
    public mutating func back() -> Bool {
        guard picture != nil else { return false }
        picture = nil
        return true
    }
}
