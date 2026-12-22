import 'package:flutter/material.dart';

import '../../theme/app_theme.dart';
import 'neko_theme_preview_card.dart';

/// 打开内置 NekoGravity 猫娘工坊与 24 套全系列主题中心（桌面/平板使用紧凑一屏双栏弹窗，手机端使用自适应底部弹层）。
Future<void> showNekoWorkshopModal(
  BuildContext context, {
  required ValueChanged<SuxinAccentTheme> onThemeSelected,
}) {
  final width = MediaQuery.sizeOf(context).width;
  if (width >= 760) {
    return showDialog<void>(
      context: context,
      builder: (ctx) => Dialog(
        backgroundColor: Colors.transparent,
        insetPadding: const EdgeInsets.symmetric(horizontal: 24, vertical: 20),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 880, maxHeight: 640),
          child: NekoWorkshopPanel(
            onThemeSelected: onThemeSelected,
            onClose: () => Navigator.of(ctx).pop(),
          ),
        ),
      ),
    );
  }
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    backgroundColor: Colors.transparent,
    builder: (ctx) => FractionallySizedBox(
      heightFactor: 0.90,
      child: NekoWorkshopPanel(
        onThemeSelected: onThemeSelected,
        onClose: () => Navigator.of(ctx).pop(),
        compact: true,
      ),
    ),
  );
}

/// 内置 NekoGravity 猫娘工坊 & 24 套全系列主题中心（猫娘 8 · Codex-Manager 8 · 小柒经典 8）。
class NekoWorkshopPanel extends StatefulWidget {
  const NekoWorkshopPanel({
    super.key,
    required this.onThemeSelected,
    this.onClose,
    this.compact = false,
  });

  final ValueChanged<SuxinAccentTheme> onThemeSelected;
  final VoidCallback? onClose;
  final bool compact;

  @override
  State<NekoWorkshopPanel> createState() => _NekoWorkshopPanelState();
}

class _NekoWorkshopPanelState extends State<NekoWorkshopPanel> {
  late SuxinAccentTheme _focusedTheme;
  late ThemeCollection _selectedCollection;

  @override
  void initState() {
    super.initState();
    _focusedTheme = SuxinThemeController.instance.accent;
    _selectedCollection = _focusedTheme.collection;
  }

  void _selectCollection(ThemeCollection collection) {
    if (_selectedCollection == collection) return;
    final items = SuxinAccentTheme.byCollection(collection);
    setState(() {
      _selectedCollection = collection;
      if (_focusedTheme.collection != collection && items.isNotEmpty) {
        _focusedTheme = items.first;
      }
    });
  }

  void _selectTheme(SuxinAccentTheme theme) {
    setState(() {
      _focusedTheme = theme;
      _selectedCollection = theme.collection;
    });
    widget.onThemeSelected(theme);
  }

  @override
  Widget build(BuildContext context) {
    final themeCtrl = SuxinThemeController.instance;
    final workshop = NekoWorkshopController.instance;

    return AnimatedBuilder(
      animation: Listenable.merge(<Listenable>[themeCtrl, workshop]),
      builder: (context, _) {
        final mix = workshop.mixFor(_focusedTheme.id);
        final isLocked = workshop.isThemeLocked(_focusedTheme.id);

        return Container(
          key: const ValueKey<String>('neko-workshop-panel'),
          decoration: appDialogDecoration(elevated: true),
          clipBehavior: Clip.antiAlias,
          child: Column(
            children: <Widget>[
              _buildHeader(),
              Divider(height: 1, color: AppColors.border),
              Expanded(
                child: widget.compact
                    ? _buildCompactBody(themeCtrl, workshop, mix, isLocked)
                    : _buildDesktopBody(themeCtrl, workshop, mix, isLocked),
              ),
              Divider(height: 1, color: AppColors.border),
              _buildFooterControls(workshop),
            ],
          ),
        );
      },
    );
  }

