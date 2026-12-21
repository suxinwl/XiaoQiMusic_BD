import Flutter
import UIKit

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    if let registrar = engineBridge.pluginRegistry.registrar(forPlugin: "PipLyricsPlugin") {
      PipLyricsManager.shared.attach(messenger: registrar.messenger())
    }
    if let registrar = engineBridge.pluginRegistry.registrar(forPlugin: "LiveActivityLyricsPlugin") {
      LiveActivityLyricsManager.shared.attach(messenger: registrar.messenger())
    }
    if let registrar = engineBridge.pluginRegistry.registrar(forPlugin: "AppLauncherPlugin") {
      attachAppLauncherChannel(messenger: registrar.messenger())
    }
  }

  private func attachAppLauncherChannel(messenger: FlutterBinaryMessenger) {
    let channel = FlutterMethodChannel(name: "xiaoqi_music/app_launcher", binaryMessenger: messenger)
    channel.setMethodCallHandler { call, result in
      DispatchQueue.main.async {
        switch call.method {
        case "saveImageToGallery":
          guard
            let args = call.arguments as? [String: Any],
            let typedData = args["bytes"] as? FlutterStandardTypedData,
            let image = UIImage(data: typedData.data)
          else {
            result(false)
            return
          }
          UIImageWriteToSavedPhotosAlbum(image, nil, nil, nil)
          result(true)
        case "launchApp":
          let args = call.arguments as? [String: Any] ?? [:]
          let uris = args["uris"] as? [String] ?? []
          for raw in uris {
            guard let url = URL(string: raw) else { continue }
            if UIApplication.shared.canOpenURL(url) {
              UIApplication.shared.open(url, options: [:]) { opened in
                result(opened)
              }
              return
            }
          }
          result(false)
        default:
          result(FlutterMethodNotImplemented)
        }
      }
    }
  }
}
