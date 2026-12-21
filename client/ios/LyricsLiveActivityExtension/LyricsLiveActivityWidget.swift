import ActivityKit
import SwiftUI
import WidgetKit

@available(iOS 16.1, *)
private func accentUIColor(_ argb: Int) -> Color {
  let r = Double((argb >> 16) & 0xFF) / 255.0
  let g = Double((argb >> 8) & 0xFF) / 255.0
  let b = Double(argb & 0xFF) / 255.0
  return Color(red: r, green: g, blue: b)
}

@available(iOS 16.1, *)
struct LyricsLiveActivityWidget: Widget {
  var body: some WidgetConfiguration {
    ActivityConfiguration(for: LyricsActivityAttributes.self) { context in
      let accent = accentUIColor(context.state.accentColor)
      VStack(alignment: .leading, spacing: 6) {
        HStack(spacing: 6) {
          Image(systemName: context.state.isPlaying ? "waveform" : "music.note")
            .foregroundColor(accent)
            .font(.system(size: 13, weight: .bold))
          Text(context.attributes.songTitle)
            .font(.system(size: 12, weight: .semibold))
            .foregroundColor(.white.opacity(0.85))
            .lineLimit(1)
          if !context.attributes.artist.isEmpty {
            Text("· \(context.attributes.artist)")
              .font(.system(size: 11))
              .foregroundColor(.white.opacity(0.55))
              .lineLimit(1)
          }
          Spacer(minLength: 4)
        }
        Text(context.state.lyric)
          .font(.system(size: 15, weight: .bold))
          .foregroundColor(accent)
          .lineLimit(1)
        if !context.state.translation.isEmpty {
          Text(context.state.translation)
            .font(.system(size: 12, weight: .medium))
            .foregroundColor(.white.opacity(0.78))
            .lineLimit(1)
        }
        ProgressView(value: min(max(context.state.progress, 0.0), 1.0))
          .tint(accent)
      }
      .padding(.horizontal, 16)
      .padding(.vertical, 12)
      .activityBackgroundTint(Color(red: 0.05, green: 0.07, blue: 0.11))
      .activitySystemActionForegroundColor(accent)
    } dynamicIsland: { context in
      let accent = accentUIColor(context.state.accentColor)
      return DynamicIsland {
        DynamicIslandExpandedRegion(.leading) {
          HStack(spacing: 5) {
            Image(systemName: context.state.isPlaying ? "waveform" : "music.note")
              .foregroundColor(accent)
              .font(.system(size: 14, weight: .bold))
            Text(context.attributes.songTitle)
              .font(.system(size: 12, weight: .semibold))
              .foregroundColor(.white.opacity(0.88))
              .lineLimit(1)
          }
        }
        DynamicIslandExpandedRegion(.trailing) {
          if !context.attributes.artist.isEmpty {
            Text(context.attributes.artist)
              .font(.system(size: 11))
              .foregroundColor(.white.opacity(0.6))
              .lineLimit(1)
          }
        }
        DynamicIslandExpandedRegion(.center) {
          VStack(spacing: 4) {
            Text(context.state.lyric)
              .font(.system(size: 15, weight: .bold))
              .foregroundColor(accent)
              .lineLimit(1)
              .multilineTextAlignment(.center)
            if !context.state.translation.isEmpty {
              Text(context.state.translation)
                .font(.system(size: 11.5, weight: .medium))
                .foregroundColor(.white.opacity(0.78))
                .lineLimit(1)
                .multilineTextAlignment(.center)
            }
          }
        }
        DynamicIslandExpandedRegion(.bottom) {
          ProgressView(value: min(max(context.state.progress, 0.0), 1.0))
            .tint(accent)
            .padding(.horizontal, 8)
        }
      } compactLeading: {
        Image(systemName: context.state.isPlaying ? "waveform" : "music.note")
          .foregroundColor(accent)
          .font(.system(size: 12, weight: .bold))
      } compactTrailing: {
        Text(context.state.lyric)
          .font(.system(size: 12, weight: .semibold))
          .foregroundColor(accent)
          .lineLimit(1)
          .frame(maxWidth: 136, alignment: .trailing)
      } minimal: {
        Image(systemName: context.state.isPlaying ? "waveform" : "music.note")
          .foregroundColor(accent)
          .font(.system(size: 12, weight: .bold))
      }
      .keylineTint(accent)
    }
  }
}

@main
struct LyricsLiveActivityBundle: WidgetBundle {
  var body: some Widget {
    if #available(iOS 16.1, *) {
      LyricsLiveActivityWidget()
    }
  }
}
