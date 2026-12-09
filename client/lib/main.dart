import 'dart:async';
import 'dart:convert';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart';
// Keep the SDK Material import for supported Flutter versions before 3.50.
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_code_editor/flutter_code_editor.dart';
import 'package:flutter_highlight/themes/github.dart';
import 'captcha.dart' as captcha;
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:highlight/languages/bash.dart' as hl_bash;
import 'package:highlight/languages/css.dart' as hl_css;
import 'package:highlight/languages/javascript.dart' as hl_js;
import 'package:highlight/languages/json.dart' as hl_json;
import 'package:highlight/languages/markdown.dart' as hl_markdown;
import 'package:highlight/languages/php.dart' as hl_php;
import 'package:highlight/languages/plaintext.dart' as hl_text;
import 'package:highlight/languages/xml.dart' as hl_xml;
import 'package:highlight/languages/yaml.dart' as hl_yaml;
import 'package:url_launcher/url_launcher.dart';
import 'package:tdesign_flutter/tdesign_flutter.dart' as td;

part 'workspace_ui.dart';
part 'database_ui.dart';
part 'static_host_ui.dart';

void main() => runApp(const Dianhui());

typedef Json = Map<String, dynamic>;

class Api {
  static const origin = String.fromEnvironment(
    'API_ORIGIN',
    defaultValue: 'https://dianhui.linjade.com:8443',
  );
  static const storage = FlutterSecureStorage();
  String? token;

  Future<dynamic> call(String method, String path, [Json? data]) async {
    final request = http.Request(
        method, Uri.parse('${kIsWeb ? Uri.base.origin : origin}/api/$path'));
    if (token != null) request.headers['Authorization'] = 'Bearer $token';
    if (data != null) {
      request.headers['Content-Type'] = 'application/json';
      request.body = jsonEncode(data);
    }
    final response = await http.Response.fromStream(await request.send())
        .timeout(const Duration(seconds: 15));
    final result = response.body.isEmpty
        ? null
        : jsonDecode(utf8.decode(response.bodyBytes));
    if (response.statusCode >= 400) {
      throw StateError(result is Map ? '${result['Error']}' : '请求失败');
    }
    return result;
  }

  Future<void> setToken(String? value) async {
    token = value;
    if (kIsWeb) return;
    if (value == null) {
      await storage.delete(key: 'session');
    } else {
      await storage.write(key: 'session', value: value);
    }
  }
}

class Dianhui extends StatelessWidget {
  const Dianhui({super.key});

  @override
  Widget build(BuildContext context) => MaterialApp(
        title: '点汇文档',
        theme: td.TThemeBuilder.light(td.TThemeData.defaultData()).copyWith(
          scaffoldBackgroundColor: const Color(0xfff3f5f9),
          appBarTheme: const AppBarTheme(backgroundColor: Colors.white),
        ),
        home: const Workspace(),
      );
}

const statuses = {
  'draft': '草稿',
  'queued': '等待构建',
  'building': '构建中',
  'published': '已发布',
  'failed': '发布失败',
};

const kinds = {
  'paragraph': '正文',
  'heading': '标题',
  'list': '列表',
  'table': '表格',
  'code': '代码',
  'tip': '提示',
  'link': '链接',
  'image': '网络图片',
  'asset': '上传图片',
};

String errorText(Object error) =>
    error is StateError ? error.message : '操作失败，请检查网络后重试。';

