#if os(iOS) && canImport(AVFoundation) && canImport(Vision)
import AVFoundation
import CoreMedia
import CoreVideo
import UIKit
import Vision
import AnpFuelCore

/// The main actor owns the current presentation. AVFoundation work stays on its own serial queue.
@MainActor
final class BoardCameraSession: ObservableObject {
    enum State { case preparing, ready, denied, unavailable }
    @Published private(set) var state = State.preparing
    @Published private(set) var board: LiveBoardZoom.Board?
    @Published private(set) var ratio = 1.0
    @Published private(set) var isManual = false
    @Published private(set) var hasLight = false
    @Published private(set) var isLit = false
    private let worker = BoardCameraWorker()
    private var presentation = UUID()
    var session: AVCaptureSession { worker.session }

    /// The simulator has no camera, so the picture tests photograph a drawn board.
    var isExample: Bool {
        #if DEBUG && targetEnvironment(simulator)
        return InterfaceTestData.isActive
        #else
        return false
        #endif
    }

    var isPermitted: Bool { isExample || AVCaptureDevice.authorizationStatus(for: .video) == .authorized }

    func start() async {
        let token = UUID()
        presentation = token
        state = .preparing
        if isExample {
            board = LiveBoardZoom.Board(left: 0.12, top: 0.22, right: 0.88, bottom: 0.78)
            state = .ready
            return
        }
        let status = AVCaptureDevice.authorizationStatus(for: .video)
        let granted = status == .notDetermined ? await AVCaptureDevice.requestAccess(for: .video) : status == .authorized
        guard !Task.isCancelled, presentation == token else { return }
        guard granted else { state = .denied; return }
        worker.start { [weak self] found, zoom in
            guard let self, self.presentation == token else { return }
            self.board = found
            self.ratio = zoom
        } ready: { [weak self] ready, light in
            guard let self, self.presentation == token else { return }
            self.state = ready ? .ready : .unavailable
            self.hasLight = light
        }
    }

    func stop() {
        presentation = UUID()
        state = .preparing
        board = nil
        isLit = false
        worker.stop()
    }

    func rotate(to angle: CGFloat) { worker.rotate(to: angle) }

    func setLight(_ on: Bool) {
        let token = presentation
        worker.setLight(on) { [weak self] lit in
            guard let self, self.presentation == token else { return }
            self.isLit = lit
        }
    }

    func pinch(to wanted: Double) {
        guard state == .ready else { return }
        isManual = true
        let token = presentation
        worker.pinch(to: wanted) { [weak self] zoom in
            guard let self, self.presentation == token else { return }
            self.ratio = zoom
        }
    }

    func capture(_ handler: @escaping @MainActor (Data?, Int64?) -> Void) {
        #if DEBUG && targetEnvironment(simulator)
        if isExample {
            handler(InterfaceTestBoard.image.jpegData(compressionQuality: 0.9), IdentityCoordinator.nowMillis())
            return
        }
        #endif
        let token = presentation
        worker.capture { [weak self] data, time in
            guard self?.presentation == token else { return }
            handler(data, time)
        }
    }
}

private final class BoardCameraWorker: NSObject, AVCaptureVideoDataOutputSampleBufferDelegate, AVCapturePhotoCaptureDelegate {
    let session = AVCaptureSession()
    private let queue = DispatchQueue(label: "com.anpfuel.board.camera", qos: .userInitiated)
    private let video = AVCaptureVideoDataOutput()
    private let photo = AVCapturePhotoOutput()
    private var device: AVCaptureDevice?
    private var lastFrame = 0.0
    private var zoom = LiveBoardZoom.State(ratio: 1)
    private var isManual = false
    private var shutterMillis: Int64?
    private var processedJPEG: Data?
    private var rotation: CGFloat?
    private var shotId: Int64?
    private var completion: (@MainActor (Data?, Int64?) -> Void)?
    private var look: (@MainActor (LiveBoardZoom.Board?, Double) -> Void)?

