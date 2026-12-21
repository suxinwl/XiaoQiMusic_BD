import Foundation
#if canImport(ActivityKit)
import ActivityKit

@available(iOS 16.1, *)
struct LyricsActivityAttributes: ActivityAttributes {
  public struct ContentState: Codable, Hashable {
    var lyric: String
    var translation: String
    var isPlaying: Bool
    var progress: Double
    var accentColor: Int
  }

  var songTitle: String
  var artist: String
}
#endif
