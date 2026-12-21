import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:xiaoqi_music/api/music_api.dart';
import 'package:xiaoqi_music/models/music_source.dart';

void main() {
  test('MusicSource.migu disables deprecated QR login just like kuwo', () {
    expect(MusicSource.migu.supportsQrLogin, isFalse);
    expect(MusicSource.kuwo.supportsQrLogin, isFalse);
    expect(MusicSource.qq.supportsQrLogin, isTrue);
    expect(MusicSource.netease.supportsQrLogin, isTrue);
    expect(MusicSource.kugou.supportsQrLogin, isTrue);
  });

  test('sendMiguSms surfaces needCaptcha details and loginMigu parses v5 session', () async {
    final requests = <http.Request>[];
    final client = MockClient((request) async {
      requests.add(request);
      if (request.url.path.endsWith('/api/client/login/migu/sms')) {
        final body = jsonDecode(request.body) as Map<String, dynamic>;
        if ((body['captcha']?.toString() ?? '').isEmpty) {
          return http.Response(
            jsonEncode(<String, dynamic>{
              'error': <String, dynamic>{
                'code': 'migu_captcha_required',
                'message': '触发咪咕安全风控，请输入官方图形验证码后重试',
              },
              'needCaptcha': true,
              'sessionId': 'mg_sess_001',
              'captchaImageUrl': 'data:image/jpeg;base64,ZmFrZQ==',
            }),
            400,
            headers: <String, String>{'content-type': 'application/json'},
          );
        }
        return http.Response(
          jsonEncode(<String, dynamic>{
            'sessionId': 'mg_sess_001',
            'sent': true,
            'message': '短信验证码已发送，请查收',
          }),
          200,
          headers: <String, String>{'content-type': 'application/json'},
        );
      }
      if (request.url.path.endsWith('/api/client/login/migu/submit')) {
        return http.Response(
          jsonEncode(<String, dynamic>{
            'source': 'mg',
            'accountId': '88990011',
            'accessKey': 'ak_migu_v5',
            'nickname': '小柒咪咕',
            'avatarUrl': 'https://img.migu.cn/u.jpg',
          }),
          200,
          headers: <String, String>{'content-type': 'application/json'},
        );
      }
      return http.Response('{}', 404);
    });

    final api = MusicApi(baseUrl: 'https://music.test/music', client: client);
    addTearDown(api.close);

    // 1. Trigger risk captcha
    late MusicApiException caught;
    try {
      await api.sendMiguSms(mobile: '13900139000');
      fail('expected MusicApiException with needCaptcha=true');
    } on MusicApiException catch (e) {
      caught = e;
    }
    expect(caught.needCaptcha, isTrue);
    expect(caught.captchaSessionId, 'mg_sess_001');
    expect(caught.captchaImageUrl, startsWith('data:image/jpeg;base64,'));

    // 2. Retry SMS with captcha on same sessionId
    final smsRes = await api.sendMiguSms(
      sessionId: caught.captchaSessionId,
      mobile: '13900139000',
      captcha: '8899',
    );
    expect(smsRes.sent, isTrue);
    expect(smsRes.sessionId, 'mg_sess_001');

    // 3. Submit SMS login
    final acc = await api.loginMigu(
      mode: 'sms',
      sessionId: smsRes.sessionId,
      mobile: '13900139000',
      smsCode: '654321',
      captcha: '8899',
    );
    expect(acc.source, MusicSource.migu);
    expect(acc.accountId, '88990011');
    expect(acc.accessKey, 'ak_migu_v5');
    expect(acc.nickname, '小柒咪咕');
  });
}
