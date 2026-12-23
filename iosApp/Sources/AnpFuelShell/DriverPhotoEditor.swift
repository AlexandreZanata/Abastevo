import AnpFuelCore
import SwiftUI

@MainActor
struct DriverPhotoEditor: View {
    private let original: CommunityAvatar.Source
    private let use: (CommunityAvatar.Source, DriverPhotoCrop) -> Void
    private let cancel: () -> Void
    @State private var source: CommunityAvatar.Source
    @State private var frame: DriverPhotoCrop
    @State private var dragStart: DriverPhotoCrop?
    @State private var pinchStart: Double?
    @State private var rotationFailed = false

    init(source: CommunityAvatar.Source, use: @escaping (CommunityAvatar.Source, DriverPhotoCrop) -> Void,
         cancel: @escaping () -> Void) {
        original = source
        _source = State(initialValue: source)
        _frame = State(initialValue: source.initialFrame)
        self.use = use
        self.cancel = cancel
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.drivers_crop_hint")).font(.bodySmall)
            GeometryReader { proxy in
                let side = min(proxy.size.width, proxy.size.height)
                if let area = source.image.cropping(to: frame.pixels) {
                    Image(area, scale: 1, label: Text(String(localized: "android.drivers_crop_area")))
                        .resizable()
                        .frame(width: side, height: side)
                        .background(Color.white)
                        .overlay(Circle().strokeBorder(Color.white, lineWidth: 2).shadow(radius: 2))
                        .contentShape(Rectangle())
                        .gesture(drag(viewport: side))
                        .simultaneousGesture(pinch)
                }
            }
            .aspectRatio(1, contentMode: .fit)
            .frame(maxWidth: 380)
            .frame(maxWidth: .infinity)
            if frame.maxZoom > 1 {
                HStack {
                    Text(String(localized: "android.drivers_crop_zoom"))
                    Spacer()
                    Text(frame.zoom, format: .number.precision(.fractionLength(1))).monospacedDigit()
                }
                Slider(value: Binding(get: { frame.zoom }, set: { frame.zoomTo($0) }), in: 1...frame.maxZoom)
                    .accessibilityLabel(Text(String(localized: "android.drivers_crop_zoom")))
                    .accessibilityValue(Text(frame.zoom, format: .number.precision(.fractionLength(1))))
            }
            if frame.pixels.width < CGFloat(source.image.width) {
                Text(String(localized: "driver.crop.horizontal")).font(.bodySmall)
                Slider(value: Binding(get: { frame.panX }, set: { frame.adjust(horizontal: $0, vertical: frame.panY) }),
                       in: -1...1)
                    .accessibilityLabel(Text(String(localized: "driver.crop.horizontal")))
            }
            if frame.pixels.height < CGFloat(source.image.height) {
                Text(String(localized: "driver.crop.vertical")).font(.bodySmall)
                Slider(value: Binding(get: { frame.panY }, set: { frame.adjust(horizontal: frame.panX, vertical: $0) }),
                       in: -1...1)
                    .accessibilityLabel(Text(String(localized: "driver.crop.vertical")))
            }
            HStack {
                Button { rotate() } label: {
                    Label(String(localized: "android.drivers_crop_rotate"), systemImage: "rotate.right")
                }
                Spacer()
                Button(String(localized: "android.drivers_crop_reset")) { reset(original) }
            }
            .buttonStyle(.bordered)
            if rotationFailed {
                Text(String(localized: "android.drivers_photo_error")).foregroundStyle(.red)
            }
            Button(String(localized: "android.drivers_crop_use")) { use(source, frame) }
                .buttonStyle(.abastevoWideFilled)
            Button(String(localized: "android.action_cancel"), role: .cancel, action: cancel)
        }
        .privacySensitive()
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
        catch { rotationFailed = true }
    }

    private func reset(_ next: CommunityAvatar.Source) {
        source = next
        frame = next.initialFrame
        rotationFailed = false
        dragStart = nil
        pinchStart = nil
    }
}
