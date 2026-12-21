import 'package:flutter/material.dart';

import '../api/music_api.dart';
import '../theme/app_theme.dart';
import 'app_dialog.dart';

/// 个人账号登录 / 注册弹窗（对接后端 gf_member 会员体系）。
Future<MemberAuthResult?> showMemberAuthDialog(
  BuildContext context, {
  required MusicApi api,
  bool initialRegister = false,
}) {
  final userCtrl = TextEditingController();
  final passCtrl = TextEditingController();
  final nickCtrl = TextEditingController();
  final emailCtrl = TextEditingController();
  var registerMode = initialRegister;
  var submitting = false;
  String? errorText;

  return showDialog<MemberAuthResult>(
    context: context,
    builder: (dialogCtx) => StatefulBuilder(
      builder: (context, setDialogState) {
        Future<void> submit() async {
          final username = userCtrl.text.trim();
          final password = passCtrl.text;
          if (username.length < 3) {
            setDialogState(() => errorText = '用户名至少需要 3 个字符');
            return;
          }
          if (password.length < 6) {
            setDialogState(() => errorText = '密码至少需要 6 位');
            return;
          }
          setDialogState(() {
            submitting = true;
            errorText = null;
          });
          try {
            final res = registerMode
                ? await api.memberRegister(
                    username: username,
                    password: password,
                    nickname: nickCtrl.text.trim(),
                    email: emailCtrl.text.trim(),
                  )
                : await api.memberLogin(
                    username: username,
                    password: password,
                  );
            if (dialogCtx.mounted) {
              Navigator.of(dialogCtx).pop(res);
            }
          } on Object catch (err) {
            setDialogState(() {
              submitting = false;
              errorText = err.toString();
            });
          }
        }

        return AppDialog(
          title: registerMode ? '注册个人账号' : '登录个人账号',
          description: registerMode
              ? '创建小柒音乐个人账号，支持个人中心与云端同步。'
              : '登录您的个人账号以同步资料与收藏状态。',
          icon: Icons.person_rounded,
          width: 420,
          actions: <Widget>[
            TextButton(
              onPressed: submitting
                  ? null
                  : () => Navigator.of(dialogCtx).pop(),
              child: const Text('取消'),
            ),
            FilledButton(
              key: const ValueKey<String>('member-auth-submit'),
              onPressed: submitting ? null : submit,
              child: Text(
                submitting
                    ? '提交中…'
                    : (registerMode ? '立即注册' : '立即登录'),
              ),
            ),
          ],
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Expanded(
                      child: ChoiceChip(
                        label: const Center(child: Text('登录')),
                        selected: !registerMode,
                        selectedColor: AppColors.accentSoft,
                        onSelected: submitting
                            ? null
                            : (_) => setDialogState(() {
                                  registerMode = false;
                                  errorText = null;
                                }),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: ChoiceChip(
                        label: const Center(child: Text('注册')),
                        selected: registerMode,
                        selectedColor: AppColors.accentSoft,
                        onSelected: submitting
                            ? null
                            : (_) => setDialogState(() {
                                  registerMode = true;
                                  errorText = null;
                                }),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 12),
                TextField(
                  key: const ValueKey<String>('member-auth-username'),
                  controller: userCtrl,
                  enabled: !submitting,
                  textInputAction: TextInputAction.next,
                  decoration: const InputDecoration(
                    labelText: '用户名',
                    hintText: '3-32 位字母或数字',
                    prefixIcon: Icon(Icons.account_circle_outlined, size: 18),
                  ),
                ),
                const SizedBox(height: 10),
                TextField(
                  key: const ValueKey<String>('member-auth-password'),
                  controller: passCtrl,
                  enabled: !submitting,
                  obscureText: true,
                  textInputAction: registerMode
                      ? TextInputAction.next
                      : TextInputAction.done,
                  onSubmitted: (_) {
                    if (!registerMode && !submitting) submit();
                  },
                  decoration: const InputDecoration(
                    labelText: '密码',
                    hintText: '至少 6 位',
                    prefixIcon: Icon(Icons.lock_outline_rounded, size: 18),
                  ),
                ),
                if (registerMode) ...<Widget>[
                  const SizedBox(height: 10),
                  TextField(
                    key: const ValueKey<String>('member-auth-nickname'),
                    controller: nickCtrl,
                    enabled: !submitting,
                    textInputAction: TextInputAction.next,
                    decoration: const InputDecoration(
                      labelText: '昵称（可选）',
                      hintText: '展示在个人中心的昵称',
                      prefixIcon: Icon(Icons.badge_outlined, size: 18),
                    ),
                  ),
                  const SizedBox(height: 10),
                  TextField(
                    key: const ValueKey<String>('member-auth-email'),
                    controller: emailCtrl,
                    enabled: !submitting,
                    keyboardType: TextInputType.emailAddress,
                    textInputAction: TextInputAction.done,
                    onSubmitted: (_) {
                      if (!submitting) submit();
                    },
                    decoration: const InputDecoration(
                      labelText: '邮箱（可选）',
                      hintText: 'name@example.com',
                      prefixIcon: Icon(Icons.email_outlined, size: 18),
                    ),
                  ),
                ],
                if (errorText != null) ...<Widget>[
                  const SizedBox(height: 10),
                  Text(
                    errorText!,
                    style: TextStyle(color: AppColors.warning, fontSize: 12),
                  ),
                ],
              ],
            ),
          ),
        );
      },
    ),
  );
}

