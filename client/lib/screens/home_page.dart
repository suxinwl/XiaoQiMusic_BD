import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../admin/admin_console_page.dart';
import '../api/music_api.dart';
import '../local_core/local_core_service.dart';
import '../local_core/xiaoqi_core_ffi.dart';
import '../lyrics/lrc_parser.dart';
import '../models/client_account.dart';
import '../models/lyric.dart';
import '../models/music_source.dart';
import '../models/playback.dart';
import '../models/playlist.dart';
import '../models/song.dart';
import '../platform/android_permissions.dart';
import '../platform/app_platform.dart';
import '../platform/desktop_lyrics_controller.dart';
import '../platform/desktop_tray_controller.dart';
import '../platform/download_file_export.dart';
import '../platform/ios_live_activity_lyrics.dart';
import '../player/android_playback_engine.dart';
import '../player/playback_engine.dart';
import '../player/playback_engine_factory.dart';
import '../player/play_queue.dart';
import '../services/download_service.dart';
import '../services/app_update_service.dart';
import '../services/playback_precache_service.dart';
import '../storage/local_library_store.dart';
import '../theme/app_theme.dart';
import '../widgets/account_dialog.dart';
import '../widgets/app_dialog.dart';
import '../widgets/app_update_dialog.dart';
import '../widgets/desktop_settings_page.dart';
import '../widgets/library_sidebar.dart';
import '../widgets/lyrics_panel.dart';
import '../widgets/member_dialogs.dart';
import '../widgets/mobile_home_page.dart';
import '../widgets/mobile_now_playing_page.dart';
import '../widgets/music_source_switcher.dart';
import '../widgets/music_source_badge.dart';
import '../widgets/mv_player_dialog.dart';
import '../widgets/neko/neko_peeker_companion.dart';
import '../widgets/neko/neko_workshop_dialog.dart';
import '../widgets/now_playing_page.dart';
import '../widgets/player_bar.dart';
import '../widgets/playlist_name_dialog.dart';
import '../widgets/suxin_network_image.dart';
import '../widgets/xiaoqi_discover_page.dart';
import '../widgets/xiaoqi_modals.dart';

/// 音乐主页：搜索、播放、歌词和本地歌单。
class HomePage extends StatefulWidget {
  /// 创建主页；测试或嵌入时可以注入 API、音乐库和播放引擎。
  const HomePage({
    super.key,
    this.api,
    this.libraryStore,
    this.playbackEngine,
    this.appUpdateService,
    this.enableUpdateChecks = true,
  });

  /// 可选的自定义 API 客户端。
  final MusicApi? api;

  /// 可选的本地音乐库；为空时打开默认应用数据目录。
  final LocalLibraryStore? libraryStore;

  /// 可选的播放引擎；为空时创建当前平台的默认实现。
  final PlaybackEngine? playbackEngine;

  /// 可选的自定义更新服务；为空时使用当前 API 创建默认实现。
  final AppUpdateService? appUpdateService;

  /// 是否启动后台周期更新检查；测试可关闭以避免定时器污染。
  final bool enableUpdateChecks;

  @override
  State<HomePage> createState() => _HomePageState();
}

class _HomePageState extends State<HomePage> with WidgetsBindingObserver {
  final TextEditingController _searchController = TextEditingController();
  final FocusNode _searchFocusNode = FocusNode();
  final ScrollController _resultsScrollController = ScrollController();
  final DownloadService _downloads = DownloadService();
  final GlobalKey<ScaffoldState> _scaffoldKey = GlobalKey<ScaffoldState>();
  final _mobilePlayerKey = GlobalKey<MobileNowPlayingPageState>();

  late final MusicApi _api;
  late final PlaybackEngine _player;
  late final bool _ownsApi;
  late final bool _ownsPlayer;
  late final bool _ownsStore;
  late final bool _ownsAppUpdates;
  late final DesktopLyricsController _desktopLyrics;
  late final DesktopTrayController _desktopTray;
  late final AppUpdateService _appUpdates;
  late final PlaybackPrecacheService _precache;
  late final StreamSubscription<Duration> _positionSubscription;
  late final StreamSubscription<Duration> _durationSubscription;
  late final StreamSubscription<PlaybackEngineState> _playerStateSubscription;
  late final StreamSubscription<void> _completeSubscription;

  LocalLibraryStore? _store;
  LibrarySnapshot? _snapshot;
  ClientAccountSession? _qqAccount;
  ClientAccountSession? _neteaseAccount;
  Map<MusicSource, ClientAccountSession?> _accountsBySource =
      <MusicSource, ClientAccountSession?>{};
  MusicSource _selectedSource = MusicSource.qq;
  final Map<String, Song> _songCache = <String, Song>{};

  ClientAccountSession? get _activeAccount =>
      _accountsBySource[_selectedSource] ??
      (_selectedSource == MusicSource.qq
          ? _qqAccount
          : _selectedSource == MusicSource.netease
          ? _neteaseAccount
          : null);

  List<Song> _searchResults = const <Song>[];
  final Map<MusicSource, List<Song>> _searchResultsBySource =
      <MusicSource, List<Song>>{};
  final Map<MusicSource, String> _searchQueryBySource = <MusicSource, String>{};
  List<Song> _playlistSongs = const <Song>[];
  List<LrcLine> _lyricLines = const <LrcLine>[];
  Map<int, String> _translations = const <int, String>{};
  Map<int, String> _romanizations = const <int, String>{};
  Song? _selectedSong;
  PlaybackResult? _playback;
  LyricData? _lyric;
  PlayQueue? _playQueue;

  Duration _position = Duration.zero;
  Duration _duration = Duration.zero;
  PlaybackEngineState _playerState = PlaybackEngineState.stopped;
  int _activeLyricIndex = -1;
  int _lyricSeekNonce = 0;
  int _searchSequence = 0;
  int _selectionSequence = 0;
  int _playlistSequence = 0;
  Future<void> _sourceOperations = Future<void>.value();

  bool _discoverSelected = true;
  bool _searchSelected = true;
  String? _selectedPlaylistId;
  PlayMode _playMode = PlayMode.sequentialLoop;
  double _volume = 0.8;
  String _preferredQualityQq = 'flac';
  String _preferredQualityNetease = 'flac';
  Map<MusicSource, String> _preferredQualitiesBySource = <MusicSource, String>{
    for (final src in MusicSource.values) src: 'flac',
  };

  bool _searching = false;
  bool _loadingLyrics = false;
  bool _loadingPlayback = false;
  bool _loadingPlaylist = false;
  bool _switchingQuality = false;
  bool _openingAccountLogin = false;
  bool _syncingCloudRouting = false;
  DateTime? _lastFailoverSyncAt;
  bool _refreshingRemotePlaylists = false;
  bool _desktopLyricsVisible = false;
  bool _showNowPlaying = false;
  int _mobileTab = 0;
  String? _searchError;
  String _lastSearchQuery = '';
  String? _lyricError;
  String? _playbackError;
  String? _playlistError;
  String? _libraryError;
  Timer? _volumeSaveTimer;
  Timer? _initialUpdateTimer;
  Timer? _updateTimer;
  final Set<String> _downloadingSongKeys = <String>{};
  final Map<String, double?> _downloadProgress = <String, double?>{};
  String _lastDesktopLyric = '';
  String _lastDesktopTranslation = '';
  bool _lastDesktopPlaying = false;
  bool Function(KeyEvent event)? _globalShortcutHandler;
  bool _checkingUpdate = false;
  String _currentVersionLabel = '读取中…';
  int? _promptedUpdateBuild;
  bool _pendingDesktopLyricsAfterPermission = false;
  bool _notificationPermissionChecked = false;
  bool _aggregateSearch = false;
  bool _serverOnline = true;
  int? _serverLatencyMs;
  bool _probingNodes = false;
  List<ServerNodeStatus> _nodeStatuses = const <ServerNodeStatus>[];
  MemberProfile? _member;
  bool _loadingDiscover = false;
  int _discoverSequence = 0;
  String _discoverBoardSource = 'all';
  String _discoverSquareSource = 'all';
  String _discoverSquareTag = '全部';
  bool _discoverAccessLocked = false;
  String _discoverAccessMode = 'open';
  List<Song> _discoverHotSongs = const <Song>[];
  List<DiscoverSongList> _discoverSongLists = const <DiscoverSongList>[];
  List<DiscoverLeaderboard> _discoverLeaderboards = const <DiscoverLeaderboard>[];
  List<String> _hotKeywords = const <String>[];
  bool _notificationsGranted = true;
  bool _batteryOptimizationIgnored = true;
  bool _overlayPermissionGranted = false;
  bool _lockScreenLyricsEnabled = true;
  bool _iosLiveActivityEnabled = false;
  double _desktopLyricsFontSize = 21.0;
  String _dspPreset = '极光空间环绕';
  bool _appInBackground = false;
  String _preResolvedNextKey = '';
  int _backgroundRetryCount = 0;
  Timer? _backgroundRetryTimer;
  String _lastLiveActivitySignature = '';
  int _cachedAudioBytes = 0;

  @override
  void initState() {
    super.initState();
    final localCore = LocalCoreService.instance;
    _api = widget.api ??
        MusicApi(
          baseUrl: localCore.isRunning ? localCore.baseUrl : null,
        );
    if (widget.api == null) {
      localCore.addEndpointListener(_handleLocalCoreEndpointChanged);
    }
    _api.pool.onChanged = _handlePoolChanged;
    _ownsAppUpdates = widget.appUpdateService == null;
    _appUpdates = widget.appUpdateService ?? AppUpdateService(api: _api);
    _ownsApi = widget.api == null;
    final injectedPlayer = widget.playbackEngine;
    _player = injectedPlayer ?? createPlaybackEngine();
    // Mobile (iOS/Android) SystemMediaPlaybackEngine is a process-wide
    // AudioService singleton; HomePage teardown must never dispose it.
    _ownsPlayer =
        injectedPlayer == null && _player is! SystemMediaPlaybackEngine;
    _ownsStore = widget.libraryStore == null;
    _precache = PlaybackPrecacheService(
      api: _api,
      isActiveBufferHealthy: () {
        final p = _player;
        return p is AndroidPlaybackEngine ? p.isBufferAheadHealthy() : true;
      },
    );
    SuxinThemeController.instance.addListener(_handleThemeChanged);
    NekoWorkshopController.instance.addListener(_handleThemeChanged);
    final mediaPlayer = _player;
    if (mediaPlayer is SystemMediaPlaybackEngine) {
      (mediaPlayer as SystemMediaPlaybackEngine).bindSystemControls(
        previous: () async {
          if (mounted) _playPrevious();
        },
        next: () async {
          if (mounted) _playNext();
        },
        retry: _retrySystemPlayback,
        closeDesktopLyrics: _closeDesktopLyricsFromSystem,
      );
      (mediaPlayer as SystemMediaPlaybackEngine).setDesktopLyricsVisible(
        _desktopLyricsVisible,
      );
    }
    _desktopLyrics = DesktopLyricsController(
      onClosed: _handleDesktopLyricsClosed,
      onToggle: () => unawaited(_toggleDesktopLyrics()),
      onPrevious: _playPrevious,
      onTogglePlayback: () => unawaited(_togglePlayback()),
      onNext: _playNext,
    );
    _desktopTray = DesktopTrayController(
      onTogglePlayback: _togglePlayback,
      onPrevious: () async {
        _playPrevious();
      },
      onNext: () async {
        _playNext();
      },
      onToggleDesktopLyrics: _toggleDesktopLyrics,
      onOpenSettings: _openSettingsPage,
    );
    WidgetsBinding.instance.addObserver(this);
    _positionSubscription = _player.onPositionChanged.listen(
      _handlePositionChanged,
      onError: _handlePlayerStreamError,
    );
    _durationSubscription = _player.onDurationChanged.listen(
      _handleDurationChanged,
      onError: _handlePlayerStreamError,
    );
    _playerStateSubscription = _player.onStateChanged.listen((state) {
      if (!mounted) {
        return;
      }
      if (_appInBackground) {
        _playerState = state;
      } else {
        setState(() => _playerState = state);
      }
      if (state == PlaybackEngineState.stopped) {
        _precache.pause();
      }
      _desktopTray.updatePlaybackState(
        playing: state == PlaybackEngineState.playing,
      );
      _syncDesktopLyrics(force: true);
    }, onError: _handlePlayerStreamError);
    _completeSubscription = _player.onComplete.listen((_) {
      _handlePlaybackCompleted();
    }, onError: _handlePlayerStreamError);
    _globalShortcutHandler = _handleGlobalShortcut;
    HardwareKeyboard.instance.addHandler(_globalShortcutHandler!);
    _api.onFailoverToStandby = (standby) {
      final now = DateTime.now();
      if (_lastFailoverSyncAt != null &&
          now.difference(_lastFailoverSyncAt!) < const Duration(seconds: 30)) {
        return;
      }
      _lastFailoverSyncAt = now;
      unawaited(_syncCloudRouting(preferredHostOrigin: standby));
    };
    unawaited(_initializeLibrary());
    unawaited(_initializeUpdateChecks());
    unawaited(_desktopTray.initialize());
    unawaited(_refreshKeepAlivePermissions());
    if (AppPlatform.isMobile) {
      _aggregateSearch = true;
    }
  }

  void _handleThemeChanged() {
    if (!mounted) return;
    setState(() {});
  }

  void _handlePoolChanged() {
    if (!mounted) return;
    setState(() {});
  }

  void _handleLocalCoreEndpointChanged(LocalCoreEngineStatus status) {
    if (!status.ok || !status.running || status.baseUrl.isEmpty) return;
    _api.pool.setOrigin(status.baseUrl, manual: true);
    if (mounted) {
      setState(() {});
    }
  }

  Future<void> _openLocalAdminConsole({int initialTabIndex = 0}) async {
    await Navigator.of(context).push<void>(
      MaterialPageRoute<void>(
        builder: (context) => LocalAdminConsolePage(
          coreService: LocalCoreService.instance,
          initialTabIndex: initialTabIndex,
        ),
      ),
    );
    if (!mounted) return;
    setState(() {});
    unawaited(_pingServerAndTelemetry());
  }

  @override
  void dispose() {
    if (_ownsApi) {
      LocalCoreService.instance.removeEndpointListener(
        _handleLocalCoreEndpointChanged,
      );
    }
    SuxinThemeController.instance.removeListener(_handleThemeChanged);
    NekoWorkshopController.instance.removeListener(_handleThemeChanged);
    WidgetsBinding.instance.removeObserver(this);
    _searchSequence++;
    _selectionSequence++;
    _playlistSequence++;
    _volumeSaveTimer?.cancel();
    _initialUpdateTimer?.cancel();
    _updateTimer?.cancel();
    _backgroundRetryTimer?.cancel();
    _precache.dispose();
    unawaited(IosLiveActivityLyrics.end());
    _searchController.dispose();
    _searchFocusNode.dispose();
    _resultsScrollController.dispose();
    _positionSubscription.cancel();
    _durationSubscription.cancel();
    _playerStateSubscription.cancel();
    _completeSubscription.cancel();
    final keyHandler = _globalShortcutHandler;
    if (keyHandler != null) {
      HardwareKeyboard.instance.removeHandler(keyHandler);
    }
    if (_ownsPlayer) {
      unawaited(_player.dispose());
    }
    _downloads.close();
    if (_ownsAppUpdates) {
      _appUpdates.close();
    }
    unawaited(_desktopTray.dispose());
    unawaited(_desktopLyrics.dispose());
    if (identical(_api.pool.onChanged, _handlePoolChanged)) {
      _api.pool.onChanged = null;
    }
    if (_ownsApi) {
      _api.close();
    }
    if (_ownsStore) {
      _store?.close();
    }
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    super.didChangeAppLifecycleState(state);
    _appInBackground = state != AppLifecycleState.resumed;
    if (state != AppLifecycleState.resumed) {
      return;
    }
    if (_ownsApi && LocalCoreService.instance.isRunning) {
      unawaited(LocalCoreService.instance.ensureListener());
    }
    if (mounted) {
      setState(() {});
    }
    unawaited(_refreshKeepAlivePermissions());
    unawaited(_refreshPrecacheStats());
    final savedMemberToken = _store?.memberToken ?? '';
    if (savedMemberToken.isNotEmpty) {
      unawaited(_refreshMemberSession());
    }
    if (AppPlatform.isMobile &&
        ((_discoverAccessLocked && _member != null) ||
            (_discoverLeaderboards.isEmpty && !_loadingDiscover))) {
      unawaited(_loadDiscoverAndTelemetry(force: true));
    }
    // Auto-recover if a background/locked-screen network hiccup stalled playback or lyrics.
    final song = _selectedSong;
    if (song != null) {
      if (_playbackError != null && !_loadingPlayback && !_switchingQuality) {
        _backgroundRetryTimer?.cancel();
        _backgroundRetryCount = 0;
        unawaited(_retrySystemPlayback());
      }
      if (_lyricError != null && !_loadingLyrics) {
        setState(() {
          _loadingLyrics = true;
          _lyricError = null;
        });
        unawaited(_loadLyrics(song, _selectionSequence));
      }
    }
    if (!_pendingDesktopLyricsAfterPermission) {
      return;
    }
    _pendingDesktopLyricsAfterPermission = false;
    unawaited(
      Future<void>.delayed(const Duration(milliseconds: 280), () async {
        if (!mounted) return;
        await _showDesktopLyrics(returningFromPermission: true);
      }),
    );
  }

  Future<void> _refreshKeepAlivePermissions() async {
    if (AppPlatform.current != AppPlatformKind.android) return;
    final results = await Future.wait<bool>(<Future<bool>>[
      androidNotificationsEnabled(),
      androidBatteryOptimizationIgnored(),
      androidOverlayPermissionGranted(),
    ]);
    if (!mounted) return;
    setState(() {
      _notificationsGranted = results[0];
      _batteryOptimizationIgnored = results[1];
      _overlayPermissionGranted = results[2];
    });
  }

  Future<void> _pingServerAndTelemetry() async {
    final latency = await _api.measureLatencyMs();
    if (!mounted) return;
    setState(() {
      _serverOnline = latency != null;
      _serverLatencyMs = latency;
    });
  }

  Future<void> _probeServerNodes() async {
    if (_probingNodes) return;
    setState(() => _probingNodes = true);
    try {
      final results = await _api.probeOfficialNodes();
      if (!mounted) return;
      ServerNodeStatus? activeStatus;
      for (final item in results) {
        if (item.origin == _api.baseUrl) {
          activeStatus = item;
          break;
        }
      }
      setState(() {
        _nodeStatuses = results;
        if (activeStatus != null) {
          _serverOnline = activeStatus.reachable;
          _serverLatencyMs = activeStatus.reachable
              ? activeStatus.latencyMs
              : null;
        }
      });
    } finally {
      if (mounted) {
        setState(() => _probingNodes = false);
      }
    }
  }

  Future<void> _switchServerNode(String nextUrl) async {
    final normalized = OriginPool.normalizeOrigin(nextUrl);
    final previous = _api.baseUrl;
    final sameOfficialCluster =
        _api.pool.isOfficialOrigin(previous) &&
        _api.pool.isOfficialOrigin(normalized);
    _api.setBaseUrl(normalized);
    _store?.setCustomServerUrl(_api.baseUrl);
    if (!sameOfficialCluster &&
        (_member != null || (_store?.memberToken.isNotEmpty ?? false))) {
      await _logoutMember();
    }
    if (!mounted) return;
    setState(() => _snapshot = _store?.snapshot());
    unawaited(_pingServerAndTelemetry());
    unawaited(_loadDiscoverAndTelemetry(force: true));
    _showSnackBar('已切换至 ${_api.pool.activeNodeLabel}');
  }

  void _selectRoutingMode(OriginRoutingMode mode) {
    _api.routingMode = mode;
    _store?.setRoutingMode(mode);
    if (!mounted) return;
    setState(() => _snapshot = _store?.snapshot());
    _showSnackBar('路由策略已切换为 ${mode.label}');
  }

  Future<void> _syncCloudRouting({
    bool force = false,
    bool showFeedback = false,
    String? preferredHostOrigin,
  }) async {
    if (_syncingCloudRouting) return;
    if (!force && _api.pool.manualOverride) return;
    if (mounted) {
      setState(() => _syncingCloudRouting = true);
    } else {
      _syncingCloudRouting = true;
    }
    try {
      final remote = await _api.fetchClientRoutingConfig(
        preferredHostOrigin: preferredHostOrigin,
      );
      if (remote == null) {
        if (showFeedback && mounted) {
          _showSnackBar('暂未拉取到云端主/备/次域名配置');
        }
        return;
      }
      final previousOrigin = _api.baseUrl;
      final applied = _api.pool.applyRoutingConfig(remote, force: force);
      if (applied) {
        _store?.setRemoteRoutingConfigJson(remote.encode());
        _store?.setManualRoutingOverride(false);
        _store?.setCustomServerUrl(_api.baseUrl);
        if (mounted) {
          setState(() => _snapshot = _store?.snapshot());
        }
        if (_api.baseUrl != previousOrigin) {
          if ((_store?.memberToken ?? '').isNotEmpty) {
            unawaited(_refreshMemberSession());
          }
          unawaited(_loadDiscoverAndTelemetry(force: true));
        }
        if (showFeedback && mounted) {
          _showSnackBar('已同步云端最新节点：${_api.pool.activeNodeLabel}');
        }
      } else if (showFeedback && mounted) {
        _showSnackBar('当前已是最新云端域名配置');
      }
    } on Object {
      if (showFeedback && mounted) {
        _showSnackBar('同步云端域名配置失败，请稍后重试');
      }
    } finally {
      if (mounted) {
        setState(() => _syncingCloudRouting = false);
      } else {
        _syncingCloudRouting = false;
      }
    }
  }

  Future<void> _resetRoutingToCloud() async {
    _api.pool.resetToDefaults();
    _store?.setManualRoutingOverride(false);
    _store?.setRemoteRoutingConfigJson('');
    _store?.setCustomServerUrl(_api.baseUrl);
    if (mounted) {
      setState(() => _snapshot = _store?.snapshot());
    }
    await _syncCloudRouting(force: true, showFeedback: true);
    unawaited(_pingServerAndTelemetry());
  }

  Future<void> _handleMobileDiscoverRefresh() async {
    final tasks = <Future<void>>[
      _loadDiscoverAndTelemetry(force: true),
    ];
    if ((_store?.memberToken ?? '').isNotEmpty) {
      tasks.add(_refreshMemberSession());
    }
    if (_activeAccount?.canSwitch == true) {
      tasks.add(_refreshRemotePlaylists(silent: true));
    }
    await Future.wait<void>(tasks);
  }

  Future<void> _loadDiscoverAndTelemetry({bool force = false}) async {
    if (_loadingDiscover && !force) return;
    final seq = ++_discoverSequence;
    if (mounted) {
      setState(() => _loadingDiscover = true);
    } else {
      _loadingDiscover = true;
    }
    unawaited(_pingServerAndTelemetry());
    final discoverSource = _selectedSource.discoverCode;
    final boardSource = _discoverBoardSource;
    final squareSource = _discoverSquareSource;
    final squareTag = squareSource == 'wy' ? _discoverSquareTag : '';
    final hotSource = _aggregateSearch || discoverSource == 'wy'
        ? 'tx'
        : discoverSource;
    try {
      final results = await Future.wait<Object?>(<Future<Object?>>[
        _api.fetchConfig(),
        _api.fetchHotKeywords(source: hotSource),
        _api.fetchLeaderboards(source: boardSource),
        _api.fetchSongLists(source: squareSource, tagId: squareTag),
      ]);
      if (!mounted || seq != _discoverSequence) return;
      final config = results[0] as PlayerServerConfig?;
      final hotWords = results[1] as List<String>;
      final boards = results[2] as List<DiscoverLeaderboard>;
      final lists = results[3] as List<DiscoverSongList>;
      final locked = config != null && !config.accessUnlocked;
      List<Song> hotSongs = _discoverHotSongs;
      if (boards.isNotEmpty) {
        try {
          final fetched = await _api.fetchLeaderboardTracks(
            boards.first.source,
            boards.first.bangId,
          );
          if (!mounted || seq != _discoverSequence) return;
          if (fetched.isNotEmpty) {
            hotSongs = fetched;
            _cacheSongs(fetched);
          }
        } on Object {
          // Keep previous hot list on transient error.
        }
      }
      if (!mounted || seq != _discoverSequence) return;
      setState(() {
        _discoverAccessLocked = locked;
        if (config != null) {
          _discoverAccessMode = config.playerAuthMode;
        }
        if (hotWords.isNotEmpty) _hotKeywords = hotWords;
        if (boards.isNotEmpty || !locked) _discoverLeaderboards = boards;
        if (lists.isNotEmpty || !locked) _discoverSongLists = lists;
        _discoverHotSongs = hotSongs;
        _loadingDiscover = false;
      });
    } on Object {
      if (mounted && seq == _discoverSequence) {
        setState(() => _loadingDiscover = false);
      }
    }
  }

  Future<void> _selectDiscoverBoardSource(String source) async {
    if (_discoverBoardSource == source) return;
    setState(() => _discoverBoardSource = source);
    try {
      final boards = await _api.fetchLeaderboards(source: source);
      if (!mounted || _discoverBoardSource != source) return;
      setState(() => _discoverLeaderboards = boards);
    } on Object {
      // Ignore transient network failure.
    }
  }