String blocksToMarkdown(List<Json> source) {
  final out = <String>[];
  for (final block in source) {
    final text = block['Text'] as String? ?? '';
    switch (block['Kind']) {
      case 'heading':
        final level = (block['Level'] as int? ?? 2).clamp(1, 6).toInt();
        out.add('${List.filled(level, '#').join()} $text');
        break;
      case 'list':
        for (final line in text.split('\n')) {
          out.add(line);
        }
        break;
      case 'rule':
        out.add('---');
        break;
      case 'tip':
        out.add('> $text');
        break;
      case 'code':
        out.add('```\n$text\n```');
        break;
      case 'table':
        final rows = text.split('\n').map((line) => line.split('\t')).toList();
        if (rows.isNotEmpty) {
          out.add('| ${rows.first.join(' | ')} |');
          out.add('| ${List.filled(rows.first.length, '---').join(' | ')} |');
          for (final row in rows.skip(1)) {
            out.add('| ${row.join(' | ')} |');
          }
        }
        break;
      case 'link':
        out.add('[$text](${block['URL']})');
        break;
      case 'image':
        out.add('![$text](${block['URL']})');
        break;
      case 'asset':
        out.add('![$text](dianhui-asset:${block['URL']})');
        break;
      case 'database':
        out.add('{{dianhui-data:$text/${block['URL']}}}');
        break;
      default:
        out.add(text);
    }
    out.add('');
  }
  return out.join('\n').trimRight();
}

List<Json> markdownToBlocks(String source) {
  final lines = source.replaceAll('\r\n', '\n').split('\n');
  final result = <Json>[];
  var code = false;
  var table = <String>[];
  final codeLines = <String>[];
  final paragraph = <String>[];
  void flush() {
    if (paragraph.isNotEmpty) {
      result
          .add({'Kind': 'paragraph', 'Text': paragraph.join('\n'), 'URL': ''});
      paragraph.clear();
    }
  }

  for (final line in lines) {
    if (line.startsWith('```')) {
      flush();
      if (code) {
        result.add({'Kind': 'code', 'Text': codeLines.join('\n'), 'URL': ''});
        codeLines.clear();
      }
      code = !code;
    } else if (code) {
      codeLines.add(line);
    } else if (RegExp(
            r'^\{\{dianhui-data:([a-z][a-z0-9-]{0,38}[a-z0-9])/([A-Za-z0-9_-]{4,64})\}\}$')
        .hasMatch(line.trim())) {
      flush();
      final match = RegExp(
              r'^\{\{dianhui-data:([a-z][a-z0-9-]{0,38}[a-z0-9])/([A-Za-z0-9_-]{4,64})\}\}$')
          .firstMatch(line.trim())!;
      result.add({
        'Kind': 'database',
        'Text': match.group(1)!,
        'URL': match.group(2)!
      });
    } else if (line.trim().startsWith('|') && line.trim().endsWith('|')) {
      flush();
      table.add(line);
    } else if (line.trim().isEmpty) {
      flush();
      if (table.isNotEmpty) {
        result.add({
          'Kind': 'table',
          'Text': table
              .where((row) => !RegExp(r'^\|[\s:|-]+\|$').hasMatch(row.trim()))
              .map((row) => row
                  .trim()
                  .replaceFirst(RegExp(r'^\|'), '')
                  .replaceFirst(RegExp(r'\|$'), '')
                  .split('|')
                  .map((cell) => cell.trim())
                  .join('\t'))
              .join('\n'),
          'URL': ''
        });
        table.clear();
      }
    } else if (RegExp(r'^#{1,6}(?:[ \t]+|(?=\S))').hasMatch(line)) {
      flush();
      final match =
          RegExp(r'^(#{1,6})[ \t]*(.*?)[ \t]*#*[ \t]*$').firstMatch(line)!;
      result.add({
        'Kind': 'heading',
        'Text': match.group(2)!,
        'Level': match.group(1)!.length,
        'URL': ''
      });
    } else if (RegExp(r'^!\[(.*?)\]\(dianhui-asset:([a-fA-F0-9-]+)\)$')
        .hasMatch(line)) {
      flush();
      final m = RegExp(r'^!\[(.*?)\]\(dianhui-asset:([a-fA-F0-9-]+)\)$')
          .firstMatch(line)!;
      result.add({'Kind': 'asset', 'Text': m.group(1)!, 'URL': m.group(2)!});
    } else if (RegExp(r'^!\[(.*?)\]\((https://[^\s)]+)\)$').hasMatch(line)) {
      flush();
      final m = RegExp(r'^!\[(.*?)\]\((https://[^\s)]+)\)$').firstMatch(line)!;
      result.add({'Kind': 'image', 'Text': m.group(1)!, 'URL': m.group(2)!});
    } else if (RegExp(r'^\[(.*?)\]\((https://[^\s)]+)\)$').hasMatch(line)) {
      flush();
      final m = RegExp(r'^\[(.*?)\]\((https://[^\s)]+)\)$').firstMatch(line)!;
      result.add({'Kind': 'link', 'Text': m.group(1)!, 'URL': m.group(2)!});
    } else if (RegExp(r'^(?:[-*+] |\d+\. )').hasMatch(line)) {
      flush();
      result.add({'Kind': 'list', 'Text': line, 'URL': ''});
    } else if (RegExp(r'^---+$').hasMatch(line.trim()) ||
        RegExp(r'^\*\*\*+$').hasMatch(line.trim())) {
      flush();
      result.add({'Kind': 'rule', 'Text': '', 'URL': ''});
    } else if (line.startsWith('> ')) {
      flush();
      result.add({'Kind': 'tip', 'Text': line.substring(2), 'URL': ''});
    } else {
      paragraph.add(line);
    }
  }
  flush();
  if (table.isNotEmpty) {
    result.add({
      'Kind': 'table',
      'Text': table
          .where((row) => !RegExp(r'^\|[\s:|-]+\|$').hasMatch(row.trim()))
          .map((row) => row
              .trim()
              .replaceFirst(RegExp(r'^\|'), '')
              .replaceFirst(RegExp(r'\|$'), '')
              .split('|')
              .map((cell) => cell.trim())
              .join('\t'))
          .join('\n'),
      'URL': ''
    });
  }
  if (code)
    result.add({'Kind': 'code', 'Text': codeLines.join('\n'), 'URL': ''});
  return result;
}

class Workspace extends StatefulWidget {
  const Workspace({super.key});

  @override
  State<Workspace> createState() => _WorkspaceState();
}

class _WorkspaceState extends State<Workspace> {
  final api = Api();
  final email = TextEditingController();
  final password = TextEditingController();
  final username = TextEditingController();
  final phone = TextEditingController();
  final smsCode = TextEditingController();
  Json authConfig = {};
  Json membership = {};
  Json appearance = {};
  String? user;
  String? error;
  bool busy = true;
  bool registering = false;
  int selection = 0;
  List<Json> documents = [];
  List<Json> workspaces = [];
  List<Json> databases = [];
  String? activeWorkspaceId;
  bool get isPremium => membership['Active'] == true;

  @override
  void initState() {
    super.initState();
    restore();
  }

  @override
  void dispose() {
    for (final controller in [email, password, username, phone, smsCode]) {
      controller.dispose();
    }
    super.dispose();
  }

  Future<void> restore() async {
    try {
      authConfig = (await api.call('GET', 'captcha/config') as Json);
      if (!kIsWeb) api.token = await Api.storage.read(key: 'session');
      final session = await api.call('GET', 'session') as Json;
      if (session['Authenticated'] == true) {
        user = session['Username'] as String;
        await refresh();
      }
    } catch (_) {
      // A new or expired session opens the sign-in form.
    } finally {
      if (mounted) setState(() => busy = false);
    }
    if (user != null && mounted) await maybeShowOnboarding();
  }

  Future<void> refresh() async {
    final result = await api.call('GET', 'documents') as List;
    documents = result.cast<Json>()
      ..sort((a, b) => (a['Slug'] as String).compareTo(b['Slug'] as String));
    workspaces = (await api.call('GET', 'workspaces') as List).cast<Json>();
    databases = (await api.call('GET', 'databases') as List).cast<Json>();
    membership = await api.call('GET', 'membership') as Json;
    if (membership['Active'] == true) {
      appearance = await api.call('GET', 'me/ui') as Json;
    } else {
      appearance = {};
    }
    if (!workspaces.any((w) => w['ID'] == activeWorkspaceId)) {
      final personal = workspaces.where((w) => w['Personal'] == true);
      final selected = personal.isNotEmpty
          ? personal.first
          : (workspaces.isNotEmpty ? workspaces.first : null);
      activeWorkspaceId = selected?['ID'] as String?;
    }
  }

  Future<void> run(Future<void> Function() operation) async {
    setState(() {
      busy = true;
      error = null;
    });
    try {
      await operation();
    } catch (e) {
      error = errorText(e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> authenticate() async {
    await run(() async {
      final emailValue = email.text.trim();
      final passwordBytes = utf8.encode(password.text).length;
      if (!RegExp(r"^[A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+$")
              .hasMatch(emailValue) ||
          emailValue.length > 254) {
        throw StateError('请输入有效邮箱地址');
      }
      if (passwordBytes < 12 || passwordBytes > 128) {
        throw StateError('密码长度需为 12–128 字节');
      }
      Json? captchaProof;
      if (authConfig['GeeTestRequired'] == true) {
        captchaProof =
            await captcha.runGeeTest(authConfig['CaptchaID'] as String);
        if (captchaProof == null) throw Exception('请完成极验验证后再继续');
      }
      final result =
          await api.call('POST', registering ? 'register' : 'login', {
        'Email': emailValue,
        'Password': password.text,
        'Mobile': !kIsWeb,
        if (registering) 'Username': username.text,
        if (registering && authConfig['SMSRegistrationRequired'] == true)
          'Phone': phone.text.trim(),
        if (registering && authConfig['SMSRegistrationRequired'] == true)
          'SMSCode': smsCode.text.trim(),
        if (captchaProof != null) 'Captcha': captchaProof,
      }) as Json;
      await api.setToken(result['Token'] as String?);
      password.clear();
      user = result['Username'] as String;
      await refresh();
    });
    if (user != null && mounted) await maybeShowOnboarding();
  }

  Future<void> sendRegistrationCode() async {
    await run(() async {
      Json? captchaProof;
      if (authConfig['GeeTestRequired'] == true) {
        captchaProof =
            await captcha.runGeeTest(authConfig['CaptchaID'] as String);
        if (captchaProof == null) throw Exception('请先完成极验验证');
      }
      await api.call('POST', 'sms/send', {
        'Phone': phone.text.trim(),
        if (captchaProof != null) 'Captcha': captchaProof,
      });
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('验证码已发送，请查收短信')),
        );
      }
    });
  }

  Future<void> maybeShowOnboarding() async {
    try {
      final me = await api.call('GET', 'me') as Json;
      if (me['OnboardingCompleted'] != true && mounted) {
        await Navigator.of(context).push(MaterialPageRoute<void>(
          builder: (_) => UsageGuide(api: api, firstRun: true),
        ));
      }
    } catch (_) {}
  }

  Future<void> openGuide() async {
    await Navigator.of(context).push(MaterialPageRoute<void>(
      builder: (_) => UsageGuide(api: api),
    ));
  }

  Future<void> openWorkspaces() async {
    await Navigator.of(context).push(MaterialPageRoute<void>(
      builder: (_) => WorkspaceManager(api: api, username: user!),
    ));
    if (mounted) await run(refresh);
  }

  Future<void> open(Json doc) async {
    await Navigator.of(context).push(MaterialPageRoute<void>(
      builder: (_) => Editor(api: api, username: user!, initial: doc),
    ));
    if (mounted) await run(refresh);
  }

  Future<void> openPersonalCenter() async {
    await Navigator.of(context).push(MaterialPageRoute<void>(
      builder: (_) => PersonalCenter(api: api, username: user!),
    ));
    if (mounted) await run(refresh);
  }

  Future<void> create() async {
    final input = await fields(context, '创建 VitePress', [
      ('站点标题', ''),
      ('地址名称（小写字母、数字和连字符）', ''),
      ('简介', ''),
      ('主题色', '#3454d1'),
    ]);
    if (input == null || !mounted) return;
    Json? created;
    await run(() async {
      created = await api.call('POST', 'documents', {
        'Slug': input[1].trim(),
        'Kind': 'document',
        if (activeWorkspaceId != null) 'WorkspaceID': activeWorkspaceId,
        'Draft': {
          'Title': input[0],
          'Description': input[2],
          'Color': input[3],
          'Pages': [
            {'Slug': 'index', 'Title': '首页', 'Blocks': <Json>[]}
          ],
        },
      }) as Json;
    });
    if (created != null && mounted) await open(created!);
  }

  void setSelection(int value) => setState(() => selection = value);
  void setWorkspace(String? value) => setState(() => activeWorkspaceId = value);
  void switchAuth() => setState(() {
        registering = !registering;
        error = null;
      });

  Future<void> createBlog() async {
    final theme = await pickBlogTheme(context);
    if (theme == null || !mounted) return;
    final input = await fields(context, '创建个人博客', [
      ('博客名称', ''),
      ('简介', ''),
      ('主题色', '#0052d9'),
    ]);
    if (input == null || !mounted) return;
    Json? created;
    await run(() async {
      created = await api.call('POST', 'documents', {
        if (activeWorkspaceId != null) 'WorkspaceID': activeWorkspaceId,
        'Draft': {
          'Theme': theme,
          'Title': input[0],
          'Description': input[1],
          'Color': input[2],
          'Pages': [
            {'Slug': 'index', 'Title': '关于我', 'Blocks': <Json>[]},
          ],
        },
      }) as Json;
    });
    if (created != null && mounted) await open(created!);
  }

  Future<void> createKnowledgeBase() async {
    final input = await fields(context, '创建知识库', [
      ('知识库名称', ''),
      ('地址名称（小写字母、数字和连字符）', ''),
      ('简介', ''),
      ('主题色', '#3454d1'),
    ]);
    if (input == null || !mounted) return;
    Json? created;
    await run(() async {
      created = await api.call('POST', 'documents', {
        'Slug': input[1].trim(),
        'Kind': 'knowledge',
        if (activeWorkspaceId != null) 'WorkspaceID': activeWorkspaceId,
        'Draft': {
          'Title': input[0],
          'Description': input[2],
          'Color': input[3],
          'Pages': [
            {
              'Slug': 'index',
              'Title': '知识库首页',
              'Category': '概览',
              'Blocks': <Json>[]
            }
          ],
        },
      }) as Json;
    });
    if (created != null && mounted) await open(created!);
  }

  Future<void> endSession(bool delete) async {
    if (delete && !await confirm(context, '删除账户', '公开站点将下线，账户与草稿将被删除。')) return;
    if (!mounted) return;
    await run(() async {
      await api.call(delete ? 'DELETE' : 'POST', delete ? 'me' : 'logout');
      await api.setToken(null);
      user = null;
      documents = [];
      workspaces = [];
      activeWorkspaceId = null;
    });
  }

  @override
  Widget build(BuildContext context) => WorkspaceView(state: this);
}

Future<bool> confirm(BuildContext context, String title, String detail) async =>
    await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
              title: Text(title),
              content: Text(detail),
              actions: [
                TextButton(
                    onPressed: () => Navigator.pop(context, false),
                    child: const Text('取消')),
                td.TButton(
                    colorPreset: td.TButtonColorPreset.primary,
                    onPressed: () => Navigator.pop(context, true),
                    child: const Text('确认')),
              ],
            )) ??
    false;

