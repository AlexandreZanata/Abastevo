import AnpFuelCore
import SwiftUI

@MainActor
struct DriverPhotoEditor: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
    @Environment(\.accessibilitySwitchControlEnabled) private var switchControl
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
        VStack(spacing: 12) {
            Text(String(localized: "android.drivers_crop_hint")).frame(maxWidth: .infinity, alignment: .leading)
            cropArea
                .aspectRatio(1, contentMode: .fit)
                .frame(maxWidth: 420)
            if frame.maxZoom > 1 {
                slider(
                    String(localized: "android.drivers_crop_zoom"), range: 1...frame.maxZoom,
                    value: Binding(get: { frame.zoom }, set: { frame.zoomTo($0) })
                )
            }
            if voiceOver || switchControl { panSliders }
            HStack(spacing: 12) {
                Button { rotate() } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "rotate.right").accessibilityHidden(true)
                        Text(String(localized: "android.drivers_crop_rotate"))
                    }
                }
                Button(String(localized: "android.drivers_crop_reset")) { reset(original) }
            }
            .buttonStyle(.abastevoWideOutlined)
            if rotationFailed {
                Text(String(localized: "android.drivers_photo_error")).foregroundStyle(AbastevoTheme.error(scheme))
            }
            Button(String(localized: "android.drivers_crop_use")) { use(source, frame) }
                .buttonStyle(.abastevoWideFilled)
            Button(String(localized: "android.action_cancel"), role: .cancel, action: cancel)
                .buttonStyle(.abastevoWideOutlined)
        }
        .privacySensitive()
    }

    private var cropArea: some View {
        GeometryReader { proxy in
            let side = min(proxy.size.width, proxy.size.height)
            // The same square the encoder reads, so the screen shows exactly what is published.
            if let area = source.image.cropping(to: frame.pixels) {
                Image(area, scale: 1, label: Text(String(localized: "android.drivers_crop_area")))
                    .resizable()
                    .frame(width: side, height: side)
                    .background(Color.white)
                    .overlay { avatarMask }
                    .contentShape(Rectangle())
                    .gesture(drag(viewport: side))
                    .simultaneousGesture(pinch)
            }
        }
    }

    /// Darkens what the round avatar will not show.
    private var avatarMask: some View {
        ZStack {
            Rectangle()
                .fill(Color.black.opacity(0.45))
                .overlay { Circle().blendMode(.destinationOut) }
                .compositingGroup()
            Circle().strokeBorder(Color.white, lineWidth: 2)
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }

    /// People who cannot drag the photo move it with these.
    @ViewBuilder
    private var panSliders: some View {
        if frame.pixels.width < CGFloat(source.image.width) {
            slider(
                String(localized: "driver.crop.horizontal"), range: -1...1,
                value: Binding(get: { frame.panX }, set: { frame.adjust(horizontal: $0, vertical: frame.panY) })
            )
        }
        if frame.pixels.height < CGFloat(source.image.height) {
            slider(
                String(localized: "driver.crop.vertical"), range: -1...1,
                value: Binding(get: { frame.panY }, set: { frame.adjust(horizontal: frame.panX, vertical: $0) })
            )
        }
    }

    private func slider(_ title: String, range: ClosedRange<Double>, value: Binding<Double>) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(title).font(.labelLarge).accessibilityHidden(true)
            Slider(value: value, in: range)
                .frame(minHeight: 44)
                .accessibilityLabel(title)
                .accessibilityValue(Text(value.wrappedValue, format: .number.precision(.fractionLength(1))))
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