  Future<void> _selectDiscoverSquareSource(String source) async {
    if (_discoverSquareSource == source) return;
    setState(() {
      _discoverSquareSource = source;
      if (source != 'wy') {
        _discoverSquareTag = '全部';
      }
    });
    try {
      final tag = source == 'wy' ? _discoverSquareTag : '';
      final lists = await _api.fetchSongLists(source: source, tagId: tag);
      if (!mounted || _discoverSquareSource != source) return;
      setState(() => _discoverSongLists = lists);
    } on Object {
      // Ignore transient network failure.
    }
  }

  Future<void> _selectDiscoverSquareTag(String tag) async {
    if (_discoverSquareTag == tag) return;
    setState(() => _discoverSquareTag = tag);
    try {
      final lists = await _api.fetchSongLists(
        source: _discoverSquareSource,
        tagId: tag,
      );
      if (!mounted || _discoverSquareTag != tag) return;
      setState(() => _discoverSongLists = lists);
    } on Object {
      // Ignore transient network failure.
    }
  }

  Future<void> _promptUnlockDiscoverAccess() async {
    if (_discoverAccessMode == 'member') {
      await _openMemberAuth();
      if (mounted) {
        unawaited(_loadDiscoverAndTelemetry());
      }
      return;
    }
    final codeCtrl = TextEditingController(text: _api.passcode);
    bool busy = false;
    String? errText;
    final unlocked = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => StatefulBuilder(
        builder: (context, setDialogState) => AppDialog(
          title: '输入服务端访问口令',
          description: '管理员开启了播放器访问口令保护，验证一次后将保存在本机并自动解锁六平台榜单与歌单广场。',
          icon: Icons.lock_open_rounded,
          width: 420,
          actions: <Widget>[
            TextButton(
              onPressed: busy ? null : () => Navigator.of(dialogContext).pop(false),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: busy
                  ? null
                  : () async {
                      final code = codeCtrl.text.trim();
                      if (code.isEmpty) {
                        setDialogState(() => errText = '请输入访问口令');
                        return;
                      }
                      setDialogState(() {
                        busy = true;
                        errText = null;
                      });
                      try {
                        final ok = await _api.verifyPasscode(code);
                        if (!ok) {
                          setDialogState(() {
                            busy = false;
                            errText = '访问口令错误，请重试';
                          });
                          return;
                        }
                        _store?.setPlayerPasscode(_api.passcode);
                        if (dialogContext.mounted) {
                          Navigator.of(dialogContext).pop(true);
                        }
                      } on Object catch (err) {
                        setDialogState(() {
                          busy = false;
                          errText = _messageFor(err);
                        });
                      }
                    },
              child: Text(busy ? '验证中…' : '立即解锁'),
            ),
          ],
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              TextField(
                controller: codeCtrl,
                obscureText: true,
                autofocus: true,
                decoration: const InputDecoration(
                  labelText: '访问口令',
                  hintText: '输入管理员设置的访问口令',
                ),
              ),
              if (errText != null) ...<Widget>[
                const SizedBox(height: 8),
                Text(
                  errText!,
                  style: TextStyle(color: AppColors.error, fontSize: 12),
                ),
              ],
            ],
          ),
        ),
      ),
    );
    codeCtrl.dispose();
    if (unlocked == true && mounted) {
      setState(() => _discoverAccessLocked = false);
      _showSnackBar('访问口令验证成功，正在刷新发现页…');
      unawaited(_loadDiscoverAndTelemetry());
    }
  }

  Future<void> _refreshMemberSession() async {
    final token = _store?.memberToken ?? '';
    if (token.isEmpty) return;
    _api.setMemberToken(token);
    try {
      final verified = await _api.memberMe();
      if (!mounted) return;
      if (verified != null) {
        _persistMember(verified, token);
        if (_discoverAccessLocked ||
            (_discoverLeaderboards.isEmpty && !_loadingDiscover)) {
          unawaited(_loadDiscoverAndTelemetry(force: true));
        }
      } else {
        _clearSavedMember();
        unawaited(_loadDiscoverAndTelemetry(force: true));
      }
    } on Object {
      // Keep cached member on transient offline launch.
    }
  }

  void _persistMember(MemberProfile profile, String token) {
    _api.setMemberToken(token);
    _store?.setMemberToken(token);
    _store?.setMemberProfileJson(jsonEncode(profile.toJson()));
    if (mounted) {
      setState(() => _member = profile);
    }
  }

  void _clearSavedMember() {
    _api.setMemberToken('');
    _store?.setMemberToken('');
    _store?.setMemberProfileJson('');
    if (mounted) {
      setState(() => _member = null);
    }
  }

  Future<void> _openMemberAuth({bool initialRegister = false}) async {
    final result = await showMemberAuthDialog(
      context,
      api: _api,
      initialRegister: initialRegister,
    );
    if (result == null || !mounted) return;
    _persistMember(result.member, result.token);
    if (_discoverAccessLocked) {
      setState(() => _discoverAccessLocked = false);
    }
    unawaited(_loadDiscoverAndTelemetry(force: true));
    _showSnackBar('欢迎回来，${result.member.displayName}');
  }

  Future<void> _openMemberProfileEdit() async {
    final current = _member;
    if (current == null) {
      await _openMemberAuth();
      return;
    }
    final updated = await showMemberProfileDialog(
      context,
      api: _api,
      current: current,
    );
    if (updated == null || !mounted) return;
    _persistMember(updated, _store?.memberToken ?? '');
    _showSnackBar('个人资料已更新');
  }

  Future<void> _openMemberPasswordChange() async {
    if (_member == null) {
      await _openMemberAuth();
      return;
    }
    final ok = await showMemberPasswordDialog(context, api: _api);
    if (ok == true && mounted) {
      _showSnackBar('登录密码已修改成功');
    }
  }

  Future<void> _logoutMember() async {
    await _api.memberLogout();
    _clearSavedMember();
    unawaited(_loadDiscoverAndTelemetry(force: true));
    if (mounted) {
      _showSnackBar('已退出个人账号');
    }
  }

  Future<void> _initializeLibrary() async {
    try {
      final store =
          widget.libraryStore ?? await LocalLibraryStore.openDefault();
      final snapshot = store.snapshot();
      final cachedSongs = store.loadCachedSongs();
      _songCache.addAll(cachedSongs);
      // Restore saved dual-axis theme, appearance & NekoGravity workshop config immediately.
      NekoWorkshopController.instance.bindPersistence(store.setNekoWorkshopJson);
      NekoWorkshopController.instance.loadFromJsonString(store.nekoWorkshopJson);
      SuxinThemeController.instance.applySaved(
        themeId: snapshot.themeId,
        appearanceId: snapshot.appearanceId,
      );
      // Local edition: always bind to the in-process embedded Go engine when running.
      final localCore = LocalCoreService.instance;
      if (_ownsApi && localCore.isRunning) {
        _api.pool.setOrigin(localCore.baseUrl, manual: true);
      } else {
        _api.routingMode = snapshot.routingMode;
        final manualOverride = store.manualRoutingOverride;
        final cachedRouting = MusicRoutingConfig.tryDecode(
          store.remoteRoutingConfigJson,
        );
        if (cachedRouting != null && !manualOverride) {
          final primaryLegacy = OriginPool.isLegacyClusterHost(
            cachedRouting.primary.origin,
          );
          if (primaryLegacy) {
            store.setRemoteRoutingConfigJson('');
          } else {
            _api.pool.applyRoutingConfig(cachedRouting, force: true);
          }
        }
        final savedServerUrl = snapshot.customServerUrl.trim();
        if (savedServerUrl.isNotEmpty) {
          final shouldUpgradeDefault = OriginPool.isRetiredOrigin(savedServerUrl) ||
              (!manualOverride && OriginPool.isLegacyClusterHost(savedServerUrl));
          final effectiveUrl = shouldUpgradeDefault
              ? _api.pool.preferredOrigin
              : OriginPool.normalizeOrigin(savedServerUrl);
          if (effectiveUrl != savedServerUrl) {
            store.setCustomServerUrl(effectiveUrl);
          }
          try {
            if (manualOverride && !_api.pool.isOfficialOrigin(effectiveUrl)) {
              _api.pool.updateManualNodes(primaryOrigin: effectiveUrl);
            } else {
              _api.pool.setOrigin(effectiveUrl, manual: false);
            }
          } on Object {
            // Keep default URL if saved custom URL is malformed.
          }
        }
        if (!localCore.isRunning && !_api.baseUrl.contains('127.0.0.1')) {
          unawaited(_syncCloudRouting());
        }
      }
      for (final src in MusicSource.values) {
        _api.setAccount(src, snapshot.accountFor(src));
      }
      _api.setActiveAccount(
        snapshot.selectedSource,
        snapshot.accountFor(snapshot.selectedSource),
      );
      final effectiveVolume = AppPlatform.current == AppPlatformKind.android
          ? 1.0
          : snapshot.volume;
      await _player.setVolume(effectiveVolume);
      if (!mounted) {
        if (_ownsStore) {
          store.close();
        }
        return;
      }
      final savedPasscode = store.playerPasscode;
      if (savedPasscode.isNotEmpty) {
        _api.setPasscode(savedPasscode);
      }
      final savedMemberToken = store.memberToken;
      MemberProfile? savedMember;
      if (savedMemberToken.isNotEmpty) {
        _api.setMemberToken(savedMemberToken);
        final rawMember = store.memberProfileJson;
        if (rawMember.isNotEmpty) {
          try {
            final decoded = jsonDecode(rawMember);
            if (decoded is Map<String, dynamic>) {
              savedMember = MemberProfile.fromJson(decoded);
            }
          } on Object {
            // Ignore malformed cached profile.
          }
        }
      }
      setState(() {
        _store = store;
        _snapshot = snapshot;
        _selectedSource = snapshot.selectedSource;
        _qqAccount = snapshot.qqAccount;
        _neteaseAccount = snapshot.neteaseAccount;
        _accountsBySource = Map<MusicSource, ClientAccountSession?>.of(
          snapshot.accountsBySource,
        );
        _member = savedMember;
        _playMode = snapshot.playMode;
        _volume = effectiveVolume;
        _preferredQualityQq = snapshot.preferredQualityQq;
        _preferredQualityNetease = snapshot.preferredQualityNetease;
        _preferredQualitiesBySource = Map<MusicSource, String>.of(
          snapshot.preferredQualities,
        );
        _lockScreenLyricsEnabled = store.lockScreenLyricsEnabled;
        _iosLiveActivityEnabled = store.iosLiveActivityEnabled;
        _desktopLyricsFontSize = store.desktopLyricsFontSize;
        _dspPreset = store.dspPreset;
        _libraryError = null;
      });
      unawaited(_precache.warmIndex().then((_) => _refreshPrecacheStats()));
      if (savedMemberToken.isNotEmpty) {
        unawaited(_refreshMemberSession());
      }
      unawaited(_loadDiscoverAndTelemetry(force: true));
      if (_activeAccount?.canSwitch == true) {
        unawaited(_refreshRemotePlaylists(silent: true));
      }
    } on Object catch (error) {
      if (!mounted) {
        return;
      }
      setState(() => _libraryError = '本地歌单加载失败：${_messageFor(error)}');
      unawaited(_loadDiscoverAndTelemetry(force: true));
    }
  }

  Future<void> _initializeUpdateChecks() async {
    final label = await _appUpdates.currentVersionLabel();
    if (!mounted) return;
    setState(() => _currentVersionLabel = label);
    // Local edition does not poll external release servers automatically.
    if (!widget.enableUpdateChecks ||
        LocalCoreService.instance.isRunning ||
        _api.baseUrl.contains('127.0.0.1')) {
      return;
    }
    _initialUpdateTimer = Timer(
      const Duration(seconds: 15),
      () => unawaited(_checkForUpdates()),
    );
    _updateTimer = Timer.periodic(
      const Duration(hours: 6),
      (_) => unawaited(_checkForUpdates()),
    );
  }

  Future<void> _checkForUpdates({bool manual = false}) async {
    if (_checkingUpdate) {
      if (manual) _showSnackBar('正在检查更新，请稍候');
      return;
    }
    setState(() => _checkingUpdate = true);
    try {
      final update = await _appUpdates.check();
      if (!mounted) return;
      setState(() => _checkingUpdate = false);
      if (!update.available) {
        if (manual) _showSnackBar('当前已是最新版本');
        return;
      }
      if (!manual && _promptedUpdateBuild == update.buildNumber) {
        return;
      }
      _promptedUpdateBuild = update.buildNumber;
      await AppUpdateDialog.show(context, update: update, service: _appUpdates);
    } on Object catch (error) {
      if (manual && mounted) {
        _showSnackBar('检查更新失败：${_messageFor(error)}');
      }
    } finally {
      if (mounted) setState(() => _checkingUpdate = false);
    }
  }

  Future<void> _openNekoWorkshop() async {
    await showNekoWorkshopModal(
      context,
      onThemeSelected: _handleThemeSelected,
    );
  }

  Future<void> _openSettingsPage() async {
    await Navigator.of(context).push<void>(
      MaterialPageRoute<void>(
        builder: (context) => DesktopSettingsPage(
          currentVersion: _currentVersionLabel,
          service: _appUpdates,
          store: _store,
          onOpenNekoWorkshop: () => unawaited(_openNekoWorkshop()),
          onOpenLocalAdmin: ({int initialTabIndex = 0}) =>
              unawaited(_openLocalAdminConsole(initialTabIndex: initialTabIndex)),
          onServerChanged: () {
            if (!mounted) return;
            setState(() => _snapshot = _store?.snapshot());
          },
          desktopLyricsVisible: _desktopLyricsVisible,
          lockScreenLyricsEnabled: _lockScreenLyricsEnabled,
          iosLiveActivityEnabled: _iosLiveActivityEnabled,
          notificationsGranted: _notificationsGranted,
          batteryOptimizationIgnored: _batteryOptimizationIgnored,
          overlayPermissionGranted: _overlayPermissionGranted,
          onToggleDesktopLyrics: _toggleMobileDesktopLyrics,
          onToggleLockScreenLyrics: _toggleLockScreenLyrics,
          onToggleIosLiveActivity: _toggleIosLiveActivity,
          onRequestBatteryOptimization: () async {
            await requestAndroidIgnoreBatteryOptimization();
            await _refreshKeepAlivePermissions();
          },
          onOpenOverlaySettings: () => unawaited(openAndroidOverlaySettings()),
          onOpenNotificationSettings: () =>
              unawaited(openAndroidNotificationSettings()),
        ),
      ),
    );
  }

  void _handlePlayerStreamError(Object error, StackTrace stackTrace) {
    if (!mounted) {
      return;
    }
    setState(() {
      _playbackError = '播放器异常：${_messageFor(error)}';
      _loadingPlayback = false;
      _switchingQuality = false;
    });
  }

  void _handleDesktopLyricsClosed() {
    if (!mounted) {
      return;
    }
    setState(() {
      _desktopLyricsVisible = false;
      _lastDesktopLyric = '';
      _lastDesktopTranslation = '';
      _lastDesktopPlaying = false;
    });
    _desktopTray.updateDesktopLyricsVisible(visible: false);
    _syncSystemMedia();
  }

  /// 处理跨平台全局快捷键。
  ///
  /// Esc 优先关闭完整播放页或退出搜索输入；搜索快捷键聚焦并全选现有
  /// 关键词；桌面歌词快捷键仅在平台支持且已有歌曲时生效。
  bool _handleGlobalShortcut(KeyEvent event) {
    if (AppPlatform.matchesEscape(event)) {
      if (_showNowPlaying) {
        setState(() => _showNowPlaying = false);
        return true;
      }
      if (_searchFocusNode.hasFocus) {
        _searchFocusNode.unfocus();
        return true;
      }
      return false;
    }
    if (AppPlatform.matchesSearchShortcut(event) && !_showNowPlaying) {
      _searchFocusNode.requestFocus();
      _searchController.selection = TextSelection(
        baseOffset: 0,
        extentOffset: _searchController.text.length,
      );
      return true;
    }
    if (!AppPlatform.matchesDesktopLyricsShortcut(event) ||
        !_desktopLyrics.isSupported) {
      return false;
    }
    if (_selectedSong != null) {
      unawaited(_toggleDesktopLyrics());
    }
    return true;
  }

  String _desktopLyricText() {
    final song = _selectedSong;
    if (song == null) {
      return MusicApi.appDisplayName;
    }
    if (_lyricLines.isEmpty) {
      return _loadingLyrics ? '正在加载歌词…' : song.name;
    }
    if (_activeLyricIndex < 0 || _activeLyricIndex >= _lyricLines.length) {
      return song.name;
    }
    return _lyricLines[_activeLyricIndex].text;
  }

  String _desktopTranslationText() {
    if (_activeLyricIndex < 0 || _activeLyricIndex >= _lyricLines.length) {
      return '';
    }
    final timestamp = _lyricLines[_activeLyricIndex].timestamp;
    if (timestamp == null) {
      return '';
    }
    return _translations[timestamp.inMilliseconds] ?? '';
  }

  void _syncDesktopLyrics({bool force = false}) {
    final lyric = _desktopLyricText();
    final translation = _desktopTranslationText();
    final playing = _playerState == PlaybackEngineState.playing;
    final player = _player;
    if (_lockScreenLyricsEnabled && player is AndroidPlaybackEngine) {
      player.updateLockScreenLyric(_selectedSong == null ? null : lyric);
    }
    if (IosLiveActivityLyrics.isSupported) {
      final song = _selectedSong;
      if (_iosLiveActivityEnabled && song != null) {
        final progress = _duration.inMilliseconds > 0
            ? (_position.inMilliseconds / _duration.inMilliseconds).clamp(
                0.0,
                1.0,
              )
            : 0.0;
        final progressBucket = (progress * 50).round();
        final signature =
            '${song.mediaKey}|$lyric|$translation|$playing|$progressBucket';
        if (force || signature != _lastLiveActivitySignature) {
          _lastLiveActivitySignature = signature;
          unawaited(
            IosLiveActivityLyrics.update(
              songTitle: song.name,
              artist: song.artistText,
              lyric: lyric,
              translation: translation,
              isPlaying: playing,
              progress: progress,
              accentColor: AppColors.accent.toARGB32(),
            ),
          );
        }
      } else if (_lastLiveActivitySignature.isNotEmpty) {
        _lastLiveActivitySignature = '';
        unawaited(IosLiveActivityLyrics.end());
      }
    }
    if (!_desktopLyricsVisible) {
      return;
    }
    if (!force &&
        lyric == _lastDesktopLyric &&
        translation == _lastDesktopTranslation &&
        playing == _lastDesktopPlaying) {
      return;
    }
    _lastDesktopLyric = lyric;
    _lastDesktopTranslation = translation;
    _lastDesktopPlaying = playing;
    unawaited(
      _desktopLyrics.update(
        lyric: lyric,
        translation: translation,
        isPlaying: playing,
        accentColor: AppColors.accent.toARGB32(),
        fontSize: _desktopLyricsFontSize,
      ),
    );
  }

  void _syncSystemMedia() {
    final player = _player;
    final song = _selectedSong;
    if (player is! SystemMediaPlaybackEngine || song == null) return;
    final artwork = song.coverUrl.trim();
    final uri = artwork.isEmpty ? null : Uri.tryParse(_api.resolveUrl(artwork));
    final safeArtwork =
        uri != null &&
        (uri.scheme == 'https' ||
            (uri.scheme == 'http' &&
                const <String>{
                  '127.0.0.1',
                  'localhost',
                  '10.0.2.2',
                }.contains(uri.host)));
    (player as SystemMediaPlaybackEngine).updateSystemMedia(
      PlaybackMetadata(
        id: song.mediaKey,
        title: song.name,
        artist: song.artistText,
        album: song.album,
        duration: _duration,
        artUri: safeArtwork ? uri : null,
      ),
      canSkip: _playQueue != null && !_playQueue!.isEmpty,
    );
    (player as SystemMediaPlaybackEngine).setDesktopLyricsVisible(
      _desktopLyricsVisible,
    );
  }

  Future<void> _retrySystemPlayback() async {
    final song = _selectedSong;
    if (!mounted || song == null || _loadingPlayback || _switchingQuality) {
      return;
    }
    final sequence = _selectionSequence;
    setState(() {
      _loadingPlayback = true;
      _playbackError = null;
    });
    await _loadPlayback(song, sequence, quality: _chooseQuality(song));
  }

  void _handlePositionChanged(Duration position) {
    if (!mounted) {
      return;
    }
    final activeIndex = LrcParser.activeIndex(_lyricLines, position);
    if (_appInBackground) {
      _position = position;
      _activeLyricIndex = activeIndex;
    } else {
      setState(() {
        _position = position;
        _activeLyricIndex = activeIndex;
      });
    }
    _syncDesktopLyrics();
    // 距离当前曲目结束 ≤18 秒时预解析下一曲直链与歌词（兜底 20MB+ 超大无损秒切）。
    if (_duration > const Duration(seconds: 20) &&
        (_duration - position) <= const Duration(seconds: 18)) {
      final upcoming = _playQueue?.peekUpcoming(_playMode, count: 1);
      if (upcoming != null && upcoming.isNotEmpty) {
        final nextSong = upcoming.first;
        final nextQuality = _choosePrecacheQuality(nextSong);
        final key = '$_selectionSequence:${nextSong.mediaKey}:$nextQuality';
        if (_preResolvedNextKey != key) {
          _preResolvedNextKey = key;
          unawaited(_precache.preResolveUpcoming(nextSong, nextQuality));
        }
      }
    }
  }

  void _handleDurationChanged(Duration duration) {
    if (!mounted || duration <= Duration.zero) {
      return;
    }
    if (_appInBackground) {
      _duration = duration;
    } else {
      setState(() => _duration = duration);
    }
    _syncSystemMedia();
  }

  void _handlePlaybackCompleted() {
    if (!mounted) {
      return;
    }
    if (_appInBackground) {
      _playerState = PlaybackEngineState.completed;
      _position = _duration;
      _activeLyricIndex = _lyricLines.isEmpty ? -1 : _lyricLines.length - 1;
    } else {
      setState(() {
        _playerState = PlaybackEngineState.completed;
        _position = _duration;
        _activeLyricIndex = _lyricLines.isEmpty ? -1 : _lyricLines.length - 1;
      });
    }
    _syncDesktopLyrics(force: true);
    final queue = _playQueue;
    if (queue == null || queue.isEmpty) {
      return;
    }
    final nextIndex = queue.indexAfterCompletion(_playMode);
    if (nextIndex == null) {
      return;
    }
    queue.moveTo(nextIndex);
    final nextSong = queue.current;
    if (nextSong != null) {
      unawaited(
        _selectSong(
          nextSong,
          queueSongs: queue.songs,
          queueIndex: nextIndex,
          sourcePlaylistId: queue.sourcePlaylistId,
          existingQueue: queue,
        ),
      );
    }
  }

  Future<void> _search() async {
    final query = _searchController.text.trim();
    if (query.isEmpty) {
      setState(() => _searchError = '请输入歌曲、歌手或专辑名');
      return;
    }

    FocusScope.of(context).unfocus();
    final source = _selectedSource;
    final sequence = ++_searchSequence;
    setState(() {
      _lastSearchQuery = query;
      _searchQueryBySource[source] = query;
      _searching = true;
      _searchError = null;
      _discoverSelected = false;
      _searchSelected = true;
      _selectedPlaylistId = null;
      _playlistSongs = const <Song>[];
      _playlistError = null;
      _loadingPlaylist = false;
    });

    try {
      final songs = _aggregateSearch
          ? await _api.searchAll(query)
          : await _api.search(query, source: source);
      if (!mounted ||
          sequence != _searchSequence ||
          (!_aggregateSearch && source != _selectedSource)) {
        return;
      }
      _cacheSongs(songs);
      if (!_aggregateSearch) {
        _searchResultsBySource[source] = songs;
      }
      setState(() {
        _searchResults = songs;
        _searching = false;
      });
    } on Object catch (error) {
      if (!mounted ||
          sequence != _searchSequence ||
          (!_aggregateSearch && source != _selectedSource)) {
        return;
      }
      if (!_aggregateSearch) {
        _searchResultsBySource[source] = const <Song>[];
      }
      setState(() {
        _searchResults = const <Song>[];
        _searching = false;
        _searchError = _messageFor(error);
      });
    }
  }

  void _selectDiscover() {
    _playlistSequence++;
    setState(() {
      _discoverSelected = true;
      _searchSelected = false;
      _selectedPlaylistId = null;
      _playlistSongs = const <Song>[];
      _playlistError = null;
      _loadingPlaylist = false;
    });
    if (_discoverLeaderboards.isEmpty && !_loadingDiscover) {
      unawaited(_loadDiscoverAndTelemetry());
    }
  }

  void _selectSearch() {
    _playlistSequence++;
    setState(() {
      _discoverSelected = false;
      _searchSelected = true;
      _selectedPlaylistId = null;
      _playlistSongs = const <Song>[];
      _playlistError = null;
      _loadingPlaylist = false;
    });
  }

  void _selectPlaylist(String playlistId) {
    final playlist = _snapshot?.playlistById(playlistId);
    if (playlist == null) {
      return;
    }
    final sequence = ++_playlistSequence;
    final songs = _songsForPlaylist(playlist);
    final isRemoteDynamic =
        playlist.isRemote &&
        playlist.songs.isEmpty &&
        playlist.remoteId.isNotEmpty;
    final needsDetails =
        isRemoteDynamic ||
        playlist.songs.any((song) => !_songCache.containsKey(song.mediaKey));
    setState(() {
      _discoverSelected = false;
      _searchSelected = false;
      _selectedPlaylistId = playlistId;
      _playlistSongs = songs;
      _playlistError = null;
      _loadingPlaylist = needsDetails;
    });
    if (needsDetails) {
      unawaited(_loadPlaylistDetails(playlistId, sequence));
    }
  }

  Future<void> _loadPlaylistDetails(String playlistId, int sequence) async {
    final playlist = _snapshot?.playlistById(playlistId);
    if (playlist == null) {
      return;
    }
    // For Kuwo/Kugou/Migu remote playlists whose songIds aren't pre-populated in list view,
    // fetch full tracks on demand via /api/client/playlists/:id/tracks and persist locally.
    if (playlist.isRemote &&
        playlist.songs.isEmpty &&
        playlist.remoteId.isNotEmpty &&
        playlist.musicSource != null) {
      final acc = _snapshot?.accountFor(playlist.musicSource!);
      if (acc != null && acc.canSwitch) {
        try {
          final fetched = await _api.remotePlaylistTracks(
            acc,
            playlist.remoteId,
          );
          if (!mounted || sequence != _playlistSequence) return;
          _cacheSongs(fetched);
          _store?.replaceRemotePlaylistSongs(
            playlist.id,
            playlist.musicSource!,
            fetched,
          );
          final refreshedSnapshot = _store?.snapshot();
          setState(() {
            if (refreshedSnapshot != null) _snapshot = refreshedSnapshot;
            _playlistSongs = fetched;
            _loadingPlaylist = false;
            _playlistError = null;
          });
          return;
        } on Object catch (error) {
          if (!mounted || sequence != _playlistSequence) return;
          setState(() {
            _loadingPlaylist = false;
            _playlistError = '读取远程歌单曲目失败：${_messageFor(error)}';
          });
          return;
        }
      }
    }

    final missingBySource = <MusicSource, List<int>>{};
    for (final song in playlist.songs) {
      if (_songCache.containsKey(song.mediaKey)) {
        continue;
      }
      if (song.songId > 0 &&
          (song.source == MusicSource.qq ||
              song.source == MusicSource.netease)) {
        missingBySource.putIfAbsent(song.source, () => <int>[]).add(song.songId);
      }
    }
    if (missingBySource.isEmpty) {
      if (mounted && sequence == _playlistSequence) {
        setState(() => _loadingPlaylist = false);
      }
      return;
    }

    try {
      final details = <Song>[];
      for (final entry in missingBySource.entries) {
        final sourceIds = entry.value.toSet().toList(growable: false);
        for (var start = 0; start < sourceIds.length; start += 50) {
          final end = (start + 50).clamp(0, sourceIds.length);
          details.addAll(
            await _api.tracks(entry.key, sourceIds.sublist(start, end)),
          );
        }
      }
      if (!mounted || sequence != _playlistSequence) {
        return;
      }
      _cacheSongs(details);
      final current = _snapshot?.playlistById(playlistId);
      setState(() {
        if (current != null) {
          _playlistSongs = _songsForPlaylist(current);
        }
        _loadingPlaylist = false;
        _playlistError = null;
      });
    } on Object catch (error) {
      if (!mounted || sequence != _playlistSequence) {
        return;
      }
      setState(() {
        _loadingPlaylist = false;
        _playlistError = '歌曲信息加载失败：${_messageFor(error)}';
      });
    }
  }

  List<Song> _songsForPlaylist(Playlist playlist) {
    return <Song>[
      for (final song in playlist.songs)
        _songCache[song.mediaKey] ??
            Song.placeholder(
              song.songId,
              source: song.source,
              rawId: song.effectiveSongId,
            ),
    ];
  }

  void _cacheSongs(Iterable<Song> songs) {
    final list = songs.toList(growable: false);
    for (final song in list) {
      _songCache[song.mediaKey] = song;
    }
    try {
      _store?.cacheSongs(list);
    } on Object {
      // Ignore cache write errors if store not ready.
    }
  }

  Future<void> _selectSong(
    Song song, {
    required List<Song> queueSongs,
    required int queueIndex,
    required String? sourcePlaylistId,
    PlayQueue? existingQueue,
  }) async {
    _backgroundRetryTimer?.cancel();
    _backgroundRetryCount = 0;
    _preResolvedNextKey = '';
    _precache.pause();
    _touchRecentlyPlayed(song);
    final sequence = ++_selectionSequence;
    final queue =
        existingQueue ??
        PlayQueue(
          songs: queueSongs,
          currentIndex: queueIndex,
          sourcePlaylistId: sourcePlaylistId,
        );
    setState(() {
      _playQueue = queue;
      _selectedSong = song;
      _playback = null;
      _lyric = null;
      _lyricLines = const <LrcLine>[];
      _translations = const <int, String>{};
      _romanizations = const <int, String>{};
      _position = Duration.zero;
      _duration = song.duration;
      _activeLyricIndex = -1;
      _playerState = PlaybackEngineState.stopped;
      _loadingLyrics = true;
      _loadingPlayback = true;
      _lyricError = null;
      _playbackError = null;
      _switchingQuality = false;
    });
    if (AppPlatform.current == AppPlatformKind.android &&
        !_notificationPermissionChecked) {
      _notificationPermissionChecked = true;
      unawaited(_ensureAndroidNotificationPermission());
    }
    _syncDesktopLyrics(force: true);

    try {
      final player = _player;
      if (player is SystemMediaPlaybackEngine) {
        await (player as SystemMediaPlaybackEngine)
            .prepareForSourceSwitch()
            .timeout(const Duration(seconds: 5));
      } else {
        await player.stop().timeout(const Duration(seconds: 5));
      }
    } on Object {
      // 旧音源停止失败不应阻止加载新歌曲，也不能无限阻塞主页。
    }
    if (!mounted || sequence != _selectionSequence) return;
    _syncSystemMedia();

    unawaited(_prepareSong(song, sequence));
  }

  Future<void> _ensureAndroidNotificationPermission() async {
    final granted = await requestAndroidNotificationPermission();
    if (mounted && !granted) {
      _showSnackBar('未开启通知权限，后台播放通知和锁屏媒体控制可能不可用');
    }
  }

  Future<void> _prepareSong(Song initialSong, int sequence) async {
    var song = initialSong;
    final preferredQuality = _chooseQuality(initialSong);
    final hasLocalAudio =
        _precache.getCachedAudioFile(initialSong, preferredQuality) != null;
    if (!hasLocalAudio || song.name.trim().isEmpty) {
      try {
        final details = await _api.tracks(initialSong.source, <int>[
          initialSong.id,
        ]);
        if (details.isNotEmpty) {
          song = details.first;
          _cacheSongs(details);
        }
      } on Object {
        // 详情失败时仍使用搜索结果中的基础信息继续尝试播放。
      }
      if (!mounted || sequence != _selectionSequence) {
        return;
      }

      final queue = _playQueue;
      if (queue != null) {
        final updated = <Song>[
          for (final item in queue.songs)
            item.mediaKey == song.mediaKey ? song : item,
        ];
        queue.replaceSongs(updated);
      }
      setState(() {
        _selectedSong = song;
        _duration = song.duration;
      });
      _syncSystemMedia();
    }

    unawaited(_loadLyrics(song, sequence));
    await _loadPlayback(song, sequence, quality: _chooseQuality(song));
  }

  Future<void> _loadLyrics(Song song, int sequence) async {
    try {
      final cached = _precache.getCachedLyricSync(song);
      final lyric = cached ?? await _api.lyrics(song);
      if (cached == null) {
        unawaited(_precache.cacheLyric(song, lyric));
      }
      if (!mounted || sequence != _selectionSequence) {
        return;
      }
      final lines = LrcParser.parse(
        lyric.lyric.trim().isNotEmpty ? lyric.lyric : lyric.translation,
      );
      setState(() {
        _lyric = lyric;
        _lyricLines = lines;
        _translations = LrcParser.byTimestamp(
          LrcParser.parse(lyric.translation),
        );
        _romanizations = LrcParser.byTimestamp(
          LrcParser.parse(lyric.romanization),
        );
        _activeLyricIndex = LrcParser.activeIndex(lines, _position);
        _loadingLyrics = false;
        _lyricError = null;
      });
      _syncDesktopLyrics(force: true);
    } on Object catch (error) {
      if (!mounted || sequence != _selectionSequence) {
        return;
      }
      setState(() {
        _loadingLyrics = false;
        _lyricError = _messageFor(error);
      });
    }
  }

  String _preferredQualityForSource(MusicSource source) {
    final saved = _preferredQualitiesBySource[source]?.trim();
    if (saved != null && saved.isNotEmpty) return saved;
    return source == MusicSource.qq
        ? _preferredQualityQq
        : _preferredQualityNetease;
  }

  String _choosePrecacheQuality(Song song) {
    final preferred = _preferredQualityForSource(song.source);
    return preferred.isNotEmpty ? preferred : _chooseQuality(song);
  }

  void _scheduleUpcomingPrecache() {
    final queue = _playQueue;
    if (queue == null || queue.isEmpty) return;
    final upcoming = queue.peekUpcoming(_playMode, count: 3);
    if (upcoming.isEmpty) return;
    _precache.schedule(
      upcomingSongs: upcoming,
      qualityResolver: _choosePrecacheQuality,
    );
  }

  Future<void> _loadPlayback(
    Song song,
    int sequence, {
    required String quality,
  }) async {
    try {
      // 1. 优先命中本地预缓存文件：锁屏 / 离线 / 弱网也能零网络请求秒播。
      final cachedFile = _precache.getCachedAudioFile(song, quality);
      if (cachedFile != null) {
        final localUri = Uri.file(cachedFile.path).toString();
        final localPlayback = PlaybackResult(
          songId: song.id,
          source: song.source,
          available: true,
          url: localUri,
          quality: quality,
          reason: '',
          attempts: const <PlaybackAttempt>[],
          resolvedProvider: 'local_precache',
        );
        try {
          setState(() {
            _playback = localPlayback;
            _loadingPlayback = true;
            _playbackError = null;
          });
          await _serializeSource(sequence, () async {
            await _setPlayerSource(localUri, song.source);
            if (!_currentSelection(sequence)) return;
            await _player.setVolume(_volume);
            if (!_currentSelection(sequence)) return;
            await _player.resume();
          });
          if (mounted && sequence == _selectionSequence) {
            _backgroundRetryCount = 0;
            setState(() => _loadingPlayback = false);
            _scheduleUpcomingPrecache();
          }
          return;
        } on Object {
          // Local cached file failed to decode/open; fall through to network.
        }
      }

      // 2. 命中 18 秒提前预解析直链或实时请求后端解析。
      final preResolved = _precache.takePreResolvedPlayback(song, quality);
      final playback =
          preResolved ?? await _api.playback(song, quality: quality);
      if (!mounted || sequence != _selectionSequence) {
        return;
      }
      setState(() {
        _playback = playback;
        _loadingPlayback = playback.available;
        _playbackError = null;
      });
      if (!playback.available) {
        if (_player is SystemMediaPlaybackEngine) await _player.stop();
        return;
      }

      await _serializeSource(sequence, () async {
        await _loadAudioSourceWithFallback(playback, song.source);
        if (!_currentSelection(sequence)) return;
        await _player.setVolume(_volume);
        if (!_currentSelection(sequence)) return;
        await _player.resume();
      });
      if (mounted && sequence == _selectionSequence) {
        _backgroundRetryCount = 0;
        setState(() => _loadingPlayback = false);
        _scheduleUpcomingPrecache();
      }
    } on Object catch (error) {
      if (!mounted || sequence != _selectionSequence) {
        return;
      }
      // 锁屏/后台网络短暂抖动时在当前曲目退避重试（2s -> 5s，最多 2 次），
      // 绝不盲目连续跳过 3 首歌；耗尽后停在当前曲，切回前台或点击播放键立即恢复。
      if (_appInBackground && _backgroundRetryCount < 2) {
        _backgroundRetryCount++;
        final delay = Duration(seconds: _backgroundRetryCount == 1 ? 2 : 5);
        _playbackError = _messageFor(error);
        _backgroundRetryTimer?.cancel();
        _backgroundRetryTimer = Timer(delay, () {
          if (!mounted || sequence != _selectionSequence) return;
          unawaited(_loadPlayback(song, sequence, quality: quality));
        });
        return;
      }
      if (_player is SystemMediaPlaybackEngine) await _player.stop();
      if (!_currentSelection(sequence)) return;
      setState(() {
        _loadingPlayback = false;
        _playbackError = _messageFor(error);
      });
    }
  }

  Future<void> _loadAudioSourceWithFallback(
    PlaybackResult playback,
    MusicSource source, {
    Duration initialPosition = Duration.zero,
  }) async {
    final primaryUrl = playback.url.trim();
    final peerUrl = _api.fallbackMediaUrl(primaryUrl)?.trim() ?? '';
    final directFallback = playback.fallbackUrl.trim();
    final candidates = <String>[
      if (primaryUrl.isNotEmpty) primaryUrl,
      if (peerUrl.isNotEmpty && peerUrl != primaryUrl) peerUrl,
      if (directFallback.isNotEmpty &&
          directFallback != primaryUrl &&
          directFallback != peerUrl)
        directFallback,
    ];
    Object? lastError;
    for (final candidate in candidates) {
      try {
        await _setPlayerSource(
          candidate,
          source,
          initialPosition: initialPosition,
        );
        return;
      } on Object catch (err) {
        lastError = err;
      }
    }
    if (lastError != null) {
      throw lastError;
    }
    throw const MusicApiException('当前歌曲暂无可用音频地址');
  }

  Future<void> _setPlayerSource(
    String url,
    MusicSource source, {
    Duration initialPosition = Duration.zero,
  }) async {
    final player = _player;
    if (player is SourceAwarePlaybackEngine) {
      return (player as SourceAwarePlaybackEngine).setSource(
        url,
        source: source,
        initialPosition: initialPosition,
      );
    }
    await player.setSourceUrl(url);
    if (initialPosition > Duration.zero) {
      await player.seek(initialPosition);
    }
  }

  bool _currentSelection(int sequence) =>
      mounted && sequence == _selectionSequence;

  Future<void> _serializeSource(int sequence, Future<void> Function() action) {
    final result = _sourceOperations.then((_) async {
      if (_currentSelection(sequence)) await action();
    });
    _sourceOperations = result.then<void>(
      (_) {},
      onError: (Object _, StackTrace _) {},
    );
    return result;
  }

  String _chooseQuality(Song song) {
    final available = song.availableQualities;
    final preferred = _preferredQualityForSource(song.source);
    if (available.isEmpty) {
      return preferred;
    }
    if (available.contains(preferred)) {
      return preferred;
    }
    for (final quality in supportedQualityOrder) {
      if (available.contains(quality)) {
        return quality;
      }
    }
    return available.first;
  }

  Future<void> _togglePlayback() async {
    if (_selectedSong == null || _loadingPlayback || _switchingQuality) {
      return;
    }
    if (_playbackError != null ||
        _playback?.available != true ||
        (_playerState == PlaybackEngineState.stopped &&
            _player is SystemMediaPlaybackEngine)) {
      // Recover cleanly from failed network load, unavailable playback, or
      // stopped native player instance instead of silently ignoring the tap.
      final song = _selectedSong!;
      final queue = _playQueue;
      await _selectSong(
        song,
        queueSongs: queue?.songs ?? <Song>[song],
        queueIndex: queue?.currentIndex ?? 0,
        sourcePlaylistId: queue?.sourcePlaylistId,
        existingQueue: queue,
      );
      return;
    }
    try {
      if (_playerState == PlaybackEngineState.playing) {
        await _player.pause();
        return;
      }
      if (_playerState == PlaybackEngineState.completed) {
        await _player.seek(Duration.zero);
        if (mounted) {
          setState(() {
            _position = Duration.zero;
            _activeLyricIndex = -1;
          });
          _syncDesktopLyrics(force: true);
        }
      }
      await _player.resume();
    } on Object catch (error) {
      if (mounted) {
        setState(() => _playbackError = '播放失败：${_messageFor(error)}');
      }
    }
  }

  Future<void> _toggleDesktopLyrics() async {
    if (_desktopLyricsVisible) {
      await _hideDesktopLyrics();
      return;
    }
    await _showDesktopLyrics();
  }

  Future<void> _showDesktopLyrics({
    bool returningFromPermission = false,
  }) async {
    if (_selectedSong == null) {
      _showSnackBar('请先播放一首歌曲');
      return;
    }

    if (AppPlatform.current == AppPlatformKind.android &&
        !await _ensureAndroidDesktopLyricsPermissions(
          returningFromPermission: returningFromPermission,
        )) {
      return;
    }

    final lyric = _desktopLyricText();
    final translation = _desktopTranslationText();
    final playing = _playerState == PlaybackEngineState.playing;
    final shown = await _desktopLyrics.show(
      lyric: lyric,
      translation: translation,
      isPlaying: playing,
      accentColor: AppColors.accent.toARGB32(),
      fontSize: _desktopLyricsFontSize,
    );
    if (!mounted) {
      return;
    }
    if (!shown) {
      _showSnackBar(
        AppPlatform.current == AppPlatformKind.android
            ? '请允许“显示在其他应用上层”权限，然后再次打开桌面歌词'
            : AppPlatform.current == AppPlatformKind.iOS
            ? '当前设备未开启画中画（PiP）权限，请在系统设置→通用→画中画中开启'
            : '桌面歌词窗口打开失败',
      );
      return;
    }
    setState(() {
      _desktopLyricsVisible = true;
      _lastDesktopLyric = lyric;
      _lastDesktopTranslation = translation;
      _lastDesktopPlaying = playing;
    });
    _desktopTray.updateDesktopLyricsVisible(visible: true);
    _syncSystemMedia();
  }

  Future<bool> _ensureAndroidDesktopLyricsPermissions({
    required bool returningFromPermission,
  }) async {
    if (!await androidOverlayPermissionGranted()) {
      if (returningFromPermission) {
        if (mounted) _showSnackBar('尚未开启悬浮窗权限，桌面歌词保持关闭');
        return false;
      }
      final shouldOpen = await _showOverlayPermissionDialog();
      if (shouldOpen && mounted) {
        _pendingDesktopLyricsAfterPermission = true;
        await openAndroidOverlaySettings();
      }
      return false;
    }

    if (!await androidNotificationsEnabled()) {
      if (returningFromPermission) {
        if (mounted) _showSnackBar('尚未开启通知权限，无法安全使用锁定歌词');
        return false;
      }
      final shouldOpen = await _showNotificationPermissionDialog();
      if (shouldOpen && mounted) {
        _pendingDesktopLyricsAfterPermission = true;
        await openAndroidNotificationSettings();
      }
      return false;
    }
    return true;
  }

  Future<bool> _showOverlayPermissionDialog() async {
    final result = await showDialog<bool>(
      context: context,
      builder: (context) => AppDialog(
        title: '开启桌面歌词',
        description: '需要允许 ${MusicApi.appDisplayName} 显示在其他应用上层，才能在切到其他应用后继续展示悬浮歌词。',
        icon: Icons.layers_rounded,
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: const Text('暂不开启'),
          ),
          FilledButton.icon(
            key: const ValueKey<String>('open-overlay-permission'),
            onPressed: () => Navigator.of(context).pop(true),
            icon: const Icon(Icons.open_in_new_rounded, size: 17),
            label: const Text('去开启权限'),
          ),
        ],
        child: Text(
          '开启后，歌词会悬浮在其他应用上方。锁定歌词后，悬浮层不会再响应触摸，关闭入口位于系统媒体通知中。',
          style: TextStyle(
            color: AppColors.textSecondary,
            fontSize: 13,
            height: 1.6,
          ),
        ),
      ),
    );
    return result ?? false;
  }

  Future<bool> _showNotificationPermissionDialog() async {
    final result = await showDialog<bool>(
      context: context,
      builder: (context) => AppDialog(
        title: '开启后台播放通知',
        description: '锁定桌面歌词后不会在悬浮层保留任何按钮，关闭入口位于系统媒体通知中。',
        icon: Icons.notifications_active_rounded,
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: const Text('暂不开启'),
          ),
          FilledButton.icon(
            key: const ValueKey<String>('open-notification-permission'),
            onPressed: () => Navigator.of(context).pop(true),
            icon: const Icon(Icons.open_in_new_rounded, size: 17),
            label: const Text('去开启通知'),
          ),
        ],
        child: Text(
          '开启通知后，播放页会显示系统媒体控件。关闭桌面歌词时请使用通知中的“关闭桌面歌词”。',
          style: TextStyle(
            color: AppColors.textSecondary,
            fontSize: 13,
            height: 1.6,
          ),
        ),
      ),
    );
    return result ?? false;
  }

  Future<void> _hideDesktopLyrics() async {
    await _desktopLyrics.hide();
    if (!mounted) return;
    setState(() {
      _desktopLyricsVisible = false;
      _lastDesktopLyric = '';
      _lastDesktopTranslation = '';
      _lastDesktopPlaying = false;
    });
    _desktopTray.updateDesktopLyricsVisible(visible: false);
    _syncSystemMedia();
  }

  Future<void> _closeDesktopLyricsFromSystem() async {
    if (!mounted || !_desktopLyricsVisible) return;
    await _hideDesktopLyrics();
  }

  Future<void> _downloadSong(Song song, {String? preferredQuality}) async {
    final songKey = song.mediaKey;
    if (_downloadingSongKeys.contains(songKey)) {
      return;
    }
    setState(() {
      _downloadingSongKeys.add(songKey);
      _downloadProgress[songKey] = 0;
    });
    try {
      final current = _playback;
      final useCurrent = preferredQuality == null &&
          _selectedSong?.mediaKey == songKey &&
          current?.available == true;
      final playback = useCurrent
          ? current!
          : await _api.playback(
              song,
              quality: preferredQuality ?? _chooseQuality(song),
            );
      if (!playback.available || playback.url.trim().isEmpty) {
        throw MusicApiException(playback.reasonLabel);
      }
      final result = await _downloadWithFallback(
        song: song,
        playback: playback,
        onProgress: (received, total) =>
            _updateDownloadProgress(songKey, received, total),
      );
      if (!mounted) {
        return;
      }
      if (AppPlatform.current == AppPlatformKind.android) {
        final exported = await const DownloadFileExport().saveAs(
          result.file,
          quality: result.quality,
        );
        if (!mounted) return;
        _showSnackBar(
          exported
              ? '已保存“${song.name}”到选择的位置'
              : '已下载“${song.name}”，取消导出后文件仍保留在应用下载目录',
        );
        return;
      }
      _showSnackBar('已下载“${song.name}”到 ${result.file.parent.path}');
    } on Object catch (error) {
      if (mounted) {
        _showSnackBar('下载失败：${_messageFor(error)}');
      }
    } finally {
      if (mounted) {
        setState(() {
          _downloadingSongKeys.remove(songKey);
          _downloadProgress.remove(songKey);
        });
      }
    }
  }

  Future<DownloadResult> _downloadWithFallback({
    required Song song,
    required PlaybackResult playback,
    void Function(int received, int total)? onProgress,
  }) async {
    final primaryUrl = playback.url.trim();
    final peerUrl = _api.fallbackMediaUrl(primaryUrl)?.trim() ?? '';
    final directFallback = playback.fallbackUrl.trim();
    final candidates = <String>[
      if (primaryUrl.isNotEmpty) primaryUrl,
      if (peerUrl.isNotEmpty && peerUrl != primaryUrl) peerUrl,
      if (directFallback.isNotEmpty &&
          directFallback != primaryUrl &&
          directFallback != peerUrl)
        directFallback,
    ];
    Object? lastError;
    for (final candidate in candidates) {
      try {
        return await _downloads.download(
          song: song,
          url: candidate,
          quality: playback.quality,
          onProgress: onProgress,
        );
      } on Object catch (err) {
        lastError = err;
      }
    }
    if (lastError != null) {
      throw lastError;
    }
    throw const DownloadException('没有可下载的音频地址');
  }

  void _updateDownloadProgress(String songKey, int received, int total) {
    if (!mounted) {
      return;
    }
    final progress = total > 0 ? received / total : null;
    final previous = _downloadProgress[songKey];
    if (progress != null &&
        previous != null &&
        (progress * 100).floor() == (previous * 100).floor()) {
      return;
    }
    setState(() => _downloadProgress[songKey] = progress);
  }

  Future<void> _playMv(Song song) async {
    final wasPlaying = _playerState == PlaybackEngineState.playing;
    try {
      if (wasPlaying) {
        await _player.pause();
      }
    } on Object {
      // MV 弹窗仍可独立播放，暂停歌曲失败不应阻断。
    }
    if (!mounted) {
      return;
    }
    await showDialog<void>(
      context: context,
      barrierDismissible: true,
      builder: (context) => MvPlayerDialog(api: _api, song: song),
    );
    if (wasPlaying && mounted && !_loadingPlayback && !_switchingQuality) {
      try {
        await _player.resume();
      } on Object catch (error) {
        if (mounted) {
          setState(() => _playbackError = '恢复播放失败：$error');
        }
      }
    }
  }

  Future<void> _seek(Duration position) async {
    if (_loadingPlayback || _switchingQuality) return;
    final sequence = _selectionSequence;
    try {
      await _player.seek(position);
      if (!_currentSelection(sequence)) {
        return;
      }
      final player = _player;
      final effectivePosition = player is AndroidPlaybackEngine
          ? player.currentPosition
          : position;
      setState(() {
        _position = effectivePosition;
        _activeLyricIndex = LrcParser.activeIndex(_lyricLines, effectivePosition);
        _lyricSeekNonce++;
      });
      _syncDesktopLyrics(force: true);
    } on Object catch (error) {
      if (_currentSelection(sequence)) {
        setState(() => _playbackError = '跳转失败：$error');
      }
    }
  }

  void _playNext() {
    final queue = _playQueue;
    if (queue == null || queue.isEmpty) {
      return;
    }
    final index = queue.indexAfterManualNext(_playMode);
    if (index == null) {
      return;
    }
    queue.moveTo(index);
    final song = queue.current;
    if (song != null) {
      unawaited(
        _selectSong(
          song,
          queueSongs: queue.songs,
          queueIndex: index,
          sourcePlaylistId: queue.sourcePlaylistId,
          existingQueue: queue,
        ),
      );
    }
  }

  void _playPrevious() {
    final queue = _playQueue;
    if (queue == null || queue.isEmpty) {
      return;
    }
    final index = queue.indexAfterPrevious(_playMode);
    if (index == null) {
      return;
    }
    queue.moveTo(index);
    final song = queue.current;
    if (song != null) {
      unawaited(
        _selectSong(
          song,
          queueSongs: queue.songs,
          queueIndex: index,
          sourcePlaylistId: queue.sourcePlaylistId,
          existingQueue: queue,
        ),
      );
    }
  }

  Future<void> _changePlayMode(PlayMode mode) async {
    if (mode == _playMode) {
      return;
    }
    setState(() => _playMode = mode);
    if (_playerState == PlaybackEngineState.playing) {
      _scheduleUpcomingPrecache();
    }
    try {
      _store?.setPlayMode(mode);
    } on Object catch (error) {
      _showSnackBar('播放模式保存失败：${_messageFor(error)}');
    }
  }

  void _changeVolume(double value) {
    final volume = value.clamp(0.0, 1.0);
    setState(() => _volume = volume);
    unawaited(
      _player.setVolume(volume).catchError((Object error) {
        if (mounted) {
          setState(() => _playbackError = '音量调整失败：${_messageFor(error)}');
        }
      }),
    );
    _volumeSaveTimer?.cancel();
    _volumeSaveTimer = Timer(const Duration(milliseconds: 300), () {
      try {
        _store?.setVolume(volume);
      } on Object catch (error) {
        _showSnackBar('音量保存失败：${_messageFor(error)}');
      }
    });
  }

  Future<void> _changeQuality(String quality) async {
    final song = _selectedSong;
    final current = _playback;
    if (song == null ||
        current == null ||
        !current.available ||
        quality == current.quality ||
        _loadingPlayback ||
        _switchingQuality) {
      return;
    }
    if (!song.availableQualities.contains(quality)) {
      return;
    }

    var switchPosition = _position;
    final sequence = _selectionSequence;
    final wasPlaying = _playerState == PlaybackEngineState.playing;
    setState(() {
      _switchingQuality = true;
      _playbackError = null;
    });
    try {
      final next = await _api.playback(
        song,
        quality: quality,
        allowFallback: false,
      );
      if (!_currentSelection(sequence)) return;
      if (!next.available) {
        throw MusicApiException(next.reasonLabel);
      }
      await _serializeSource(sequence, () async {
        // 旧音频在请求新地址期间仍在播放，因此必须在真正替换音源前取进度。
        switchPosition = _position;
        try {
          await _loadAudioSourceWithFallback(
            next,
            song.source,
            initialPosition: switchPosition,
          );
          if (!_currentSelection(sequence)) return;
          if (wasPlaying) await _player.resume();
        } on Object {
          // 只为同一首歌回滚；过期音质请求不能恢复旧歌并停止新歌。
          if (!_currentSelection(sequence)) return;
          await _loadAudioSourceWithFallback(
            current,
            song.source,
            initialPosition: switchPosition,
          );
          if (_currentSelection(sequence) && wasPlaying) await _player.resume();
          rethrow;
        }
      });
      if (!_currentSelection(sequence)) return;
      setState(() {
        _playback = next;
        _position = switchPosition;
        _activeLyricIndex = LrcParser.activeIndex(_lyricLines, switchPosition);
        _preferredQualitiesBySource[song.source] = quality;
        if (song.source == MusicSource.qq) {
          _preferredQualityQq = quality;
        } else if (song.source == MusicSource.netease) {
          _preferredQualityNetease = quality;
        }
      });
      _syncDesktopLyrics(force: true);
      _store?.setPreferredQuality(quality, song.source);
    } on Object catch (error) {
      if (_currentSelection(sequence)) {
        setState(() => _playbackError = '音质切换失败：${_messageFor(error)}');
      }
    } finally {
      if (_currentSelection(sequence)) {
        setState(() => _switchingQuality = false);
      }
    }
  }

  void _touchRecentlyPlayed(Song song) {
    final store = _store;
    if (store == null) {
      return;
    }
    try {
      _cacheSongs(<Song>[song]);
      store.touchRecentlyPlayed(
        song.source,
        song.id,
        rawSongId: song.trackId,
      );
      final snapshot = store.snapshot();
      if (!mounted) {
        return;
      }
      setState(() {
        _snapshot = snapshot;
        if (_selectedPlaylistId == recentlyPlayedPlaylistId) {
          _playlistSongs = _songsForPlaylist(snapshot.recentlyPlayed);
        }
      });
    } on Object catch (error) {
      if (mounted) {
        _showSnackBar('最近播放记录失败：${_messageFor(error)}');
      }
    }
  }

  Future<void> _createPlaylist() async {
    await _createLocalPlaylist(title: '新建歌单', confirmLabel: '保存');
  }

  Future<Playlist?> _createLocalPlaylist({
    required String title,
    String? description,
    String confirmLabel = '保存',
  }) async {
    final store = _store;
    if (store == null) {
      _showSnackBar('本地歌单尚未加载完成');
      return null;
    }
    final name = await _promptPlaylistName(
      title: title,
      description: description,
      confirmLabel: confirmLabel,
    );
    if (name == null || !mounted) {
      return null;
    }
    try {
      final playlist = store.createPlaylist(name);
      final snapshot = store.snapshot();
      setState(() => _snapshot = snapshot);
      _showSnackBar('已创建“${playlist.name}”');
      return playlist;
    } on Object catch (error) {
      _showSnackBar(_messageFor(error));
      return null;
    }
  }

  Future<void> _renamePlaylist(Playlist playlist) async {
    final store = _store;
    if (store == null || !playlist.allowsLocalManagement) {
      return;
    }
    final name = await _promptPlaylistName(
      title: '重命名歌单',
      initialValue: playlist.name,
    );
    if (name == null || !mounted) {
      return;
    }
    try {
      store.renamePlaylist(playlist.id, name);
      final snapshot = store.snapshot();
      setState(() => _snapshot = snapshot);
      _showSnackBar('歌单已重命名');
    } on Object catch (error) {
      _showSnackBar(_messageFor(error));
    }
  }

  Future<void> _deletePlaylist(Playlist playlist) async {
    final store = _store;
    if (store == null || !playlist.allowsLocalManagement) {
      return;
    }
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AppDialog(
        title: '删除歌单',
        description: '本地记录会一并删除，此操作无法撤销。',
        icon: Icons.delete_outline_rounded,
        width: 440,
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            style: FilledButton.styleFrom(
              backgroundColor: AppColors.error,
              foregroundColor: AppColors.accentOn,
            ),
            child: const Text('删除'),
          ),
        ],
        child: Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: AppColors.errorSurface,
            borderRadius: BorderRadius.circular(13),
            border: Border.all(color: AppColors.errorBorder),
          ),
          child: Row(
            children: <Widget>[
              Icon(
                Icons.queue_music_rounded,
                size: 20,
                color: AppColors.error,
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  playlist.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              Text(
                '${playlist.songs.length} 首',
                style: TextStyle(
                  color: AppColors.textMuted,
                  fontSize: 11,
                ),
              ),
            ],
          ),
        ),
      ),
    );
    if (confirmed != true || !mounted) {
      return;
    }
    try {
      store.deletePlaylist(playlist.id);
      final snapshot = store.snapshot();
      setState(() {
        _snapshot = snapshot;
        if (_selectedPlaylistId == playlist.id) {
          _searchSelected = true;
          _selectedPlaylistId = null;
          _playlistSongs = const <Song>[];
        }
      });
      _showSnackBar('歌单已删除');
    } on Object catch (error) {
      _showSnackBar(_messageFor(error));
    }
  }

  Future<void> _refreshRemotePlaylists({bool silent = false}) async {
    final store = _store;
    final source = _selectedSource;
    final account = _activeAccount;
    if (store == null) {
      if (!silent) _showSnackBar('本地歌单尚未加载完成');
      return;
    }
    if (account == null || !account.canSwitch) {
      if (!silent) {
        _showSnackBar(
          source.supportsQrLogin
              ? '请先扫码授权${source.label}账号'
              : '请先登录授权${source.label}账号',
        );
      }
      return;
    }
    if (_refreshingRemotePlaylists) {
      return;
    }

    final requestedAccountID = account.accountId;
    setState(() => _refreshingRemotePlaylists = true);
    try {
      final remotePlaylists = await _api.remotePlaylists(account);
      if (!mounted) {
        return;
      }

      // 网络请求成功后才替换缓存；失败时继续保留上一次可用数据。
      store.replaceRemotePlaylists(source, requestedAccountID, remotePlaylists);
      final snapshot = store.snapshot();
      final selected = snapshot.playlistById(_selectedPlaylistId ?? '');
      final activeAccountID = snapshot.accountFor(source)?.accountId ?? '';
      final keepRemoteSelection =
          selected != null &&
          selected.isRemote &&
          selected.musicSource == source &&
          selected.accountId == activeAccountID;
      final clearSelection =
          selected != null &&
          selected.isRemote &&
          (selected.musicSource != source ||
              selected.accountId != activeAccountID);
      if (clearSelection) {
        _playlistSequence++;
      }

      setState(() {
        _snapshot = snapshot;
        if (clearSelection) {
          _searchSelected = true;
          _selectedPlaylistId = null;
          _playlistSongs = const <Song>[];
          _playlistError = null;
          _loadingPlaylist = false;
        }
      });
      if (keepRemoteSelection) {
        _selectPlaylist(selected.id);
      }
      if (!silent) {
        _showSnackBar('已刷新 ${remotePlaylists.length} 个远程歌单');
      }
    } on MusicApiException catch (error) {
      if (!mounted) {
        return;
      }
      if (error.statusCode == 401) {
        store.clearClientAccountAccessKey(source, requestedAccountID);
        final snapshot = store.snapshot();
        final nextAccount = snapshot.accountFor(source);
        _api.setAccount(source, nextAccount);
        if (source == _selectedSource) {
          _api.setActiveAccount(
            source,
            nextAccount?.canSwitch == true ? nextAccount : null,
          );
        }
        final selected = snapshot.playlistById(_selectedPlaylistId ?? '');
        final clearSelection =
            selected?.isRemote == true &&
            (selected?.musicSource != source ||
                selected?.accountId != (nextAccount?.accountId ?? ''));
        if (clearSelection) {
          _playlistSequence++;
        }
        setState(() {
          _snapshot = snapshot;
          if (clearSelection) {
            _searchSelected = true;
            _selectedPlaylistId = null;
            _playlistSongs = const <Song>[];
            _playlistError = null;
            _loadingPlaylist = false;
          }
        });
        if (!silent) {
          _showSnackBar(
            source.supportsQrLogin
                ? '${source.label}授权已过期，旧远程缓存已保留，请重新扫码授权'
                : '${source.label}授权已过期，旧远程缓存已保留，请重新登录授权',
          );
        }
      } else if (!silent) {
        _showSnackBar('刷新远程歌单失败：${error.message}');
      }
    } on Object catch (error) {
      if (mounted && !silent) {
        _showSnackBar('刷新远程歌单失败：${_messageFor(error)}');
      }
    } finally {
      if (mounted) {
        setState(() => _refreshingRemotePlaylists = false);
      }
    }
  }

  Future<void> _importRemotePlaylist() async {
    final store = _store;
    var snapshot = _snapshot;
    if (store == null || snapshot == null) {
      _showSnackBar('本地歌单尚未加载完成');
      return;
    }
    final account = _activeAccount;
    final remotePlaylists = snapshot.remotePlaylistsFor(
      _selectedSource,
      account?.accountId ?? '',
    );
    if (remotePlaylists.isEmpty) {
      _showSnackBar('暂无远程歌单缓存，请先刷新远程歌单');
      return;
    }
    var localPlaylists = snapshot.customPlaylists;
    if (localPlaylists.isEmpty) {
      final created = await _createLocalPlaylist(
        title: '新建本地歌单用于导入',
        description: '当前还没有自建本地歌单，创建后会继续导入远程歌单。',
        confirmLabel: '创建并继续',
      );
      if (created == null || !mounted) {
        return;
      }
      snapshot = _snapshot ?? store.snapshot();
      localPlaylists = snapshot.customPlaylists;
      if (localPlaylists.isEmpty) {
        return;
      }
    }

    var selectedSourceId = remotePlaylists.first.id;
    var selectedTargetId = localPlaylists.first.id;
    final selection = await showDialog<_PlaylistImportSelection>(
      context: context,
      builder: (dialogContext) => StatefulBuilder(
        builder: (context, setDialogState) => AppDialog(
          title: '导入远程歌单',
          description: '按远程歌单顺序追加到本地歌单末尾，已存在的歌曲自动跳过。',
          icon: Icons.playlist_add_rounded,
          width: 470,
          actions: <Widget>[
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: const Text('取消'),
            ),
            FilledButton(
              key: const ValueKey<String>('confirm-import-playlist'),
              onPressed: () => Navigator.of(dialogContext).pop(
                _PlaylistImportSelection(
                  sourcePlaylistId: selectedSourceId,
                  targetPlaylistId: selectedTargetId,
                ),
              ),
              child: const Text('开始导入'),
            ),
          ],
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              AppSelectField<String>(
                fieldKey: const ValueKey<String>('import-source-playlist'),
                value: selectedSourceId,
                labelText: '远程歌单',
                prefixIcon: Icons.cloud_queue_rounded,
                items: <DropdownMenuItem<String>>[
                  for (final playlist in remotePlaylists)
                    DropdownMenuItem<String>(
                      value: playlist.id,
                      child: Text(
                        '${playlist.name}（${playlist.songs.length} 首）',
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                ],
                onChanged: (value) {
                  if (value != null) {
                    setDialogState(() => selectedSourceId = value);
                  }
                },
              ),
              const SizedBox(height: 14),
              AppSelectField<String>(
                fieldKey: const ValueKey<String>('import-target-playlist'),
                value: selectedTargetId,
                labelText: '导入到本地歌单',
                prefixIcon: Icons.queue_music_rounded,
                items: <DropdownMenuItem<String>>[
                  for (final playlist in localPlaylists)
                    DropdownMenuItem<String>(
                      value: playlist.id,
                      child: Text(
                        '${playlist.name}（${playlist.songs.length} 首）',
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                ],
                onChanged: (value) {
                  if (value != null) {
                    setDialogState(() => selectedTargetId = value);
                  }
                },
              ),
            ],
          ),
        ),
      ),
    );
    if (selection == null || !mounted) {
      return;
    }

    try {
      final source = snapshot.playlistById(selection.sourcePlaylistId);
      final target = snapshot.playlistById(selection.targetPlaylistId);
      if (source == null || target == null) {
        _showSnackBar('歌单数据已经变化，请重试');
        return;
      }
      final added = store.importPlaylistSongs(
        sourcePlaylistId: source.id,
        targetPlaylistId: target.id,
      );
      final skipped = source.songs.length - added;
      final nextSnapshot = store.snapshot();
      setState(() => _snapshot = nextSnapshot);
      if (_selectedPlaylistId == target.id) {
        _selectPlaylist(target.id);
      }
      _showSnackBar('已导入 $added 首歌曲，跳过 $skipped 首已存在歌曲');
    } on Object catch (error) {
      _showSnackBar('导入失败：${_messageFor(error)}');
    }
  }

  Future<void> _addRemoteSongToLocalPlaylist(Song song) async {
    await _chooseLocalPlaylistForSong(song);
  }

  Future<void> _addSongToOtherLocalPlaylist(
    Song song,
    String currentPlaylistId,
  ) async {
    await _chooseLocalPlaylistForSong(
      song,
      disabledPlaylistId: currentPlaylistId,
    );
  }

  Future<void> _chooseLocalPlaylistForSong(
    Song song, {
    String? disabledPlaylistId,
  }) async {
    final localPlaylists = _snapshot?.customPlaylists ?? const <Playlist>[];
    if (localPlaylists.isEmpty) {
      final created = await _createLocalPlaylist(
        title: '新建本地歌单并加入',
        description: '当前还没有自建本地歌单，输入名称后将自动创建并加入“${song.name}”。',
        confirmLabel: '创建并加入',
      );
      if (created == null || !mounted) {
        return;
      }
      _addSongToPlaylist(song, created.id);
      return;
    }
    const createNewSentinel = '__create_new_playlist__';
    final selectedId = await showDialog<String>(
      context: context,
      builder: (dialogContext) => AppDialog(
        title: '添加到本地歌单',
        description: '选择“${song.name}”要加入的歌单，或新建一个本地歌单。',
        icon: Icons.playlist_add_rounded,
        width: 470,
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: const Text('取消'),
          ),
        ],
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxHeight: 360),
          child: ListView.separated(
            shrinkWrap: true,
            itemCount: localPlaylists.length + 1,
            separatorBuilder: (_, _) => const SizedBox(height: 7),
            itemBuilder: (context, index) {
              if (index == 0) {
                return AppChoiceTile(
                  key: const ValueKey<String>('create-playlist-and-add-song'),
                  icon: Icons.add_circle_outline_rounded,
                  title: '新建本地歌单并加入',
                  subtitle: '创建一个新歌单并立即收藏这首歌',
                  trailing: Icon(
                    Icons.add_rounded,
                    size: 18,
                    color: AppColors.accentStrong,
                  ),
                  onTap: () =>
                      Navigator.of(dialogContext).pop(createNewSentinel),
                );
              }
              final playlist = localPlaylists[index - 1];
              final isCurrent = playlist.id == disabledPlaylistId;
              return AppChoiceTile(
                key: ValueKey<String>('target-playlist-${playlist.id}'),
                icon: Icons.queue_music_rounded,
                title: playlist.name,
                subtitle: isCurrent
                    ? '当前歌单，请选择其他歌单'
                    : '${playlist.songs.length} 首歌曲',
                enabled: !isCurrent,
                trailing: isCurrent
                    ? const Icon(
                        Icons.check_circle_rounded,
                        size: 18,
                        color: Color(0xFF5E6875),
                      )
                    : const Icon(
                        Icons.chevron_right_rounded,
                        size: 18,
                        color: Color(0xFF68717E),
                      ),
                onTap: () => Navigator.of(dialogContext).pop(playlist.id),
              );
            },
          ),
        ),
      ),
    );
    if (selectedId == null || !mounted) {
      return;
    }
    if (selectedId == createNewSentinel) {
      final created = await _createLocalPlaylist(
        title: '新建本地歌单并加入',
        description: '创建后会自动将“${song.name}”加入新歌单。',
        confirmLabel: '创建并加入',
      );
      if (created == null || !mounted) {
        return;
      }
      _addSongToPlaylist(song, created.id);
      return;
    }
    _addSongToPlaylist(song, selectedId);
  }

  Future<String?> _promptPlaylistName({
    required String title,
    String initialValue = '',
    String? description,
    String confirmLabel = '保存',
  }) {
    return showDialog<String>(
      context: context,
      builder: (context) => PlaylistNameDialog(
        title: title,
        initialValue: initialValue,
        description: description,
        confirmLabel: confirmLabel,
      ),
    );
  }

  void _addSongToPlaylist(Song song, String playlistId) {
    final store = _store;
    if (store == null) {
      _showSnackBar('本地歌单尚未加载完成');
      return;
    }
    try {
      final added = store.addSongTrackToPlaylist(
        playlistId,
        song.source,
        song.trackId,
      );
      final snapshot = store.snapshot();
      _cacheSongs(<Song>[song]);
      setState(() => _snapshot = snapshot);
      final playlist = snapshot.playlistById(playlistId);
      if (!added) {
        _showSnackBar('“${song.name}”已经在“${playlist?.name ?? '歌单'}”中');
        return;
      }
      _showSnackBar('已添加到“${playlist?.name ?? '歌单'}”');
    } on Object catch (error) {
      _showSnackBar(_messageFor(error));
    }
  }

  void _removeSongFromPlaylist(Playlist playlist, Song song) {
    final store = _store;
    if (store == null || !playlist.isLocal) {
      return;
    }
    try {
      final removed = store.removeSongFromPlaylist(
        playlist.id,
        song.source,
        song.id,
        rawSongId: song.trackId,
      );
      if (!removed) {
        return;
      }
      final snapshot = store.snapshot();
      final current = snapshot.playlistById(playlist.id);
      setState(() {
        _snapshot = snapshot;
        _playlistSongs = current == null
            ? const <Song>[]
            : _songsForPlaylist(current);
      });
      _showSnackBar('已从“${playlist.name}”移除');
    } on Object catch (error) {
      _showSnackBar(_messageFor(error));
    }
  }

  void _reorderPlaylistSongs(int oldIndex, int newIndex) {
    final store = _store;
    final playlist = _snapshot?.playlistById(_selectedPlaylistId ?? '');
    if (store == null || playlist == null || !playlist.allowsReorder) {
      return;
    }
    final songs = List<Song>.of(_playlistSongs);
    if (oldIndex < 0 || oldIndex >= songs.length) {
      return;
    }
    if (newIndex < 0 || newIndex >= songs.length || newIndex == oldIndex) {
      return;
    }
    final moved = songs.removeAt(oldIndex);
    songs.insert(newIndex, moved);
    try {
      store.reorderSongs(
        playlist.id,
        songs
            .map(
              (song) => PlaylistSongRef(
                source: song.source,
                songId: song.id,
                rawSongId: song.trackId,
              ),
            )
            .toList(growable: false),
      );
      final snapshot = store.snapshot();
      setState(() {
        _snapshot = snapshot;
        _playlistSongs = songs;
      });
    } on Object catch (error) {
      _showSnackBar('排序保存失败：${_messageFor(error)}');
    }
  }

  /// 通过公开链接 / 数字 ID / 酷狗码一键导入歌单到本地混合歌单。
  Future<void> _importPlaylistByLink() async {
    final store = _store;
    if (store == null) {
      _showSnackBar('本地歌单尚未加载完成');
      return;
    }
    final inputCtrl = TextEditingController();
    String selectedSource = '';
    bool busy = false;
    String? dialogErr;

    final imported = await showDialog<LinkImportedPlaylist>(
      context: context,
      builder: (dialogContext) => StatefulBuilder(
        builder: (context, setDialogState) => AppDialog(
          title: '链接 / 酷狗码导入歌单',
          description: '支持酷我、酷狗（链接或酷狗码）、咪咕、网易云、QQ、汽水音乐公开歌单链接（含分享短链）或 ID。',
          icon: Icons.link_rounded,
          width: 460,
          actions: <Widget>[
            TextButton(
              onPressed: busy ? null : () => Navigator.of(dialogContext).pop(),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: busy
                  ? null
                  : () async {
                      final raw = inputCtrl.text.trim();
                      if (raw.isEmpty) {
                        setDialogState(() => dialogErr = '请输入歌单链接、ID 或酷狗码');
                        return;
                      }
                      setDialogState(() {
                        busy = true;
                        dialogErr = null;
                      });
                      try {
                        final res = await _api.importPlaylistLink(
                          source: selectedSource,
                          input: raw,
                        );
                        if (res.songs.isEmpty) {
                          setDialogState(() {
                            busy = false;
                            dialogErr = '未从该链接解析到任何曲目';
                          });
                          return;
                        }
                        if (dialogContext.mounted) {
                          Navigator.of(dialogContext).pop(res);
                        }
                      } on Object catch (err) {
                        setDialogState(() {
                          busy = false;
                          dialogErr = _messageFor(err);
                        });
                      }
                    },
              child: Text(busy ? '解析中…' : '一键导入'),
            ),
          ],
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              AppSelectField<String>(
                value: selectedSource,
                labelText: '目标平台',
                items: const <DropdownMenuItem<String>>[
                  DropdownMenuItem(value: '', child: Text('自动识别链接平台')),
                  DropdownMenuItem(value: 'kw', child: Text('酷我音乐')),
                  DropdownMenuItem(value: 'kg', child: Text('酷狗音乐 / 酷狗码')),
                  DropdownMenuItem(value: 'mg', child: Text('咪咕音乐')),
                  DropdownMenuItem(value: 'wy', child: Text('网易云音乐')),
                  DropdownMenuItem(value: 'tx', child: Text('QQ 音乐')),
                  DropdownMenuItem(value: 'qs', child: Text('汽水音乐（分享短链 / 歌单 ID）')),
                ],
                onChanged: (v) {
                  if (v != null) setDialogState(() => selectedSource = v);
                },
              ),
              const SizedBox(height: 12),
              TextField(
                controller: inputCtrl,
                decoration: const InputDecoration(
                  labelText: '歌单链接 / ID / 酷狗码',
                  hintText: '如 qishui.douyin.com/s/...、1082685104 或完整分享链接',
                ),
              ),
              if (dialogErr != null) ...<Widget>[
                const SizedBox(height: 8),
                Text(
                  dialogErr!,
                  style: TextStyle(color: AppColors.error, fontSize: 12),
                ),
              ],
            ],
          ),
        ),
      ),
    );
    inputCtrl.dispose();
    if (imported == null || !mounted) return;
    try {
      final created = store.createImportedPlaylist(
        imported.name,
        imported.songs,
      );
      _cacheSongs(imported.songs);
      final snap = store.snapshot();
      setState(() => _snapshot = snap);
      _showSnackBar('已导入「${created.name}」共 ${imported.songs.length} 首歌曲');
      _selectPlaylist(created.id);
    } on Object catch (error) {
      _showSnackBar('保存歌单失败：${_messageFor(error)}');
    }
  }

  /// 切换主题配色并持久化到 SQLite；若主题带有原生推荐明暗则同步对齐，否则保留当前深浅模式。
  void _handleThemeSelected(SuxinAccentTheme preset) {
    SuxinThemeController.instance.setAccent(preset);
    final preferred = preset.preferredAppearance;
    if (preferred != null) {
      SuxinThemeController.instance.setAppearance(preferred);
    }
    _store?.setThemePreference(
      themeId: preset.id,
      appearanceId: preferred?.id,
    );
    _syncDesktopLyrics(force: true);
  }

  /// 切换深浅外观模式并持久化到 SQLite。
  void _handleAppearanceSelected(SuxinAppearance appearance) {
    SuxinThemeController.instance.setAppearance(appearance);
    _store?.setThemePreference(appearanceId: appearance.id);
  }

  void _toggleQuickAppearance() {
    final next = SuxinThemeController.instance.isDark
        ? SuxinAppearance.light
        : SuxinAppearance.dark;
    _handleAppearanceSelected(next);
  }

  void _toggleLockScreenLyrics(bool enabled) {
    setState(() => _lockScreenLyricsEnabled = enabled);
    _store?.setLockScreenLyricsEnabled(enabled);
    final player = _player;
    if (!enabled && player is AndroidPlaybackEngine) {
      player.updateLockScreenLyric(null);
    } else {
      _syncDesktopLyrics(force: true);
    }
  }

  void _toggleIosLiveActivity(bool enabled) {
    setState(() => _iosLiveActivityEnabled = enabled);
    _store?.setIosLiveActivityEnabled(enabled);
    if (!enabled) {
      _lastLiveActivitySignature = '';
      unawaited(IosLiveActivityLyrics.end());
    } else {
      _syncDesktopLyrics(force: true);
    }
  }

  Future<void> _refreshPrecacheStats() async {
    final bytes = await _precache.totalCachedAudioBytes();
    if (!mounted) return;
    if (bytes != _cachedAudioBytes) {
      setState(() => _cachedAudioBytes = bytes);
    }
  }

  Future<void> _clearPlaybackPrecache() async {
    await _precache.clearAll();
    if (!mounted) return;
    setState(() => _cachedAudioBytes = 0);
    _showSnackBar('已清理本地音频与歌词预缓存');
  }

  void _changeDesktopLyricsFontSize(double size) {
    setState(() => _desktopLyricsFontSize = size);
    _store?.setDesktopLyricsFontSize(size);
    _syncDesktopLyrics(force: true);
  }

  void _openQueueSheet() {
    final queue = _playQueue?.songs ?? const <Song>[];
    unawaited(
      showXiaoQiQueueSheet(
        context,
        queue: queue,
        currentSong: _selectedSong,
        isPlaying: _playerState == PlaybackEngineState.playing,
        onSelectIndex: (index) {
          if (index < 0 || index >= queue.length) return;
          unawaited(
            _selectSong(
              queue[index],
              queueSongs: queue,
              queueIndex: index,
              sourcePlaylistId: _playQueue?.sourcePlaylistId,
            ),
          );
        },
      ),
    );
  }

  void _openAudioEngineSheet() {
    unawaited(
      showXiaoQiAudioEngineSheet(
        context,
        currentPreset: _dspPreset,
        lyricsFontSize: _desktopLyricsFontSize,
        desktopLyricsVisible: _desktopLyricsVisible,
        onPresetChanged: (preset) {
          setState(() => _dspPreset = preset);
          _store?.setDspPreset(preset);
          _showSnackBar('声学模式已切换为「$preset」');
        },
        onLyricsFontSizeChanged: _changeDesktopLyricsFontSize,
        onToggleDesktopLyrics: _toggleMobileDesktopLyrics,
      ),
    );
  }

  Future<void> _promptDownloadSong(Song song) async {
    final quality = await showXiaoQiDownloadSheet(
      context,
      song: song,
      availableQualities: song.availableQualities,
    );
    if (quality != null && mounted) {
      await _downloadSong(song, preferredQuality: quality);
    }
  }

  void _selectAggregateMode() {
    setState(() => _aggregateSearch = true);
    if (_mobileTab == 0 || _discoverSelected) {
      unawaited(_loadDiscoverAndTelemetry());
    }
  }

  void _selectSingleSourceMobile(MusicSource src) {
    setState(() => _aggregateSearch = false);
    _switchMusicSource(src);
    if (_mobileTab == 0 || _discoverSelected) {
      unawaited(_loadDiscoverAndTelemetry());
    }
  }

  void _searchKeywordFromUi(String keyword) {
    _searchController.text = keyword;
    setState(() {
      _mobileTab = 1;
      _discoverSelected = false;
      _searchSelected = true;
    });
    unawaited(_search());
  }

  Future<void> _playMoodStation(MoodStation station) async {
    _showSnackBar('正在连接「${station.title}」无损电台…');
    try {
      final songs = await _api.searchAll(station.query, pageSize: 16);
      if (!mounted || songs.isEmpty) {
        if (mounted) _showSnackBar('暂无匹配曲目，请稍后重试');
        return;
      }
      _cacheSongs(songs);
      await _selectSong(
        songs.first,
        queueSongs: songs,
        queueIndex: 0,
        sourcePlaylistId: null,
      );
    } on Object catch (err) {
      if (mounted) _showSnackBar('电台连接失败：${_messageFor(err)}');
    }
  }

  /// 自定义 / 局域网服务器地址配置弹窗（支持 `10.10.1.11:5320` 自动补齐 http:// 与 /music）。
  Future<void> _editServerUrl() async {
    final ctrl = TextEditingController(text: _api.baseUrl);
    String? errText;
    bool testing = false;
    final nextUrl = await showDialog<String>(
      context: context,
      builder: (dialogContext) => StatefulBuilder(
        builder: (context, setDialogState) => AppDialog(
          title: '配置服务器 / 局域网直连',
          description:
              '支持填写公网域名或局域网 IP:端口（如 10.10.1.11:5320，自动补齐 http:// 与 /music）。',
          icon: Icons.dns_rounded,
          width: 460,
          actions: <Widget>[
            TextButton(
              onPressed: testing
                  ? null
                  : () {
                      ctrl.text = MusicApi.defaultProductionBaseUrl;
                    },
              child: const Text('恢复默认'),
            ),
            TextButton(
              onPressed: testing
                  ? null
                  : () => Navigator.of(dialogContext).pop(),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: testing
                  ? null
                  : () async {
                      final raw = ctrl.text.trim();
                      if (raw.isEmpty) {
                        setDialogState(() => errText = '请输入服务器地址或局域网 IP:端口');
                        return;
                      }
                      final candidate = OriginPool.normalizeOrigin(raw);
                      final parsed = Uri.tryParse(candidate);
                      if (parsed == null ||
                          !parsed.hasScheme ||
                          parsed.host.isEmpty) {
                        setDialogState(
                          () => errText = '请输入合法的域名或局域网 IP:端口（例如 10.10.1.11:5320）',
                        );
                        return;
                      }
                      setDialogState(() {
                        testing = true;
                        errText = null;
                      });
                      final ok = await _api.checkHealth(candidate);
                      if (!ok) {
                        setDialogState(() {
                          testing = false;
                          errText = '连通性检测失败，请确认目标服务在线（解析地址：$candidate）';
                        });
                        return;
                      }
                      if (dialogContext.mounted) {
                        Navigator.of(dialogContext).pop(candidate);
                      }
                    },
              child: Text(testing ? '检测中…' : '测试并保存'),
            ),
          ],
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              TextField(
                controller: ctrl,
                keyboardType: TextInputType.url,
                decoration: const InputDecoration(
                  labelText: '服务器地址（例如 10.10.1.11:5320）',
                  hintText: MusicApi.defaultProductionBaseUrl,
                ),
              ),
              if (errText != null) ...<Widget>[
                const SizedBox(height: 8),
                Text(
                  errText!,
                  style: TextStyle(color: AppColors.error, fontSize: 12),
                ),
              ],
            ],
          ),
        ),
      ),
    );
    ctrl.dispose();
    if (nextUrl == null || !mounted) return;
    try {
      final isOfficial = _api.pool.isOfficialOrigin(nextUrl);
      if (isOfficial) {
        _store?.setManualRoutingOverride(false);
        await _switchServerNode(nextUrl);
      } else {
        _store?.setManualRoutingOverride(true);
        _api.pool.updateManualNodes(primaryOrigin: nextUrl);
        _store?.setCustomServerUrl(_api.baseUrl);
        if (_member != null || (_store?.memberToken.isNotEmpty ?? false)) {
          await _logoutMember();
        }
        if (mounted) {
          setState(() => _snapshot = _store?.snapshot());
        }
        unawaited(_pingServerAndTelemetry());
        unawaited(_loadDiscoverAndTelemetry());
        _showSnackBar('已切换至 ${_api.pool.activeNodeLabel}');
      }
    } on Object catch (error) {
      _showSnackBar(_messageFor(error));
    }
  }

  void _showSnackBar(String message) {
    if (!mounted) {
      return;
    }
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(message)));
  }

  String _messageFor(Object error) {
    if (error is MusicApiException) {
      return error.message;
    }
    if (error is PlatformException) {
      return '音频加载失败，当前平台源文件可能不存在或已下架，请尝试其他版本';
    }
    return error.toString();
  }

  void _switchMusicSource(MusicSource source) {
    if (source == _selectedSource) {
      return;
    }
    _searchResultsBySource[_selectedSource] = _searchResults;
    _searchQueryBySource[_selectedSource] = _searchController.text.trim();
    _searchSequence++;
    final nextQuery = _searchQueryBySource[source] ?? '';
    final selected = _snapshot?.playlistById(_selectedPlaylistId ?? '');
    final clearRemoteSelection = selected?.isRemote == true;
    _store?.setSelectedSource(source);
    final snapshot = _store?.snapshot();
    if (snapshot != null) {
      for (final src in MusicSource.values) {
        _api.setAccount(src, snapshot.accountFor(src));
      }
    }
    _searchController.value = TextEditingValue(
      text: nextQuery,
      selection: TextSelection.collapsed(offset: nextQuery.length),
    );
    if (clearRemoteSelection) {
      _playlistSequence++;
    }
    setState(() {
      _selectedSource = source;
      if (snapshot != null) {
        _snapshot = snapshot;
        _qqAccount = snapshot.qqAccount;
        _neteaseAccount = snapshot.neteaseAccount;
        _accountsBySource = Map<MusicSource, ClientAccountSession?>.of(
          snapshot.accountsBySource,
        );
        _preferredQualityQq = snapshot.preferredQualityQq;
        _preferredQualityNetease = snapshot.preferredQualityNetease;
        _preferredQualitiesBySource = Map<MusicSource, String>.of(
          snapshot.preferredQualities,
        );
      }
      _searchResults = _searchResultsBySource[source] ?? const <Song>[];
      _lastSearchQuery = nextQuery;
      _searchError = null;
      _searching = false;
      if (clearRemoteSelection) {
        _discoverSelected = false;
        _searchSelected = true;
        _selectedPlaylistId = null;
        _playlistSongs = const <Song>[];
        _playlistError = null;
        _loadingPlaylist = false;
      }
    });
    _api.setActiveAccount(source, _activeAccount);
  }

  MusicSource _preferredAccountPanelSource() {
    if (_activeAccount?.canSwitch == true) {
      return _selectedSource;
    }
    for (final src in MusicSource.values) {
      if (_accountsBySource[src]?.canSwitch == true) {
        return src;
      }
    }
    return MusicSource.qq;
  }

  ClientAccountSession? _preferredConnectedAccount() {
    if (_activeAccount?.canSwitch == true) {
      return _activeAccount;
    }
    for (final src in MusicSource.values) {
      final acct = _accountsBySource[src];
      if (acct?.canSwitch == true) {
        return acct;
      }
    }
    return null;
  }

  Future<void> _openAccountPanel({MusicSource? initialSource}) async {
    if (_openingAccountLogin) {
      return;
    }
    final store = _store;
    if (store == null) {
      _showSnackBar('本地存储尚未初始化，请稍后重试');
      return;
    }
    final targetSource = initialSource ?? _selectedSource;
    final initialSnapshot = store.snapshot();

    setState(() => _openingAccountLogin = true);
    try {
      await AccountDialog.show(
        context,
        api: _api,
        store: store,
        activeAccount: initialSnapshot.accountFor(targetSource),
        source: targetSource,
      );
      if (!mounted) {
        return;
      }
      final snapshot = store.snapshot();
      final source = snapshot.selectedSource;
      final account = snapshot.accountFor(source);
      for (final src in MusicSource.values) {
        _api.setAccount(src, snapshot.accountFor(src));
      }
      _api.setActiveAccount(
        source,
        account?.canSwitch == true ? account : null,
      );
      final selected = snapshot.playlistById(_selectedPlaylistId ?? '');
      final clearRemoteSelection =
          selected?.isRemote == true &&
          (selected?.musicSource != source ||
              selected?.accountId != (account?.accountId ?? ''));
      if (clearRemoteSelection) {
        _playlistSequence++;
      }
      setState(() {
        _selectedSource = source;
        _qqAccount = snapshot.qqAccount;
        _neteaseAccount = snapshot.neteaseAccount;
        _accountsBySource = Map<MusicSource, ClientAccountSession?>.of(
          snapshot.accountsBySource,
        );
        _preferredQualityQq = snapshot.preferredQualityQq;
        _preferredQualityNetease = snapshot.preferredQualityNetease;
        _preferredQualitiesBySource = Map<MusicSource, String>.of(
          snapshot.preferredQualities,
        );
        _snapshot = snapshot;
        if (clearRemoteSelection) {
          _discoverSelected = false;
          _searchSelected = true;
          _selectedPlaylistId = null;
          _playlistSongs = const <Song>[];
          _playlistError = null;
          _loadingPlaylist = false;
        }
      });
    } finally {
      if (mounted) {
        setState(() => _openingAccountLogin = false);
      }
    }
  }

  /// 创建侧边栏；宽屏直接展示，窄屏通过 Scaffold 抽屉展示。
  Widget _buildLibrarySidebar() {
    return LibrarySidebar(
      snapshot: _snapshot,
      error: _libraryError,
      discoverSelected: _discoverSelected,
      searchSelected: _searchSelected,
      selectedPlaylistId: _selectedPlaylistId,
      onSelectDiscover: () {
        if (_scaffoldKey.currentState?.isDrawerOpen == true) {
          Navigator.of(context).pop();
        }
        _selectDiscover();
      },
      onSelectSearch: () {
        if (_scaffoldKey.currentState?.isDrawerOpen == true) {
          Navigator.of(context).pop();
        }
        _selectSearch();
      },
      onSelectPlaylist: (playlistId) {
        if (_scaffoldKey.currentState?.isDrawerOpen == true) {
          Navigator.of(context).pop();
        }
        _selectPlaylist(playlistId);
      },
      onCreatePlaylist: () => unawaited(_createPlaylist()),
      onImportPlaylist: () => unawaited(_importRemotePlaylist()),
      onRefreshRemotePlaylists: _refreshRemotePlaylists,
      refreshingRemotePlaylists: _refreshingRemotePlaylists,
      onRenamePlaylist: (playlist) => unawaited(_renamePlaylist(playlist)),
      onDeletePlaylist: (playlist) => unawaited(_deletePlaylist(playlist)),
      onOpenNekoWorkshop: () {
        if (_scaffoldKey.currentState?.isDrawerOpen == true) {
          Navigator.of(context).pop();
        }
        unawaited(_openNekoWorkshop());
      },
      onOpenLocalAdmin: () {
        if (_scaffoldKey.currentState?.isDrawerOpen == true) {
          Navigator.of(context).pop();
        }
        unawaited(_openLocalAdminConsole());
      },
    );
  }

  /// 创建主内容面板，在发现音乐、搜索列表和当前歌单之间切换。
  Widget _buildPrimaryPanel() {
    if (_discoverSelected) {
      return DecoratedBox(
        decoration: appPanelDecoration(color: AppColors.surface),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(AppRadii.panel),
          child: _buildDiscoverPage(embeddedInDesktopWorkspace: true),
        ),
      );
    }
    final currentPlaylist = _snapshot?.playlistById(_selectedPlaylistId ?? '');
    if (_searchSelected || currentPlaylist == null) {
      return _SearchResultsPanel(
        songs: _searchResults,
        selectedSong: _selectedSong,
        playing: _playerState == PlaybackEngineState.playing,
        searching: _searching,
        error: _searchError,
        searched: _lastSearchQuery.isNotEmpty,
        lastQuery: _lastSearchQuery,
        scrollController: _resultsScrollController,
        customPlaylists: _snapshot?.customPlaylists ?? const <Playlist>[],
        downloadingSongKeys: _downloadingSongKeys,
        downloadProgress: _downloadProgress,
        onDownload: (song) => unawaited(_downloadSong(song)),
        onPlayMv: (song) => unawaited(_playMv(song)),
        onSelect: (song) {
          final index = _searchResults.indexWhere(
            (item) => item.mediaKey == song.mediaKey,
          );
          if (index < 0) {
            return;
          }
          unawaited(
            _selectSong(
              song,
              queueSongs: _searchResults,
              queueIndex: index,
              sourcePlaylistId: null,
            ),
          );
        },
        onTogglePlayback: () => unawaited(_togglePlayback()),
        onAddSong: _addSongToPlaylist,
      );
    }
    return _PlaylistPanel(
      playlist: currentPlaylist,
      songs: _playlistSongs,
      selectedSong: _selectedSong,
      playing: _playerState == PlaybackEngineState.playing,
      loading: _loadingPlaylist,
      error: _playlistError,
      downloadingSongKeys: _downloadingSongKeys,
      downloadProgress: _downloadProgress,
      onDownload: (song) => unawaited(_downloadSong(song)),
      onPlayMv: (song) => unawaited(_playMv(song)),
      onSelect: (song) {
        final index = _playlistSongs.indexWhere(
          (item) => item.mediaKey == song.mediaKey,
        );
        if (index < 0) {
          return;
        }
        unawaited(
          _selectSong(
            song,
            queueSongs: _playlistSongs,
            queueIndex: index,
            sourcePlaylistId: currentPlaylist.id,
          ),
        );
      },
      onTogglePlayback: () => unawaited(_togglePlayback()),
      onRemove: (song) => _removeSongFromPlaylist(currentPlaylist, song),
      onAddToLocal: (song) => unawaited(_addRemoteSongToLocalPlaylist(song)),
      onAddToPlaylist: (song) =>
          unawaited(_addSongToOtherLocalPlaylist(song, currentPlaylist.id)),
      onReorder: _reorderPlaylistSongs,
      onRename: () => unawaited(_renamePlaylist(currentPlaylist)),
      onDelete: () => unawaited(_deletePlaylist(currentPlaylist)),
    );
  }

  /// 创建歌词面板；宽屏嵌入三栏，窄屏通过右侧抽屉显示。
  Widget _buildLyricsPanel() {
    return LyricsPanel(
      song: _selectedSong,
      lyric: _lyric,
      lines: _lyricLines,
      translations: _translations,
      romanizations: _romanizations,
      activeIndex: _activeLyricIndex,
      loading: _loadingLyrics,
      error: _lyricError,
    );
  }

  /// 创建完整播放页，并复用主页中的实时播放状态。
  Widget _buildNowPlayingPage() {
    return NowPlayingPage(
      song: _selectedSong,
      isPlaying: _playerState == PlaybackEngineState.playing,
      lyric: _lyric,
      lyricLines: _lyricLines,
      translations: _translations,
      romanizations: _romanizations,
      activeLyricIndex: _activeLyricIndex,
      loadingLyrics: _loadingLyrics,
      lyricError: _lyricError,
    );
  }

  Widget _buildMobileNowPlayingPage() {
    final song = _selectedSong;
    final duration = _duration > Duration.zero
        ? _duration
        : Duration(seconds: song?.durationSeconds ?? 0);
    return MobileNowPlayingPage(
      key: _mobilePlayerKey,
      song: song,
      playback: _playback,
      position: _position,
      duration: duration,
      isPlaying: _playerState == PlaybackEngineState.playing,
      loading: _loadingPlayback,
      switchingQuality: _switchingQuality,
      error: _playbackError,
      playMode: _playMode,
      volume: _volume,
      availableQualities: song?.availableQualities ?? const <String>[],
      canSkip: _playQueue != null && !_playQueue!.isEmpty,
      downloading: song != null && _downloadingSongKeys.contains(song.mediaKey),
      desktopLyricsSupported: _desktopLyrics.isSupported,
      desktopLyricsVisible: _desktopLyricsVisible,
      lyric: _lyric,
      lyricLines: _lyricLines,
      translations: _translations,
      romanizations: _romanizations,
      activeLyricIndex: _activeLyricIndex,
      seekNonce: _lyricSeekNonce,
      loadingLyrics: _loadingLyrics,
      lyricError: _lyricError,
      onClose: () => setState(() => _showNowPlaying = false),
      onTogglePlayback: () => unawaited(_togglePlayback()),
      onSeek: (position) => unawaited(_seek(position)),
      onPrevious: _playPrevious,
      onNext: _playNext,
      onPlayModeChanged: (mode) => unawaited(_changePlayMode(mode)),
      onVolumeChanged: _changeVolume,
      onQualityChanged: (quality) => unawaited(_changeQuality(quality)),
      onDownload: song == null ? null : () => unawaited(_downloadSong(song)),
      onAddToPlaylist: song == null
          ? null
          : () => unawaited(_addRemoteSongToLocalPlaylist(song)),
      onToggleDesktopLyrics: _toggleMobileDesktopLyrics,
      onOpenQueue: _openQueueSheet,
      onOpenAudioEngine: _openAudioEngineSheet,
    );
  }

  Widget _buildMobileApp(BuildContext context) {
    final keyboardVisible = MediaQuery.viewInsetsOf(context).bottom > 0;
    final currentPlaylist = _snapshot?.playlistById(_selectedPlaylistId ?? '');
    final playlistOpen =
        _mobileTab == 2 && !_searchSelected && currentPlaylist != null;
    final activeLyricPreview =
        (_activeLyricIndex >= 0 && _activeLyricIndex < _lyricLines.length)
        ? _lyricLines[_activeLyricIndex].text
        : null;
    return PopScope<Object?>(
      canPop: !_showNowPlaying && !playlistOpen,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) return;
        if (_showNowPlaying) {
          if (_mobilePlayerKey.currentState?.handleBack() != true) {
            setState(() => _showNowPlaying = false);
          }
        } else if (playlistOpen) {
          _closeMobilePlaylist();
        }
      },
      child: Scaffold(
        backgroundColor: AppColors.background,
        body: _showNowPlaying
            ? _buildMobileNowPlayingPage()
            : DecoratedBox(
                decoration: appAmbientBackdropDecoration(),
                child: SafeArea(
                  child: Column(
                    children: <Widget>[
                      if (_mobileTab == 2)
                        Offstage(
                          offstage: keyboardVisible,
                          child: Padding(
                            padding: const EdgeInsets.fromLTRB(12, 8, 12, 4),
                            child: Align(
                              alignment: Alignment.centerLeft,
                              child: MusicSourceSwitcher(
                                selected: _selectedSource,
                                accountsBySource: _accountsBySource,
                                qqAccount: _qqAccount,
                                neteaseAccount: _neteaseAccount,
                                onChanged: _switchMusicSource,
                                compact: true,
                              ),
                            ),
                          ),
                        ),
                      Expanded(
                        child: Stack(
                          fit: StackFit.expand,
                          children: <Widget>[
                            _buildMobilePage(),
                            if (NekoWorkshopController.instance.peekerEnabled &&
                                (SuxinThemeController.instance.accent.isNekoTheme ||
                                    NekoWorkshopController
                                        .instance.peekerOnAllThemes) &&
                                !keyboardVisible)
                              NekoPeekerCompanion(
                                themeId:
                                    SuxinThemeController.instance.accent.isNekoTheme
                                    ? SuxinThemeController.instance.accent.id
                                    : 'gemini',
                                mix: NekoWorkshopController.instance.mixFor(
                                  SuxinThemeController.instance.accent.isNekoTheme
                                      ? SuxinThemeController.instance.accent.id
                                      : 'gemini',
                                ),
                                width: 72,
                                bottomOffset: 8,
                              ),
                          ],
                        ),
                      ),
                      if (_selectedSong != null)
                        Offstage(
                          offstage: keyboardVisible,
                          child: MobileMiniPlayer(
                            song: _selectedSong!,
                            position: _position,
                            duration: _duration,
                            isPlaying:
                                _playerState == PlaybackEngineState.playing,
                            loading: _loadingPlayback,
                            error: _playbackError,
                            activeLyricLine: activeLyricPreview,
                            qualityTag: shortQualityBadge(_playback?.quality),
                            onNext: _playQueue != null && !_playQueue!.isEmpty
                                ? _playNext
                                : null,
                            onOpenQueue: _openQueueSheet,
                            onOpen: () => setState(() => _showNowPlaying = true),
                            onTogglePlayback: () =>
                                unawaited(_togglePlayback()),
                          ),
                        ),
                      Offstage(
                        offstage: keyboardVisible,
                        child: MobileBottomNavigation(
                          selectedIndex: _mobileTab,
                          onSelected: _switchMobileTab,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
      ),
    );
  }

  void _switchMobileTab(int index) {
    _searchFocusNode.unfocus();
    if (index == 2 && _mobileTab == 2) {
      _closeMobilePlaylist();
      return;
    }
    setState(() => _mobileTab = index);
    if (index == 3) {
      unawaited(_refreshKeepAlivePermissions());
      unawaited(_pingServerAndTelemetry());
      unawaited(_refreshPrecacheStats());
    }
  }

  void _closeMobilePlaylist() {
    _playlistSequence++;
    setState(() {
      _selectedPlaylistId = null;
      _playlistSongs = const <Song>[];
      _playlistError = null;
      _loadingPlaylist = false;
      _searchSelected = false;
      _mobileTab = 2;
    });
  }

  Widget _buildDiscoverPage({required bool embeddedInDesktopWorkspace}) {
    final snapshot = _snapshot;
    return XiaoQiDiscoverPage(
      embeddedInDesktopWorkspace: embeddedInDesktopWorkspace,
      selectedSource: _selectedSource,
      aggregateMode: _aggregateSearch,
      serverOnline: _serverOnline,
      serverLatencyMs: _serverLatencyMs,
      desktopLyricsVisible: _desktopLyricsVisible,
      loadingDiscover: _loadingDiscover,
      hotSongs: _discoverHotSongs,
      songLists: _discoverSongLists,
      leaderboards: _discoverLeaderboards,
      selectedSong: _selectedSong,
      isPlaying: _playerState == PlaybackEngineState.playing,
      onTapSearchBar: () {
        if (embeddedInDesktopWorkspace) {
          _selectSearch();
        } else {
          setState(() => _mobileTab = 1);
        }
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) _searchFocusNode.requestFocus();
        });
      },
      onSelectSource: _selectSingleSourceMobile,
      onSelectAggregate: _selectAggregateMode,
      onPlayHeroDaily: () {
        if (_discoverHotSongs.isNotEmpty) {
          unawaited(
            _selectSong(
              _discoverHotSongs.first,
              queueSongs: _discoverHotSongs,
              queueIndex: 0,
              sourcePlaylistId: null,
            ),
          );
        } else {
          _searchKeywordFromUi('热歌');
        }
      },
      onOpenVinylMode: () {
        if (_selectedSong != null) {
          setState(() => _showNowPlaying = true);
        } else if (_discoverHotSongs.isNotEmpty) {
          unawaited(
            _selectSong(
              _discoverHotSongs.first,
              queueSongs: _discoverHotSongs,
              queueIndex: 0,
              sourcePlaylistId: null,
            ),
          );
          setState(() => _showNowPlaying = true);
        } else {
          _showSnackBar('请先点播一首歌曲进入黑胶舞台');
        }
      },
      onTapMoodStation: (st) => unawaited(_playMoodStation(st)),
      onPlayHotSong: (queue, index) => unawaited(
        _selectSong(
          queue[index],
          queueSongs: queue,
          queueIndex: index,
          sourcePlaylistId: null,
        ),
      ),
      onDownloadSong: (song) => unawaited(_promptDownloadSong(song)),
      onAddSongToPlaylist: (song) =>
          unawaited(_addRemoteSongToLocalPlaylist(song)),
      onOpenSongList: (item) => unawaited(
        showXiaoQiDiscoverDetailSheet(
          context,
          title: item.name,
          subtitle: item.author.isNotEmpty ? item.author : '跨平台精选歌单',
          songsFuture: _api.fetchSongListTracks(item.source, item.id),
          onPlayTrack: (queue, idx) {
            _cacheSongs(queue);
            unawaited(
              _selectSong(
                queue[idx],
                queueSongs: queue,
                queueIndex: idx,
                sourcePlaylistId: null,
              ),
            );
          },
          onAddToPlaylist: (song) =>
              unawaited(_addRemoteSongToLocalPlaylist(song)),
        ),
      ),
      onOpenLeaderboard: (board) => unawaited(
        showXiaoQiDiscoverDetailSheet(
          context,
          title: board.name,
          subtitle: board.updateFrequency.isNotEmpty
              ? board.updateFrequency
              : '实时热度榜',
          songsFuture: _api.fetchLeaderboardTracks(
            board.source,
            board.bangId,
          ),
          onPlayTrack: (queue, idx) {
            _cacheSongs(queue);
            unawaited(
              _selectSong(
                queue[idx],
                queueSongs: queue,
                queueIndex: idx,
                sourcePlaylistId: null,
              ),
            );
          },
          onAddToPlaylist: (song) =>
              unawaited(_addRemoteSongToLocalPlaylist(song)),
        ),
      ),
      onImportByLink: () => unawaited(_importPlaylistByLink()),
      onOpenAccountImport: () => unawaited(
        _openAccountPanel(initialSource: _preferredAccountPanelSource()),
      ),
      onToggleDesktopLyrics: _toggleMobileDesktopLyrics,
      onToggleQuickAppearance: _toggleQuickAppearance,
      onRefresh: _handleMobileDiscoverRefresh,
      coverUrlResolver: (url, {int size = 300}) =>
          _api.coverProxyUrl(url, size: size),
      boardSource: _discoverBoardSource,
      onSelectBoardSource: (src) =>
          unawaited(_selectDiscoverBoardSource(src)),
      squareSource: _discoverSquareSource,
      onSelectSquareSource: (src) =>
          unawaited(_selectDiscoverSquareSource(src)),
      squareTag: _discoverSquareTag,
      onSelectSquareTag: (tag) => unawaited(_selectDiscoverSquareTag(tag)),
      accessLocked: _discoverAccessLocked,
      accessLockMode: _discoverAccessMode,
      onUnlockAccess: () => unawaited(_promptUnlockDiscoverAccess()),
      member: _member,
      onTapMember: () {
        if (_member != null) {
          if (embeddedInDesktopWorkspace) {
            unawaited(_openMemberProfileEdit());
          } else {
            setState(() => _mobileTab = 3);
          }
        } else {
          unawaited(_openMemberAuth());
        }
      },
      personalPlaylists: <Playlist>[
        ...(snapshot?.customPlaylists ?? const <Playlist>[]),
        for (final src in MusicSource.values)
          if (snapshot?.accountFor(src)?.canSwitch == true)
            ...(snapshot?.remotePlaylistsFor(
                  src,
                  snapshot.accountFor(src)!.accountId,
                ) ??
                const <Playlist>[]),
      ],
      onOpenPersonalPlaylist: (playlist) {
        setState(() {
          _mobileTab = 2;
          _discoverSelected = false;
          _searchSelected = false;
        });
        _selectPlaylist(playlist.id);
      },
    );
  }

  Widget _buildMobilePage() {
    final snapshot = _snapshot;
    final account = _activeAccount;
    final avatarUrl = account?.avatarUrl.trim().isNotEmpty == true
        ? _api.resolveUrl(account!.avatarUrl)
        : '';
    if (_mobileTab == 0) {
      return _buildDiscoverPage(embeddedInDesktopWorkspace: false);
    }
    if (_mobileTab == 2) {
      final playlist = snapshot?.playlistById(_selectedPlaylistId ?? '');
      if (!_searchSelected && playlist != null) {
        return MobilePlaylistPage(
          playlist: playlist,
          songs: _playlistSongs,
          selectedSong: _selectedSong,
          playing: _playerState == PlaybackEngineState.playing,
          loading: _loadingPlaylist,
          error: _playlistError,
          downloadingSongKeys: _downloadingSongKeys,
          downloadProgress: _downloadProgress,
          onBack: _closeMobilePlaylist,
          onSelect: (song) {
            final index = _playlistSongs.indexWhere(
              (item) => item.mediaKey == song.mediaKey,
            );
            if (index < 0) return;
            unawaited(
              _selectSong(
                song,
                queueSongs: _playlistSongs,
                queueIndex: index,
                sourcePlaylistId: playlist.id,
              ),
            );
          },
          onTogglePlayback: () => unawaited(_togglePlayback()),
          onDownload: (song) => unawaited(_promptDownloadSong(song)),
          onPlayMv: (song) => unawaited(_playMv(song)),
          onAddToPlaylist: (song) {
            if (playlist.isRemote) {
              unawaited(_addRemoteSongToLocalPlaylist(song));
            } else {
              unawaited(_addSongToOtherLocalPlaylist(song, playlist.id));
            }
          },
          onRemoveSong: (song) => _removeSongFromPlaylist(playlist, song),
          onRename: () => unawaited(_renamePlaylist(playlist)),
          onDelete: () => unawaited(_deletePlaylist(playlist)),
        );
      }
      return MobileLibraryPage(
        snapshot: snapshot,
        error: _libraryError,
        refreshingRemotePlaylists: _refreshingRemotePlaylists,
        onCreatePlaylist: () => unawaited(_createPlaylist()),
        onImportPlaylist: () => unawaited(_importRemotePlaylist()),
        onImportByLink: () => unawaited(_importPlaylistByLink()),
        onRefreshRemotePlaylists: _refreshRemotePlaylists,
        onSelectSource: _switchMusicSource,
        onOpenPlaylist: (playlist) {
          setState(() {
            _mobileTab = 2;
            _searchSelected = false;
          });
          _selectPlaylist(playlist.id);
        },
        onRenamePlaylist: (playlist) => unawaited(_renamePlaylist(playlist)),
        onDeletePlaylist: (playlist) => unawaited(_deletePlaylist(playlist)),
        onOpenAccount: () => unawaited(_openAccountPanel()),
        onOpenAccountForSource: (src) =>
            unawaited(_openAccountPanel(initialSource: src)),
      );
    }
    if (_mobileTab == 3) {
      return MobileAccountPage(
        member: _member,
        account: account,
        accountsBySource: _accountsBySource,
        source: _selectedSource,
        avatarUrl: avatarUrl,
        openingAccountLogin: _openingAccountLogin,
        localPlaylistCount: snapshot?.localPlaylists.length ?? 0,
        remotePlaylistCount:
            snapshot
                ?.remotePlaylistsFor(_selectedSource, account?.accountId ?? '')
                .length ??
            0,
        currentServerUrl: _api.baseUrl,
        originPool: _api.pool,
        routingMode: _api.routingMode,
        nodeStatuses: _nodeStatuses,
        probingNodes: _probingNodes,
        onProbeNodes: () => unawaited(_probeServerNodes()),
        onSwitchServerNode: (url) => unawaited(_switchServerNode(url)),
        onSelectRoutingMode: _selectRoutingMode,
        syncingRouting: _syncingCloudRouting,
        onSyncCloudRouting: () =>
            unawaited(_syncCloudRouting(force: true, showFeedback: true)),
        onResetToCloud: () => unawaited(_resetRoutingToCloud()),
        serverOnline: _serverOnline,
        serverLatencyMs: _serverLatencyMs,
        notificationsGranted: _notificationsGranted,
        batteryOptimizationIgnored: _batteryOptimizationIgnored,
        overlayPermissionGranted: _overlayPermissionGranted,
        desktopLyricsVisible: _desktopLyricsVisible,
        lockScreenLyricsEnabled: _lockScreenLyricsEnabled,
        iosLiveActivityEnabled: _iosLiveActivityEnabled,
        desktopLyricsFontSize: _desktopLyricsFontSize,
        precacheBytes: _cachedAudioBytes,
        onMemberLogin: () => unawaited(_openMemberAuth()),
        onMemberRegister: () => unawaited(_openMemberAuth(initialRegister: true)),
        onEditMemberProfile: () => unawaited(_openMemberProfileEdit()),
        onChangeMemberPassword: () => unawaited(_openMemberPasswordChange()),
        onMemberLogout: () => unawaited(_logoutMember()),
        onImportByLink: () => unawaited(_importPlaylistByLink()),
        onPingServer: () => unawaited(_pingServerAndTelemetry()),
        onRequestBatteryOptimization: () async {
          await requestAndroidIgnoreBatteryOptimization();
          await _refreshKeepAlivePermissions();
        },
        onOpenOverlaySettings: () => unawaited(openAndroidOverlaySettings()),
        onOpenAppDetailsSettings: () =>
            unawaited(openAndroidAppDetailsSettings()),
        onToggleDesktopLyrics: _toggleMobileDesktopLyrics,
        onToggleLockScreenLyrics: _toggleLockScreenLyrics,
        onToggleIosLiveActivity: _toggleIosLiveActivity,
        onDesktopLyricsFontSizeChanged: _changeDesktopLyricsFontSize,
        onClearPrecache: () => unawaited(_clearPlaybackPrecache()),
        onOpenAccount: () => unawaited(
          _openAccountPanel(initialSource: _preferredAccountPanelSource()),
        ),
        onOpenAccountForSource: (src) =>
            unawaited(_openAccountPanel(initialSource: src)),
        onEditServerUrl: () => unawaited(_editServerUrl()),
        onThemeSelected: _handleThemeSelected,
        onAppearanceSelected: _handleAppearanceSelected,
        onOpenNotificationSettings: () =>
            unawaited(openAndroidNotificationSettings()),
        onCheckUpdate: () => unawaited(_checkForUpdates(manual: true)),
        currentVersion: _currentVersionLabel,
        onOpenNekoWorkshop: () => unawaited(_openNekoWorkshop()),
        onOpenLocalAdmin: ({int initialTabIndex = 0}) =>
            unawaited(_openLocalAdminConsole(initialTabIndex: initialTabIndex)),
        localCoreRunning: LocalCoreService.instance.isRunning,
        localCorePort: LocalCoreService.instance.status.port,
      );
    }
    final searchAccount = _aggregateSearch
        ? (_preferredConnectedAccount() ?? account)
        : account;
    final searchAvatarUrl = searchAccount?.avatarUrl.trim().isNotEmpty == true
        ? _api.resolveUrl(searchAccount!.avatarUrl)
        : '';
    return MobileSearchPage(
      source: _selectedSource,
      aggregateMode: _aggregateSearch,
      hotKeywords: _hotKeywords,
      controller: _searchController,
      focusNode: _searchFocusNode,
      searching: _searching,
      account: searchAccount,
      accountAvatarUrl: searchAvatarUrl,
      openingAccountLogin: _openingAccountLogin,
      songs: _searchResults,
      selectedSong: _selectedSong,
      playing: _playerState == PlaybackEngineState.playing,
      error: _searchError,
      searched: _lastSearchQuery.isNotEmpty,
      lastQuery: _lastSearchQuery,
      downloadingSongKeys: _downloadingSongKeys,
      downloadProgress: _downloadProgress,
      onSearch: () => unawaited(_search()),
      onQuickKeywordTap: _searchKeywordFromUi,
      onSelectAggregate: _selectAggregateMode,
      onSelectSource: _selectSingleSourceMobile,
      onAccountPressed: () => unawaited(
        _openAccountPanel(
          initialSource: _aggregateSearch
              ? _preferredAccountPanelSource()
              : _selectedSource,
        ),
      ),
      onSelect: (song) {
        final index = _searchResults.indexWhere(
          (item) => item.mediaKey == song.mediaKey,
        );
        if (index < 0) return;
        unawaited(
          _selectSong(
            song,
            queueSongs: _searchResults,
            queueIndex: index,
            sourcePlaylistId: null,
          ),
        );
      },
      onTogglePlayback: () => unawaited(_togglePlayback()),
      onDownload: (song) => unawaited(_promptDownloadSong(song)),
      onPlayMv: (song) => unawaited(_playMv(song)),
      onAddToPlaylist: (song) => unawaited(_addRemoteSongToLocalPlaylist(song)),
    );
  }

  void _toggleMobileDesktopLyrics() {
    if (!_desktopLyrics.isSupported) {
      _showSnackBar('当前平台不支持桌面歌词');
      return;
    }
    unawaited(_toggleDesktopLyrics());
  }

  @override
  Widget build(BuildContext context) {
    return MusicMediaFallbackScope(
      fallbackResolver: _api.fallbackMediaUrl,
      child: _buildRoot(context),
    );
  }

  Widget _buildRoot(BuildContext context) {
    final queue = _playQueue;
    // Scaffold removes bottom insets from its resized body. Read the keyboard
    // state here, before entering that body, rather than from LayoutBuilder.
    final keyboardVisible = MediaQuery.viewInsetsOf(context).bottom > 0;
    return LayoutBuilder(
      builder: (context, rootConstraints) {
        final viewportSize = rootConstraints.hasBoundedWidth &&
                rootConstraints.hasBoundedHeight
            ? Size(rootConstraints.maxWidth, rootConstraints.maxHeight)
            : MediaQuery.sizeOf(context);
        if (!AppPlatform.useDesktopWorkspace(viewportSize)) {
          return _buildMobileApp(context);
        }
        final screenWidth = viewportSize.width;
        final libraryDrawerWidth = screenWidth * 0.86 < 236
            ? screenWidth * 0.86
            : 236.0;
        final lyricsDrawerWidth = screenWidth * 0.9 < 440
            ? screenWidth * 0.9
            : 440.0;
        return PopScope<Object?>(
          canPop: !_showNowPlaying,
          onPopInvokedWithResult: (didPop, _) {
            if (!didPop && _showNowPlaying) {
              setState(() => _showNowPlaying = false);
            }
          },
          child: Scaffold(
            key: _scaffoldKey,
            backgroundColor: AppColors.background,
            drawer: Drawer(
              width: libraryDrawerWidth,
              backgroundColor: Colors.transparent,
              child: SafeArea(child: _buildLibrarySidebar()),
            ),
            endDrawer: Drawer(
              width: lyricsDrawerWidth,
              backgroundColor: Colors.transparent,
              child: SafeArea(
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(10, 16, 16, 16),
                  child: _buildLyricsPanel(),
                ),
              ),
            ),
            body: SafeArea(
              child: LayoutBuilder(
                builder: (context, constraints) {
                  final width = constraints.maxWidth;
                  final effectiveSize = Size(width, viewportSize.height);
                  final showSidebar = AppPlatform.showPermanentSidebar(
                    effectiveSize,
                  );
                  final showLyrics = AppPlatform.showInlineLyricsPanel(
                    effectiveSize,
                  );
                  final compactPadding = width < 800;
                  final mediumPadding = width < 1160;
                  final gap = mediumPadding ? 12.0 : 18.0;
                  final content = DecoratedBox(
                    key: const ValueKey<String>('desktop-workspace-root'),
                    decoration: appAmbientBackdropDecoration(),
                    child: Column(
                      children: <Widget>[
                        _TopSearchBar(
                          controller: _searchController,
                          focusNode: _searchFocusNode,
                          searching: _searching,
                          source: _selectedSource,
                          accountsBySource: _accountsBySource,
                          qqAccount: _qqAccount,
                          neteaseAccount: _neteaseAccount,
                          account: _activeAccount,
                          accountAvatarUrl:
                              _activeAccount?.avatarUrl.trim().isNotEmpty ==
                                  true
                              ? _api.resolveUrl(_activeAccount!.avatarUrl)
                              : '',
                          openingAccountLogin: _openingAccountLogin,
                          showLibraryButton: !showSidebar,
                          showLyricsButton: !showLyrics,
                          showSettingsButton: true,
                          onSearch: _search,
                          onSourceChanged: (src) {
                            _aggregateSearch = false;
                            _switchMusicSource(src);
                          },
                          onAccountPressed: () =>
                              unawaited(_openAccountPanel()),
                          onOpenSettings: () => unawaited(_openSettingsPage()),
                          onOpenLocalAdmin: () =>
                              unawaited(_openLocalAdminConsole()),
                          onOpenLibrary: () =>
                              _scaffoldKey.currentState?.openDrawer(),
                          onOpenLyrics: () =>
                              _scaffoldKey.currentState?.openEndDrawer(),
                        ),
                        Expanded(
                          child: Padding(
                            padding: EdgeInsets.fromLTRB(
                              compactPadding ? 10 : (mediumPadding ? 14 : 24),
                              4,
                              compactPadding ? 10 : (mediumPadding ? 14 : 24),
                              compactPadding ? 8 : (mediumPadding ? 12 : 18),
                            ),
                            child: Row(
                              crossAxisAlignment: CrossAxisAlignment.stretch,
                              children: <Widget>[
                                if (showSidebar) ...<Widget>[
                                  _buildLibrarySidebar(),
                                  SizedBox(width: gap),
                                ],
                                Expanded(
                                  child: Row(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.stretch,
                                    children: <Widget>[
                                      Expanded(
                                        flex: showLyrics ? 11 : 1,
                                        child: _buildPrimaryPanel(),
                                      ),
                                      if (showLyrics) ...<Widget>[
                                        SizedBox(width: gap),
                                        Expanded(
                                          flex: 9,
                                          child: _buildLyricsPanel(),
                                        ),
                                      ],
                                    ],
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ],
                    ),
                  );
                  return Column(
                    children: <Widget>[
                      Expanded(
                        child: Stack(
                          fit: StackFit.expand,
                          children: <Widget>[
                            content,
                            if (NekoWorkshopController.instance.peekerEnabled &&
                                (SuxinThemeController.instance.accent.isNekoTheme ||
                                    NekoWorkshopController
                                        .instance.peekerOnAllThemes) &&
                                !_showNowPlaying)
                              NekoPeekerCompanion(
                                themeId:
                                    SuxinThemeController.instance.accent.isNekoTheme
                                    ? SuxinThemeController.instance.accent.id
                                    : 'gemini',
                                mix: NekoWorkshopController.instance.mixFor(
                                  SuxinThemeController.instance.accent.isNekoTheme
                                      ? SuxinThemeController.instance.accent.id
                                      : 'gemini',
                                ),
                                width: 94,
                                bottomOffset: 12,
                              ),
                            IgnorePointer(
                              ignoring: !_showNowPlaying,
                              child: AnimatedSwitcher(
                                duration: const Duration(milliseconds: 460),
                                reverseDuration: const Duration(
                                  milliseconds: 340,
                                ),
                                switchInCurve: Curves.easeOutCubic,
                                switchOutCurve: Curves.easeInCubic,
                                layoutBuilder:
                                    (currentChild, previousChildren) {
                                      return Stack(
                                        fit: StackFit.expand,
                                        children: <Widget>[
                                          ...previousChildren,
                                          ?currentChild,
                                        ],
                                      );
                                    },
                                transitionBuilder: (child, animation) {
                                  final curved = CurvedAnimation(
                                    parent: animation,
                                    curve: Curves.easeOutCubic,
                                    reverseCurve: Curves.easeInCubic,
                                  );
                                  return FadeTransition(
                                    opacity: curved,
                                    child: SlideTransition(
                                      position: Tween<Offset>(
                                        begin: const Offset(0, 0.025),
                                        end: Offset.zero,
                                      ).animate(curved),
                                      child: ScaleTransition(
                                        scale: Tween<double>(
                                          begin: 0.985,
                                          end: 1,
                                        ).animate(curved),
                                        child: child,
                                      ),
                                    ),
                                  );
                                },
                                child: _showNowPlaying
                                    ? KeyedSubtree(
                                        key: const ValueKey<String>(
                                          'now-playing-layer',
                                        ),
                                        child: Stack(
                                          fit: StackFit.expand,
                                          children: [
                                            _buildNowPlayingPage(),
                                            if (AppPlatform.isMobile)
                                              Positioned(
                                                left: 4,
                                                top: 4,
                                                child: IconButton(
                                                  key: const ValueKey<String>(
                                                    'close-now-playing-mobile',
                                                  ),
                                                  tooltip: '返回音乐库',
                                                  onPressed: () => setState(
                                                    () =>
                                                        _showNowPlaying = false,
                                                  ),
                                                  icon: const Icon(
                                                    Icons
                                                        .keyboard_arrow_down_rounded,
                                                  ),
                                                ),
                                              ),
                                          ],
                                        ),
                                      )
                                    : const SizedBox.expand(
                                        key: ValueKey<String>(
                                          'main-content-layer',
                                        ),
                                      ),
                              ),
                            ),
                          ],
                        ),
                      ),
                      if (!AppPlatform.isMobile || !keyboardVisible)
                        PlayerBar(
                          song: _selectedSong,
                          playback: _playback,
                          position: _position,
                          duration: _duration,
                          isPlaying:
                              _playerState == PlaybackEngineState.playing,
                          loading: _loadingPlayback,
                          switchingQuality: _switchingQuality,
                          error: _playbackError,
                          playMode: _playMode,
                          volume: _volume,
                          availableQualities:
                              _selectedSong?.availableQualities ??
                              const <String>[],
                          canSkip: queue != null && !queue.isEmpty,
                          downloading:
                              _selectedSong != null &&
                              _downloadingSongKeys.contains(
                                _selectedSong!.mediaKey,
                              ),
                          desktopLyricsSupported: _desktopLyrics.isSupported,
                          desktopLyricsVisible: _desktopLyricsVisible,
                          onTogglePlayback: () => unawaited(_togglePlayback()),
                          onSeek: (position) => unawaited(_seek(position)),
                          onPrevious: _playPrevious,
                          onNext: _playNext,
                          onPlayModeChanged: (mode) =>
                              unawaited(_changePlayMode(mode)),
                          onVolumeChanged: _changeVolume,
                          onQualityChanged: (quality) =>
                              unawaited(_changeQuality(quality)),
                          onDownload: _selectedSong == null
                              ? null
                              : () => unawaited(_downloadSong(_selectedSong!)),
                          onToggleDesktopLyrics: _selectedSong == null
                              ? null
                              : () => unawaited(_toggleDesktopLyrics()),
                          nowPlayingExpanded: _showNowPlaying,
                          onToggleNowPlaying: _selectedSong == null
                              ? null
                              : () => setState(
                                  () => _showNowPlaying = !_showNowPlaying,
                                ),
                        ),
                    ],
                  );
                },
              ),
            ),
          ),
        );
      },
    );
  }
}

/// 顶部搜索输入框的统一焦点、悬停和快捷键反馈。
class _SearchFieldShell extends StatefulWidget {
  const _SearchFieldShell({
    required this.controller,
    required this.focusNode,
    required this.searching,
    required this.compact,
    required this.showSearchButton,
    required this.showShortcutHint,
    required this.onSearch,
  });

  final TextEditingController controller;
  final FocusNode focusNode;
  final bool searching;
  final bool compact;
  final bool showSearchButton;
  final bool showShortcutHint;
  final VoidCallback onSearch;

  @override
  State<_SearchFieldShell> createState() => _SearchFieldShellState();
}

class _SearchFieldShellState extends State<_SearchFieldShell> {
  bool _hovered = false;

  @override
  void initState() {
    super.initState();
    widget.focusNode.addListener(_handleFocusChanged);
  }

  @override
  void didUpdateWidget(covariant _SearchFieldShell oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.focusNode != widget.focusNode) {
      oldWidget.focusNode.removeListener(_handleFocusChanged);
      widget.focusNode.addListener(_handleFocusChanged);
    }
  }

  @override
  void dispose() {
    widget.focusNode.removeListener(_handleFocusChanged);
    super.dispose();
  }

  void _handleFocusChanged() {
    if (mounted) {
      setState(() {});
    }
  }

  @override
  Widget build(BuildContext context) {
    final focused = widget.focusNode.hasFocus;
    final borderColor = focused
        ? AppColors.accent
        : _hovered
        ? AppColors.borderStrong
        : AppColors.border;
    return MouseRegion(
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: AnimatedContainer(
        duration: AppDurations.fast,
        curve: Curves.easeOutCubic,
        height: widget.compact ? 46 : 50,
        decoration: BoxDecoration(
          color: focused ? AppColors.surfaceHigh : AppColors.surfaceRaised,
          borderRadius: BorderRadius.circular(AppRadii.search),
          border: Border.all(color: borderColor, width: focused ? 1.2 : 1),
          boxShadow: <BoxShadow>[
            const BoxShadow(
              color: Color(0x18000000),
              blurRadius: 18,
              offset: Offset(0, 7),
            ),
            if (focused)
              BoxShadow(
                color: AppColors.accent.withValues(alpha: 0.13),
                blurRadius: 20,
                spreadRadius: 1,
              ),
          ],
        ),
        child: Row(
          children: <Widget>[
            Expanded(
              child: TextField(
                key: const ValueKey<String>('search-field'),
                controller: widget.controller,
                focusNode: widget.focusNode,
                textInputAction: TextInputAction.search,
                onSubmitted: (_) => widget.onSearch(),
                onTapOutside: (_) => FocusScope.of(context).unfocus(),
                style: TextStyle(
                  color: AppColors.textPrimary,
                  fontSize: 14,
                ),
                decoration: InputDecoration(
                  hintText: widget.compact ? '搜索歌曲、歌手' : '搜索歌曲、歌手或专辑',
                  hintStyle: TextStyle(
                    color: AppColors.textDisabled,
                    fontSize: 13,
                  ),
                  prefixIcon: Icon(
                    Icons.search_rounded,
                    color: AppColors.textMuted,
                    size: 21,
                  ),
                  border: InputBorder.none,
                  enabledBorder: InputBorder.none,
                  focusedBorder: InputBorder.none,
                  filled: false,
                  contentPadding: EdgeInsets.symmetric(
                    vertical: widget.compact ? 13 : 15,
                  ),
                ),
              ),
            ),
            if (widget.showShortcutHint &&
                !focused &&
                !widget.searching) ...<Widget>[
              Container(
                margin: const EdgeInsets.only(right: 9),
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 4),
                decoration: BoxDecoration(
                  color: AppColors.surfaceHigh,
                  borderRadius: BorderRadius.circular(AppRadii.small),
                  border: Border.all(color: AppColors.border),
                ),
                child: Text(
                  AppPlatform.searchShortcutLabel,
                  style: TextStyle(
                    color: AppColors.textMuted,
                    fontSize: 10,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
            if (widget.showSearchButton) ...<Widget>[
              Padding(
                padding: const EdgeInsets.only(right: 7),
                child: FilledButton(
                  key: const ValueKey<String>('search-button'),
                  onPressed: widget.searching ? null : widget.onSearch,
                  style: FilledButton.styleFrom(
                    minimumSize: const Size(46, 36),
                    maximumSize: const Size(46, 36),
                    padding: EdgeInsets.zero,
                    backgroundColor: AppColors.accent,
                    foregroundColor: AppColors.accentOn,
                    disabledBackgroundColor: AppColors.accentSoft,
                    disabledForegroundColor: AppColors.accentBorder,
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(AppRadii.control),
                    ),
                  ),
                  child: widget.searching
                      ? SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(
                            strokeWidth: 2,
                            color: AppColors.accent.withValues(alpha: 0.58),
                          ),
                        )
                      : const Icon(Icons.arrow_forward_rounded, size: 20),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _TopSearchBar extends StatelessWidget {
  const _TopSearchBar({
    required this.controller,
    required this.focusNode,
    required this.searching,
    required this.source,
    this.accountsBySource = const <MusicSource, ClientAccountSession?>{},
    required this.qqAccount,
    required this.neteaseAccount,
    required this.account,
    required this.accountAvatarUrl,
    required this.openingAccountLogin,
    required this.showLibraryButton,
    required this.showLyricsButton,
    required this.showSettingsButton,
    required this.onSearch,
    required this.onSourceChanged,
    required this.onAccountPressed,
    required this.onOpenLibrary,
    required this.onOpenLyrics,
    required this.onOpenSettings,
    this.onOpenLocalAdmin,
  });

  final TextEditingController controller;
  final FocusNode focusNode;
  final bool searching;
  final MusicSource source;
  final Map<MusicSource, ClientAccountSession?> accountsBySource;
  final ClientAccountSession? qqAccount;
  final ClientAccountSession? neteaseAccount;
  final ClientAccountSession? account;
  final String accountAvatarUrl;
  final bool openingAccountLogin;
  final bool showLibraryButton;
  final bool showLyricsButton;
  final bool showSettingsButton;
  final VoidCallback onSearch;
  final ValueChanged<MusicSource> onSourceChanged;
  final VoidCallback onAccountPressed;
  final VoidCallback onOpenLibrary;
  final VoidCallback onOpenLyrics;
  final VoidCallback onOpenSettings;
  final VoidCallback? onOpenLocalAdmin;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final useDesktopBar = AppPlatform.isDesktop || width >= 720;
        if (!useDesktopBar) {
          if (MediaQuery.sizeOf(context).height < 500) {
            return Padding(
              padding: const EdgeInsets.fromLTRB(8, 6, 8, 8),
              child: Row(
                children: [
                  IconButton(
                    key: const ValueKey<String>('open-library'),
                    tooltip: '打开音乐库',
                    onPressed: onOpenLibrary,
                    icon: const Icon(Icons.library_music_rounded),
                  ),
                  const SizedBox(width: 4),
                  Expanded(
                    child: _SearchFieldShell(
                      controller: controller,
                      focusNode: focusNode,
                      searching: searching,
                      compact: true,
                      showSearchButton: true,
                      showShortcutHint: false,
                      onSearch: onSearch,
                    ),
                  ),
                  IconButton(
                    key: const ValueKey<String>('open-lyrics'),
                    tooltip: '查看歌词',
                    onPressed: onOpenLyrics,
                    icon: const Icon(Icons.lyrics_outlined),
                  ),
                  IconButton(
                    key: const ValueKey<String>('account-button'),
                    tooltip: '${source.label}账号',
                    onPressed: openingAccountLogin ? null : onAccountPressed,
                    icon: _TopAccountContent(
                      account: account,
                      avatarUrl: accountAvatarUrl,
                      loading: openingAccountLogin,
                      compact: true,
                    ),
                  ),
                ],
              ),
            );
          }
          return Padding(
            padding: const EdgeInsets.fromLTRB(12, 4, 12, 12),
            child: Column(
              children: [
                Row(
                  children: [
                    IconButton(
                      key: const ValueKey<String>('open-library'),
                      tooltip: '打开音乐库',
                      onPressed: onOpenLibrary,
                      icon: const Icon(Icons.library_music_rounded),
                    ),
                    Expanded(
                      child: Text(
                        MusicApi.appDisplayName,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.titleLarge,
                      ),
                    ),
                    IconButton(
                      key: const ValueKey<String>('open-lyrics'),
                      tooltip: '查看歌词',
                      onPressed: onOpenLyrics,
                      icon: const Icon(Icons.lyrics_outlined),
                    ),
                    IconButton(
                      key: const ValueKey<String>('account-button'),
                      tooltip: '${source.label}账号',
                      onPressed: openingAccountLogin ? null : onAccountPressed,
                      icon: _TopAccountContent(
                        account: account,
                        avatarUrl: accountAvatarUrl,
                        loading: openingAccountLogin,
                        compact: true,
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 4),
                _SearchFieldShell(
                  controller: controller,
                  focusNode: focusNode,
                  searching: searching,
                  compact: true,
                  showSearchButton: true,
                  showShortcutHint: false,
                  onSearch: onSearch,
                ),
              ],
            ),
          );
        }
        final compact = width < 1120;
        final showBrand = width >= 1180;
        final detailedBrand = width >= 1340;
        final accountCompact = width < 1020;
        final switcherMaxWidth = width < 600
            ? 108.0
            : width < 760
            ? 176.0
            : width < 1160
            ? 280.0
            : width < 1340
            ? 340.0
            : double.infinity;
        final horizontalPadding = width < 600
            ? 10.0
            : compact
            ? 14.0
            : 28.0;
        return SizedBox(
          height: compact ? 74 : 92,
          child: Padding(
            padding: EdgeInsets.symmetric(
              horizontal: horizontalPadding,
              vertical: compact ? 11 : 16,
            ),
            child: Row(
              children: <Widget>[
                if (showLibraryButton) ...<Widget>[
                  IconButton(
                    key: const ValueKey<String>('open-library'),
                    tooltip: '打开音乐库',
                    onPressed: onOpenLibrary,
                    style: _toolbarIconButtonStyle(),
                    icon: const Icon(Icons.library_music_rounded, size: 20),
                  ),
                  SizedBox(width: width < 600 ? 6 : 10),
                ],
                ConstrainedBox(
                  constraints: BoxConstraints(maxWidth: switcherMaxWidth),
                  child: MusicSourceSwitcher(
                    selected: source,
                    accountsBySource: accountsBySource,
                    qqAccount: qqAccount,
                    neteaseAccount: neteaseAccount,
                    onChanged: onSourceChanged,
                    compact: compact,
                  ),
                ),
                SizedBox(width: width < 600 ? 6 : compact ? 10 : 14),
                if (showBrand) ...<Widget>[
                  SizedBox(
                    width: detailedBrand ? 208 : 146,
                    child: Row(
                      children: <Widget>[
                        Container(
                          width: detailedBrand ? 45 : 40,
                          height: detailedBrand ? 45 : 40,
                          decoration: BoxDecoration(
                            color: AppColors.accent,
                            borderRadius: BorderRadius.circular(
                              detailedBrand ? 14 : 12,
                            ),
                            boxShadow: const <BoxShadow>[
                              BoxShadow(
                                color: Color(0x3369DFA0),
                                blurRadius: 22,
                                offset: Offset(0, 8),
                              ),
                            ],
                          ),
                          child: Icon(
                            Icons.graphic_eq_rounded,
                            color: AppColors.accentOn,
                            size: 27,
                          ),
                        ),
                        SizedBox(width: detailedBrand ? 12 : 9),
                        Expanded(
                          child: Column(
                            mainAxisAlignment: MainAxisAlignment.center,
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: <Widget>[
                              Text(
                                MusicApi.appDisplayName,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: theme.textTheme.headlineSmall?.copyWith(
                                  fontSize: detailedBrand ? 23 : 19,
                                ),
                              ),
                              if (detailedBrand)
                                Text(
                                  '${source.label} · ${AppPlatform.displayName}',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(
                                    color: AppColors.textDisabled,
                                    fontSize: 10.5,
                                    letterSpacing: 1,
                                  ),
                                ),
                            ],
                          ),
                        ),
                      ],
                    ),
                  ),
                  SizedBox(width: detailedBrand ? 18 : 12),
                ],
                Expanded(
                  child: _SearchFieldShell(
                    controller: controller,
                    focusNode: focusNode,
                    searching: searching,
                    compact: compact,
                    showSearchButton: width >= 450,
                    showShortcutHint: AppPlatform.isDesktop && width >= 1050,
                    onSearch: onSearch,
                  ),
                ),
                if (showLyricsButton) ...<Widget>[
                  SizedBox(width: compact ? 8 : 10),
                  IconButton(
                    key: const ValueKey<String>('open-lyrics'),
                    tooltip: '查看歌词',
                    onPressed: onOpenLyrics,
                    style: _toolbarIconButtonStyle(),
                    icon: const Icon(Icons.lyrics_outlined, size: 20),
                  ),
                ],
                if (showSettingsButton) ...<Widget>[
                  if (onOpenLocalAdmin != null) ...<Widget>[
                    SizedBox(width: compact ? 6 : 8),
                    IconButton(
                      key: const ValueKey<String>('open-local-admin'),
                      tooltip: '本地后台配置',
                      onPressed: onOpenLocalAdmin,
                      style: _toolbarIconButtonStyle(),
                      icon: const Icon(Icons.admin_panel_settings_outlined, size: 20),
                    ),
                  ],
                  SizedBox(width: compact ? 6 : 8),
                  IconButton(
                    key: const ValueKey<String>('open-settings'),
                    tooltip: '设置',
                    onPressed: onOpenSettings,
                    style: _toolbarIconButtonStyle(),
                    icon: const Icon(Icons.settings_outlined, size: 20),
                  ),
                ],
                SizedBox(width: compact ? 8 : 18),
                SizedBox(
                  width: accountCompact ? 48 : (account == null ? 126 : 174),
                  height: compact ? 46 : 50,
                  child: OutlinedButton(
                    key: const ValueKey<String>('account-button'),
                    onPressed: openingAccountLogin ? null : onAccountPressed,
                    style: _accountTriggerStyle(
                      horizontalPadding: account == null ? 14 : 9,
                    ),
                    child: _TopAccountContent(
                      account: account,
                      avatarUrl: accountAvatarUrl,
                      loading: openingAccountLogin,
                      compact: accountCompact,
                    ),
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}

class _TopAccountContent extends StatelessWidget {
  const _TopAccountContent({
    required this.account,
    required this.avatarUrl,
    required this.loading,
    required this.compact,
  });

  final ClientAccountSession? account;
  final String avatarUrl;
  final bool loading;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final current = account;
    if (loading) {
      return const SizedBox(
        width: 18,
        height: 18,
        child: CircularProgressIndicator(strokeWidth: 2),
      );
    }
    if (current == null) {
      if (compact) {
        return const Icon(Icons.qr_code_2_rounded, size: 20);
      }
      return const Row(
        mainAxisAlignment: MainAxisAlignment.center,
        children: <Widget>[
          Icon(Icons.qr_code_2_rounded, size: 20),
          SizedBox(width: 8),
          Text(
            '扫码登录',
            style: TextStyle(fontWeight: FontWeight.w600, fontSize: 13),
          ),
        ],
      );
    }
    if (compact) {
      return _TopAccountAvatar(account: current, imageUrl: avatarUrl);
    }
    return Row(
      children: <Widget>[
        _TopAccountAvatar(account: current, imageUrl: avatarUrl),
        const SizedBox(width: 9),
        Expanded(
          child: Column(
            mainAxisAlignment: MainAxisAlignment.center,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(
                current.displayName,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: AppColors.textPrimary,
                  fontSize: 12.5,
                  fontWeight: FontWeight.w700,
                ),
              ),
              const SizedBox(height: 2),
              Text(
                '${current.source.label}账号',
                style: TextStyle(
                  color: AppColors.textMuted,
                  fontSize: 9.5,
                  letterSpacing: 0.2,
                ),
              ),
            ],
          ),
        ),
        Icon(
          Icons.keyboard_arrow_down_rounded,
          size: 16,
          color: AppColors.textDisabled,
        ),
      ],
    );
  }
}

class _TopAccountAvatar extends StatelessWidget {
  const _TopAccountAvatar({required this.account, required this.imageUrl});

  final ClientAccountSession account;
  final String imageUrl;

  @override
  Widget build(BuildContext context) {
    final fallback = Container(
      width: 34,
      height: 34,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: AppColors.surfaceHigh,
        shape: BoxShape.circle,
      ),
      child: Text(
        account.avatarFallbackText,
        style: TextStyle(
          color: AppColors.textPrimary,
          fontSize: 13,
          fontWeight: FontWeight.w700,
        ),
      ),
    );
    return Container(
      width: 36,
      height: 36,
      padding: const EdgeInsets.all(1.5),
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: AppColors.surfaceRaised,
        border: Border.all(color: AppColors.accentBorder),
        boxShadow: <BoxShadow>[
          BoxShadow(
            color: AppColors.shadowSoft,
            blurRadius: 10,
            offset: Offset(0, 3),
          ),
        ],
      ),
      child: ClipOval(
        child: imageUrl.isEmpty
            ? fallback
            : SuxinNetworkImage(
                url: imageUrl,
                width: 33,
                height: 33,
                fit: BoxFit.cover,
                errorBuilder: (_, _, _) => fallback,
              ),
      ),
    );
  }
}

class _SearchResultsPanel extends StatelessWidget {
  const _SearchResultsPanel({
    required this.songs,
    required this.selectedSong,
    required this.playing,
    required this.searching,
    required this.error,
    required this.searched,
    required this.lastQuery,
    required this.scrollController,
    required this.customPlaylists,
    required this.downloadingSongKeys,
    required this.downloadProgress,
    required this.onDownload,
    required this.onPlayMv,
    required this.onSelect,
    required this.onTogglePlayback,
    required this.onAddSong,
  });

  final List<Song> songs;
  final Song? selectedSong;
  final bool playing;
  final bool searching;
  final String? error;
  final bool searched;
  final String lastQuery;
  final ScrollController scrollController;
  final List<Playlist> customPlaylists;
  final Set<String> downloadingSongKeys;
  final Map<String, double?> downloadProgress;
  final ValueChanged<Song> onDownload;
  final ValueChanged<Song> onPlayMv;
  final ValueChanged<Song> onSelect;
  final VoidCallback onTogglePlayback;
  final void Function(Song song, String playlistId) onAddSong;

  @override
  Widget build(BuildContext context) {
    return _LibraryPanel(
      icon: Icons.library_music_rounded,
      title: '搜索结果',
      count: songs.isEmpty ? null : '${songs.length} 首',
      child: _buildContent(context),
    );
  }

  Widget _buildContent(BuildContext context) {
    if (searching && songs.isEmpty) {
      return const _SearchSkeletonList();
    }
    if (error != null) {
      return _ResultsMessage(
        icon: Icons.cloud_off_rounded,
        title: '搜索失败',
        description: error!,
      );
    }
    if (songs.isEmpty) {
      if (searched) {
        return _ResultsMessage(
          icon: Icons.search_off_rounded,
          title: '没有找到“$lastQuery”',
          description: '试试更短的关键词，或换用歌手名、专辑名搜索',
        );
      }
      return const _ResultsMessage(
        icon: Icons.search_rounded,
        title: '搜索音乐',
        description: '输入歌曲名、歌手或专辑名开始搜索',
      );
    }
    return Scrollbar(
      controller: scrollController,
      thumbVisibility: true,
      child: ListView.builder(
        controller: scrollController,
        padding: const EdgeInsets.fromLTRB(12, 10, 12, 16),
        itemCount: songs.length,
        itemBuilder: (context, index) {
          final song = songs[index];
          return _SongTile(
            key: ValueKey<String>('search-song-${song.mediaKey}'),
            song: song,
            selected: selectedSong?.mediaKey == song.mediaKey,
            playing: playing,
            onTap: () => onSelect(song),
            onTogglePlayback: onTogglePlayback,
            downloading: downloadingSongKeys.contains(song.mediaKey),
            downloadProgress: downloadProgress[song.mediaKey],
            onDownload: () => onDownload(song),
            onPlayMv: song.hasMv ? () => onPlayMv(song) : null,
            actionSlots: 1,
            action: SizedBox(
              width: 32,
              height: 32,
              child: PopupMenuButton<String>(
                key: ValueKey<String>('add-song-${song.mediaKey}'),
                tooltip: '添加到歌单',
                enabled: customPlaylists.isNotEmpty,
                padding: EdgeInsets.zero,
                iconSize: 19,
                onSelected: (playlistId) => onAddSong(song, playlistId),
                itemBuilder: (context) {
                  if (customPlaylists.isEmpty) {
                    return const <PopupMenuEntry<String>>[
                      PopupMenuItem<String>(
                        enabled: false,
                        child: Text('请先创建歌单'),
                      ),
                    ];
                  }
                  return <PopupMenuEntry<String>>[
                    for (final playlist in customPlaylists)
                      PopupMenuItem<String>(
                        value: playlist.id,
                        child: Row(
                          children: <Widget>[
                            const Icon(Icons.queue_music_rounded, size: 18),
                            const SizedBox(width: 9),
                            Expanded(
                              child: Text(
                                playlist.name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                              ),
                            ),
                          ],
                        ),
                      ),
                  ];
                },
                icon: const Icon(
                  Icons.add_circle_outline_rounded,
                  color: Color(0xFF7E8795),
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

/// 搜索请求期间用列表骨架保持页面结构稳定，避免内容区域突然跳变。
class _SearchSkeletonList extends StatefulWidget {
  const _SearchSkeletonList();

  @override
  State<_SearchSkeletonList> createState() => _SearchSkeletonListState();
}

class _SearchSkeletonListState extends State<_SearchSkeletonList>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1450),
  )..repeat();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return KeyedSubtree(
      key: const ValueKey<String>('search-skeleton'),
      child: AnimatedBuilder(
        animation: _controller,
        child: _buildList(),
        builder: (context, child) {
          final offset = -1.7 + _controller.value * 3.4;
          return ShaderMask(
            blendMode: BlendMode.srcATop,
            shaderCallback: (bounds) => LinearGradient(
              begin: Alignment(offset - 0.7, 0),
              end: Alignment(offset + 0.7, 0),
              colors: <Color>[
                AppColors.surfaceHigh,
                AppColors.surfaceHover,
                AppColors.surfaceHigh,
              ],
              stops: const <double>[0.18, 0.5, 0.82],
            ).createShader(bounds),
            child: child,
          );
        },
      ),
    );
  }

  Widget _buildList() {
    return ListView.builder(
      physics: const NeverScrollableScrollPhysics(),
      padding: const EdgeInsets.fromLTRB(12, 12, 12, 20),
      itemCount: 7,
      itemBuilder: (context, index) => Padding(
        padding: const EdgeInsets.only(bottom: 7),
        child: Container(
          height: 68,
          padding: const EdgeInsets.symmetric(horizontal: 12),
          decoration: BoxDecoration(
            color: AppColors.surfaceRaised.withValues(
              alpha: 0.48 - index * 0.035,
            ),
            borderRadius: BorderRadius.circular(AppRadii.tile),
            border: Border.all(color: AppColors.border.withValues(alpha: 0.6)),
          ),
          child: Row(
            children: <Widget>[
              Container(
                width: 44,
                height: 44,
                decoration: BoxDecoration(
                  color: AppColors.surfaceHigh,
                  borderRadius: BorderRadius.circular(AppRadii.control),
                ),
              ),
              const SizedBox(width: 13),
              Expanded(
                child: Column(
                  mainAxisAlignment: MainAxisAlignment.center,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    FractionallySizedBox(
                      widthFactor: index.isEven ? 0.42 : 0.34,
                      child: Container(
                        height: 11,
                        decoration: BoxDecoration(
                          color: AppColors.surfaceHigh,
                          borderRadius: BorderRadius.circular(99),
                        ),
                      ),
                    ),
                    const SizedBox(height: 8),
                    FractionallySizedBox(
                      widthFactor: index.isEven ? 0.25 : 0.31,
                      child: Container(
                        height: 8,
                        decoration: BoxDecoration(
                          color: AppColors.surfaceHigh.withValues(alpha: 0.7),
                          borderRadius: BorderRadius.circular(99),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _PlaylistImportSelection {
  const _PlaylistImportSelection({
    required this.sourcePlaylistId,
    required this.targetPlaylistId,
  });

  final String sourcePlaylistId;
  final String targetPlaylistId;
}

class _PlaylistPanel extends StatelessWidget {
  const _PlaylistPanel({
    required this.playlist,
    required this.songs,
    required this.selectedSong,
    required this.playing,
    required this.loading,
    required this.error,
    required this.downloadingSongKeys,
    required this.downloadProgress,
    required this.onDownload,
    required this.onPlayMv,
    required this.onSelect,
    required this.onTogglePlayback,
    required this.onRemove,
    required this.onAddToLocal,
    required this.onAddToPlaylist,
    required this.onReorder,
    required this.onRename,
    required this.onDelete,
  });

  final Playlist playlist;
  final List<Song> songs;
  final Song? selectedSong;
  final bool playing;
  final bool loading;
  final String? error;
  final Set<String> downloadingSongKeys;
  final Map<String, double?> downloadProgress;
  final ValueChanged<Song> onDownload;
  final ValueChanged<Song> onPlayMv;
  final ValueChanged<Song> onSelect;
  final VoidCallback onTogglePlayback;
  final ValueChanged<Song> onRemove;
  final ValueChanged<Song> onAddToLocal;
  final ValueChanged<Song> onAddToPlaylist;
  final ReorderCallback onReorder;
  final VoidCallback onRename;
  final VoidCallback onDelete;

  @override
  Widget build(BuildContext context) {
    return _LibraryPanel(
      icon: playlist.isRecentlyPlayed
          ? Icons.history_rounded
          : playlist.isRemote
          ? Icons.cloud_queue_rounded
          : Icons.queue_music_rounded,
      title: playlist.name,
      count: '${songs.length} 首',
      progress: loading,
      actions: !playlist.allowsLocalManagement
          ? null
          : <Widget>[
              IconButton(
                tooltip: '重命名歌单',
                onPressed: onRename,
                style: _libraryPanelActionStyle(),
                icon: const Icon(Icons.edit_outlined, size: 19),
              ),
              IconButton(
                tooltip: '删除歌单',
                onPressed: onDelete,
                style: _libraryPanelActionStyle(),
                icon: const Icon(Icons.delete_outline_rounded, size: 19),
              ),
            ],
      child: _buildContent(context),
    );
  }

  Widget _buildContent(BuildContext context) {
    if (loading && songs.isEmpty) {
      return const Center(
        child: SizedBox(
          width: 28,
          height: 28,
          child: CircularProgressIndicator(strokeWidth: 2.5),
        ),
      );
    }
    if (error != null && songs.isEmpty) {
      return _ResultsMessage(
        icon: Icons.cloud_off_rounded,
        title: '歌单加载失败',
        description: error!,
      );
    }
    if (songs.isEmpty) {
      return _ResultsMessage(
        icon: playlist.isRecentlyPlayed
            ? Icons.history_toggle_off_rounded
            : playlist.isRemote
            ? Icons.cloud_download_outlined
            : Icons.playlist_add_rounded,
        title: playlist.isRecentlyPlayed
            ? '还没有播放记录'
            : playlist.isRemote
            ? '远程歌单还是空的'
            : '歌单还是空的',
        description: playlist.isRecentlyPlayed
            ? '播放任意歌曲后，它会自动出现在这里'
            : playlist.isRemote
            ? '该${playlist.musicSource?.label ?? '平台'}歌单中没有可播放的歌曲'
            : '从搜索结果点击“+”，将歌曲加入这个歌单',
      );
    }

    Widget buildTile(
      BuildContext context,
      int index, {
      required bool draggable,
    }) {
      final song = songs[index];
      final tileKey = ValueKey<String>(
        'playlist-song-${playlist.id}-${song.mediaKey}',
      );
      final actionSlots = playlist.isRemote ? 1 : 2;
      final tile = _SongTile(
        song: song,
        selected: selectedSong?.mediaKey == song.mediaKey,
        playing: playing,
        onTap: () => onSelect(song),
        onTogglePlayback: onTogglePlayback,
        downloading: downloadingSongKeys.contains(song.mediaKey),
        downloadProgress: downloadProgress[song.mediaKey],
        onDownload: () => onDownload(song),
        onPlayMv: song.hasMv ? () => onPlayMv(song) : null,
        actionSlots: actionSlots,
        action: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            SizedBox(
              width: 32,
              height: 32,
              child: IconButton(
                key: ValueKey<String>(
                  playlist.isRemote
                      ? 'add-remote-song-${song.mediaKey}'
                      : 'add-local-song-${song.mediaKey}',
                ),
                tooltip: playlist.isRemote ? '添加到本地歌单' : '添加到其他本地歌单',
                onPressed: playlist.isRemote
                    ? () => onAddToLocal(song)
                    : () => onAddToPlaylist(song),
                padding: EdgeInsets.zero,
                visualDensity: VisualDensity.compact,
                style: IconButton.styleFrom(
                  minimumSize: const Size(32, 32),
                  maximumSize: const Size(32, 32),
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                constraints: const BoxConstraints.tightFor(
                  width: 32,
                  height: 32,
                ),
                icon: const Icon(Icons.playlist_add_rounded, size: 19),
              ),
            ),
            if (!playlist.isRemote)
              SizedBox(
                width: 32,
                height: 32,
                child: IconButton(
                  key: ValueKey<String>(
                    'remove-playlist-song-${song.mediaKey}',
                  ),
                  tooltip: '从歌单移除',
                  onPressed: () => onRemove(song),
                  padding: EdgeInsets.zero,
                  visualDensity: VisualDensity.compact,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(32, 32),
                    maximumSize: const Size(32, 32),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints.tightFor(
                    width: 32,
                    height: 32,
                  ),
                  icon: const Icon(
                    Icons.remove_circle_outline_rounded,
                    size: 19,
                  ),
                ),
              ),
          ],
        ),
      );
      if (!draggable) {
        return KeyedSubtree(key: tileKey, child: tile);
      }
      final dragListener = AppPlatform.isMobile
          ? ReorderableDelayedDragStartListener(index: index, child: tile)
          : ReorderableDragStartListener(index: index, child: tile);
      return KeyedSubtree(key: tileKey, child: dragListener);
    }

    if (!playlist.allowsReorder) {
      return ListView.builder(
        padding: const EdgeInsets.fromLTRB(12, 10, 12, 16),
        itemCount: songs.length,
        itemBuilder: (context, index) =>
            buildTile(context, index, draggable: false),
      );
    }
    return ReorderableListView.builder(
      padding: const EdgeInsets.fromLTRB(12, 10, 12, 16),
      buildDefaultDragHandles: false,
      itemCount: songs.length,
      onReorderItem: onReorder,
      proxyDecorator: (child, index, animation) => Material(
        color: AppColors.accentSoft,
        borderRadius: BorderRadius.circular(AppRadii.tile),
        elevation: 8,
        child: child,
      ),
      itemBuilder: (context, index) =>
          buildTile(context, index, draggable: true),
    );
  }
}

class _LibraryPanel extends StatelessWidget {
  const _LibraryPanel({
    required this.icon,
    required this.title,
    required this.child,
    this.count,
    this.progress = false,
    this.actions,
  });

  final IconData icon;
  final String title;
  final Widget child;
  final String? count;
  final bool progress;
  final List<Widget>? actions;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final compact = constraints.maxWidth < 430;
        return DecoratedBox(
          decoration: appPanelDecoration(color: AppColors.surface),
          child: Column(
            children: <Widget>[
              SizedBox(
                height: compact ? 64 : 72,
                child: Padding(
                  padding: EdgeInsets.fromLTRB(compact ? 12 : 18, 0, 10, 0),
                  child: Row(
                    children: <Widget>[
                      Container(
                        width: compact ? 30 : 34,
                        height: compact ? 30 : 34,
                        decoration: BoxDecoration(
                          color: AppColors.accentSoft,
                          borderRadius: BorderRadius.circular(compact ? 9 : 11),
                          border: Border.all(color: AppColors.accentBorder),
                        ),
                        alignment: Alignment.center,
                        child: Icon(
                          icon,
                          color: AppColors.accentStrong,
                          size: compact ? 16 : 18,
                        ),
                      ),
                      SizedBox(width: compact ? 8 : 11),
                      Expanded(
                        child: Text(
                          title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: AppColors.textPrimary,
                            fontSize: compact ? 14.5 : 16,
                            fontWeight: FontWeight.w800,
                            letterSpacing: -0.15,
                          ),
                        ),
                      ),
                      if (count != null && !compact)
                        Container(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 9,
                            vertical: 4,
                          ),
                          decoration: BoxDecoration(
                            color: AppColors.surfaceHigh,
                            borderRadius: BorderRadius.circular(AppRadii.pill),
                            border: Border.all(color: AppColors.border),
                          ),
                          child: Text(
                            count!,
                            style: TextStyle(
                              color: AppColors.textMuted,
                              fontSize: 10.5,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                      if (actions != null) ...<Widget>[
                        const SizedBox(width: 6),
                        ...actions!,
                      ],
                    ],
                  ),
                ),
              ),
              if (progress)
                LinearProgressIndicator(
                  minHeight: 2,
                  color: AppColors.accent,
                  backgroundColor: AppColors.surfaceHigh,
                ),
              Divider(height: 1, color: AppColors.border),
              Expanded(child: child),
            ],
          ),
        );
      },
    );
  }
}

class _SongTile extends StatefulWidget {
  const _SongTile({
    super.key,
    required this.song,
    required this.selected,
    required this.playing,
    required this.onTap,
    required this.onTogglePlayback,
    this.onDownload,
    this.onPlayMv,
    this.downloading = false,
    this.downloadProgress,
    this.actionSlots = 0,
    this.action,
  });

  final Song song;
  final bool selected;
  final bool playing;
  final VoidCallback onTap;
  final VoidCallback onTogglePlayback;
  final VoidCallback? onDownload;
  final VoidCallback? onPlayMv;
  final bool downloading;
  final double? downloadProgress;
  final int actionSlots;
  final Widget? action;

  @override
  State<_SongTile> createState() => _SongTileState();
}

class _SongTileState extends State<_SongTile> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final desktop = AppPlatform.isDesktop;
    final showActions =
        !desktop || _hovered || widget.downloading || widget.actionSlots == 0;
    final showCoverOverlay = widget.selected || _hovered;
    // Reserve the Material tap-target width rather than the visible icon width.
    // This keeps the hover controls from overflowing when several actions are
    // available (for example download + add + remove in a playlist row).
    final actionWidth =
        ((widget.onDownload == null ? 0 : 1) + widget.actionSlots) * 32.0;

    return LayoutBuilder(
      builder: (context, constraints) {
        final compact = constraints.maxWidth < 640;
        final coverSize = compact ? 44.0 : 52.0;
        return Padding(
          padding: const EdgeInsets.only(bottom: 6),
          child: MouseRegion(
            onEnter: (_) {
              if (desktop && !_hovered) {
                setState(() => _hovered = true);
              }
            },
            onExit: (_) {
              if (desktop && _hovered) {
                setState(() => _hovered = false);
              }
            },
            child: AnimatedContainer(
              duration: AppDurations.fast,
              curve: Curves.easeOut,
              decoration: BoxDecoration(
                color: widget.selected
                    ? AppColors.accentSoft
                    : _hovered
                    ? AppColors.surfaceRaised
                    : Colors.transparent,
                borderRadius: BorderRadius.circular(AppRadii.tile),
                border: Border.all(
                  color: widget.selected
                      ? AppColors.accentBorder
                      : _hovered
                      ? AppColors.borderStrong
                      : Colors.transparent,
                ),
              ),
              child: Semantics(
                button: true,
                label: '播放 ${widget.song.name}，${widget.song.artistText}',
                child: InkWell(
                  onTap: widget.onTap,
                  borderRadius: BorderRadius.circular(AppRadii.tile),
                  hoverColor: Colors.transparent,
                  child: Padding(
                    padding: EdgeInsets.symmetric(
                      horizontal: compact ? 8 : 10,
                      vertical: 8,
                    ),
                    child: Row(
                      children: <Widget>[
                        _buildCover(showCoverOverlay, coverSize),
                        SizedBox(width: compact ? 9 : 12),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: <Widget>[
                              Row(
                                children: <Widget>[
                                  Flexible(
                                    child: Text(
                                      widget.song.name,
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: theme.textTheme.titleSmall
                                          ?.copyWith(
                                            color: widget.selected
                                                ? AppColors.accentStrong
                                                : AppColors.textPrimary,
                                            fontWeight: FontWeight.w700,
                                            fontSize: compact ? 13.5 : 14,
                                          ),
                                    ),
                                  ),
                                  const SizedBox(width: 6),
                                  MusicSourceBadge(
                                    source: widget.song.source,
                                    compact: compact,
                                  ),
                                  if (widget.song.hasMv) ...<Widget>[
                                    const SizedBox(width: 7),
                                    _MvBadge(
                                      key: ValueKey<String>(
                                        'mv-song-${widget.song.mediaKey}',
                                      ),
                                      onTap: widget.onPlayMv,
                                    ),
                                  ],
                                ],
                              ),
                              SizedBox(height: compact ? 4 : 5),
                              Text(
                                compact || widget.song.album.trim().isEmpty
                                    ? widget.song.artistText
                                    : '${widget.song.artistText}  ·  ${widget.song.album}',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: theme.textTheme.bodySmall?.copyWith(
                                  color: AppColors.textMuted,
                                  fontSize: compact ? 11 : 12,
                                ),
                              ),
                            ],
                          ),
                        ),
                        SizedBox(width: compact ? 5 : 8),
                        if (actionWidth > 0)
                          SizedBox(
                            width: actionWidth,
                            height: 32,
                            child: IgnorePointer(
                              ignoring: !showActions,
                              child: AnimatedOpacity(
                                opacity: showActions ? 1 : 0,
                                duration: const Duration(milliseconds: 140),
                                curve: Curves.easeOut,
                                child: Row(
                                  mainAxisAlignment: MainAxisAlignment.end,
                                  children: <Widget>[
                                    if (widget.onDownload != null)
                                      _SongDownloadButton(
                                        key: ValueKey<String>(
                                          'download-song-${widget.song.mediaKey}',
                                        ),
                                        downloading: widget.downloading,
                                        progress: widget.downloadProgress,
                                        onPressed: widget.onDownload,
                                      ),
                                    ?widget.action,
                                  ],
                                ),
                              ),
                            ),
                          ),
                        SizedBox(width: compact ? 5 : 8),
                        SizedBox(
                          width: compact ? 36 : 42,
                          child: Text(
                            _formatSongDuration(widget.song.duration),
                            textAlign: TextAlign.right,
                            style: TextStyle(
                              color: AppColors.textMuted,
                              fontSize: compact ? 10.5 : 11,
                              fontFeatures: <FontFeature>[
                                FontFeature.tabularFigures(),
                              ],
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        );
      },
    );
  }

  Widget _buildCover(bool showOverlay, double size) {
    final interactive = !AppPlatform.isDesktop || _hovered;
    final icon = widget.selected && !interactive
        ? Icons.graphic_eq_rounded
        : widget.selected && widget.playing
        ? Icons.pause_rounded
        : Icons.play_arrow_rounded;
    return ClipRRect(
      borderRadius: BorderRadius.circular(size <= 44 ? 9 : 11),
      child: SizedBox(
        width: size,
        height: size,
        child: Stack(
          fit: StackFit.expand,
          children: <Widget>[
            if (widget.song.coverUrl.isEmpty)
              ColoredBox(
                color: AppColors.surfaceHigh,
                child: Icon(
                  Icons.music_note_rounded,
                  color: AppColors.textMuted,
                ),
              )
            else
              SuxinNetworkImage(
                url: widget.song.coverUrl,
                fit: BoxFit.cover,
                errorBuilder: (_, _, _) => ColoredBox(
                  color: AppColors.surfaceHigh,
                  child: Icon(
                    Icons.music_note_rounded,
                    color: AppColors.textMuted,
                  ),
                ),
              ),
            IgnorePointer(
              ignoring: !showOverlay,
              child: AnimatedOpacity(
                opacity: showOverlay ? 1 : 0,
                duration: const Duration(milliseconds: 140),
                curve: Curves.easeOut,
                child: Material(
                  color: AppColors.overlay,
                  child: InkWell(
                    onTap: widget.selected
                        ? widget.onTogglePlayback
                        : widget.onTap,
                    child: Center(
                      child: widget.selected && !_hovered
                          ? const _PlayingIndicator()
                          : Icon(icon, size: 25, color: AppColors.textPrimary),
                    ),
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _MvBadge extends StatelessWidget {
  const _MvBadge({super.key, required this.onTap});

  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: '播放 MV',
      child: Material(
        color: AppColors.warningSurface,
        borderRadius: BorderRadius.circular(6),
        child: InkWell(
          onTap: onTap,
          borderRadius: BorderRadius.circular(6),
          hoverColor: AppColors.warning.withValues(alpha: 0.08),
          child: Padding(
            padding: EdgeInsets.fromLTRB(5, 2, 6, 2),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Icon(
                  Icons.play_circle_fill_rounded,
                  size: 11,
                  color: AppColors.warning,
                ),
                SizedBox(width: 2),
                Text(
                  'MV',
                  style: TextStyle(
                    color: AppColors.warning,
                    fontSize: 9,
                    fontWeight: FontWeight.w800,
                    height: 1.2,
                    letterSpacing: 0.25,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _PlayingIndicator extends StatelessWidget {
  const _PlayingIndicator();

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.end,
      children: const <Widget>[
        _PlayingBar(height: 8),
        SizedBox(width: 2),
        _PlayingBar(height: 15),
        SizedBox(width: 2),
        _PlayingBar(height: 11),
      ],
    );
  }
}

class _PlayingBar extends StatelessWidget {
  const _PlayingBar({required this.height});

  final double height;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: 3,
      height: height,
      decoration: BoxDecoration(
        color: AppColors.accent,
        borderRadius: BorderRadius.circular(2),
      ),
    );
  }
}

class _SongDownloadButton extends StatelessWidget {
  const _SongDownloadButton({
    super.key,
    required this.downloading,
    required this.progress,
    required this.onPressed,
  });

  final bool downloading;
  final double? progress;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    if (downloading) {
      final percent = progress == null ? null : (progress! * 100).round();
      return Tooltip(
        message: percent == null ? '正在下载' : '正在下载 $percent%',
        child: SizedBox(
          width: 32,
          height: 32,
          child: Center(
            child: SizedBox(
              width: 18,
              height: 18,
              child: CircularProgressIndicator(
                value: progress,
                strokeWidth: 2,
                color: AppColors.accent,
              ),
            ),
          ),
        ),
      );
    }
    return IconButton(
      tooltip: '下载歌曲',
      onPressed: onPressed,
      padding: EdgeInsets.zero,
      visualDensity: VisualDensity.compact,
      style: IconButton.styleFrom(
        minimumSize: const Size(32, 32),
        maximumSize: const Size(32, 32),
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
      ),
      constraints: const BoxConstraints.tightFor(width: 32, height: 32),
      icon: Icon(
        Icons.download_rounded,
        size: 20,
        color: AppColors.textMuted,
      ),
    );
  }
}

class _ResultsMessage extends StatelessWidget {
  const _ResultsMessage({
    required this.icon,
    required this.title,
    required this.description,
  });

  final IconData icon;
  final String title;
  final String description;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(28),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Container(
              width: 62,
              height: 62,
              decoration: BoxDecoration(
                color: AppColors.surfaceRaised,
                borderRadius: BorderRadius.circular(19),
                border: Border.all(color: AppColors.border),
              ),
              alignment: Alignment.center,
              child: Icon(icon, size: 27, color: AppColors.textMuted),
            ),
            const SizedBox(height: 16),
            Text(
              title,
              textAlign: TextAlign.center,
              style: theme.textTheme.titleMedium?.copyWith(
                color: AppColors.textPrimary,
                fontWeight: FontWeight.w700,
              ),
            ),
            const SizedBox(height: 7),
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 360),
              child: Text(
                description,
                textAlign: TextAlign.center,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: AppColors.textMuted,
                  height: 1.55,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

String _formatSongDuration(Duration duration) {
  final totalSeconds = duration.inSeconds.clamp(0, 359999);
  final minutes = totalSeconds ~/ 60;
  final seconds = totalSeconds % 60;
  return '$minutes:${seconds.toString().padLeft(2, '0')}';
}

ButtonStyle _toolbarIconButtonStyle() {
  return ButtonStyle(
    minimumSize: const WidgetStatePropertyAll<Size>(Size(44, 44)),
    animationDuration: AppDurations.fast,
    foregroundColor: WidgetStateProperty.resolveWith<Color>((states) {
      if (states.contains(WidgetState.disabled)) {
        return AppColors.textDisabled;
      }
      if (states.contains(WidgetState.hovered) ||
          states.contains(WidgetState.focused)) {
        return AppColors.accentStrong;
      }
      return AppColors.textSecondary;
    }),
    backgroundColor: WidgetStateProperty.resolveWith<Color>((states) {
      if (states.contains(WidgetState.disabled)) {
        return AppColors.surfaceDisabled;
      }
      if (states.contains(WidgetState.hovered) ||
          states.contains(WidgetState.focused)) {
        return AppColors.surfaceHover;
      }
      return AppColors.surfaceRaised;
    }),
    side: WidgetStateProperty.resolveWith<BorderSide?>((states) {
      if (states.contains(WidgetState.hovered) ||
          states.contains(WidgetState.focused)) {
        return BorderSide(color: AppColors.accentBorder);
      }
      return BorderSide(color: AppColors.border);
    }),
    overlayColor: WidgetStatePropertyAll<Color>(
      AppColors.accent.withValues(alpha: 0.08),
    ),
    shape: WidgetStatePropertyAll<RoundedRectangleBorder>(
      RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(AppRadii.input),
      ),
    ),
  );
}

ButtonStyle _libraryPanelActionStyle() {
  return IconButton.styleFrom(
    foregroundColor: AppColors.textMuted,
    hoverColor: AppColors.accentSoft,
    focusColor: AppColors.accent.withValues(alpha: 0.12),
    highlightColor: AppColors.accent.withValues(alpha: 0.1),
    minimumSize: const Size(38, 38),
    maximumSize: const Size(38, 38),
    padding: EdgeInsets.zero,
    shape: RoundedRectangleBorder(
      borderRadius: BorderRadius.circular(AppRadii.small),
    ),
  );
}

ButtonStyle _accountTriggerStyle({required double horizontalPadding}) {
  return ButtonStyle(
    animationDuration: AppDurations.fast,
    padding: WidgetStatePropertyAll<EdgeInsets>(
      EdgeInsets.symmetric(horizontal: horizontalPadding),
    ),
    foregroundColor: WidgetStateProperty.resolveWith<Color>((states) {
      if (states.contains(WidgetState.disabled)) {
        return AppColors.textDisabled;
      }
      return AppColors.textPrimary;
    }),
    backgroundColor: WidgetStateProperty.resolveWith<Color>((states) {
      if (states.contains(WidgetState.disabled)) {
        return AppColors.surfaceDisabled;
      }
      if (states.contains(WidgetState.hovered) ||
          states.contains(WidgetState.focused)) {
        return AppColors.surfaceHover;
      }
      return AppColors.surface;
    }),
    side: WidgetStateProperty.resolveWith<BorderSide?>((states) {
      if (states.contains(WidgetState.hovered) ||
          states.contains(WidgetState.focused)) {
        return BorderSide(color: AppColors.accentBorder);
      }
      return BorderSide(color: AppColors.borderStrong);
    }),
    overlayColor: WidgetStatePropertyAll<Color>(
      AppColors.accent.withValues(alpha: 0.08),
    ),
    shape: WidgetStatePropertyAll<RoundedRectangleBorder>(
      RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(AppRadii.search),
      ),
    ),
  );
}
