import 'dart:async';
import 'dart:convert';
import 'dart:js_interop';

@JS('window.dianhuiVerifyGeeTestJson')
external JSPromise<JSString> _verifyGeeTest(String captchaId);

@JS('window.dianhuiCancelGeeTest')
external void _cancelGeeTest();

Future<Map<String, dynamic>?> runGeeTest(String captchaId) async {
  try {
    final value = await _verifyGeeTest(captchaId)
        .toDart
        .timeout(const Duration(minutes: 2));
    final decoded = jsonDecode(value.toDart);
    return decoded is Map ? Map<String, dynamic>.from(decoded) : null;
  } catch (_) {
    _cancelGeeTest();
    return null;
  }
}