    func start(
        look: @escaping @MainActor (LiveBoardZoom.Board?, Double) -> Void, ready: @escaping @MainActor (Bool, Bool) -> Void
    ) {
        queue.async {
            self.look = look
            if self.device == nil { self.configure() }
            if self.device != nil && !self.session.isRunning {
                self.applyRotation(self.rotation ?? 90)
                self.session.startRunning()
            }
            let running = self.session.isRunning
            let light = self.device?.hasTorch == true
            DispatchQueue.main.async { ready(running, light) }
        }
    }

    private func configure() {
        guard let lens = AVCaptureDevice.default(.builtInWideAngleCamera, for: .video, position: .back),
              let input = try? AVCaptureDeviceInput(device: lens), session.canAddInput(input) else { return }
        session.beginConfiguration()
        defer { session.commitConfiguration() }
        session.addInput(input)
        // The photo preset is the camera's own 4:3 picture, so the viewfinder shows exactly what the photo keeps.
        if session.canSetSessionPreset(.photo) { session.sessionPreset = .photo }
        guard session.canAddOutput(photo) else {
            session.removeInput(input)
            return
        }
        session.addOutput(photo)
        if session.canAddOutput(video) {
            video.alwaysDiscardsLateVideoFrames = true
            video.setSampleBufferDelegate(self, queue: queue)
            session.addOutput(video)
        }
        device = lens
    }

    func rotate(to angle: CGFloat) {
        queue.async { self.applyRotation(angle) }
    }

    private func applyRotation(_ angle: CGFloat) {
        guard rotation != angle else { return }
        rotation = angle
        zoom = .init(ratio: zoom.ratio)
        for connection in [video.connection(with: .video), photo.connection(with: .video)].compactMap({ $0 }) {
            if connection.isVideoRotationAngleSupported(angle), connection.videoRotationAngle != angle {
                connection.videoRotationAngle = angle
            }
        }
    }

    func setLight(_ on: Bool, _ done: @escaping @MainActor (Bool) -> Void) {
        queue.async {
            guard let device = self.device, device.hasTorch, (try? device.lockForConfiguration()) != nil else { return }
            if !on || device.isTorchAvailable { device.torchMode = on ? .on : .off }
            device.unlockForConfiguration()
            let lit = device.torchMode == .on
            DispatchQueue.main.async { done(lit) }
        }
    }

    func pinch(to wanted: Double, _ done: @escaping @MainActor (Double) -> Void) {
        queue.async {
            guard let device = self.device, (try? device.lockForConfiguration()) != nil else { return }
            self.isManual = true
            let limit = min(Double(device.maxAvailableVideoZoomFactor), LiveBoardZoom.maxRatio)
            let ratio = min(max(wanted, Double(device.minAvailableVideoZoomFactor)), limit)
            if device.isRampingVideoZoom { device.cancelVideoZoomRamp() }
            device.videoZoomFactor = CGFloat(ratio)
            device.unlockForConfiguration()
            self.zoom = .init(ratio: ratio)
            DispatchQueue.main.async { done(ratio) }
        }
    }

    func stop() {
        queue.async {
            self.look = nil
            self.resetShot()
            // Leaving the camera also turns its light off.
            if self.session.isRunning { self.session.stopRunning() }
        }
    }

    private func resetShot() {
        completion = nil
        processedJPEG = nil
        shutterMillis = nil
        shotId = nil
    }

    func capture(_ handler: @escaping @MainActor (Data?, Int64?) -> Void) {
        queue.async {
            guard self.session.isRunning, self.completion == nil, self.photo.connection(with: .video)?.isActive == true,
                  self.photo.availablePhotoCodecTypes.contains(.jpeg) else {
                DispatchQueue.main.async { handler(nil, nil) }
                return
            }
            let settings = AVCapturePhotoSettings(format: [AVVideoCodecKey: AVVideoCodecType.jpeg])
            self.shotId = settings.uniqueID
            self.shutterMillis = nil
            self.processedJPEG = nil
            self.completion = handler
            self.photo.capturePhoto(with: settings, delegate: self)
        }
    }

    func photoOutput(_ output: AVCapturePhotoOutput, willCapturePhotoFor resolvedSettings: AVCaptureResolvedPhotoSettings) {
        let now = Int64(Date().timeIntervalSince1970 * 1000)
        let id = resolvedSettings.uniqueID
        queue.async {
            if self.shotId == id { self.shutterMillis = now }
        }
    }

