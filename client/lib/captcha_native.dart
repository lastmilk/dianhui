import 'dart:async';
import 'dart:io';

import 'package:gt4_flutter_plugin/gt4_flutter_plugin.dart';
import 'package:gt4_flutter_plugin/gt4_session_configuration.dart';

Future<Map<String, dynamic>?> runGeeTest(String captchaId) async {
  if (!Platform.isAndroid && !Platform.isIOS) return null;
  final result = Completer<Map<String, dynamic>?>();
  final session = Gt4FlutterPlugin(captchaId, GT4SessionConfiguration());
  session.addEventHandler(
    onResult: (message) async {
      if (message['status'] == '1' && message['result'] is Map) {
        result.complete(Map<String, dynamic>.from(message['result'] as Map));
      } else if (!result.isCompleted) {
        result.complete(null);
      }
      session.close();
    },
    onError: (_) async {
      if (!result.isCompleted) result.complete(null);
      session.close();
    },
  );
  session.verify();
  return result.future.timeout(const Duration(minutes: 2), onTimeout: () {
    session.close();
    return null;
  });
}