Future<List<String>?> fields(
    BuildContext context, String title, List<(String, String)> values) {
  final result = values.map((entry) => entry.$2).toList();
  return showDialog<List<String>>(
      context: context,
      builder: (context) => AlertDialog(
            title: Text(title),
            content: SizedBox(
                width: 400,
                child: SingleChildScrollView(
                    child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    for (var i = 0; i < values.length; i++)
                      LabeledInput(
                        label: values[i].$1,
                        initialValue: values[i].$2,
                        onChanged: (value) => result[i] = value,
                      ),
                  ],
                ))),
            actions: [
              TextButton(
                  onPressed: () => Navigator.pop(context),
                  child: const Text('取消')),
              td.TButton(
                  colorPreset: td.TButtonColorPreset.primary,
                  onPressed: () => Navigator.pop(context, result),
                  child: const Text('确定')),
            ],
          ));
}

class Editor extends StatefulWidget {
  const Editor(
      {super.key,
      required this.api,
      required this.username,
      required this.initial});
  final Api api;
  final String username;
  final Json initial;

  @override
  State<Editor> createState() => _EditorState();
}

class _EditorState extends State<Editor> {
  late Json doc = widget.initial;
  late Json draft = jsonDecode(jsonEncode(doc['Draft'])) as Json;
  late int version = doc['Version'] as int;
  late final TextEditingController markdownController =
      TextEditingController(text: blocksToMarkdown(blocks));
  final blockKeys = Expando<Key>();
  final uploaded = <String, Future<Uint8List>>{};
  List<Json> get pages => (draft['Pages'] as List).cast<Json>();
  Json get page => pages[pageIndex];
  List<Json> get blocks => (page['Blocks'] as List).cast<Json>();
  String get owner => doc['Owner'] as String? ?? widget.username;
  String get path => 'documents/$owner/${doc['Slug']}';
  String get historyPath => 'projects/$owner/${doc['Slug']}/history';
  bool get isBlog =>
      doc['Kind'] == 'blog' || (draft['Theme'] as String? ?? '').isNotEmpty;
  bool get isKnowledge => doc['Kind'] == 'knowledge';
  String get link {
    final management = kIsWeb ? Uri.base : Uri.parse(Api.origin);
    return Uri(
      scheme: 'https',
      host: '$owner.nbs.red',
      port: management.scheme == 'https' && management.port != 443
          ? management.port
          : null,
      pathSegments: isBlog ? const [''] : [doc['Slug'] as String, ''],
    ).toString();
  }

  int pageIndex = 0;
  int changes = 0;
  int saved = 0;
  bool saving = false;
  bool leaving = false;
  bool busy = false;
  bool preview = false;
  String? error;
  Timer? debounce;
  Timer? polling;

