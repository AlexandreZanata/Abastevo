#if os(iOS) && canImport(AVFoundation) && canImport(Vision)
import AVFoundation
import SwiftUI
import UIKit
import AnpFuelCore

/// What the shutter gave. Only a photo with a grant is evidence; without one it is read on this device and never sent.
struct BoardShot {
    let bytes: Data
    let takenAt: Int64
    let grant: PhotoCaptureGrant?
    let owner: String?
    let origin: String
}

/// Step 2 of a contribution: the viewfinder finds the board, zooms onto it and shows where it is. Always dark.
@MainActor
struct BoardCameraView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    let allowsLocal: Bool
    /// Leaves the camera to choose another station; nil while a photo is under review.
    let changeStation: (() -> Void)?
    /// The service or the account did not allow an evidence photo.
    let refused: (PhotoCaptureRefusal) -> String
    let accept: (BoardShot) -> Void
    @StateObject private var camera = BoardCameraSession()
    @State private var busy = false
    @State private var generation = UUID()
    @State private var localOption = false
    @State private var failure: String?
    @State private var pinchStart: Double?

    private static let shutterSize: CGFloat = 76
    private static let shutterRoom: CGFloat = 108

    var body: some View {
        GeometryReader { space in
            let lying = space.size.width > space.size.height
            VStack(spacing: 0) {
                BoardCameraHeader(
                    station: StationText.display(station.name), enabled: !busy, camera: camera, close: close,
                    changeStation: leaveForStation
                )
                if !lying { ContributionStepsBar(current: .photo) }
                GeometryReader { room in
                    switch camera.state {
                    case .preparing: ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
                    case .denied, .unavailable: unavailable
                    case .ready: finder(in: room.size, lying: lying)
                    }
                }
            }
        }
        .background(Color.black.ignoresSafeArea())
        .environment(\.colorScheme, .dark)
        .tint(AbastevoTheme.accentDark)
        .interactiveDismissDisabled(busy)
        .task(id: phase) {
            if phase == .active { await camera.start() } else { invalidate() }
        }
        .task(id: phase) {
            if phase == .active { await viewModel.coins.presence.whileCameraIsOpen() }
        }
        .onDisappear { invalidate() }
    }

    private var unavailable: some View {
        ScrollView {
            VStack(spacing: 16) {
                IconBadge(icon: "photo_camera", size: 56)
                Text(String(localized: "android.capture_permission_required"))
                    .font(.titleMediumBold)
                    .foregroundStyle(.white)
                    .multilineTextAlignment(.center)
                if camera.state == .denied, let settings = URL(string: UIApplication.openSettingsURLString) {
                    Link(String(localized: "map.active.open_settings"), destination: settings)
                        .buttonStyle(.abastevoOnHero)
                }
                Text(String(localized: "capture.camera_unavailable"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.chromeMuted)
                    .multilineTextAlignment(.center)
            }
            .padding(24)
            .frame(maxWidth: .infinity)
        }
    }

    // MARK: Viewfinder

    private func finder(in room: CGSize, lying: Bool) -> some View {
        let ratio: CGFloat = lying ? 4 / 3 : 3 / 4
        let height = min(room.height, room.width / ratio)
        let below = room.height - height
        // The shutter never covers the board: below the picture on a tall screen, beside it when lying down.
        let clear = lying || below >= Self.shutterRoom
        return ZStack(alignment: .top) {
            picture(showsHint: clear)
                .frame(width: height * ratio, height: height)
                .frame(maxWidth: .infinity)
            if lying {
                controls(showsHint: false)
                    .frame(width: max(Self.shutterSize, (room.width - height * ratio) / 2))
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .trailing)
            } else {
                controls(showsHint: !clear)
                    .padding(.bottom, clear && !localOption ? (below - Self.shutterSize) / 2 : 16)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
            }
        }
    }

    private func picture(showsHint: Bool) -> some View {
        ZStack {
            viewfinder
                .opacity(phase == .active ? 1 : 0)
                .privacySensitive()
                .accessibilityLabel(String(localized: "android.capture_photo_tip"))
            BoardGuides(board: camera.board)
        }
        .overlay(alignment: .topTrailing) {
            CameraPill(text: zoomText).padding(12)
        }
        .overlay(alignment: .bottom) {
            if showsHint { hint.padding(16) }
        }
        .clipped()
        .contentShape(Rectangle())
        // A pinch is the driver's own zoom: the automatic one stops for this visit.
        .gesture(
            MagnifyGesture()
                .onChanged { value in
                    let start = pinchStart ?? camera.ratio
                    pinchStart = start
                    camera.pinch(to: start * Double(value.magnification))
                }
                .onEnded { _ in pinchStart = nil }
        )
        .accessibilityZoomAction { action in
            camera.pinch(to: camera.ratio * (action.direction == .zoomIn ? 1.25 : 0.8))
        }
    }

    @ViewBuilder
    private var viewfinder: some View {
        #if DEBUG && targetEnvironment(simulator)
        if camera.isExample {
            Image(uiImage: InterfaceTestBoard.image).resizable().scaledToFill()
        } else {
            BoardCameraPreview(camera: camera)
        }
        #else
        BoardCameraPreview(camera: camera)
        #endif
    }

    private func controls(showsHint: Bool) -> some View {
        VStack(spacing: 12) {
            if showsHint { hint.padding(.horizontal, 16) }
            if localOption {
                Button(String(localized: "capture.local_only")) { takePhoto(localOnly: true) }
                    .buttonStyle(.abastevoOutlinedOnHero)
                    .disabled(busy)
                    .padding(.horizontal, 16)
            }
            ShutterButton(busy: busy) { takePhoto(localOnly: false) }
        }
    }

    private var hint: some View {
        let found = camera.board != nil && failure == nil
        let words = found ? String(localized: "android.capture_live_found") : String(localized: "android.capture_live_point")
        return CameraPill(text: failure ?? words, accent: found)
    }

    private var zoomText: String {
        let ratio = camera.ratio.formatted(.number.precision(.fractionLength(1))) + "x"
        return camera.isManual ? String(format: String(localized: "android.capture_live_zoom_manual"), ratio) : ratio
    }

    // MARK: Shutter

    private var leaveForStation: (() -> Void)? {
        guard let changeStation else { return nil }
        return {
            close()
            changeStation()
        }
    }

    private func close() {
        invalidate()
        dismiss()
    }

    private func invalidate() {
        generation = UUID()
        busy = false
        camera.stop()
    }

    private func fail(_ message: String) {
        failure = message
        busy = false
        IosHaptics.warning()
        UIAccessibility.post(notification: .announcement, argument: message)
    }

    /// One authorization for each press. A refused one never turns the photo into a silent local reading.
    private func takePhoto(localOnly: Bool) {
        guard !busy, camera.state == .ready, !viewModel.isAuthWorking, phase == .active else { return }
        let token = generation
        let origin = viewModel.snapshot.apiEnvironment.origin
        let owner = viewModel.identity.signedTransport.ownerScope()
        let local = localOnly || camera.isExample
        busy = true
        failure = nil
        Task {
            let fix = local ? nil : await viewModel.coins.presence.fixForReceipt()
            guard token == generation else { return }
            let authorization = local ? nil : await viewModel.identity.authorizePhotoCapture(stationId: station.id, fix: fix)
            guard token == generation else { return }
            guard phase == .active, origin == viewModel.snapshot.apiEnvironment.origin,
                  !viewModel.isAuthWorking, owner == viewModel.identity.signedTransport.ownerScope() else {
                close()
                return
            }
            let grant: PhotoCaptureGrant?
            switch authorization {
            case .success(let accepted) where owner != nil: grant = accepted
            case nil where local: grant = nil
            case .failure(let reason):
                localOption = allowsLocal
                fail(refused(reason))
                return
            default:
                localOption = allowsLocal
                fail(refused(.authorizationRequired) + " " + String(localized: "android.capture_retry_shot"))
                return
            }
            camera.capture { data, instant in
                guard token == generation else { return }
                busy = false
                guard phase == .active, camera.isPermitted, viewModel.identity.signedTransport.ownerScope() == owner,
                      viewModel.snapshot.apiEnvironment.origin == origin, !viewModel.isAuthWorking else {
                    close()
                    return
                }
                guard let data, let instant else {
                    fail(String(localized: "android.capture_live_failed"))
                    return
                }
                guard local || grant?.admits(stationId: station.id, capturedAtMillis: instant) == true else {
                    fail(String(localized: "community.photo.grantInvalid"))
                    return
                }
                accept(BoardShot(bytes: data, takenAt: instant, grant: grant, owner: owner, origin: origin))
                dismiss()
            }
        }
    }
}