    func photoOutput(_ output: AVCapturePhotoOutput, didFinishProcessingPhoto photo: AVCapturePhoto, error: Error?) {
        let id = photo.resolvedSettings.uniqueID
        let bytes = error == nil ? photo.fileDataRepresentation() : nil
        queue.async {
            guard id == self.shotId, let bytes, !bytes.isEmpty,
                  Int64(bytes.count) <= PortablePhoto.workingMemoryHypothesisBytes else { return }
            self.processedJPEG = bytes
        }
    }

    func photoOutput(_ output: AVCapturePhotoOutput, didFinishCaptureFor resolvedSettings: AVCaptureResolvedPhotoSettings, error: Error?) {
        let id = resolvedSettings.uniqueID
        let succeeded = error == nil
        queue.async {
            guard id == self.shotId, let handler = self.completion else { return }
            let instant = self.shutterMillis
            let bytes = succeeded ? self.processedJPEG : nil
            self.resetShot()
            DispatchQueue.main.async { handler(bytes, instant) }
        }
    }

    func captureOutput(_ output: AVCaptureOutput, didOutput sampleBuffer: CMSampleBuffer, from connection: AVCaptureConnection) {
        let now = ProcessInfo.processInfo.systemUptime
        guard now - lastFrame >= 0.35, completion == nil, let device, !device.isRampingVideoZoom,
              let buffer = CMSampleBufferGetImageBuffer(sampleBuffer) else { return }
        lastFrame = now
        let width = CVPixelBufferGetWidth(buffer)
        let height = CVPixelBufferGetHeight(buffer)
        let handler = VNImageRequestHandler(cvPixelBuffer: buffer, options: [:])
        let tokens = BoardVision.scan(handler, width: width, height: height, live: true)
        var board = FuelBoardFraming.locate(tokens: tokens, width: width, height: height).flatMap {
            BoardVision.share($0, width: width, height: height)
        }
        if !isManual {
            let next = LiveBoardZoom.next(state: zoom, board: board, minRatio: Double(device.minAvailableVideoZoomFactor),
                                          maxRatio: Double(device.maxAvailableVideoZoomFactor))
            if next.ratio != zoom.ratio {
                do {
                    try device.lockForConfiguration()
                    defer { device.unlockForConfiguration() }
                    device.ramp(toVideoZoomFactor: CGFloat(next.ratio), withRate: 2)
                } catch { return }
                // The frame moves with the picture while the zoom glides.
                board = board?.zoomed(by: next.ratio / zoom.ratio)
            }
            zoom = next
        }
        let ratio = zoom.ratio
        let found = board
        let publish = look
        DispatchQueue.main.async { publish?(found, ratio) }
    }
}

#if DEBUG && targetEnvironment(simulator)
/// A drawn price board, only in the picture tests of a simulator build.
enum InterfaceTestBoard {
    static let image: UIImage = {
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        return UIGraphicsImageRenderer(size: CGSize(width: 900, height: 1_200), format: format).image { context in
            UIColor(white: 0.62, alpha: 1).setFill()
            context.fill(CGRect(x: 0, y: 0, width: 900, height: 1_200))
            UIColor(white: 0.08, alpha: 1).setFill()
            context.fill(CGRect(x: 100, y: 260, width: 700, height: 680))
            let rows = [("GASOLINA COMUM", "6,19"), ("GASOLINA ADITIVADA", "6,39"), ("ETANOL", "4,29"), ("", "7,99")]
            for (index, row) in rows.enumerated() {
                let top = 300 + CGFloat(index) * 155
                (row.0 as NSString).draw(at: CGPoint(x: 130, y: top + 34), withAttributes: [
                    .font: UIFont.boldSystemFont(ofSize: 38), .foregroundColor: UIColor.white,
                ])
                (row.1 as NSString).draw(at: CGPoint(x: 585, y: top), withAttributes: [
                    .font: UIFont.boldSystemFont(ofSize: 92), .foregroundColor: UIColor.white,
                ])
            }
        }
    }()
}
#endif
#endif