  Widget _buildHeader() {
    return Container(
      padding: const EdgeInsets.fromLTRB(18, 12, 12, 12),
      color: AppColors.sidebar,
      child: Row(
        children: <Widget>[
          Container(
            width: 32,
            height: 32,
            decoration: BoxDecoration(
              gradient: AppColors.brandGradient,
              borderRadius: BorderRadius.circular(10),
            ),
            child: Icon(
              Icons.auto_awesome_outlined,
              size: 18,
              color: AppColors.accentOn,
            ),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(
                  'NekoGravity 猫娘工坊',
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 15,
                    fontWeight: FontWeight.w800,
                  ),
                ),
                Text(
                  '24 套深浅主题（猫娘 8 · Codex 8 · 经典 8）· 4×2 盲盒混搭 · 零外链纯离线',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: AppColors.textMuted,
                    fontSize: 11,
                  ),
                ),
              ],
            ),
          ),
          if (widget.onClose != null)
            IconButton(
              tooltip: '关闭工坊',
              onPressed: widget.onClose,
              icon: Icon(
                Icons.close_rounded,
                size: 19,
                color: AppColors.textSecondary,
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildCollectionSwitcher() {
    return Container(
      padding: const EdgeInsets.all(3),
      decoration: BoxDecoration(
        color: AppColors.surfaceRaised,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: AppColors.border),
      ),
      child: Row(
        children: <Widget>[
          for (final col in ThemeCollection.values)
            Expanded(
              child: GestureDetector(
                key: ValueKey<String>('workshop-collection-${col.id}'),
                onTap: () => _selectCollection(col),
                child: AnimatedContainer(
                  duration: AppDurations.fast,
                  padding: const EdgeInsets.symmetric(vertical: 6),
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    color: _selectedCollection == col
                        ? AppColors.accentSoft
                        : Colors.transparent,
                    borderRadius: BorderRadius.circular(7),
                    border: Border.all(
                      color: _selectedCollection == col
                          ? AppColors.accentBorder
                          : Colors.transparent,
                    ),
                  ),
                  child: Text(
                    col.label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: _selectedCollection == col
                          ? AppColors.accentStrong
                          : AppColors.textSecondary,
                      fontSize: 11,
                      fontWeight: _selectedCollection == col
                          ? FontWeight.w800
                          : FontWeight.w600,
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildDesktopBody(
    SuxinThemeController themeCtrl,
    NekoWorkshopController workshop,
    NekoThemeMixConfig mix,
    bool isLocked,
  ) {
    final collectionThemes = SuxinAccentTheme.byCollection(_selectedCollection);
    return Row(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        // Left: 3-collection tabs + 8-theme list
        SizedBox(
          width: 322,
          child: Container(
            color: AppColors.sidebar.withValues(alpha: 0.65),
            child: Column(
              children: <Widget>[
                Padding(
                  padding: const EdgeInsets.fromLTRB(10, 10, 10, 6),
                  child: _buildCollectionSwitcher(),
                ),
                Expanded(
                  child: ListView(
                    padding: const EdgeInsets.fromLTRB(10, 2, 10, 10),
                    children: <Widget>[
                      for (final t in collectionThemes)
                        _buildThemeRow(t, themeCtrl, workshop),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
        VerticalDivider(width: 1, color: AppColors.border),
        // Right: Neko 4x2 mixer OR Codex/Classic live detail panel
        Expanded(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(14),
            child: _focusedTheme.isNekoTheme
                ? _buildMixerPane(workshop, mix, isLocked)
                : _buildStandardThemePane(themeCtrl, workshop),
          ),
        ),
      ],
    );
  }

  Widget _buildCompactBody(
    SuxinThemeController themeCtrl,
    NekoWorkshopController workshop,
    NekoThemeMixConfig mix,
    bool isLocked,
  ) {
    final collectionThemes = SuxinAccentTheme.byCollection(_selectedCollection);
    return ListView(
      padding: const EdgeInsets.all(12),
      children: <Widget>[
        _buildCollectionSwitcher(),
        const SizedBox(height: 8),
        for (final t in collectionThemes)
          _buildThemeRow(t, themeCtrl, workshop),
        const SizedBox(height: 10),
        Divider(height: 1, color: AppColors.border),
        const SizedBox(height: 12),
        if (_focusedTheme.isNekoTheme)
          _buildMixerPane(workshop, mix, isLocked)
        else
          _buildStandardThemePane(themeCtrl, workshop),
      ],
    );
  }

  Widget _buildThemeRow(
    SuxinAccentTheme theme,
    SuxinThemeController themeCtrl,
    NekoWorkshopController workshop,
  ) {
    final selected = _focusedTheme == theme;
    final active = themeCtrl.accent == theme;

    late final String badgeText;
    late final IconData badgeIcon;
    bool highlightAccent = false;
    bool highlightWarn = false;

    if (theme.isNekoTheme) {
      final mix = workshop.mixFor(theme.id);
      final locked = workshop.isThemeLocked(theme.id);
      badgeText = mix.statusBadgeText(theme.id, isLocked: locked);
      badgeIcon = locked
          ? Icons.lock_outline_rounded
          : (mix.isAllBlindBox
                ? Icons.auto_awesome_outlined
                : (mix.isBlindBox
                      ? Icons.shuffle_rounded
                      : Icons.person_outline_rounded));
      highlightWarn = locked;
      highlightAccent = !locked && mix.isBlindBox;
    } else if (theme.isCodexTheme) {
      badgeText = theme.isMonochrome
          ? '控制台 · 纯色'
          : (theme.isLightNative ? '控制台 · 浅' : '控制台 · 深');
      badgeIcon = Icons.terminal_rounded;
      highlightAccent = active;
    } else {
      badgeText = theme.isMonochrome ? '经典 · 纯色' : '双轴 · 极光';
      badgeIcon = Icons.palette_outlined;
      highlightAccent = active;
    }

    final modeTag = theme.preferredAppearance == null
        ? '双轴'
        : (theme.isLightNative ? '浅' : '深');

    return Padding(
      padding: const EdgeInsets.only(bottom: 5),
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          key: ValueKey<String>('workshop-theme-${theme.id}'),
          onTap: () => _selectTheme(theme),
          borderRadius: BorderRadius.circular(11),
          child: AnimatedContainer(
            duration: AppDurations.fast,
            padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 7),
            decoration: BoxDecoration(
              color: selected ? AppColors.accentSoft : Colors.transparent,
              borderRadius: BorderRadius.circular(11),
              border: Border.all(
                color: selected ? AppColors.accentBorder : Colors.transparent,
              ),
            ),
            child: Row(
              children: <Widget>[
                NekoThemePreviewSwatch(theme: theme, width: 46, height: 28),
                const SizedBox(width: 9),
                Expanded(
                  child: Row(
                    children: <Widget>[
                      Flexible(
                        child: Text(
                          theme.label,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: AppColors.textPrimary,
                            fontSize: 12.5,
                            fontWeight: active
                                ? FontWeight.w800
                                : FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 5),
                      Text(
                        modeTag,
                        style: TextStyle(
                          color: AppColors.textMuted,
                          fontSize: 10,
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: 6),
                Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 7,
                    vertical: 3,
                  ),
                  decoration: BoxDecoration(
                    color: highlightWarn
                        ? AppColors.warningSurface
                        : (highlightAccent
                              ? AppColors.accentSoft
                              : AppColors.surfaceRaised),
                    borderRadius: BorderRadius.circular(999),
                    border: Border.all(
                      color: highlightWarn
                          ? AppColors.warningBorder
                          : (highlightAccent
                                ? AppColors.accentBorder
                                : AppColors.border),
                    ),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(
                        badgeIcon,
                        size: 11,
                        color: highlightWarn
                            ? AppColors.warning
                            : (highlightAccent
                                  ? AppColors.accentStrong
                                  : AppColors.textSecondary),
                      ),
                      const SizedBox(width: 4),
                      Text(
                        badgeText,
                        style: TextStyle(
                          color: highlightWarn
                              ? AppColors.warning
                              : (highlightAccent
                                    ? AppColors.accentStrong
                                    : AppColors.textSecondary),
                          fontSize: 10,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  /// Codex-Manager 控制台主题 & 小柒原有经典主题右侧详情面板。
  Widget _buildStandardThemePane(
    SuxinThemeController themeCtrl,
    NekoWorkshopController workshop,
  ) {
    final theme = _focusedTheme;
    final bool previewDark = theme.preferredAppearance != null
        ? theme.preferredAppearance == SuxinAppearance.dark
        : themeCtrl.isDark;
    final pal = theme.paletteFor(isDark: previewDark);
    final isActive = themeCtrl.accent == theme;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Row(
          children: <Widget>[
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    '${theme.label} · ${theme.collection.label}',
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 15,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                  const SizedBox(height: 3),
                  Text(
                    theme.tagline,
                    style: TextStyle(color: AppColors.textMuted, fontSize: 11.5),
                  ),
                ],
              ),
            ),
            if (!isActive)
              FilledButton.icon(
                key: const ValueKey<String>('workshop-apply-standard-theme'),
                onPressed: () => _selectTheme(theme),
                style: FilledButton.styleFrom(
                  minimumSize: const Size(0, 34),
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                ),
                icon: const Icon(Icons.check_rounded, size: 15),
                label: const Text('应用主题'),
              )
            else
              Container(
                padding: const EdgeInsets.symmetric(
                  horizontal: 10,
                  vertical: 5,
                ),
                decoration: BoxDecoration(
                  color: AppColors.accentSoft,
                  borderRadius: BorderRadius.circular(999),
                  border: Border.all(color: AppColors.accentBorder),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    Icon(
                      Icons.check_circle_outline_rounded,
                      size: 14,
                      color: AppColors.accentStrong,
                    ),
                    const SizedBox(width: 4),
                    Text(
                      '当前使用中',
                      style: TextStyle(
                        color: AppColors.accentStrong,
                        fontSize: 11,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ],
                ),
              ),
          ],
        ),
        const SizedBox(height: 14),
        Container(
          width: double.infinity,
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: AppColors.surfaceRaised,
            borderRadius: BorderRadius.circular(14),
            border: Border.all(color: AppColors.border),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Center(
                child: NekoThemePreviewSwatch(
                  theme: theme,
                  width: widget.compact ? 220 : 280,
                  height: widget.compact ? 110 : 136,
                  forceDark: previewDark,
                ),
              ),
              const SizedBox(height: 14),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: <Widget>[
                  _paletteDotChip('背景', pal.background),
                  _paletteDotChip('侧栏', pal.sidebar),
                  _paletteDotChip('面板', pal.surface),
                  _paletteDotChip('主色', pal.accent),
                  _paletteDotChip('点缀', pal.accentSecondary),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 14),
        Text(
          '明暗外观模式',
          style: TextStyle(
            color: AppColors.textSecondary,
            fontSize: 11.5,
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 8),
        SegmentedButton<SuxinAppearance>(
          segments: <ButtonSegment<SuxinAppearance>>[
            for (final m in SuxinAppearance.values)
              ButtonSegment<SuxinAppearance>(
                value: m,
                label: Text(m.label),
              ),
          ],
          selected: <SuxinAppearance>{themeCtrl.appearance},
          onSelectionChanged: (set) {
            themeCtrl.setAppearance(set.first);
          },
        ),
        const SizedBox(height: 14),
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          decoration: BoxDecoration(
            color: AppColors.surfaceRaised,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: AppColors.border),
          ),
          child: Row(
            children: <Widget>[
              Icon(
                Icons.pets_outlined,
                size: 16,
                color: AppColors.textSecondary,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      '在 Codex / 经典主题中也显示右侧猫娘陪伴',
                      style: TextStyle(
                        color: AppColors.textPrimary,
                        fontSize: 12,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                    Text(
                      '默认关闭以保持纯正控制台 / 极光风格，开启后复用星光猫陪伴池',
                      style: TextStyle(
                        color: AppColors.textMuted,
                        fontSize: 10.5,
                      ),
                    ),
                  ],
                ),
              ),
              Switch(
                key: const ValueKey<String>('workshop-peeker-all-themes'),
                value: workshop.peekerOnAllThemes,
                onChanged: workshop.setPeekerOnAllThemes,
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _paletteDotChip(String label, Color color) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
      decoration: BoxDecoration(
        color: AppColors.surface,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: AppColors.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Container(
            width: 11,
            height: 11,
            decoration: BoxDecoration(
              color: color,
              shape: BoxShape.circle,
              border: Border.all(color: AppColors.borderStrong, width: 0.8),
            ),
          ),
          const SizedBox(width: 6),
          Text(
            label,
            style: TextStyle(
              color: AppColors.textSecondary,
              fontSize: 11,
              fontWeight: FontWeight.w600,
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildMixerPane(
    NekoWorkshopController workshop,
    NekoThemeMixConfig mix,
    bool isLocked,
  ) {
    final spec = _focusedTheme.spec;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        // Theme summary + quick actions
        Row(
          children: <Widget>[
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    '${_focusedTheme.label} · 陪伴与壁纸混搭',
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 14,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    spec.tagline,
                    style: TextStyle(color: AppColors.textMuted, fontSize: 11),
                  ),
                ],
              ),
            ),
            if (!isLocked) ...<Widget>[
              _miniActionBtn(
                key: const ValueKey<String>('workshop-all-blindbox'),
                icon: Icons.shuffle_rounded,
                label: '全员盲盒',
                onTap: () => workshop.setAllCatsBlindBox(_focusedTheme.id),
              ),
              const SizedBox(width: 6),
              _miniActionBtn(
                key: const ValueKey<String>('workshop-reset-theme'),
                icon: Icons.restart_alt_rounded,
                label: '恢复默认',
                onTap: () => workshop.resetThemeMix(_focusedTheme.id),
              ),
            ],
          ],
        ),

        // Pure-white default protection lock banner
        if (_focusedTheme.lockedByDefault) ...<Widget>[
          const SizedBox(height: 10),
          Container(
            key: const ValueKey<String>('workshop-white-lock-banner'),
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
            decoration: BoxDecoration(
              color: isLocked
                  ? AppColors.warningSurface
                  : AppColors.accentSoft,
              borderRadius: BorderRadius.circular(11),
              border: Border.all(
                color: isLocked
                    ? AppColors.warningBorder
                    : AppColors.accentBorder,
              ),
            ),
            child: Row(
              children: <Widget>[
                Icon(
                  isLocked
                      ? Icons.lock_outline_rounded
                      : Icons.lock_open_rounded,
                  size: 16,
                  color: isLocked ? AppColors.warning : AppColors.accentStrong,
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    isLocked
                        ? '纯白主题默认锁定，防止误操作覆盖。点击右侧「临时解锁」仅允许当前会话修改。'
                        : '纯白主题已临时解锁（仅本次会话生效，重启后自动恢复锁定）。',
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 11.5,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                TextButton.icon(
                  key: const ValueKey<String>('workshop-white-unlock-btn'),
                  onPressed: isLocked
                      ? workshop.unlockWhiteForSession
                      : workshop.lockWhiteAgain,
                  style: TextButton.styleFrom(
                    minimumSize: const Size(0, 32),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 10,
                      vertical: 4,
                    ),
                  ),
                  icon: Icon(
                    isLocked
                        ? Icons.lock_open_rounded
                        : Icons.lock_outline_rounded,
                    size: 14,
                  ),
                  label: Text(
                    isLocked ? '临时解锁' : '重新锁定',
                    style: const TextStyle(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],

        const SizedBox(height: 12),
        Row(
          children: <Widget>[
            Icon(
              Icons.grid_view_outlined,
              size: 14,
              color: AppColors.accentStrong,
            ),
            const SizedBox(width: 6),
            Text(
              '4×2 猫娘陪伴池（已选 ${mix.cats.length}/8 只 · ${mix.isBlindBox ? '盲盒随机轮换' : '单只 191s 四幕剧本'}）',
              style: TextStyle(
                color: AppColors.textSecondary,
                fontSize: 11.5,
                fontWeight: FontWeight.w700,
              ),
            ),
          ],
        ),
        const SizedBox(height: 8),

        // 4x2 Avatar Grid
        IgnorePointer(
          ignoring: isLocked,
          child: Opacity(
            opacity: isLocked ? 0.52 : 1.0,
            child: GridView.builder(
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              itemCount: kNekoCatSpecs.length,
              gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                crossAxisCount: widget.compact ? 2 : 4,
                mainAxisSpacing: 8,
                crossAxisSpacing: 8,
                childAspectRatio: widget.compact ? 2.4 : 1.25,
              ),
              itemBuilder: (context, index) {
                final cat = kNekoCatSpecs[index];
                final picked = mix.cats.contains(cat.id);
                return Material(
                  color: Colors.transparent,
                  child: InkWell(
                    key: ValueKey<String>('workshop-cat-${cat.id}'),
                    onTap: () =>
                        workshop.toggleCatInPool(_focusedTheme.id, cat.id),
                    borderRadius: BorderRadius.circular(12),
                    child: AnimatedContainer(
                      duration: AppDurations.fast,
                      padding: const EdgeInsets.symmetric(
                        horizontal: 8,
                        vertical: 7,
                      ),
                      decoration: BoxDecoration(
                        color: picked
                            ? AppColors.accentSoft
                            : AppColors.surfaceRaised,
                        borderRadius: BorderRadius.circular(12),
                        border: Border.all(
                          color: picked
                              ? AppColors.accent
                              : AppColors.border,
                          width: picked ? 1.4 : 1.0,
                        ),
                      ),
                      child: widget.compact
                          ? Row(
                              children: <Widget>[
                                _avatarThumb(cat, picked),
                                const SizedBox(width: 8),
                                Expanded(
                                  child: Text(
                                    cat.catName,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: TextStyle(
                                      color: AppColors.textPrimary,
                                      fontSize: 11.5,
                                      fontWeight: picked
                                          ? FontWeight.w800
                                          : FontWeight.w600,
                                    ),
                                  ),
                                ),
                              ],
                            )
                          : Column(
                              mainAxisAlignment: MainAxisAlignment.center,
                              children: <Widget>[
                                _avatarThumb(cat, picked),
                                const SizedBox(height: 6),
                                Text(
                                  cat.catName,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(
                                    color: AppColors.textPrimary,
                                    fontSize: 11,
                                    fontWeight: picked
                                        ? FontWeight.w800
                                        : FontWeight.w600,
                                  ),
                                ),
                              ],
                            ),
                    ),
                  ),
                );
              },
            ),
          ),
        ),

        const SizedBox(height: 12),

        // Stay duration + Home wallpaper character picker
        IgnorePointer(
          ignoring: isLocked,
          child: Opacity(
            opacity: isLocked ? 0.52 : 1.0,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Icon(
                      Icons.timer_outlined,
                      size: 14,
                      color: AppColors.textSecondary,
                    ),
                    const SizedBox(width: 6),
                    Text(
                      '盲盒轮换停留时长：${mix.staySeconds}s',
                      style: TextStyle(
                        color: AppColors.textSecondary,
                        fontSize: 11.5,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                    const Spacer(),
                    Text(
                      mix.isBlindBox
                          ? '每 ${mix.staySeconds}s 随机切下一只'
                          : '单只模式运行 191s 四幕剧本',
                      style: TextStyle(
                        color: AppColors.textMuted,
                        fontSize: 10.5,
                      ),
                    ),
                  ],
                ),
                SliderTheme(
                  data: SliderTheme.of(context).copyWith(
                    trackHeight: 3,
                    thumbShape: const RoundSliderThumbShape(
                      enabledThumbRadius: 6,
                    ),
                  ),
                  child: Slider(
                    min: 12,
                    max: 45,
                    divisions: 33,
                    value: mix.staySeconds.toDouble(),
                    activeColor: AppColors.accent,
                    onChanged: (v) =>
                        workshop.setStaySeconds(_focusedTheme.id, v.round()),
                  ),
                ),
                Row(
                  children: <Widget>[
                    Icon(
                      Icons.wallpaper_outlined,
                      size: 14,
                      color: AppColors.textSecondary,
                    ),
                    const SizedBox(width: 6),
                    Text(
                      '首页动态壁纸角色',
                      style: TextStyle(
                        color: AppColors.textSecondary,
                        fontSize: 11.5,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 7),
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: <Widget>[
                    for (final cat in kNekoCatSpecs)
                      ChoiceChip(
                        visualDensity: VisualDensity.compact,
                        label: Text(
                          cat.catName,
                          style: const TextStyle(fontSize: 11),
                        ),
                        selected: mix.homeCat == cat.id,
                        selectedColor: AppColors.accentSoft,
                        onSelected: (_) =>
                            workshop.setHomeCat(_focusedTheme.id, cat.id),
                      ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _avatarThumb(NekoCatSpec cat, bool picked) {
    return Stack(
      clipBehavior: Clip.none,
      children: <Widget>[
        Container(
          width: 42,
          height: 42,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            border: Border.all(
              color: picked ? AppColors.accent : AppColors.borderStrong,
              width: picked ? 2 : 1,
            ),
          ),
          clipBehavior: Clip.antiAlias,
          child: Image.asset(
            cat.avatarAsset,
            fit: BoxFit.cover,
            filterQuality: FilterQuality.medium,
          ),
        ),
        if (picked)
          Positioned(
            right: -2,
            bottom: -2,
            child: Container(
              width: 15,
              height: 15,
              decoration: BoxDecoration(
                color: AppColors.accent,
                shape: BoxShape.circle,
                border: Border.all(color: AppColors.surface, width: 1.5),
              ),
              child: Icon(
                Icons.check_rounded,
                size: 10,
                color: AppColors.accentOn,
              ),
            ),
          ),
      ],
    );
  }

  Widget _miniActionBtn({
    Key? key,
    required IconData icon,
    required String label,
    required VoidCallback onTap,
  }) {
    return OutlinedButton.icon(
      key: key,
      onPressed: onTap,
      style: OutlinedButton.styleFrom(
        minimumSize: const Size(0, 30),
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
        side: BorderSide(color: AppColors.borderStrong),
        textStyle: const TextStyle(fontSize: 11, fontWeight: FontWeight.w700),
      ),
      icon: Icon(icon, size: 13),
      label: Text(label),
    );
  }

  Widget _buildFooterControls(NekoWorkshopController workshop) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
      color: AppColors.sidebar,
      child: Wrap(
        spacing: 8,
        runSpacing: 6,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: <Widget>[
          _toggleChip(
            key: const ValueKey<String>('workshop-toggle-wallpaper'),
            icon: Icons.wallpaper_outlined,
            label: '动态壁纸',
            active: workshop.wallpaperEnabled,
            onTap: () => workshop.setWallpaperEnabled(!workshop.wallpaperEnabled),
          ),
          _toggleChip(
            key: const ValueKey<String>('workshop-toggle-particles'),
            icon: Icons.grain_rounded,
            label: '60fps 粒子',
            active: workshop.particlesEnabled,
            onTap: () => workshop.setParticlesEnabled(!workshop.particlesEnabled),
          ),
          _toggleChip(
            key: const ValueKey<String>('workshop-toggle-peeker'),
            icon: Icons.pets_outlined,
            label: '右侧陪伴',
            active: workshop.peekerEnabled,
            onTap: () => workshop.setPeekerEnabled(!workshop.peekerEnabled),
          ),
          _toggleChip(
            key: const ValueKey<String>('workshop-toggle-panel-preset'),
            icon: Icons.layers_outlined,
            label: workshop.panelPreset == CodexPanelPreset.modern
                ? '面板：渐变质感'
                : '面板：默认轻玻璃',
            active: workshop.panelPreset == CodexPanelPreset.modern,
            onTap: () => workshop.setPanelPreset(
              workshop.panelPreset == CodexPanelPreset.modern
                  ? CodexPanelPreset.classic
                  : CodexPanelPreset.modern,
            ),
          ),
        ],
      ),
    );
  }

  Widget _toggleChip({
    Key? key,
    required IconData icon,
    required String label,
    required bool active,
    required VoidCallback onTap,
  }) {
    return InkWell(
      key: key,
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: active ? AppColors.accentSoft : AppColors.surfaceRaised,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: active ? AppColors.accentBorder : AppColors.border,
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Icon(
              icon,
              size: 13,
              color: active ? AppColors.accentStrong : AppColors.textMuted,
            ),
            const SizedBox(width: 5),
            Text(
              label,
              style: TextStyle(
                color: active ? AppColors.textPrimary : AppColors.textSecondary,
                fontSize: 11,
                fontWeight: active ? FontWeight.w700 : FontWeight.w500,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
