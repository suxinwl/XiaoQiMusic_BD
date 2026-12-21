package com.xiaoqi.music

import android.Manifest
import android.app.Activity
import android.app.NotificationManager
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.PixelFormat
import android.graphics.drawable.GradientDrawable
import android.media.AudioManager
import android.media.MediaScannerConnection
import android.net.Uri
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Environment
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.provider.MediaStore
import android.provider.Settings
import android.text.TextUtils
import android.util.TypedValue
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.WindowManager
import android.widget.ImageButton
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.core.content.FileProvider
import com.ryanheise.audioservice.AudioServiceActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.util.concurrent.Executors

class MainActivity : AudioServiceActivity() {
    private var pendingExport: MethodChannel.Result? = null
    private var pendingNotificationPermission: MethodChannel.Result? = null
    private var sourceFile: File? = null
    private val exportExecutor = Executors.newSingleThreadExecutor()
    private val mainHandler = Handler(Looper.getMainLooper())
    private lateinit var audioManager: AudioManager
    private var desktopLyricsChannel: MethodChannel? = null
    private var overlayWindowManager: WindowManager? = null
    private var overlayView: View? = null
    private var overlayCard: LinearLayout? = null
    private var overlayLyric: TextView? = null
    private var overlayTranslation: TextView? = null
    private var overlayPlayPause: ImageButton? = null
    private var overlayControls: View? = null
    private var overlayParams: WindowManager.LayoutParams? = null
    private var overlayLocked = false
    private var overlayAccentColor: Int = Color.parseColor("#00E5B0")
    private var overlayFontSizeSp: Float = 21f
    private var hideOverlayControlsRunnable: Runnable? = null
    private var playbackWifiLock: WifiManager.WifiLock? = null
    private var transitionWakeLock: PowerManager.WakeLock? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        configureUpdateInstallerChannel(flutterEngine)
        configureAndroidPermissionsChannel(flutterEngine)
        configureDesktopLyricsChannel(flutterEngine)
        configureAppLauncherChannel(flutterEngine)
        configurePlaybackLocksChannel(flutterEngine)
        audioManager = getSystemService(Context.AUDIO_SERVICE) as AudioManager
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "xiaoqi_music/system_volume")
            .setMethodCallHandler { call, result ->
                try {
                    when (call.method) {
                        "get" -> {
                            val current = audioManager.getStreamVolume(AudioManager.STREAM_MUSIC)
                            val maximum = audioManager.getStreamMaxVolume(AudioManager.STREAM_MUSIC)
                            result.success(if (maximum > 0) current.toDouble() / maximum else 0.0)
                        }
                        "set" -> {
                            val normalized =
                                (call.argument<Number>("value")?.toDouble() ?: 0.0)
                                    .coerceIn(0.0, 1.0)
                            val maximum = audioManager.getStreamMaxVolume(AudioManager.STREAM_MUSIC)
                            val target = Math.round(normalized * maximum).toInt()
                            audioManager.setStreamVolume(AudioManager.STREAM_MUSIC, target, 0)
                            result.success(true)
                        }
                        else -> result.notImplemented()
                    }
                } catch (_: SecurityException) {
                    result.error("volume_denied", "Cannot change system media volume", null)
                }
            }
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "xiaoqi_music/file_export")
            .setMethodCallHandler { call, result ->
                if (call.method != "saveAs") {
                    result.notImplemented()
                } else if (pendingExport != null) {
                    result.error("busy", "A file export is already active", null)
                } else {
                    try {
                        val path = call.argument<String>("path") ?: ""
                        val file = File(path).canonicalFile
                        // Restrict reads to the two download locations created
                        // by DownloadService, excluding account DB/cache files.
                        val roots = listOfNotNull(
                            File(filesDir, "downloads/XiaoQiMusic"),
                            getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS)
                                ?.let { File(it, "XiaoQiMusic") }
                        )
                        val allowed = roots.any {
                            file.path.startsWith(it.canonicalPath + File.separator)
                        }
                        if (!allowed || !file.isFile) {
                            result.error("invalid_file", "Not an application download", null)
                        } else {
                            sourceFile = file
                            pendingExport = result
                            val intent = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                                addCategory(Intent.CATEGORY_OPENABLE)
                                type = call.argument<String>("mimeType") ?: "audio/mpeg"
                                putExtra(Intent.EXTRA_TITLE, file.name)
                            }
                            @Suppress("DEPRECATION")
                            startActivityForResult(intent, EXPORT_REQUEST)
                        }
                    } catch (_: Exception) {
                        pendingExport = null
                        sourceFile = null
                        result.error("export_failed", "Cannot open save dialog", null)
                    }
                }
            }
    }

    private fun configureUpdateInstallerChannel(flutterEngine: FlutterEngine) {
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "xiaoqi_music/update_installer")
            .setMethodCallHandler { call, result ->
                if (call.method != "installApk") {
                    result.notImplemented()
                    return@setMethodCallHandler
                }
                val rawPath = call.argument<String>("path").orEmpty()
                val file = try {
                    File(rawPath).canonicalFile
                } catch (_: Exception) {
                    result.error("invalid_apk", "Invalid APK path", null)
                    return@setMethodCallHandler
                }
                val updateRoot = File(cacheDir, "xiaoqi-music-updates").canonicalFile
                if (!file.path.startsWith(updateRoot.path + File.separator) || !file.isFile) {
                    result.error("invalid_apk", "APK is outside the update directory", null)
                    return@setMethodCallHandler
                }
                if (
                    Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
                    !packageManager.canRequestPackageInstalls()
                ) {
                    try {
                        startActivity(
                            Intent(
                                Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                Uri.parse("package:$packageName"),
                            ),
                        )
                    } catch (_: Exception) {
                        // The caller still receives a stable result and can guide the user.
                    }
                    result.success("permission_required")
                    return@setMethodCallHandler
                }
                try {
                    val uri = FileProvider.getUriForFile(
                        this,
                        "$packageName.fileprovider",
                        file,
                    )
                    val intent = Intent(Intent.ACTION_VIEW).apply {
                        setDataAndType(uri, "application/vnd.android.package-archive")
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    }
                    startActivity(intent)
                    result.success("launched")
                } catch (_: Exception) {
                    result.error("installer_failed", "Cannot launch package installer", null)
                }
            }
    }

    private fun configureAndroidPermissionsChannel(flutterEngine: FlutterEngine) {
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "xiaoqi_music/android_permissions")
            .setMethodCallHandler { call, result ->
                when (call.method) {
                    "notificationsEnabled" -> {
                        val manager =
                            getSystemService(Context.NOTIFICATION_SERVICE) as android.app.NotificationManager
                        result.success(manager.areNotificationsEnabled())
                    }
                    "openNotificationSettings" -> {
                        val intent = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).apply {
                            putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
                            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                        startActivity(intent)
                        result.success(null)
                    }
                    "overlayPermissionGranted" -> {
                        result.success(Settings.canDrawOverlays(this))
                    }
                    "openOverlaySettings" -> {
                        requestOverlayPermission()
                        result.success(null)
                    }
                    "batteryOptimizationIgnored" -> {
                        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) {
                            result.success(true)
                        } else {
                            val pm = getSystemService(Context.POWER_SERVICE) as PowerManager
                            result.success(pm.isIgnoringBatteryOptimizations(packageName))
                        }
                    }
                    "requestIgnoreBatteryOptimization" -> {
                        requestIgnoreBatteryOptimization()
                        result.success(null)
                    }
                    "openAppDetailsSettings" -> {
                        openAppDetailsSettings()
                        result.success(null)
                    }
                    "requestNotificationPermission" -> {
                        if (
                            Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
                            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) ==
                            PackageManager.PERMISSION_GRANTED
                        ) {
                            result.success(true)
                            return@setMethodCallHandler
                        }
                        if (pendingNotificationPermission != null) {
                            result.error(
                                "permission_busy",
                                "Notification permission is already pending",
                                null,
                            )
                            return@setMethodCallHandler
                        }
                        pendingNotificationPermission = result
                        requestPermissions(
                            arrayOf(Manifest.permission.POST_NOTIFICATIONS),
                            NOTIFICATION_PERMISSION_REQUEST,
                        )
                    }
                    else -> result.notImplemented()
                }
            }
    }

    private fun configureDesktopLyricsChannel(flutterEngine: FlutterEngine) {
        val channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "xiaoqi_music/desktop_lyrics")
        desktopLyricsChannel = channel
        channel.setMethodCallHandler { call, result ->
            try {
                when (call.method) {
                    "show" -> {
                        if (!Settings.canDrawOverlays(this)) {
                            result.error(
                                "overlay_permission_required",
                                "请先通过应用内引导开启悬浮窗权限",
                                null,
                            )
                            return@setMethodCallHandler
                        }
                        showDesktopLyrics(
                            lyric = call.argument<String>("lyric").orEmpty(),
                            translation = call.argument<String>("translation").orEmpty(),
                            isPlaying = call.argument<Boolean>("isPlaying") ?: false,
                            accentColor = call.argument<Number>("accentColor")?.toInt(),
                            fontSize = call.argument<Number>("fontSize")?.toFloat(),
                        )
                        result.success(true)
                    }
                    "update" -> {
                        updateDesktopLyrics(
                            lyric = call.argument<String>("lyric").orEmpty(),
                            translation = call.argument<String>("translation").orEmpty(),
                            isPlaying = call.argument<Boolean>("isPlaying") ?: false,
                            accentColor = call.argument<Number>("accentColor")?.toInt(),
                            fontSize = call.argument<Number>("fontSize")?.toFloat(),
                        )
                        result.success(null)
                    }
                    "hide" -> {
                        hideDesktopLyrics()
                        result.success(null)
                    }
                    else -> result.notImplemented()
                }
            } catch (_: Exception) {
                hideDesktopLyrics()
                result.error("overlay_failed", "Cannot display desktop lyrics", null)
            }
        }
    }

    private fun configureAppLauncherChannel(flutterEngine: FlutterEngine) {
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "xiaoqi_music/app_launcher")
            .setMethodCallHandler { call, result ->
                when (call.method) {
                    "saveImageToGallery" -> {
                        val bytes = call.argument<ByteArray>("bytes")
                        val rawName = call.argument<String>("filename")?.trim().orEmpty()
                        val filename = if (rawName.isNotEmpty()) rawName else "xiaoqi_music_qr_${System.currentTimeMillis()}.png"
                        if (bytes == null || bytes.isEmpty()) {
                            result.success(false)
                            return@setMethodCallHandler
                        }
                        exportExecutor.execute {
                            val ok = savePngToGallery(bytes, filename)
                            mainHandler.post { result.success(ok) }
                        }
                    }
                    "launchApp" -> {
                        val uris = call.argument<List<String>>("uris").orEmpty()
                        val packages = call.argument<List<String>>("packages").orEmpty()
                        result.success(launchExternalMusicApp(uris, packages))
                    }
                    else -> result.notImplemented()
                }
            }
    }

    private fun configurePlaybackLocksChannel(flutterEngine: FlutterEngine) {
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "xiaoqi_music/playback_locks")
            .setMethodCallHandler { call, result ->
                try {
                    when (call.method) {
                        "setWifiLock" -> {
                            val active = call.argument<Boolean>("active") ?: false
                            setPlaybackWifiLock(active)
                            result.success(true)
                        }
                        "acquireTransitionWakeLock" -> {
                            val rawMs = call.argument<Number>("durationMs")?.toLong() ?: 20_000L
                            acquireTransitionWakeLock(rawMs.coerceIn(3_000L, 30_000L))
                            result.success(true)
                        }
                        "releaseAll" -> {
                            releasePlaybackLocks()
                            result.success(true)
                        }
                        else -> result.notImplemented()
                    }
                } catch (_: Exception) {
                    result.success(false)
                }
            }
    }

    private fun setPlaybackWifiLock(active: Boolean) {
        if (active) {
            val lock = playbackWifiLock ?: run {
                val wm = applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
                    ?: return
                val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    WifiManager.WIFI_MODE_FULL_LOW_LATENCY
                } else {
                    @Suppress("DEPRECATION")
                    WifiManager.WIFI_MODE_FULL_HIGH_PERF
                }
                wm.createWifiLock(mode, "XiaoQiMusic:PlaybackWifi").apply {
                    setReferenceCounted(false)
                }.also { playbackWifiLock = it }
            }
            if (!lock.isHeld) {
                lock.acquire()
            }
        } else {
            playbackWifiLock?.let { lock ->
                if (lock.isHeld) {
                    try {
                        lock.release()
                    } catch (_: Exception) {
                        // Ignore already-released lock.
                    }
                }
            }
        }
    }

    private fun acquireTransitionWakeLock(durationMs: Long) {
        val lock = transitionWakeLock ?: run {
            val pm = applicationContext.getSystemService(Context.POWER_SERVICE) as? PowerManager
                ?: return
            pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "XiaoQiMusic:TrackTransition").apply {
                setReferenceCounted(false)
            }.also { transitionWakeLock = it }
        }
        lock.acquire(durationMs)
    }

    private fun releasePlaybackLocks() {
        setPlaybackWifiLock(false)
        transitionWakeLock?.let { lock ->
            if (lock.isHeld) {
                try {
                    lock.release()
                } catch (_: Exception) {
                    // Ignore already-released lock.
                }
            }
        }
    }

    private fun savePngToGallery(bytes: ByteArray, filename: String): Boolean {
        return try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                val values = ContentValues().apply {
                    put(MediaStore.Images.Media.DISPLAY_NAME, filename)
                    put(MediaStore.Images.Media.MIME_TYPE, "image/png")
                    put(MediaStore.Images.Media.RELATIVE_PATH, "${Environment.DIRECTORY_PICTURES}/XiaoQiMusic")
                    put(MediaStore.Images.Media.IS_PENDING, 1)
                }
                val uri = contentResolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values)
                    ?: return false
                contentResolver.openOutputStream(uri)?.use { out ->
                    out.write(bytes)
                    out.flush()
                } ?: return false
                values.clear()
                values.put(MediaStore.Images.Media.IS_PENDING, 0)
                contentResolver.update(uri, values, null, null)
                true
            } else {
                @Suppress("DEPRECATION")
                val dir = File(
                    Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES),
                    "XiaoQiMusic",
                )
                if (!dir.exists()) dir.mkdirs()
                val outFile = File(dir, filename)
                outFile.writeBytes(bytes)
                MediaScannerConnection.scanFile(this, arrayOf(outFile.absolutePath), arrayOf("image/png"), null)
                true
            }
        } catch (_: Exception) {
            false
        }
    }

    private fun launchExternalMusicApp(uris: List<String>, packages: List<String>): Boolean {
        for (raw in uris) {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) continue
            try {
                val intent = Intent(Intent.ACTION_VIEW, Uri.parse(trimmed)).apply {
                    addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                }
                startActivity(intent)
                return true
            } catch (_: Exception) {
                // Try next URI candidate.
            }
        }
        for (pkg in packages) {
            val trimmed = pkg.trim()
            if (trimmed.isEmpty()) continue
            try {
                val intent = packageManager.getLaunchIntentForPackage(trimmed)
                if (intent != null) {
                    intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    startActivity(intent)
                    return true
                }
            } catch (_: Exception) {
                // Try next package candidate.
            }
        }
        return false
    }

    private fun requestOverlayPermission() {
        val intent = Intent(
            Settings.ACTION_MANAGE_OVERLAY_PERMISSION,
            Uri.parse("package:$packageName"),
        )
        startActivity(intent)
    }

    private fun requestIgnoreBatteryOptimization() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return
        val pm = getSystemService(Context.POWER_SERVICE) as PowerManager
        if (pm.isIgnoringBatteryOptimizations(packageName)) return
        try {
            val intent = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
                data = Uri.parse("package:$packageName")
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            startActivity(intent)
        } catch (_: Exception) {
            try {
                startActivity(
                    Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS).apply {
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    },
                )
            } catch (_: Exception) {
                openAppDetailsSettings()
            }
        }
    }

    private fun openAppDetailsSettings() {
        try {
            val intent = Intent(
                Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                Uri.parse("package:$packageName"),
            ).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            startActivity(intent)
        } catch (_: Exception) {
            // Ignore when device does not expose app details intent.
        }
    }

    private fun buildLyricsCardBackground(accentColor: Int): GradientDrawable {
        val strokeColor = Color.argb(175, Color.red(accentColor), Color.green(accentColor), Color.blue(accentColor))
        return GradientDrawable(
            GradientDrawable.Orientation.TL_BR,
            intArrayOf(
                Color.argb(238, 9, 11, 16),
                Color.argb(232, 17, 22, 34),
                Color.argb(238, 12, 15, 26),
            ),
        ).apply {
            cornerRadius = dp(24).toFloat()
            setStroke(dp(1), strokeColor)
        }
    }

    private fun showDesktopLyrics(
        lyric: String,
        translation: String,
        isPlaying: Boolean,
        accentColor: Int? = null,
        fontSize: Float? = null,
    ) {
        if (accentColor != null) overlayAccentColor = accentColor
        if (fontSize != null && fontSize in 14f..32f) overlayFontSizeSp = fontSize
        if (overlayView != null) {
            updateDesktopLyrics(lyric, translation, isPlaying, accentColor, fontSize)
            return
        }

        val windowManager = getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            clipChildren = false
            clipToPadding = false
        }

        val controls = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            visibility = View.GONE
            setPadding(dp(7), dp(4), dp(7), dp(4))
            elevation = dp(10).toFloat()
            background = GradientDrawable(
                GradientDrawable.Orientation.LEFT_RIGHT,
                intArrayOf(
                    Color.argb(242, 15, 23, 24),
                    Color.argb(236, 25, 38, 34),
                    Color.argb(242, 13, 20, 22),
                ),
            ).apply {
                cornerRadius = dp(22).toFloat()
                setStroke(dp(1), Color.argb(120, 105, 223, 160))
            }
        }

        val lyricsCard = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(dp(20), dp(13), dp(20), dp(12))
            elevation = dp(14).toFloat()
            background = buildLyricsCardBackground(overlayAccentColor)
        }
        val lyricView = TextView(this).apply {
            textSize = overlayFontSizeSp
            setTextColor(overlayAccentColor)
            gravity = Gravity.CENTER
            maxLines = 1
            ellipsize = TextUtils.TruncateAt.END
            setTypeface(typeface, android.graphics.Typeface.BOLD)
            setShadowLayer(dp(3).toFloat(), 0f, dp(1).toFloat(), Color.argb(230, 0, 0, 0))
        }
        val translationView = TextView(this).apply {
            textSize = 13f
            setTextColor(Color.argb(220, 169, 201, 188))
            gravity = Gravity.CENTER
            maxLines = 1
            ellipsize = TextUtils.TruncateAt.END
            setShadowLayer(dp(1).toFloat(), 0f, dp(1).toFloat(), Color.argb(210, 0, 0, 0))
        }
        lyricsCard.addView(
            lyricView,
            LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ),
        )
        lyricsCard.addView(
            translationView,
            LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { topMargin = dp(4) },
        )

        val playPauseButton = overlayIconButton(
            R.drawable.ic_lyrics_play,
            "播放",
        ) {
            desktopLyricsChannel?.invokeMethod("togglePlayback", null)
        }
        controls.addView(
            overlayIconButton(R.drawable.ic_lyrics_previous, "上一首") {
                desktopLyricsChannel?.invokeMethod("previous", null)
            },
        )
        controls.addView(playPauseButton)
        controls.addView(
            overlayIconButton(R.drawable.ic_lyrics_next, "下一首") {
                desktopLyricsChannel?.invokeMethod("next", null)
            },
        )
        controls.addView(
            overlayIconButton(R.drawable.ic_lyrics_lock, "锁定桌面歌词") {
                if (notificationsEnabled()) {
                    setOverlayLocked(true)
                } else {
                    Toast.makeText(
                        this,
                        "请先开启应用通知，锁定后需要通过通知关闭桌面歌词",
                        Toast.LENGTH_LONG,
                    ).show()
                }
            },
        )
        controls.addView(
            overlayIconButton(R.drawable.ic_lyrics_close, "关闭桌面歌词") {
                hideDesktopLyrics()
                desktopLyricsChannel?.invokeMethod("closed", null)
            },
        )

        root.addView(
            controls,
            LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { bottomMargin = dp(6) },
        )
        root.addView(
            lyricsCard,
            LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ),
        )

        val params = WindowManager.LayoutParams(
            overlayWidth(),
            WindowManager.LayoutParams.WRAP_CONTENT,
            overlayWindowType(),
            overlayWindowFlags(locked = false),
            PixelFormat.TRANSLUCENT,
        ).apply {
            gravity = Gravity.TOP or Gravity.START
            x = ((resources.displayMetrics.widthPixels - width) / 2).coerceAtLeast(0)
            y = dp(150)
        }
        attachDrag(lyricsCard, root, params, windowManager) {
            showOverlayControlsTemporarily()
        }

        windowManager.addView(root, params)
        overlayWindowManager = windowManager
        overlayView = root
        overlayCard = lyricsCard
        overlayLyric = lyricView
        overlayTranslation = translationView
        overlayPlayPause = playPauseButton
        overlayControls = controls
        overlayParams = params
        overlayLocked = false
        updateDesktopLyrics(lyric, translation, isPlaying, overlayAccentColor, overlayFontSizeSp)
        showOverlayControlsTemporarily()
    }

    private fun overlayWidth(): Int {
        val available = (resources.displayMetrics.widthPixels * 0.9f).toInt()
        return minOf(available, dp(560)).coerceAtLeast(dp(280))
    }

    private fun notificationsEnabled(): Boolean {
        val manager = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        return manager.areNotificationsEnabled()
    }

    private fun overlayIconButton(
        iconResource: Int,
        description: String,
        onClick: () -> Unit,
    ): ImageButton {
        return ImageButton(this).apply {
            setImageResource(iconResource)
            contentDescription = description
            setColorFilter(Color.WHITE)
            scaleType = android.widget.ImageView.ScaleType.CENTER_INSIDE
            setPadding(dp(8), dp(8), dp(8), dp(8))
            background = GradientDrawable().apply {
                shape = GradientDrawable.OVAL
                setColor(Color.argb(34, 255, 255, 255))
            }
            isClickable = true
            isFocusable = true
            layoutParams = LinearLayout.LayoutParams(dp(36), dp(36)).apply {
                marginStart = dp(3)
                marginEnd = dp(3)
            }
            setOnClickListener { onClick() }
        }
    }

    private fun overlayWindowType(): Int {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
        } else {
            @Suppress("DEPRECATION")
            WindowManager.LayoutParams.TYPE_PHONE
        }
    }

    private fun overlayWindowFlags(locked: Boolean): Int {
        var flags = WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
            WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN
        if (locked) flags = flags or WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE
        return flags
    }

    private fun attachDrag(
        view: View,
        root: View,
        params: WindowManager.LayoutParams,
        windowManager: WindowManager,
        onTap: (() -> Unit)? = null,
    ) {
        var startX = 0
        var startY = 0
        var touchStartX = 0f
        var touchStartY = 0f
        var dragged = false
        val touchSlop = dp(5)
        view.setOnTouchListener { _, event ->
            when (event.actionMasked) {
                MotionEvent.ACTION_DOWN -> {
                    startX = params.x
                    startY = params.y
                    touchStartX = event.rawX
                    touchStartY = event.rawY
                    dragged = false
                    true
                }
                MotionEvent.ACTION_MOVE -> {
                    val dx = (event.rawX - touchStartX).toInt()
                    val dy = (event.rawY - touchStartY).toInt()
                    if (kotlin.math.abs(dx) > touchSlop || kotlin.math.abs(dy) > touchSlop) {
                        dragged = true
                    }
                    params.x = (startX + dx).coerceIn(
                        0,
                        (resources.displayMetrics.widthPixels - params.width).coerceAtLeast(0),
                    )
                    params.y = (startY + dy).coerceIn(
                        0,
                        (resources.displayMetrics.heightPixels - dp(80)).coerceAtLeast(0),
                    )
                    windowManager.updateViewLayout(root, params)
                    true
                }
                MotionEvent.ACTION_UP -> {
                    if (!dragged) onTap?.invoke()
                    true
                }
                MotionEvent.ACTION_CANCEL -> true
                else -> false
            }
        }
    }

    private fun setOverlayLocked(locked: Boolean) {
        val root = overlayView ?: return
        val params = overlayParams ?: return
        val windowManager = overlayWindowManager ?: return
        overlayLocked = locked
        params.flags = overlayWindowFlags(locked)
        windowManager.updateViewLayout(root, params)
        if (locked) {
            hideOverlayControls()
        } else {
            showOverlayControlsTemporarily()
        }
    }

    private fun showOverlayControlsTemporarily() {
        if (overlayLocked) return
        val controls = overlayControls ?: return
        controls.visibility = View.VISIBLE
        hideOverlayControlsRunnable?.let { mainHandler.removeCallbacks(it) }
        hideOverlayControlsRunnable = Runnable { hideOverlayControls() }.also {
            mainHandler.postDelayed(it, 3_200)
        }
    }

    private fun hideOverlayControls() {
        hideOverlayControlsRunnable?.let { mainHandler.removeCallbacks(it) }
        hideOverlayControlsRunnable = null
        overlayControls?.visibility = View.GONE
    }

    private fun updateDesktopLyrics(
        lyric: String,
        translation: String,
        isPlaying: Boolean,
        accentColor: Int? = null,
        fontSize: Float? = null,
    ) {
        if (accentColor != null && accentColor != overlayAccentColor) {
            overlayAccentColor = accentColor
            overlayLyric?.setTextColor(accentColor)
            overlayCard?.background = buildLyricsCardBackground(accentColor)
        }
        if (fontSize != null && fontSize in 14f..32f && fontSize != overlayFontSizeSp) {
            overlayFontSizeSp = fontSize
            overlayLyric?.textSize = fontSize
        }
        updateOverlayText(overlayLyric, lyric.trim().ifEmpty { "♪" })
        overlayTranslation?.apply {
            val nextTranslation = translation.trim()
            if (text.toString() != nextTranslation) {
                animate().cancel()
                animate().alpha(0f).setDuration(80).withEndAction {
                    text = nextTranslation
                    visibility = if (nextTranslation.isEmpty()) View.GONE else View.VISIBLE
                    animate().alpha(1f).setDuration(160).start()
                }.start()
            }
            if (nextTranslation.isNotEmpty()) visibility = View.VISIBLE
        }
        overlayPlayPause?.apply {
            setImageResource(
                if (isPlaying) R.drawable.ic_lyrics_pause else R.drawable.ic_lyrics_play,
            )
            contentDescription = if (isPlaying) "暂停" else "播放"
        }
    }

    private fun updateOverlayText(view: TextView?, nextText: String) {
        val target = view ?: return
        if (target.text.toString() == nextText) return
        target.animate().cancel()
        target.animate().alpha(0f).setDuration(80).withEndAction {
            target.text = nextText
            target.animate().alpha(1f).setDuration(180).start()
        }.start()
    }

    private fun hideDesktopLyrics() {
        hideOverlayControls()
        val view = overlayView ?: return
        try {
            overlayWindowManager?.removeView(view)
        } catch (_: IllegalArgumentException) {
            // The activity may already have detached the overlay.
        }
        overlayView = null
        overlayCard = null
        overlayWindowManager = null
        overlayLyric = null
        overlayTranslation = null
        overlayPlayPause = null
        overlayControls = null
        overlayParams = null
        overlayLocked = false
    }

    private fun dp(value: Int): Int {
        return TypedValue.applyDimension(
            TypedValue.COMPLEX_UNIT_DIP,
            value.toFloat(),
            resources.displayMetrics,
        ).toInt()
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray,
    ) {
        if (requestCode == NOTIFICATION_PERMISSION_REQUEST) {
            val granted = grantResults.isNotEmpty() &&
                grantResults[0] == PackageManager.PERMISSION_GRANTED
            pendingNotificationPermission?.success(granted)
            pendingNotificationPermission = null
            return
        }
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
    }

    @Deprecated("Activity result bridge for Storage Access Framework")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != EXPORT_REQUEST) return
        val result = pendingExport ?: return
        val file = sourceFile
        val destination = data?.data
        if (resultCode != Activity.RESULT_OK || destination == null || file == null) {
            pendingExport = null
            sourceFile = null
            result.success(false)
            return
        }
        exportExecutor.execute {
            var succeeded = false
            try {
                contentResolver.openOutputStream(destination, "w")?.use { output ->
                    file.inputStream().use { input -> input.copyTo(output) }
                    succeeded = true
                }
            } catch (_: Exception) {
                // No signed URL, provider URI or local path in logs/errors.
            }
            mainHandler.post {
                if (pendingExport !== result) return@post
                pendingExport = null
                sourceFile = null
                if (succeeded) result.success(true)
                else result.error("export_failed", "Cannot write the selected document", null)
            }
        }
    }

    override fun onDestroy() {
        releasePlaybackLocks()
        hideDesktopLyrics()
        desktopLyricsChannel?.setMethodCallHandler(null)
        desktopLyricsChannel = null
        pendingNotificationPermission?.error(
            "cancelled",
            "Activity closed while requesting notification permission",
            null,
        )
        pendingNotificationPermission = null
        pendingExport?.error("cancelled", "Activity closed during export", null)
        pendingExport = null
        sourceFile = null
        exportExecutor.shutdown()
        super.onDestroy()
    }

    companion object {
        private const val EXPORT_REQUEST = 4101
        private const val NOTIFICATION_PERMISSION_REQUEST = 4102
    }
}