  @override
  void initState() {
    super.initState();
    polling = Timer.periodic(const Duration(seconds: 3), (_) async {
      if (doc['Status'] != 'queued' && doc['Status'] != 'building') return;
      try {
        final update = await widget.api.call('GET', path) as Json;
        if (mounted && !busy && update['Version'] == version)
          setState(() => doc = update);
      } catch (_) {}
    });
  }

  @override
  void dispose() {
    debounce?.cancel();
    polling?.cancel();
    markdownController.dispose();
    super.dispose();
  }

  void selectPage(int value) {
    if (value < 0 || value >= pages.length) return;
    setState(() {
      pageIndex = value;
      markdownController.value = TextEditingValue(
        text: blocksToMarkdown(blocks),
        selection:
            TextSelection.collapsed(offset: blocksToMarkdown(blocks).length),
      );
    });
  }

  void insertMarkdown(String before, [String after = '']) {
    final selection = markdownController.selection;
    final text = markdownController.text;
    final start = selection.isValid ? selection.start : text.length;
    final end = selection.isValid ? selection.end : text.length;
    final selected = text.substring(start, end);
    final inner = selected.isEmpty ? '文本' : selected;
    final replacement = '$before$inner$after';
    final next = text.replaceRange(start, end, replacement);
    final contentStart = start + before.length;
    markdownController.value = TextEditingValue(
      text: next,
      selection: TextSelection(
          baseOffset: contentStart, extentOffset: contentStart + inner.length),
    );
    change(() => page['Blocks'] = markdownToBlocks(next));
  }

  void insertBlock(String prefix) {
    final selection = markdownController.selection;
    final text = markdownController.text;
    final offset = selection.isValid ? selection.start : text.length;
    final lineStart = text.lastIndexOf('\n', offset - 1) + 1;
    final insertion = '$prefix';
    final next = text.replaceRange(lineStart, lineStart, insertion);
    markdownController.value = TextEditingValue(
        text: next,
        selection: TextSelection.collapsed(offset: offset + insertion.length));
    change(() => page['Blocks'] = markdownToBlocks(next));
  }

  void insertAtCursor(String value) {
    final text = markdownController.text;
    final offset = markdownController.selection.isValid
        ? markdownController.selection.start
        : text.length;
    final next = text.replaceRange(offset, offset, value);
    markdownController.value = TextEditingValue(
        text: next,
        selection: TextSelection.collapsed(offset: offset + value.length));
    change(() => page['Blocks'] = markdownToBlocks(next));
  }

  void change(VoidCallback edit) {
    setState(() {
      edit();
      changes++;
    });
    debounce?.cancel();
    debounce = Timer(const Duration(milliseconds: 900), save);
  }

  Future<bool> save() async {
    if (saving) return false;
    if (changes == saved) return true;
    final revision = changes;
    final snapshot = jsonDecode(jsonEncode(draft));
    setState(() => saving = true);
    try {
      final update = await widget.api.call('PUT', path, {
        'Version': version,
        'Draft': snapshot,
        'Source': 'autosave'
      }) as Json;
      version = update['Version'] as int;
      saved = revision;
      doc = update;
      error = null;
      return true;
    } catch (e) {
      error = errorText(e);
      return false;
    } finally {
      if (mounted) {
        setState(() => saving = false);
        if (error == null && changes > saved) {
          debounce?.cancel();
          debounce = Timer(const Duration(milliseconds: 900), save);
        }
      }
    }
  }

