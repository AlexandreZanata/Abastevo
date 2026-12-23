import AnpFuelCore
import SwiftUI

@MainActor
struct DriverPhotoEditor: View {
    @Environment(\.colorScheme) private var scheme
    private let use: (CommunityAvatar.Source, DriverPhotoCrop) -> Void
    private let cancel: () -> Void
    @State private var source: CommunityAvatar.Source
    @State private var frame: DriverPhotoCrop
    @State private var dragStart: DriverPhotoCrop?
    @State private var pinchStart: Double?
    /// The photo could not be turned or prepared.
    @State private var photoFailed: Bool

    /// `frame` is the last one the person chose, so back from the preview or a failure shows the same crop.
    init(source: CommunityAvatar.Source, frame: DriverPhotoCrop, failed: Bool,
         use: @escaping (CommunityAvatar.Source, DriverPhotoCrop) -> Void, cancel: @escaping () -> Void) {
        _source = State(initialValue: source)
        _frame = State(initialValue: frame)
        _photoFailed = State(initialValue: failed)
        self.use = use
        self.cancel = cancel
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.drivers_crop_hint"))
            cropArea
            sliders
            HStack(spacing: 12) {
                Button { rotate() } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "rotate.right").accessibilityHidden(true)
                        Text(String(localized: "android.drivers_crop_rotate"))
                    }
                }
                Button(String(localized: "android.drivers_crop_reset")) { reset(source) }
            }
            if photoFailed {
                Text(String(localized: "android.drivers_photo_error")).foregroundStyle(AbastevoTheme.error(scheme))
            }
            Button(String(localized: "android.drivers_crop_use")) { use(source, frame) }
                .buttonStyle(.abastevoWideFilled)
            Button(String(localized: "android.action_cancel"), action: cancel)
        }
        .privacySensitive()
    }

    /// The same square the encoder reads, so the screen shows exactly what is published.
    private var cropArea: some View {
        GeometryReader { proxy in
            let side = min(proxy.size.width, proxy.size.height)
            if let area = source.image.cropping(to: frame.pixels) {
                Image(area, scale: 1, label: Text(String(localized: "android.drivers_crop_area")))
                    .resizable()
                    .frame(width: side, height: side)
                    .background(Color.white)
                    .overlay { DriverPhotoMask().allowsHitTesting(false) }
                    .contentShape(Rectangle())
                    .gesture(drag(viewport: side))
                    .simultaneousGesture(pinch)
            }
        }
        .aspectRatio(1, contentMode: .fit)
        .frame(maxWidth: 420)
        .frame(maxWidth: .infinity)
    }

    /// Android frames with two fingers and the zoom. The two position sliders also serve who cannot drag.
    @ViewBuilder
    private var sliders: some View {
        if frame.maxZoom > 1 {
            slider(
                String(localized: "android.drivers_crop_zoom"),
                value: Binding(get: { frame.zoom }, set: { frame.zoomTo($0) }), in: 1...frame.maxZoom
            )
            .accessibilityValue(Text(frame.zoom, format: .number.precision(.fractionLength(1))))
        }
        if frame.pixels.width < CGFloat(source.image.width) {
            slider(
                String(localized: "driver.crop.horizontal"),
                value: Binding(get: { frame.panX }, set: { frame.adjust(horizontal: $0, vertical: frame.panY) }), in: -1...1
            )
        }
        if frame.pixels.height < CGFloat(source.image.height) {
            slider(
                String(localized: "driver.crop.vertical"),
                value: Binding(get: { frame.panY }, set: { frame.adjust(horizontal: frame.panX, vertical: $0) }), in: -1...1
            )
        }
    }

    private func slider(_ title: String, value: Binding<Double>, in range: ClosedRange<Double>) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(title).font(.labelLarge).accessibilityHidden(true)
            Slider(value: value, in: range)
                .tint(AbastevoTheme.primary(scheme))
                .accessibilityLabel(Text(title))
        }
    }

    private func drag(viewport: CGFloat) -> some Gesture {
        DragGesture().onChanged { change in
            var next = dragStart ?? frame
            dragStart = next
            next.zoomTo(frame.zoom)
            next.move(dx: change.translation.width, dy: change.translation.height, viewport: viewport)
            frame = next
        }.onEnded { _ in dragStart = nil }
    }

    private var pinch: some Gesture {
        MagnifyGesture().onChanged { change in
            let base = pinchStart ?? frame.zoom
            pinchStart = base
            frame.zoomTo(base * change.magnification)
        }.onEnded { _ in pinchStart = nil }
    }

    private func rotate() {
        do { reset(try source.clockwise()) }
        catch { photoFailed = true }
    }

    private func reset(_ next: CommunityAvatar.Source) {
        source = next
        frame = next.initialFrame
        photoFailed = false
        dragStart = nil
        pinchStart = nil
    }
}

/// Darkens what the round photo leaves out and draws its edge.
private struct DriverPhotoMask: View {
    var body: some View {
        Canvas { context, size in
            let square = CGRect(origin: .zero, size: size)
            var outside = Path(square)
            outside.addEllipse(in: square)
            context.fill(outside, with: .color(.black.opacity(0.45)), style: FillStyle(eoFill: true))
            context.stroke(Path(ellipseIn: square.insetBy(dx: 1, dy: 1)), with: .color(.white), lineWidth: 2)
        }
    }
}
