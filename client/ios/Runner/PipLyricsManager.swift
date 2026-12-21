import AVFoundation
import AVKit
import CoreGraphics
import CoreMedia
import CoreVideo
import Flutter
import UIKit

/// Native iOS Picture-in-Picture (PiP) floating desktop lyrics overlay.
/// Renders bilingual lyrics on-demand into an AVSampleBufferDisplayLayer backed
/// by AVPictureInPictureController so lyrics float cleanly over the iOS Home
/// Screen and other apps with minimal battery usage.
final class PipLyricsManager: NSObject,
  AVPictureInPictureControllerDelegate,
  AVPictureInPictureSampleBufferPlaybackDelegate
{
  static let shared = PipLyricsManager()

  private var channel: FlutterMethodChannel?
  private var hostView: UIView?
  private var displayLayer: AVSampleBufferDisplayLayer?
  private var pipController: AVPictureInPictureController?
  private var refreshTimer: Timer?

  private var currentLyric: String = "小柒音乐 · 桌面歌词"
  private var currentTranslation: String = ""
  private var isPlaying: Bool = false
  private var accentColor: UIColor = UIColor(red: 0.0, green: 0.898, blue: 0.690, alpha: 1.0)
  private var fontSize: CGFloat = 30.0
  private var active: Bool = false

  private let frameSize = CGSize(width: 640, height: 200)

  func attach(messenger: FlutterBinaryMessenger) {
    let ch = FlutterMethodChannel(name: "xiaoqi_music/desktop_lyrics", binaryMessenger: messenger)
    self.channel = ch
    ch.setMethodCallHandler { [weak self] call, result in
      guard let self else {
        result(false)
        return
      }
      DispatchQueue.main.async {
        switch call.method {
        case "show":
          let args = call.arguments as? [String: Any] ?? [:]
          self.applyArgs(args)
          let started = self.startPip()
          result(started)
        case "update":
          let args = call.arguments as? [String: Any] ?? [:]
          self.applyArgs(args)
          if self.active {
            self.enqueueCurrentFrame()
            self.pipController?.invalidatePlaybackState()
          }
          result(nil)
        case "hide":
          self.stopPip(notifyFlutter: false)
          result(nil)
        default:
          result(FlutterMethodNotImplemented)
        }
      }
    }
  }

  private func applyArgs(_ args: [String: Any]) {
    if let lyric = args["lyric"] as? String {
      let trimmed = lyric.trimmingCharacters(in: .whitespacesAndNewlines)
      self.currentLyric = trimmed.isEmpty ? "♪" : trimmed
    }
    if let trans = args["translation"] as? String {
      self.currentTranslation = trans.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    if let playing = args["isPlaying"] as? Bool {
      self.isPlaying = playing
    }
    if let argb = args["accentColor"] as? Int {
      let r = CGFloat((argb >> 16) & 0xFF) / 255.0
      let g = CGFloat((argb >> 8) & 0xFF) / 255.0
      let b = CGFloat(argb & 0xFF) / 255.0
      self.accentColor = UIColor(red: r, green: g, blue: b, alpha: 1.0)
    }
    if let sizeNum = args["fontSize"] as? NSNumber {
      let raw = CGFloat(truncating: sizeNum)
      self.fontSize = min(max(raw * 1.45, 22.0), 42.0)
    }
  }

  private func activeKeyWindow() -> UIWindow? {
    for scene in UIApplication.shared.connectedScenes {
      guard let windowScene = scene as? UIWindowScene else { continue }
      if let win = windowScene.windows.first(where: { $0.isKeyWindow }) {
        return win
      }
      if let win = windowScene.windows.first {
        return win
      }
    }
    return nil
  }

  private func ensureAudioSessionForPip() {
    let session = AVAudioSession.sharedInstance()
    do {
      try session.setCategory(.playback, mode: .default, options: [])
      try session.setActive(true)
    } catch {
      // AudioService may already own the active session.
    }
  }

  private func startPip() -> Bool {
    guard AVPictureInPictureController.isPictureInPictureSupported() else {
      return false
    }
    ensureAudioSessionForPip()

    if let existing = pipController, existing.isPictureInPictureActive {
      active = true
      enqueueCurrentFrame()
      existing.invalidatePlaybackState()
      return true
    }

    guard let window = activeKeyWindow() else {
      return false
    }

    if hostView == nil {
      let container = UIView(frame: CGRect(x: 0, y: 0, width: 2, height: 2))
      container.backgroundColor = .clear
      container.isUserInteractionEnabled = false
      container.alpha = 0.01

      let layer = AVSampleBufferDisplayLayer()
      layer.frame = container.bounds
      layer.videoGravity = .resizeAspect
      container.layer.addSublayer(layer)
      window.addSubview(container)

      let contentSource = AVPictureInPictureController.ContentSource(
        sampleBufferDisplayLayer: layer,
        playbackDelegate: self
      )
      let controller = AVPictureInPictureController(contentSource: contentSource)
      controller.delegate = self
      controller.canStartPictureInPictureAutomaticallyFromInline = true

      self.hostView = container
      self.displayLayer = layer
      self.pipController = controller
    }

    active = true
    enqueueCurrentFrame()
    pipController?.invalidatePlaybackState()

    DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) { [weak self] in
      guard let self, self.active else { return }
      self.enqueueCurrentFrame()
      self.pipController?.startPictureInPicture()
    }

    refreshTimer?.invalidate()
    refreshTimer = Timer.scheduledTimer(withTimeInterval: 1.5, repeats: true) { [weak self] _ in
      guard let self, self.active else { return }
      self.enqueueCurrentFrame()
    }
    return true
  }

  private func stopPip(notifyFlutter: Bool) {
    active = false
    refreshTimer?.invalidate()
    refreshTimer = nil
    if let controller = pipController, controller.isPictureInPictureActive {
      controller.stopPictureInPicture()
    }
    if notifyFlutter {
      channel?.invokeMethod("closed", arguments: nil)
    }
  }

  private func enqueueCurrentFrame() {
    guard let layer = displayLayer else { return }
    if layer.status == .failed {
      layer.flush()
    }
    guard let buffer = renderLyricSampleBuffer() else { return }
    layer.flush()
    layer.enqueue(buffer)
  }

  private func renderLyricSampleBuffer() -> CMSampleBuffer? {
    let width = Int(frameSize.width)
    let height = Int(frameSize.height)
    let attrs: [CFString: Any] = [
      kCVPixelBufferCGImageCompatibilityKey: true,
      kCVPixelBufferCGBitmapContextCompatibilityKey: true,
      kCVPixelBufferIOSurfacePropertiesKey: [:] as CFDictionary,
    ]
    var pixelBufferOpt: CVPixelBuffer?
    let status = CVPixelBufferCreate(
      kCFAllocatorDefault,
      width,
      height,
      kCVPixelFormatType_32BGRA,
      attrs as CFDictionary,
      &pixelBufferOpt
    )
    guard status == kCVReturnSuccess, let pixelBuffer = pixelBufferOpt else {
      return nil
    }

    CVPixelBufferLockBaseAddress(pixelBuffer, [])
    defer { CVPixelBufferUnlockBaseAddress(pixelBuffer, []) }

    guard let baseAddr = CVPixelBufferGetBaseAddress(pixelBuffer) else { return nil }
    let bytesPerRow = CVPixelBufferGetBytesPerRow(pixelBuffer)
    let colorSpace = CGColorSpaceCreateDeviceRGB()
    let bitmapInfo = CGBitmapInfo.byteOrder32Little.rawValue | CGImageAlphaInfo.premultipliedFirst.rawValue

    guard let ctx = CGContext(
      data: baseAddr,
      width: width,
      height: height,
      bitsPerComponent: 8,
      bytesPerRow: bytesPerRow,
      space: colorSpace,
      bitmapInfo: bitmapInfo
    ) else {
      return nil
    }

    // Flip coordinate system to UIKit top-left origin for clean text layout.
    ctx.translateBy(x: 0, y: CGFloat(height))
    ctx.scaleBy(x: 1.0, y: -1.0)

    UIGraphicsPushContext(ctx)
    defer { UIGraphicsPopContext() }

    let rect = CGRect(origin: .zero, size: frameSize)

    // Cyber Aurora dark background gradient
    let bgColors = [
      UIColor(red: 0.035, green: 0.043, blue: 0.063, alpha: 1.0).cgColor,
      UIColor(red: 0.075, green: 0.102, blue: 0.165, alpha: 1.0).cgColor,
      UIColor(red: 0.055, green: 0.047, blue: 0.118, alpha: 1.0).cgColor,
    ] as CFArray
    if let grad = CGGradient(colorsSpace: colorSpace, colors: bgColors, locations: [0.0, 0.5, 1.0]) {
      ctx.drawLinearGradient(
        grad,
        start: CGPoint(x: 0, y: 0),
        end: CGPoint(x: rect.width, y: rect.height),
        options: []
      )
    }

    // Subtle accent top & bottom glow line
    accentColor.withAlphaComponent(0.65).setStroke()
    let borderPath = UIBezierPath(roundedRect: rect.insetBy(dx: 6, dy: 6), cornerRadius: 20)
    borderPath.lineWidth = 2.5
    borderPath.stroke()

    let paragraph = NSMutableParagraphStyle()
    paragraph.alignment = .center
    paragraph.lineBreakMode = .byTruncatingTail

    let hasTrans = !currentTranslation.isEmpty
    let mainAttrs: [NSAttributedString.Key: Any] = [
      .font: UIFont.systemFont(ofSize: fontSize, weight: .bold),
      .foregroundColor: accentColor,
      .paragraphStyle: paragraph,
    ]
    let mainRect = CGRect(
      x: 24,
      y: hasTrans ? 46 : 74,
      width: rect.width - 48,
      height: 52
    )
    (currentLyric as NSString).draw(in: mainRect, withAttributes: mainAttrs)

    if hasTrans {
      let transAttrs: [NSAttributedString.Key: Any] = [
        .font: UIFont.systemFont(ofSize: 20, weight: .medium),
        .foregroundColor: UIColor(white: 0.92, alpha: 0.88),
        .paragraphStyle: paragraph,
      ]
      let transRect = CGRect(x: 28, y: 112, width: rect.width - 56, height: 42)
      (currentTranslation as NSString).draw(in: transRect, withAttributes: transAttrs)
    }

    var formatDescOpt: CMVideoFormatDescription?
    CMVideoFormatDescriptionCreateForImageBuffer(
      allocator: kCFAllocatorDefault,
      imageBuffer: pixelBuffer,
      formatDescriptionOut: &formatDescOpt
    )
    guard let formatDesc = formatDescOpt else { return nil }

    let now = CMClockGetTime(CMClockGetHostTimeClock())
    var timing = CMSampleTimingInfo(
      duration: CMTime(value: 1, timescale: 2),
      presentationTimeStamp: now,
      decodeTimeStamp: .invalid
    )
    var sampleBufferOpt: CMSampleBuffer?
    CMSampleBufferCreateReadyWithImageBuffer(
      allocator: kCFAllocatorDefault,
      imageBuffer: pixelBuffer,
      formatDescription: formatDesc,
      sampleTiming: &timing,
      sampleBufferOut: &sampleBufferOpt
    )
    if let sample = sampleBufferOpt,
       let attachments = CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: true)
    {
      let dict = unsafeBitCast(CFArrayGetValueAtIndex(attachments, 0), to: CFMutableDictionary.self)
      CFDictionarySetValue(
        dict,
        Unmanaged.passUnretained(kCMSampleAttachmentKey_DisplayImmediately).toOpaque(),
        Unmanaged.passUnretained(kCFBooleanTrue).toOpaque()
      )
    }
    return sampleBufferOpt
  }

  // MARK: - AVPictureInPictureControllerDelegate

  func pictureInPictureControllerDidStopPictureInPicture(_ pictureInPictureController: AVPictureInPictureController) {
    stopPip(notifyFlutter: true)
  }

  func pictureInPictureController(
    _ pictureInPictureController: AVPictureInPictureController,
    failedToStartPictureInPictureWithError error: Error
  ) {
    stopPip(notifyFlutter: true)
  }

  // MARK: - AVPictureInPictureSampleBufferPlaybackDelegate

  func pictureInPictureController(_ pictureInPictureController: AVPictureInPictureController, setPlaying playing: Bool) {
    if playing != isPlaying {
      isPlaying = playing
      channel?.invokeMethod("togglePlayback", arguments: nil)
      pictureInPictureController.invalidatePlaybackState()
    }
  }

  func pictureInPictureControllerTimeRangeForPlayback(_ pictureInPictureController: AVPictureInPictureController) -> CMTimeRange {
    return CMTimeRange(start: .zero, duration: CMTime(seconds: 3600, preferredTimescale: 600))
  }

  func pictureInPictureControllerIsPlaybackPaused(_ pictureInPictureController: AVPictureInPictureController) -> Bool {
    return !isPlaying
  }

  func pictureInPictureController(_ pictureInPictureController: AVPictureInPictureController, didTransitionToRenderSize newRenderSize: CMVideoDimensions) {
    enqueueCurrentFrame()
  }

  func pictureInPictureController(
    _ pictureInPictureController: AVPictureInPictureController,
    skipByInterval skipInterval: CMTime,
    completion completionHandler: @escaping () -> Void
  ) {
    if skipInterval.seconds < 0 {
      channel?.invokeMethod("previous", arguments: nil)
    } else {
      channel?.invokeMethod("next", arguments: nil)
    }
    completionHandler()
  }
}