// MARK: - Parts

/// Which station the photo is for, the way back to choose another one, and the light.
private struct BoardCameraHeader: View {
    let station: String
    let enabled: Bool
    @ObservedObject var camera: BoardCameraSession
    let close: () -> Void
    let changeStation: (() -> Void)?

    var body: some View {
        HStack(spacing: 0) {
            Button(action: close) { icon("arrow_back") }
                .accessibilityLabel(String(localized: "android.capture_live_close"))
            if let changeStation {
                Button(action: changeStation) { name }
                    .accessibilityHint(String(localized: "android.capture_change_station"))
                    .accessibilityIdentifier("change-station")
            } else {
                name
            }
            if camera.hasLight {
                Button { camera.setLight(!camera.isLit) } label: {
                    icon(camera.isLit ? "flash_on" : "flash_off")
                        .foregroundStyle(camera.isLit ? AbastevoTheme.accentDark : Color.white)
                }
                .accessibilityLabel(
                    camera.isLit ? String(localized: "android.capture_torch_off") : String(localized: "android.capture_torch_on")
                )
            }
        }
        .buttonStyle(.plain)
        .foregroundStyle(.white)
        .disabled(!enabled)
        .padding(.horizontal, 4)
        .frame(minHeight: 64)
    }

    private func icon(_ name: String) -> some View {
        AbIcon(name).frame(width: 48, height: 48).contentShape(Rectangle())
    }

