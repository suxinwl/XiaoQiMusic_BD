import 'dart:math';

import '../models/playlist.dart';
import '../models/song.dart';

/// 当前播放队列及播放模式决策。
///
/// 用户点击搜索结果或歌单歌曲时创建队列；模式变化不会重建队列。
class PlayQueue {
  /// 创建队列并定位到 [currentIndex]。
  PlayQueue({
    required List<Song> songs,
    required int currentIndex,
    this.sourcePlaylistId,
  }) : _songs = List<Song>.of(songs),
       _currentIndex = songs.isEmpty
           ? -1
           : currentIndex.clamp(0, songs.length - 1);

  final List<Song> _songs;
  int _currentIndex;
  final List<int> _upcomingShuffleIndices = <int>[];

  /// 队列来源歌单 ID；来自搜索结果时为空。
  final String? sourcePlaylistId;

  /// 队列歌曲快照。
  List<Song> get songs => List<Song>.unmodifiable(_songs);

  /// 当前歌曲下标；空队列为 -1。
  int get currentIndex => _currentIndex;

  /// 当前歌曲；空队列为空。
  Song? get current => _currentIndex >= 0 && _currentIndex < _songs.length
      ? _songs[_currentIndex]
      : null;

  /// 队列是否为空。
  bool get isEmpty => _songs.isEmpty;

  /// 预览接下来最多 [count] 首待播歌曲（供边听边预缓存引擎使用）。
  ///
  /// - 单曲循环：返回当前歌曲本身（用于零网络原地重播）。
  /// - 随机播放：预先生成确定性的后续随机序列，确保预缓存命中实际下一首。
  /// - 顺序循环：按队列顺序循环取后续去重曲目。
  List<Song> peekUpcoming(PlayMode mode, {int count = 3, Random? random}) {
    if (_songs.isEmpty || count <= 0) return const <Song>[];
    if (mode == PlayMode.repeatOne) {
      final cur = current;
      return cur == null ? const <Song>[] : <Song>[cur];
    }
    if (_songs.length == 1) {
      return <Song>[_songs.first];
    }
    if (mode == PlayMode.shuffle) {
      _fillUpcomingShuffle(count, random: random);
      final seen = <String>{};
      final out = <Song>[];
      for (final idx in _upcomingShuffleIndices) {
        if (idx < 0 || idx >= _songs.length) continue;
        final song = _songs[idx];
        if (seen.add(song.mediaKey)) {
          out.add(song);
          if (out.length >= count) break;
        }
      }
      return out;
    }
    final seen = <String>{};
    if (current != null) seen.add(current!.mediaKey);
    final out = <Song>[];
    for (var step = 1; step < _songs.length && out.length < count; step++) {
      final song = _songs[(_currentIndex + step) % _songs.length];
      if (seen.add(song.mediaKey)) {
        out.add(song);
      }
    }
    return out;
  }

  /// 播放完成后的下一首下标；单曲循环返回当前歌曲。
  int? indexAfterCompletion(PlayMode mode, {Random? random}) {
    if (_songs.isEmpty) {
      return null;
    }
    if (mode == PlayMode.repeatOne) {
      return _currentIndex;
    }
    if (mode == PlayMode.shuffle) {
      return _nextShuffleIndex(random);
    }
    return (_currentIndex + 1) % _songs.length;
  }

  /// 用户点击“下一首”时的目标下标。
  ///
  /// 即使当前是单曲循环，手动下一首仍然切换到队列中的下一首歌。
  int? indexAfterManualNext(PlayMode mode, {Random? random}) {
    if (_songs.isEmpty) {
      return null;
    }
    if (mode == PlayMode.shuffle) {
      return _nextShuffleIndex(random);
    }
    return (_currentIndex + 1) % _songs.length;
  }

  /// 用户点击“上一首”时的目标下标。
  int? indexAfterPrevious(PlayMode mode, {Random? random}) {
    if (_songs.isEmpty) {
      return null;
    }
    if (mode == PlayMode.shuffle) {
      return _randomIndex(random);
    }
    return (_currentIndex - 1 + _songs.length) % _songs.length;
  }

  /// 记录实际开始播放的队列下标。
  void moveTo(int index) {
    if (_songs.isEmpty) {
      _currentIndex = -1;
      _upcomingShuffleIndices.clear();
      return;
    }
    final clamped = index.clamp(0, _songs.length - 1);
    if (_upcomingShuffleIndices.isNotEmpty &&
        _upcomingShuffleIndices.first == clamped) {
      _upcomingShuffleIndices.removeAt(0);
    } else if (clamped != _currentIndex) {
      _upcomingShuffleIndices.clear();
    }
    _currentIndex = clamped;
  }

  /// 用新的歌单顺序替换队列，并尽量保持当前歌曲不变。
  ///
  /// 返回替换后是否仍然包含当前歌曲。
  bool replaceSongs(List<Song> songs) {
    final currentKey = current?.mediaKey;
    _upcomingShuffleIndices.clear();
    _songs
      ..clear()
      ..addAll(songs);
    if (_songs.isEmpty) {
      _currentIndex = -1;
      return false;
    }
    if (currentKey == null) {
      _currentIndex = _currentIndex.clamp(0, _songs.length - 1);
      return false;
    }
    final newIndex = _songs.indexWhere((song) => song.mediaKey == currentKey);
    if (newIndex < 0) {
      _currentIndex = _currentIndex.clamp(0, _songs.length - 1);
      return false;
    }
    _currentIndex = newIndex;
    return true;
  }

  void _fillUpcomingShuffle(int count, {Random? random}) {
    if (_songs.length <= 1) return;
    _upcomingShuffleIndices.removeWhere(
      (i) => i < 0 || i >= _songs.length || i == _currentIndex,
    );
    final rng = random ?? Random();
    var lastIdx = _upcomingShuffleIndices.isNotEmpty
        ? _upcomingShuffleIndices.last
        : _currentIndex;
    var guard = 0;
    while (_upcomingShuffleIndices.length < count && guard < count * 8) {
      guard++;
      var candidate = rng.nextInt(_songs.length - 1);
      if (candidate >= lastIdx) candidate++;
      if (_songs.length > count + 1 &&
          _upcomingShuffleIndices.contains(candidate)) {
        continue;
      }
      _upcomingShuffleIndices.add(candidate);
      lastIdx = candidate;
    }
  }

  int _nextShuffleIndex(Random? random) {
    // Drop any stale entries that are out of bounds or equal to currentIndex,
    // then return the front pre-rolled index without popping it — moveTo() will
    // consume it once the transition commits (preventing double-consume/clear).
    while (_upcomingShuffleIndices.isNotEmpty) {
      final idx = _upcomingShuffleIndices.first;
      if (idx >= 0 && idx < _songs.length && idx != _currentIndex) {
        return idx;
      }
      _upcomingShuffleIndices.removeAt(0);
    }
    return _randomIndex(random);
  }

  int _randomIndex(Random? random) {
    if (_songs.length <= 1) {
      return 0;
    }
    final source = random ?? Random();
    var next = source.nextInt(_songs.length - 1);
    if (next >= _currentIndex) {
      next++;
    }
    return next;
  }
}
