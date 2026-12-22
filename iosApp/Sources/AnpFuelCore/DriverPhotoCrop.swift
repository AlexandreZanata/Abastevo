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
