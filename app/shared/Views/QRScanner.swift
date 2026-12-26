// The camera that reads an invite's QR; Add a card asks it for every barcode a shop uses. AVFoundation only; the code
// is handed back as text, with its type when asked, and the view does nothing else with the
// picture.
import AVFoundation
import SwiftUI

struct QRScanner: UIViewRepresentable {
    var found: @MainActor (String) -> Void
    /// The kinds of code to read; an invite is a QR, a card any of Barcode.cameraTypes.
    var types: [AVMetadataObject.ObjectType] = [.qr]
    /// Told the code and its type as well, for a reader that draws it again.
    var foundType: (@MainActor (String, AVMetadataObject.ObjectType) -> Void)? = nil

    static var isAvailable: Bool {
        if UITestHooks.noCamera { return false }
        #if targetEnvironment(simulator)
        return false
        #else
        return AVCaptureDevice.default(for: .video) != nil
        #endif
    }

    /// The person has said no to the camera, here or for the whole phone: nothing to show but
    /// the way to Settings.
    static var isRefused: Bool {
        let status = AVCaptureDevice.authorizationStatus(for: .video)
        return status == .denied || status == .restricted
    }

    func makeCoordinator() -> Coordinator { Coordinator(found: found, types: types, foundType: foundType) }

    func makeUIView(context: Context) -> PreviewView { make(context) }
    func updateUIView(_ view: PreviewView, context: Context) {
        context.coordinator.found = found
        context.coordinator.foundType = foundType
    }
    static func dismantleUIView(_ view: PreviewView, coordinator: Coordinator) { coordinator.stop() }

    private func make(_ context: Context) -> PreviewView {
        let view = PreviewView()
        context.coordinator.start(in: view)
        return view
    }

    /// Unchecked, and safe by hand: what the view may change (found, foundType) lives on the
    /// main actor, where the camera's queue hands each code over; the session is only touched
    /// on its own queue; the rest never changes.
    final class Coordinator: NSObject, AVCaptureMetadataOutputObjectsDelegate, @unchecked Sendable {
        @MainActor var found: @MainActor (String) -> Void
        @MainActor var foundType: (@MainActor (String, AVMetadataObject.ObjectType) -> Void)?
        private let types: [AVMetadataObject.ObjectType]
        private let session = AVCaptureSession()
        private let queue = DispatchQueue(label: "nl.w4j.doma.scan")

        @MainActor init(found: @escaping @MainActor (String) -> Void, types: [AVMetadataObject.ObjectType], foundType: (@MainActor (String, AVMetadataObject.ObjectType) -> Void)?) {
            self.found = found
            self.types = types
            self.foundType = foundType
        }

        @MainActor func start(in view: PreviewView) {
            let preview = AVCaptureVideoPreviewLayer(session: session)
            preview.videoGravity = .resizeAspectFill
            view.previewLayer = preview
            let session = self.session
            AVCaptureDevice.requestAccess(for: .video) { [weak self] granted in
                guard granted, let self else { return }
                // the answer comes on a queue of the system's: the session is set up on its own
                self.queue.async {
                    guard let device = AVCaptureDevice.default(for: .video), let input = try? AVCaptureDeviceInput(device: device) else { return }
                    session.beginConfiguration()
                    if session.canAddInput(input) { session.addInput(input) }
                    let output = AVCaptureMetadataOutput()
                    if session.canAddOutput(output) {
                        session.addOutput(output)
                        output.setMetadataObjectsDelegate(self, queue: self.queue)
                        let wanted = self.types.filter { output.availableMetadataObjectTypes.contains($0) }
                        if !wanted.isEmpty {
                            output.metadataObjectTypes = wanted
                        }
                    }
                    session.commitConfiguration()
                    session.startRunning()
                }
            }
        }

        func stop() {
            let session = self.session
            queue.async { session.stopRunning() }
        }

        func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection) {
            guard let object = objects.compactMap({ $0 as? AVMetadataMachineReadableCodeObject }).first(where: { $0.stringValue != nil }), let code = object.stringValue else { return }
            let type = object.type
            Task { @MainActor in
                self.foundType?(code, type)
                self.found(code)
            }
        }
    }
}

/// The camera where it may be used, with one line of help under it; where the person has
/// refused it, one line in its place and the way to the phone's Settings.
struct CameraGate<Camera: View>: View {
    var help: LocalizedStringKey?
    @ViewBuilder var camera: () -> Camera
    @Environment(\.scenePhase) private var scenePhase
    @State private var refused = QRScanner.isRefused

    var body: some View {
        Group {
            if refused {
                VStack(spacing: Tokens.space3) {
                    HelpLine(text: "doma may not use the camera: allow it in Settings")
                    Button("Turn on in Settings") { SystemSettings.open() }
                        .buttonStyle(.plain)
                        .foregroundStyle(Tokens.accent)
                        .frame(minHeight: Tokens.rowH)
                        .accessibilityIdentifier("camera-settings")
                }
                .padding(.vertical, Tokens.space4)
            } else {
                VStack(spacing: Tokens.space3) {
                    camera()
                    if let help { HelpLine(text: help) }
                }
            }
        }
        // the answer to the system's question, and a change made in Settings, show on return
        .onChange(of: scenePhase) { _, now in
            if now == .active { refused = QRScanner.isRefused }
        }
    }
}

final class PreviewView: UIView {
    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .black
    }

    required init?(coder: NSCoder) { fatalError() }

    var previewLayer: AVCaptureVideoPreviewLayer? {
        didSet {
            oldValue?.removeFromSuperlayer()
            if let previewLayer {
                previewLayer.frame = bounds
                layer.addSublayer(previewLayer)
            }
        }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        previewLayer?.frame = bounds
    }
}
