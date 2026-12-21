import Flutter
import Foundation
import UIKit
#if canImport(ActivityKit)
import ActivityKit
#endif

/// Bridges Flutter lyric ticks to iOS 16.1+ ActivityKit Live Activities (Dynamic Island
/// & Lock Screen bilingual lyric card). Opt-in via Settings toggle (default OFF so iOS
/// displays the single native Lock Screen Now Playing card & Dynamic Island waveform).
final class LiveActivityLyricsManager: NSObject {
  static let shared = LiveActivityLyricsManager()

  private var channel: FlutterMethodChannel?
  private var activeSongKey: String = ""

  func attach(messenger: FlutterBinaryMessenger) {
    let ch = FlutterMethodChannel(name: "xiaoqi_music/live_activity_lyrics", binaryMessenger: messenger)
    self.channel = ch
    ch.setMethodCallHandler { [weak self] call, result in
      guard let self else {
        result(false)
        return
      }
      DispatchQueue.main.async {
        switch call.method {
        case "update":
          let args = call.arguments as? [String: Any] ?? [:]
          self.handleUpdate(args)
          result(true)
        case "end":
          self.handleEnd()
          result(true)
        default:
          result(FlutterMethodNotImplemented)
        }
      }
    }
  }

  private func handleUpdate(_ args: [String: Any]) {
    #if canImport(ActivityKit)
    if #available(iOS 16.1, *) {
      guard ActivityAuthorizationInfo().areActivitiesEnabled else { return }
      let songTitle = (args["songTitle"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "小柒音乐"
      let artist = (args["artist"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
      let rawLyric = (args["lyric"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
      let lyric = rawLyric.isEmpty ? songTitle : rawLyric
      let translation = (args["translation"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
      let isPlaying = (args["isPlaying"] as? Bool) ?? false
      let progress = min(max((args["progress"] as? Double) ?? 0.0, 0.0), 1.0)
      let accentColor = (args["accentColor"] as? Int) ?? 0x00E5B0

      let state = LyricsActivityAttributes.ContentState(
        lyric: lyric,
        translation: translation,
        isPlaying: isPlaying,
        progress: progress,
        accentColor: accentColor
      )
      let nextSongKey = "\(songTitle)|\(artist)"

      Task {
        let existing = Activity<LyricsActivityAttributes>.activities
        if let current = existing.first, self.activeSongKey == nextSongKey {
          if #available(iOS 16.2, *) {
            await current.update(ActivityContent(state: state, staleDate: nil))
          } else {
            await current.update(using: state)
          }
          return
        }
        for old in existing {
          if #available(iOS 16.2, *) {
            await old.end(nil, dismissalPolicy: .immediate)
          } else {
            await old.end(dismissalPolicy: .immediate)
          }
        }
        let attrs = LyricsActivityAttributes(songTitle: songTitle, artist: artist)
        do {
          if #available(iOS 16.2, *) {
            _ = try Activity<LyricsActivityAttributes>.request(
              attributes: attrs,
              content: ActivityContent(state: state, staleDate: nil),
              pushType: nil
            )
          } else {
            _ = try Activity<LyricsActivityAttributes>.request(
              attributes: attrs,
              contentState: state,
              pushType: nil
            )
          }
          self.activeSongKey = nextSongKey
        } catch {
          // Live Activity request may be rejected when backgrounded; ignore safely.
        }
      }
    }
    #endif
  }

  private func handleEnd() {
    activeSongKey = ""
    #if canImport(ActivityKit)
    if #available(iOS 16.1, *) {
      Task {
        for activity in Activity<LyricsActivityAttributes>.activities {
          if #available(iOS 16.2, *) {
            await activity.end(nil, dismissalPolicy: .immediate)
          } else {
            await activity.end(dismissalPolicy: .immediate)
          }
        }
      }
    }
    #endif
  }
}