/// 修改个人资料弹窗（昵称、绑定邮箱）。
Future<MemberProfile?> showMemberProfileDialog(
  BuildContext context, {
  required MusicApi api,
  required MemberProfile current,
}) {
  final nickCtrl = TextEditingController(text: current.nickname);
  final emailCtrl = TextEditingController(text: current.email);
  var submitting = false;
  String? errorText;

  return showDialog<MemberProfile>(
    context: context,
    builder: (dialogCtx) => StatefulBuilder(
      builder: (context, setDialogState) {
        Future<void> submit() async {
          final nickname = nickCtrl.text.trim();
          if (nickname.isEmpty) {
            setDialogState(() => errorText = '昵称不能为空');
            return;
          }
          setDialogState(() {
            submitting = true;
            errorText = null;
          });
          try {
            final updated = await api.memberUpdateProfile(
              nickname: nickname,
              email: emailCtrl.text.trim(),
            );
            if (dialogCtx.mounted) {
              Navigator.of(dialogCtx).pop(updated);
            }
          } on Object catch (err) {
            setDialogState(() {
              submitting = false;
              errorText = err.toString();
            });
          }
        }

        return AppDialog(
          title: '修改个人资料',
          description: '更新展示昵称与绑定邮箱（用户名：@${current.username}）。',
          icon: Icons.edit_rounded,
          width: 420,
          actions: <Widget>[
            TextButton(
              onPressed: submitting
                  ? null
                  : () => Navigator.of(dialogCtx).pop(),
              child: const Text('取消'),
            ),
            FilledButton(
              key: const ValueKey<String>('member-profile-submit'),
              onPressed: submitting ? null : submit,
              child: Text(submitting ? '保存中…' : '保存资料'),
            ),
          ],
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              TextField(
                controller: nickCtrl,
                enabled: !submitting,
                decoration: const InputDecoration(
                  labelText: '展示昵称',
                  prefixIcon: Icon(Icons.badge_outlined, size: 18),
                ),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: emailCtrl,
                enabled: !submitting,
                keyboardType: TextInputType.emailAddress,
                decoration: const InputDecoration(
                  labelText: '绑定邮箱（可选）',
                  prefixIcon: Icon(Icons.email_outlined, size: 18),
                ),
              ),
              if (errorText != null) ...<Widget>[
                const SizedBox(height: 10),
                Text(
                  errorText!,
                  style: TextStyle(color: AppColors.warning, fontSize: 12),
                ),
              ],
            ],
          ),
        );
      },
    ),
  );
}

/// 修改个人密码弹窗（校验原密码并更新登录密码）。
Future<bool?> showMemberPasswordDialog(
  BuildContext context, {
  required MusicApi api,
}) {
  final oldCtrl = TextEditingController();
  final newCtrl = TextEditingController();
  final confirmCtrl = TextEditingController();
  var submitting = false;
  String? errorText;

  return showDialog<bool>(
    context: context,
    builder: (dialogCtx) => StatefulBuilder(
      builder: (context, setDialogState) {
        Future<void> submit() async {
          final oldPwd = oldCtrl.text;
          final newPwd = newCtrl.text;
          final confirmPwd = confirmCtrl.text;
          if (oldPwd.isEmpty) {
            setDialogState(() => errorText = '请输入当前密码');
            return;
          }
          if (newPwd.length < 6) {
            setDialogState(() => errorText = '新密码至少需要 6 位');
            return;
          }
          if (newPwd != confirmPwd) {
            setDialogState(() => errorText = '两次输入的新密码不一致');
            return;
          }
          setDialogState(() {
            submitting = true;
            errorText = null;
          });
          try {
            await api.memberChangePassword(
              oldPassword: oldPwd,
              newPassword: newPwd,
            );
            if (dialogCtx.mounted) {
              Navigator.of(dialogCtx).pop(true);
            }
          } on Object catch (err) {
            setDialogState(() {
              submitting = false;
              errorText = err.toString();
            });
          }
        }

        return AppDialog(
          title: '修改登录密码',
          description: '验证原密码后设置新的个人账号密码（至少 6 位）。',
          icon: Icons.vpn_key_rounded,
          width: 420,
          actions: <Widget>[
            TextButton(
              onPressed: submitting
                  ? null
                  : () => Navigator.of(dialogCtx).pop(false),
              child: const Text('取消'),
            ),
            FilledButton(
              key: const ValueKey<String>('member-password-submit'),
              onPressed: submitting ? null : submit,
              child: Text(submitting ? '修改中…' : '确认修改'),
            ),
          ],
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                TextField(
                  controller: oldCtrl,
                  enabled: !submitting,
                  obscureText: true,
                  textInputAction: TextInputAction.next,
                  decoration: const InputDecoration(
                    labelText: '当前密码',
                    prefixIcon: Icon(Icons.lock_outline_rounded, size: 18),
                  ),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: newCtrl,
                  enabled: !submitting,
                  obscureText: true,
                  textInputAction: TextInputAction.next,
                  decoration: const InputDecoration(
                    labelText: '新密码（至少 6 位）',
                    prefixIcon: Icon(Icons.lock_reset_rounded, size: 18),
                  ),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: confirmCtrl,
                  enabled: !submitting,
                  obscureText: true,
                  textInputAction: TextInputAction.done,
                  onSubmitted: (_) {
                    if (!submitting) submit();
                  },
                  decoration: const InputDecoration(
                    labelText: '确认新密码',
                    prefixIcon: Icon(Icons.verified_user_outlined, size: 18),
                  ),
                ),
                if (errorText != null) ...<Widget>[
                  const SizedBox(height: 10),
                  Text(
                    errorText!,
                    style: TextStyle(color: AppColors.warning, fontSize: 12),
                  ),
                ],
              ],
            ),
          ),
        );
      },
    ),
  );
}