  Future<void> saveHistoryPoint() async {
    if (!await save()) return;
    try {
      await widget.api
          .call('POST', historyPath, {'Version': version, 'Message': '手动保存版本'});
      await showHistory();
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  Future<void> restoreHistory(Json item) async {
    final id = item['ID'] as String;
    try {
      final detail = await widget.api.call('GET', '$historyPath/$id') as Json;
      final snapshot = detail['Draft'] as Json;
      final accepted = await showDialog<bool>(
          context: context,
          builder: (_) => AlertDialog(
                title: Text('恢复版本 ${detail['Version']}？'),
                content: SizedBox(
                    width: 560,
                    child: Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                              '将恢复“${snapshot['Title']}”的草稿。当前内容会先作为新历史版本保存，恢复不会自动发布。'),
                          const SizedBox(height: 12),
                          Container(
                              height: 240,
                              width: double.infinity,
                              padding: const EdgeInsets.all(12),
                              decoration: BoxDecoration(
                                  color: Colors.black.withValues(alpha: .035),
                                  borderRadius: BorderRadius.circular(8)),
                              child: SingleChildScrollView(
                                  child: SelectableText((snapshot['Pages']
                                          as List)
                                      .cast<Json>()
                                      .map((p) =>
                                          '# ${p['Title']}\n\n${blocksToMarkdown((p['Blocks'] as List).cast<Json>())}')
                                      .join('\n\n')))),
                        ])),
                actions: [
                  TextButton(
                      onPressed: () => Navigator.pop(context, false),
                      child: const Text('取消')),
                  FilledButton(
                      onPressed: () => Navigator.pop(context, true),
                      child: const Text('恢复草稿'))
                ],
              ));
      if (accepted != true || !mounted) return;
      setState(() => busy = true);
      doc = await widget.api.call(
          'POST', '$historyPath/$id/restore', {'Version': version}) as Json;
      draft = jsonDecode(jsonEncode(doc['Draft'])) as Json;
      version = doc['Version'] as int;
      changes = saved = 0;
      pageIndex = 0;
      markdownController.text = blocksToMarkdown(blocks);
      if (mounted) setState(() {});
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> showHistory() async {
    try {
      final history = (await widget.api.call('GET', historyPath) as List)
          .cast<Json>()
          .reversed
          .toList();
      if (!mounted) return;
      await showDialog<void>(
          context: context,
          builder: (context) => AlertDialog(
                title: const Text('草稿历史版本'),
                content: SizedBox(
                    width: 520,
                    height: 420,
                    child: history.isEmpty
                        ? const Center(child: Text('还没有历史版本'))
                        : ListView(children: [
                            for (final item in history)
                              ListTile(
                                leading: const Icon(Icons.history),
                                title: Text(
                                    '版本 ${item['Version']} · ${item['Message'] ?? item['Source']}'),
                                subtitle: Text(
                                    '${item['Author']} · ${item['CreatedAt']}'),
                                trailing: TextButton(
                                    onPressed: busy
                                        ? null
                                        : () async {
                                            Navigator.pop(context);
                                            await restoreHistory(item);
                                          },
                                    child: const Text('预览并恢复')),
                              )
                          ])),
                actions: [
                  TextButton(
                      onPressed: () => Navigator.pop(context),
                      child: const Text('关闭'))
                ],
              ));
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  Widget formatTool(IconData icon, String label, VoidCallback action) =>
      IconButton(
        tooltip: label,
        visualDensity: VisualDensity.compact,
        onPressed: busy || saving ? null : action,
        icon: Icon(icon, size: 20),
      );

  Widget formatToolbar() => SizedBox(
        height: 48,
        child: DecoratedBox(
          decoration: const BoxDecoration(color: Colors.white),
          child: SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(children: [
              const SizedBox(width: 10),
              formatTool(
                  Icons.format_bold, '粗体', () => insertMarkdown('**', '**')),
              formatTool(
                  Icons.format_italic, '斜体', () => insertMarkdown('*', '*')),
              formatTool(Icons.format_underline, '下划线',
                  () => insertMarkdown('++', '++')),
              formatTool(Icons.strikethrough_s, '删除线',
                  () => insertMarkdown('~~', '~~')),
              const VerticalDivider(width: 10),
              formatTool(Icons.title, '标题', () => insertBlock('## ')),
              formatTool(
                  Icons.exposure_plus_1, '上标', () => insertMarkdown('^{', '}')),
              formatTool(Icons.exposure_minus_1, '下标',
                  () => insertMarkdown('~{', '}')),
              formatTool(Icons.format_quote, '引用', () => insertBlock('> ')),
              formatTool(Icons.code, '代码块',
                  () => insertMarkdown('\n```\n', '\n```\n')),
              formatTool(Icons.link, '链接',
                  () => insertMarkdown('[', '](https://example.com)')),
              formatTool(
                  Icons.image_outlined,
                  '插入图片链接',
                  () =>
                      insertMarkdown('![', '](https://example.com/image.png)')),
              formatTool(
                  Icons.upload_file_outlined, '上传图片', () => addBlock('asset')),
              formatTool(
                  Icons.table_chart_outlined,
                  '表格',
                  () => insertAtCursor(
                      '\n| 标题 | 标题 |\n| --- | --- |\n| 内容 | 内容 |\n')),
              formatTool(
                  Icons.format_list_bulleted, '无序列表', () => insertBlock('- ')),
              formatTool(
                  Icons.format_list_numbered, '有序列表', () => insertBlock('1. ')),
              formatTool(Icons.checklist, '任务列表', () => insertBlock('- [ ] ')),
              formatTool(Icons.horizontal_rule, '分隔线',
                  () => insertAtCursor('\n---\n')),
              formatTool(Icons.history, '历史版本', showHistory),
              if (isBlog)
                formatTool(Icons.storage, '插入共享数据库', addDatabaseEmbed),
              const SizedBox(width: 10),
            ]),
          ),
        ),
      );

  Future<void> settings() async {
    final result = await fields(context, '站点设置', [
      ('站点标题', draft['Title'] as String),
      ('简介', draft['Description'] as String),
      ('主题色', draft['Color'] as String),
    ]);
    if (mounted && result != null)
      change(() {
        draft['Title'] = result[0];
        draft['Description'] = result[1];
        draft['Color'] = result[2];
      });
  }

  Future<void> changeTheme() async {
    final chosen = await pickBlogTheme(context);
    if (mounted && chosen != null) {
      change(() => draft['Theme'] = chosen);
    }
  }

  Future<void> deletePage() async {
    final index = pageIndex;
    if (index == 0) return;
    final name = isBlog ? '文章' : '页面';
    if (await confirm(context, '删除$name', '将从草稿中删除这个$name。') && mounted) {
      change(() {
        pages.removeAt(index);
        pageIndex = 0;
      });
    }
  }

  Future<void> editPage(bool adding) async {
    final article = isBlog && (adding || pageIndex > 0);
    final knowledgeArticle = isKnowledge && (adding || pageIndex > 0);
    final label = article || knowledgeArticle
        ? '文章'
        : (isBlog
            ? '个人介绍'
            : isKnowledge
                ? '分类首页'
                : '页面');
    final date = DateTime.now().toIso8601String().substring(0, 10);
    final input = await fields(context, adding ? '添加$label' : '编辑$label', [
      ('标题', adding ? '' : page['Title'] as String),
      if (adding) ('地址名称（小写字母、数字和连字符）', ''),
      if (article || knowledgeArticle) ...[
        ('摘要', adding ? '' : page['Summary'] as String? ?? ''),
        if (article)
          ('发布日期（YYYY-MM-DD）', adding ? date : page['Date'] as String? ?? date),
        if (knowledgeArticle)
          ('分类', adding ? '未分类' : page['Category'] as String? ?? '未分类'),
        ('标签（使用逗号分隔）', adding ? '' : ((page['Tags'] as List?) ?? []).join('，')),
      ],
    ]);
    if (input == null || !mounted) return;
    change(() {
      var offset = adding ? 2 : 1;
      final values = <String, dynamic>{
        'Title': input[0],
        if (article || knowledgeArticle) ...{
          'Summary': input[offset++],
          if (article) 'Date': input[offset++],
          if (knowledgeArticle) 'Category': input[offset++],
          'Tags': input[offset]
              .split(RegExp('[,，]'))
              .map((tag) => tag.trim())
              .where((tag) => tag.isNotEmpty)
              .toList(),
        },
      };
      if (adding) {
        pages.add({'Slug': input[1].trim(), 'Blocks': <Json>[], ...values});
        pageIndex = pages.length - 1;
      } else {
        page.addAll(values);
      }
    });
    if (adding && mounted) {
      final content = blocksToMarkdown(blocks);
      markdownController.value = TextEditingValue(
          text: content,
          selection: TextSelection.collapsed(offset: content.length));
    }
  }

  Future<void> addBlock(String kind) async {
    if (kind == 'database') {
      await addDatabaseEmbed();
      return;
    }
    if (kind != 'asset') {
      change(() => blocks.add(
          {'Kind': kind, 'Text': kind == 'table' ? '\t\n\t' : '', 'URL': ''}));
      return;
    }
    final target = page;
    try {
      final selected = await FilePicker.platform.pickFiles(
        type: FileType.custom,
        allowedExtensions: ['png', 'jpg', 'jpeg', 'webp'],
        withData: true,
      );
      if (!mounted || selected == null) return;
      final image = selected.files.single;
      if (image.size > 5 * 1024 * 1024 || image.bytes == null) {
        throw StateError('请选择大小不超过 5 MiB 的图片');
      }
      setState(() => busy = true);
      final response = await widget.api.call(
          'POST', '$path/assets', {'Data': base64Encode(image.bytes!)}) as Json;
      if (!mounted || !pages.contains(target)) return;
      final id = response['ID'] as String;
      uploaded[id] = Future.value(image.bytes!);
      final targetBlocks = target['Blocks'] as List<Json>;
      targetBlocks.add({'Kind': 'asset', 'Text': image.name, 'URL': id});
      final next = blocksToMarkdown(targetBlocks);
      markdownController.value = TextEditingValue(
          text: next, selection: TextSelection.collapsed(offset: next.length));
      change(() {});
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> addDatabaseEmbed() async {
    try {
      final dbs = (await widget.api.call('GET', 'databases') as List)
          .cast<Json>()
          .where((db) =>
              db['Public'] == true &&
              ((db['PublicTables'] as List?)?.isNotEmpty ?? false))
          .toList();
      if (dbs.isEmpty) throw StateError('请先在数据库共享设置中公开数据库和至少一张表');
      Json selectedDb = dbs.first;
      String? selectedTable =
          (selectedDb['PublicTables'] as List).first as String;
      final selected = await showDialog<Json>(
        context: context,
        builder: (context) =>
            StatefulBuilder(builder: (context, setDialogState) {
          List<Json> tablesOf(Json db) => (db['Tables'] as List)
              .cast<Json>()
              .where(
                  (table) => (db['PublicTables'] as List).contains(table['ID']))
              .toList();
          final available = tablesOf(selectedDb);
          if (available.isNotEmpty &&
              !available.any((table) => table['ID'] == selectedTable)) {
            selectedTable = available.first['ID'] as String;
          }
          return AlertDialog(
            title: const Text('插入共享数据表'),
            content: Column(mainAxisSize: MainAxisSize.min, children: [
              DropdownButtonFormField<Json>(
                initialValue: selectedDb,
                decoration: const InputDecoration(labelText: '数据库'),
                items: dbs
                    .map((db) => DropdownMenuItem(
                        value: db, child: Text(db['Name'] as String)))
                    .toList(),
                onChanged: (db) => setDialogState(() {
                  if (db != null) {
                    selectedDb = db;
                    final nextTables = tablesOf(db);
                    selectedTable = nextTables.isEmpty
                        ? null
                        : nextTables.first['ID'] as String;
                  }
                }),
              ),
              const SizedBox(height: 12),
              DropdownButtonFormField<String>(
                initialValue: selectedTable,
                decoration: const InputDecoration(labelText: '公开数据表'),
                items: available
                    .map((table) => DropdownMenuItem(
                        value: table['ID'] as String,
                        child: Text(table['Name'] as String)))
                    .toList(),
                onChanged: (id) => setDialogState(() => selectedTable = id),
              ),
            ]),
            actions: [
              TextButton(
                  onPressed: () => Navigator.pop(context),
                  child: const Text('取消')),
              FilledButton(
                  onPressed: selectedTable == null
                      ? null
                      : () => Navigator.pop(context,
                          {'Slug': selectedDb['Slug'], 'Table': selectedTable}),
                  child: const Text('插入'))
            ],
          );
        }),
      );
      if (!mounted || selected == null) return;
      blocks.add({
        'Kind': 'database',
        'Text': selected['Slug'],
        'URL': selected['Table']
      });
      final text = blocksToMarkdown(blocks);
      markdownController.value = TextEditingValue(
          text: text, selection: TextSelection.collapsed(offset: text.length));
      change(() {});
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  void movePage(int delta) => change(() {
        final item = pages.removeAt(pageIndex);
        pageIndex += delta;
        pages.insert(pageIndex, item);
      });
  List<List<String>> tableRows(Json block) => (block['Text'] as String)
      .split('\n')
      .map((line) => line.split('\t'))
      .toList();

  Widget tableEditor(Json block) {
    final rows = tableRows(block);
    void update(VoidCallback edit) => change(() {
          edit();
          block['Text'] = rows.map((row) => row.join('\t')).join('\n');
        });
    return Column(children: [
      for (var row = 0; row < rows.length; row++)
        Row(children: [
          for (var column = 0; column < rows[row].length; column++)
            Expanded(
                child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 4),
              child: TextFormField(
                key: ValueKey('$row-$column'),
                initialValue: rows[row][column],
                decoration: InputDecoration(hintText: row == 0 ? '表头' : '内容'),
                onChanged: (value) => update(
                    () => rows[row][column] = value.replaceAll('\t', ' ')),
              ),
            )),
        ]),
      Wrap(children: [
        TextButton(
            onPressed: rows.length >= 30
                ? null
                : () =>
                    update(() => rows.add(List.filled(rows.first.length, ''))),
            child: const Text('添加行')),
        TextButton(
            onPressed: rows.first.length >= 8
                ? null
                : () => update(() {
                      for (final row in rows) {
                        row.add('');
                      }
                    }),
            child: const Text('添加列')),
      ]),
    ]);
  }

  Future<void> action(String kind) async {
    if (kind == 'theme') {
      await changeTheme();
      return;
    }
    const prompts = {
      'publish': ('公开发布', '发布后，任何获得链接的人均可访问此版本。'),
      'unpublish': ('下线文档', '此站点将停止公开访问。'),
      'rollback': ('恢复发布版本', '将使用已保留的成功版本。'),
      'delete': ('删除文档', '此文档的草稿和发布记录将被删除。'),
    };
    final prompt = prompts[kind]!;
    if (!await confirm(context, prompt.$1, prompt.$2) || !mounted) return;
    if (busy || saving) return;
    setState(() => busy = true);
    try {
      if (kind == 'publish' && !await save()) return;
      if (kind == 'delete') {
        await widget.api.call('DELETE', path);
        if (mounted) {
          setState(() => saved = changes);
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (mounted) Navigator.pop(context);
          });
        }
        return;
      }
      doc = await widget.api.call('POST', '$path/$kind',
          kind == 'publish' ? {'Version': version} : null) as Json;
      error = null;
    } catch (e) {
      error = errorText(e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Widget editing() => Column(
        children: [
          if (isBlog && pageIndex > 0)
            ListTile(
              dense: true,
              title: Text(page['Title'] as String,
                  maxLines: 1, overflow: TextOverflow.ellipsis),
              subtitle: Text(
                  '${page['Date'] ?? ''} · ${(page['Tags'] as List? ?? []).join('、')}'),
              trailing: TextButton(
                  onPressed: () => editPage(false), child: const Text('文章信息')),
            ),
          Expanded(
            child: TextField(
              controller: markdownController,
              expands: true,
              maxLines: null,
              minLines: null,
              textAlignVertical: TextAlignVertical.top,
              style: const TextStyle(
                  fontFamily: 'monospace', fontSize: 14, height: 1.6),
              decoration: const InputDecoration(
                hintText: '从这里开始编写。输入 # 标题、- 列表或普通段落…',
                border: InputBorder.none,
                contentPadding: EdgeInsets.all(20),
              ),
              onChanged: (value) =>
                  change(() => page['Blocks'] = markdownToBlocks(value)),
            ),
          ),
        ],
      );

  Widget fileAndProperties() => Container(
        width: 264,
        color: Colors.white,
        child: DefaultTabController(
          length: 2,
          child: Column(children: [
            const TabBar(tabs: [Tab(text: '文件'), Tab(text: '站点属性')]),
            Expanded(
                child: TabBarView(children: [
              Column(children: [
                Expanded(
                    child: ListView.builder(
                  itemCount: pages.length,
                  itemBuilder: (context, index) => ListTile(
                    dense: true,
                    selected: pageIndex == index,
                    leading: Icon(isBlog && index > 0
                        ? Icons.article_outlined
                        : Icons.description_outlined),
                    title: Text('${pages[index]['Slug']}.md',
                        maxLines: 1, overflow: TextOverflow.ellipsis),
                    subtitle: Text(pages[index]['Title'] as String,
                        maxLines: 1, overflow: TextOverflow.ellipsis),
                    onTap: () => selectPage(index),
                  ),
                )),
                TextButton.icon(
                    onPressed: () => editPage(true),
                    icon: const Icon(Icons.add),
                    label: Text(isBlog ? '新增文章' : '新增页面')),
              ]),
              ListView(padding: const EdgeInsets.all(16), children: [
                const Text('网站默认文案',
                    style: TextStyle(fontWeight: FontWeight.w700)),
                const SizedBox(height: 12),
                TextFormField(
                    initialValue: draft['Title'] as String,
                    decoration: const InputDecoration(labelText: '站点标题'),
                    onChanged: (v) => change(() => draft['Title'] = v)),
                TextFormField(
                    initialValue: draft['Description'] as String,
                    maxLines: 3,
                    decoration: const InputDecoration(labelText: '简介'),
                    onChanged: (v) => change(() => draft['Description'] = v)),
                TextFormField(
                    initialValue: draft['Banner'] as String? ?? '',
                    decoration:
                        const InputDecoration(labelText: '首图 Banner URL'),
                    onChanged: (v) => change(() => draft['Banner'] = v)),
                TextFormField(
                    initialValue: draft['Color'] as String,
                    decoration: const InputDecoration(labelText: '主题色'),
                    onChanged: (v) => change(() => draft['Color'] = v)),
                if (!isBlog && !isKnowledge) ...[
                  const Divider(height: 24),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    value:
                        (draft['HomePageMode'] as String? ?? 'home') == 'home',
                    title: const Text('启用传统 VitePress 首页'),
                    subtitle: const Text('关闭后，首页按普通文档页面展示。'),
                    onChanged: (enabled) => change(() =>
                        draft['HomePageMode'] = enabled ? 'home' : 'docs'),
                  ),
                  if ((draft['HomePageMode'] as String? ?? 'home') ==
                      'home') ...[
                    TextFormField(
                        initialValue: draft['HomeHeroName'] as String? ?? '',
                        decoration: const InputDecoration(labelText: '首页主标题'),
                        onChanged: (v) =>
                            change(() => draft['HomeHeroName'] = v)),
                    TextFormField(
                        initialValue: draft['HomeHeroText'] as String? ?? '',
                        decoration: const InputDecoration(labelText: '首页标语'),
                        onChanged: (v) =>
                            change(() => draft['HomeHeroText'] = v)),
                    TextFormField(
                        initialValue: draft['HomeHeroTagline'] as String? ?? '',
                        maxLines: 2,
                        decoration: const InputDecoration(labelText: '首页简介文案'),
                        onChanged: (v) =>
                            change(() => draft['HomeHeroTagline'] = v)),
                    TextFormField(
                        initialValue: draft['HomeActionText'] as String? ?? '',
                        decoration:
                            const InputDecoration(labelText: '首页按钮文案（可选）'),
                        onChanged: (v) =>
                            change(() => draft['HomeActionText'] = v)),
                    TextFormField(
                        initialValue: draft['HomeActionLink'] as String? ?? '',
                        decoration: const InputDecoration(
                            labelText: '按钮链接（站内路径或 HTTPS）'),
                        onChanged: (v) =>
                            change(() => draft['HomeActionLink'] = v)),
                  ],
                ],
                if (isBlog)
                  Padding(
                      padding: const EdgeInsets.only(top: 12),
                      child: OutlinedButton.icon(
                          onPressed: changeTheme,
                          icon: const Icon(Icons.palette_outlined),
                          label: Text(
                              '博客主题：${blogThemes[draft['Theme']]?.$1 ?? '切换'}'))),
                const Padding(
                    padding: EdgeInsets.only(top: 12),
                    child: Text('文案和主题属性会随草稿自动保存。')),
              ]),
            ])),
          ]),
        ),
      );

  Widget rendered() => ListView(
        padding: const EdgeInsets.all(24),
        children: [
          Text(page['Title'] as String,
              style: Theme.of(context).textTheme.headlineMedium),
          if (isBlog && pageIndex > 0) ...[
            const SizedBox(height: 10),
            if ((page['Summary'] as String? ?? '').isNotEmpty)
              Text(page['Summary'] as String),
            if ((page['Tags'] as List?)?.isNotEmpty ?? false)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Wrap(spacing: 6, runSpacing: 6, children: [
                  for (final tag in (page['Tags'] as List).cast<String>())
                    td.TTag(tag, variant: td.TTagVariant.light),
                ]),
              ),
          ],
          const SizedBox(height: 16),
          for (final block in blocks)
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: previewBlock(block),
            ),
        ],
      );

  Widget previewBlock(Json block) {
    final text = block['Text'] as String;
    switch (block['Kind']) {
      case 'image':
        return Text('图片 · $text');
      case 'asset':
        final id = block['URL'] as String;
        final image = uploaded.putIfAbsent(id, () async {
          final result =
              await widget.api.call('GET', '$path/assets/$id') as Json;
          return base64Decode(result['Data'] as String);
        });
        return FutureBuilder<Uint8List>(
            future: image,
            builder: (context, snapshot) {
              final bytes = snapshot.data;
              return bytes == null
                  ? Text('图片 · $text')
                  : Image.memory(bytes, semanticLabel: text);
            });
      case 'heading':
        final level = (block['Level'] as int? ?? 2).clamp(1, 6).toInt();
        final theme = Theme.of(context).textTheme;
        final base = switch (level) {
          1 => theme.headlineSmall,
          2 => theme.titleLarge,
          3 => theme.titleMedium,
          4 => theme.titleSmall,
          5 => theme.bodyLarge,
          _ => theme.bodyMedium,
        };
        return Padding(
          padding: const EdgeInsets.symmetric(vertical: 5),
          child: Text(text,
              style: base?.copyWith(
                color: const Color(0xff1f2937),
                fontWeight: FontWeight.w700,
                decoration: TextDecoration.none,
              )),
        );
      case 'list':
        return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          for (final line in text.split('\n'))
            Padding(
                padding: const EdgeInsets.only(bottom: 4),
                child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      const Text('• '),
                      Expanded(
                          child: inlinePreview(line.replaceFirst(
                              RegExp(r'^(?:[-*+] |\d+\. )'), '')))
                    ]))
        ]);
      case 'code':
        return Card(
            child: Padding(
                padding: const EdgeInsets.all(12),
                child: SelectableText(text,
                    style: const TextStyle(fontFamily: 'monospace'))));
      case 'tip':
        return Card(
            child: ListTile(
                leading: const Icon(Icons.info_outline), title: Text(text)));
      case 'table':
        final rows = tableRows(block);
        return SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: DataTable(
              columns: [
                for (final header in rows.first) DataColumn(label: Text(header))
              ],
              rows: [
                for (final row in rows.skip(1))
                  DataRow(cells: [
                    for (var i = 0; i < rows.first.length; i++)
                      DataCell(Text(i < row.length ? row[i] : '')),
                  ])
              ],
            ));
      case 'rule':
        return const Divider(height: 16);
      default:
        return inlinePreview(text);
    }
  }

  Widget inlinePreview(String source) {
    final pattern = RegExp(
        r'(\*\*.+?\*\*|~~.+?~~|\+\+.+?\+\+|\^\{.+?\}|~\{.+?\}|\*.+?\*|`.+?`)');
    final spans = <TextSpan>[];
    var offset = 0;
    for (final match in pattern.allMatches(source)) {
      if (match.start > offset)
        spans.add(TextSpan(text: source.substring(offset, match.start)));
      final token = match.group(0)!;
      var inner = token;
      TextStyle? style;
      if (token.startsWith('**')) {
        inner = token.substring(2, token.length - 2);
        style = const TextStyle(fontWeight: FontWeight.bold);
      } else if (token.startsWith('~~')) {
        inner = token.substring(2, token.length - 2);
        style = const TextStyle(decoration: TextDecoration.lineThrough);
      } else if (token.startsWith('++')) {
        inner = token.substring(2, token.length - 2);
        style = const TextStyle(decoration: TextDecoration.underline);
      } else if (token.startsWith('^{')) {
        inner = token.substring(2, token.length - 1);
        style = const TextStyle(fontSize: 11, height: .7);
      } else if (token.startsWith('~{')) {
        inner = token.substring(2, token.length - 1);
        style = const TextStyle(fontSize: 11, height: 1.4);
      } else if (token.startsWith('*')) {
        inner = token.substring(1, token.length - 1);
        style = const TextStyle(fontStyle: FontStyle.italic);
      } else if (token.startsWith('`')) {
        inner = token.substring(1, token.length - 1);
        style = const TextStyle(
            fontFamily: 'monospace', backgroundColor: Color(0xffeef1f6));
      }
      spans.add(TextSpan(text: inner, style: style));
      offset = match.end;
    }
    if (offset < source.length)
      spans.add(TextSpan(text: source.substring(offset)));
    return SelectableText.rich(TextSpan(
        style: Theme.of(context).textTheme.bodyLarge?.copyWith(
            color: const Color(0xff1f2937), decoration: TextDecoration.none),
        children: spans));
  }

  @override
  Widget build(BuildContext context) => PopScope(
        canPop: changes == saved || doc['Status'] == 'deleted',
        onPopInvokedWithResult: (popped, _) async {
          if (popped || leaving || saving) return;
          leaving = true;
          try {
            if (!await save()) {
              if (!mounted) return;
              final copy =
                  await confirm(context, '草稿尚未保存', '可以复制本地草稿后退出，或者返回编辑器继续编辑。');
              if (!copy || !mounted) return;
              await Clipboard.setData(ClipboardData(text: jsonEncode(draft)));
              if (!mounted) return;
              setState(() => saved = changes);
            }
            WidgetsBinding.instance.addPostFrameCallback((_) {
              if (mounted) Navigator.maybePop(context);
            });
          } finally {
            leaving = false;
          }
        },
        child: Scaffold(
          endDrawer: Drawer(child: SafeArea(child: fileAndProperties())),
          appBar: AppBar(
              title: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(draft['Title'] as String,
                        overflow: TextOverflow.ellipsis),
                    Text(
                        isBlog
                            ? '个人博客 · ${blogThemes[draft['Theme']]?.$1 ?? ''}'
                            : 'VitePress 文档站',
                        style: Theme.of(context).textTheme.labelMedium),
                  ]),
              actions: [
                if (MediaQuery.sizeOf(context).width < 1100)
                  Builder(
                      builder: (context) => IconButton(
                          onPressed: () => Scaffold.of(context).openEndDrawer(),
                          tooltip: '文件与站点属性',
                          icon: const Icon(Icons.folder_open_outlined))),
                IconButton(
                    onPressed: busy ? null : settings,
                    tooltip: '站点设置',
                    icon: const Icon(Icons.settings_outlined)),
                PopupMenuButton<String>(
                    enabled: !busy,
                    onSelected: action,
                    itemBuilder: (_) => [
                          if (isBlog)
                            const PopupMenuItem(
                                value: 'theme', child: Text('切换博客主题')),
                          if (doc['Live'] != '')
                            const PopupMenuItem(
                                value: 'unpublish', child: Text('下线')),
                          if (doc['Previous'] != '')
                            const PopupMenuItem(
                                value: 'rollback', child: Text('恢复发布版本')),
                          PopupMenuItem(
                              value: 'delete',
                              child: Text(isBlog ? '删除博客' : '删除文档')),
                        ]),
              ]),
          body: Column(children: [
            SizedBox(
              height: 2,
              child: busy || saving
                  ? const LinearProgressIndicator(minHeight: 2)
                  : const SizedBox.shrink(),
            ),
            if (error != null)
              ListTile(
                  title: Text(error!),
                  trailing:
                      TextButton(onPressed: save, child: const Text('重新保存'))),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16),
              child: Wrap(
                  spacing: 10,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    SizedBox(
                        width: 198,
                        child: DropdownButton<int>(
                            isExpanded: true,
                            value: pageIndex,
                            onChanged: (value) {
                              if (value != null) selectPage(value);
                            },
                            items: [
                              for (var i = 0; i < pages.length; i++)
                                DropdownMenuItem(
                                    value: i,
                                    child: Text(pages[i]['Title'] as String,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis))
                            ])),
                    IconButton(
                        onPressed: () => editPage(true),
                        tooltip: isBlog ? '添加文章' : '添加页面',
                        icon: const Icon(Icons.note_add_outlined)),
                    IconButton(
                        onPressed: () => editPage(false),
                        tooltip: isBlog ? '编辑文章信息或个人介绍' : '修改页面标题',
                        icon: const Icon(Icons.edit_outlined)),
                    if (pageIndex > 0)
                      IconButton(
                          onPressed: deletePage,
                          tooltip: isBlog ? '删除文章' : '删除页面',
                          icon: const Icon(Icons.delete_outline)),
                    if (!isBlog && pageIndex > 0)
                      FilterChip(
                          label: const Text('加入导航'),
                          selected: page['Nav'] == true,
                          onSelected: (selected) =>
                              change(() => page['Nav'] = selected)),
                    if (!isBlog && pageIndex > 1)
                      IconButton(
                          onPressed: () => movePage(-1),
                          tooltip: '在侧栏中上移',
                          icon: const Icon(Icons.arrow_upward)),
                    if (!isBlog &&
                        pageIndex > 0 &&
                        pageIndex < pages.length - 1)
                      IconButton(
                          onPressed: () => movePage(1),
                          tooltip: '在侧栏中下移',
                          icon: const Icon(Icons.arrow_downward)),
                    siteStatus(doc['Status'] as String),
                    if (doc['Live'] != '')
                      IconButton(
                          onPressed: () =>
                              Clipboard.setData(ClipboardData(text: link)),
                          tooltip: '复制公开链接',
                          icon: const Icon(Icons.link)),
                    td.TButton(
                        colorPreset: td.TButtonColorPreset.primary,
                        onPressed: busy ||
                                saving ||
                                doc['Status'] == 'queued' ||
                                doc['Status'] == 'building'
                            ? null
                            : () => action('publish'),
                        child: const Text('发布')),
                  ]),
            ),
            formatToolbar(),
            const Divider(),
            Expanded(child: LayoutBuilder(builder: (context, size) {
              if (size.maxWidth >= 1100) {
                return Row(children: [
                  Expanded(
                      child: Row(children: [
                    Expanded(child: editing()),
                    const VerticalDivider(width: 1),
                    Expanded(child: rendered()),
                  ])),
                  const VerticalDivider(width: 1),
                  fileAndProperties(),
                ]);
              }
              if (size.maxWidth >= 760) {
                return Row(children: [
                  Expanded(child: editing()),
                  const VerticalDivider(width: 1),
                  Expanded(child: rendered()),
                ]);
              }
              return Column(children: [
                TextButton(
                    onPressed: () => setState(() => preview = !preview),
                    child: Text(preview ? '返回编辑' : '预览')),
                Expanded(child: preview ? rendered() : editing()),
              ]);
            })),
          ]),
        ),
      );
}