    private var name: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(station).font(.titleMediumBold).lineLimit(1)
            if changeStation != nil {
                Text(String(localized: "android.capture_change_station"))
                    .font(.labelMedium)
                    .foregroundStyle(AbastevoTheme.chromeMuted)
            }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
        .contentShape(Rectangle())
    }
}

private struct CameraPill: View {
    let text: String
    var accent = false

    var body: some View {
        HStack(spacing: 8) {
            if accent { AbIcon("check", size: 18) }
            Text(text).font(.labelLarge).multilineTextAlignment(.center)
        }
        .foregroundStyle(accent ? AbastevoTheme.ink : AbastevoTheme.mist)
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(accent ? AbastevoTheme.accentDark : AbastevoTheme.darkElevated, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
    }
}

private struct ShutterButton: View {
    let busy: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Circle()
                .fill(AbastevoTheme.mist)
                .padding(8)
                .overlay { Circle().strokeBorder(AbastevoTheme.mist, lineWidth: 4) }
                .opacity(busy ? 0.4 : 1)
                .overlay { if busy { ProgressView().tint(.white) } }
                .frame(width: 76, height: 76)
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .disabled(busy)
        .accessibilityLabel(String(localized: "android.capture_live_shutter"))
        .accessibilityIdentifier("capture-shutter")
    }
}

/// Corner guides: neutral while searching, green around the board once it is found.
private struct BoardGuides: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    let board: LiveBoardZoom.Board?

    var body: some View {
        GuideCorners(
            left: board?.left ?? 0.1, top: board?.top ?? 0.3, right: board?.right ?? 0.9, bottom: board?.bottom ?? 0.7
        )
        .stroke(
            board == nil ? AbastevoTheme.mist.opacity(0.7) : AbastevoTheme.accentDark,
            style: StrokeStyle(lineWidth: 4, lineCap: .round)
        )
        .animation(reduceMotion ? nil : .spring(duration: 0.35), value: board)
        .accessibilityHidden(true)
        .allowsHitTesting(false)
    }
}

private struct GuideCorners: Shape {
    var left: Double
    var top: Double
    var right: Double
    var bottom: Double

    var animatableData: AnimatablePair<AnimatablePair<Double, Double>, AnimatablePair<Double, Double>> {
        get { AnimatablePair(AnimatablePair(left, top), AnimatablePair(right, bottom)) }
        set {
            left = newValue.first.first
            top = newValue.first.second
            right = newValue.second.first
            bottom = newValue.second.second
        }
    }

    func path(in rect: CGRect) -> Path {
        let box = CGRect(
            x: rect.minX + rect.width * CGFloat(left), y: rect.minY + rect.height * CGFloat(top),
            width: rect.width * CGFloat(right - left), height: rect.height * CGFloat(bottom - top)
        )
        let radius = min(16, box.width / 2, box.height / 2)
        let arm = min(32, box.width / 2, box.height / 2)
        var path = Path()
        let corners: [(CGFloat, CGFloat, CGFloat, CGFloat)] = [
            (box.minX, box.minY, 1, 1), (box.maxX, box.minY, -1, 1),
            (box.minX, box.maxY, 1, -1), (box.maxX, box.maxY, -1, -1),
        ]
        for (x, y, across, down) in corners {
            path.move(to: CGPoint(x: x + arm * across, y: y))
            path.addLine(to: CGPoint(x: x + radius * across, y: y))
            path.addQuadCurve(to: CGPoint(x: x, y: y + radius * down), control: CGPoint(x: x, y: y))
            path.addLine(to: CGPoint(x: x, y: y + arm * down))
        }
        return path
    }
}

private struct BoardCameraPreview: UIViewRepresentable {
    let camera: BoardCameraSession

    func makeUIView(context: Context) -> Preview {
        let view = Preview()
        view.previewLayer?.videoGravity = .resizeAspectFill
        view.previewLayer?.session = camera.session
        view.camera = camera
        view.isAccessibilityElement = true
        return view
    }

    func updateUIView(_ uiView: Preview, context: Context) {}

    final class Preview: UIView {
        override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
        var previewLayer: AVCaptureVideoPreviewLayer? { layer as? AVCaptureVideoPreviewLayer }
        weak var camera: BoardCameraSession?
        private var lastAngle: CGFloat?

        override func layoutSubviews() {
            super.layoutSubviews()
            guard let orientation = window?.windowScene?.interfaceOrientation else { return }
            let angle: CGFloat
            switch orientation {
            case .landscapeLeft: angle = 180
            case .landscapeRight: angle = 0
            case .portraitUpsideDown: angle = 270
            default: angle = 90
            }
            guard lastAngle != angle, let connection = previewLayer?.connection,
                  connection.isVideoRotationAngleSupported(angle) else { return }
            lastAngle = angle
            if connection.videoRotationAngle != angle { connection.videoRotationAngle = angle }
            camera?.rotate(to: angle)
        }
    }
}
#endif
