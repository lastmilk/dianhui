import 'dart:async';
import 'dart:convert';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart';
// Keep the SDK Material import for supported Flutter versions before 3.50.
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:tdesign_flutter/tdesign_flutter.dart' as td;

part 'workspace_ui.dart';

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
      case 'heading': out.add('## $text'); break;
      case 'list': out.add('- $text'); break;
      case 'tip': out.add('> $text'); break;
      case 'code': out.add('```\n$text\n```'); break;
      case 'table':
        final rows = text.split('\n').map((line) => line.split('\t')).toList();
        if (rows.isNotEmpty) {
          out.add('| ${rows.first.join(' | ')} |');
          out.add('| ${List.filled(rows.first.length, '---').join(' | ')} |');
          for (final row in rows.skip(1)) { out.add('| ${row.join(' | ')} |'); }
        }
        break;
      case 'link': out.add('[$text](${block['URL']})'); break;
      case 'image': out.add('![$text](${block['URL']})'); break;
      default: out.add(text);
    }
    out.add('');
  }
  return out.join('\n').trimRight();
}

List<Json> markdownToBlocks(String source) {
  final lines = source.replaceAll('\r\n', '\n').split('\n');
  final result = <Json>[];
  var code = false;
  final codeLines = <String>[];
  final paragraph = <String>[];
  void flush() {
    if (paragraph.isNotEmpty) {
      result.add({'Kind': 'paragraph', 'Text': paragraph.join('\n'), 'URL': ''});
      paragraph.clear();
    }
  }
  for (final line in lines) {
    if (line.startsWith('```')) {
      flush();
      if (code) { result.add({'Kind': 'code', 'Text': codeLines.join('\n'), 'URL': ''}); codeLines.clear(); }
      code = !code;
    } else if (code) {
      codeLines.add(line);
    } else if (line.trim().isEmpty) {
      flush();
    } else if (RegExp(r'^#{1,3} ').hasMatch(line)) {
      flush(); result.add({'Kind': 'heading', 'Text': line.replaceFirst(RegExp(r'^#{1,3} '), ''), 'URL': ''});
    } else if (line.startsWith('- ') || line.startsWith('* ')) {
      flush(); result.add({'Kind': 'list', 'Text': line.substring(2), 'URL': ''});
    } else if (line.startsWith('> ')) {
      flush(); result.add({'Kind': 'tip', 'Text': line.substring(2), 'URL': ''});
    } else {
      paragraph.add(line);
    }
  }
  flush();
  if (code) result.add({'Kind': 'code', 'Text': codeLines.join('\n'), 'URL': ''});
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
  final invite = TextEditingController();
  String? user;
  String? error;
  bool busy = true;
  bool registering = false;
  int selection = 0;
  List<Json> documents = [];

  @override
  void initState() {
    super.initState();
    restore();
  }

  @override
  void dispose() {
    for (final controller in [email, password, username, invite]) {
      controller.dispose();
    }
    super.dispose();
  }

  Future<void> restore() async {
    try {
      if (!kIsWeb) api.token = await Api.storage.read(key: 'session');
      final me = await api.call('GET', 'me') as Json;
      user = me['Username'] as String;
      await refresh();
    } catch (_) {
      // A new or expired session opens the sign-in form.
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> refresh() async {
    final result = await api.call('GET', 'documents') as List;
    documents = result.cast<Json>()
      ..sort((a, b) => (a['Slug'] as String).compareTo(b['Slug'] as String));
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

  Future<void> authenticate() => run(() async {
        final result =
            await api.call('POST', registering ? 'register' : 'login', {
          'Email': email.text,
          'Password': password.text,
          'Mobile': !kIsWeb,
          if (registering) 'Username': username.text,
          if (registering) 'Invite': invite.text,
        }) as Json;
        await api.setToken(result['Token'] as String?);
        password.clear();
        invite.clear();
        user = result['Username'] as String;
        await refresh();
      });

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

  Future<void> endSession(bool delete) async {
    if (delete && !await confirm(context, '删除账户', '公开站点将下线，账户与草稿将被删除。')) return;
    if (!mounted) return;
    await run(() async {
      await api.call(delete ? 'DELETE' : 'POST', delete ? 'me' : 'logout');
      await api.setToken(null);
      user = null;
      documents = [];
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
  final blockKeys = Expando<Key>();
  final uploaded = <String, Future<Uint8List>>{};
  List<Json> get pages => (draft['Pages'] as List).cast<Json>();
  Json get page => pages[pageIndex];
  List<Json> get blocks => (page['Blocks'] as List).cast<Json>();
  String get path => 'documents/${doc['Slug']}';
  bool get isBlog => (draft['Theme'] as String? ?? '').isNotEmpty;
  String get link {
    final management = kIsWeb ? Uri.base : Uri.parse(Api.origin);
    return Uri(
      scheme: 'https',
      host: '${widget.username}.nbs.red',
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
    super.dispose();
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
      final update = await widget.api
          .call('PUT', path, {'Version': version, 'Draft': snapshot}) as Json;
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
    final label = article ? '文章' : (isBlog ? '个人介绍' : '页面');
    final date = DateTime.now().toIso8601String().substring(0, 10);
    final input = await fields(context, adding ? '添加$label' : '编辑$label', [
      ('标题', adding ? '' : page['Title'] as String),
      if (adding) ('地址名称（小写字母、数字和连字符）', ''),
      if (article) ...[
        ('摘要', adding ? '' : page['Summary'] as String? ?? ''),
        ('发布日期（YYYY-MM-DD）', adding ? date : page['Date'] as String? ?? date),
        ('标签（使用逗号分隔）', adding ? '' : ((page['Tags'] as List?) ?? []).join('，')),
      ],
    ]);
    if (input == null || !mounted) return;
    change(() {
      final offset = adding ? 2 : 1;
      final values = <String, dynamic>{
        'Title': input[0],
        if (article) ...{
          'Summary': input[offset],
          'Date': input[offset + 1],
          'Tags': input[offset + 2]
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
  }

  Future<void> addBlock(String kind) async {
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
      change(() => (target['Blocks'] as List)
          .add({'Kind': 'asset', 'Text': image.name, 'URL': id}));
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    } finally {
      if (mounted) setState(() => busy = false);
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
              title: Text(page['Title'] as String, maxLines: 1, overflow: TextOverflow.ellipsis),
              subtitle: Text('${page['Date'] ?? ''} · ${(page['Tags'] as List? ?? []).join('、')}'),
              trailing: TextButton(onPressed: () => editPage(false), child: const Text('文章信息')),
            ),
          Expanded(
            child: TextFormField(
              key: ValueKey('markdown-$pageIndex'),
              initialValue: blocksToMarkdown(blocks),
              expands: true,
              maxLines: null,
              minLines: null,
              textAlignVertical: TextAlignVertical.top,
              style: const TextStyle(fontFamily: 'monospace', fontSize: 14, height: 1.6),
              decoration: const InputDecoration(
                hintText: '从这里开始编写。输入 # 标题、- 列表或普通段落…',
                border: InputBorder.none,
                contentPadding: EdgeInsets.all(20),
              ),
              onChanged: (value) => change(() => page['Blocks'] = markdownToBlocks(value)),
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
            Expanded(child: TabBarView(children: [
              Column(children: [
                Expanded(child: ListView.builder(
                  itemCount: pages.length,
                  itemBuilder: (context, index) => ListTile(
                    dense: true,
                    selected: pageIndex == index,
                    leading: Icon(isBlog && index > 0 ? Icons.article_outlined : Icons.description_outlined),
                    title: Text('${pages[index]['Slug']}.md', maxLines: 1, overflow: TextOverflow.ellipsis),
                    subtitle: Text(pages[index]['Title'] as String, maxLines: 1, overflow: TextOverflow.ellipsis),
                    onTap: () => setState(() => pageIndex = index),
                  ),
                )),
                TextButton.icon(onPressed: () => editPage(true), icon: const Icon(Icons.add), label: Text(isBlog ? '新增文章' : '新增页面')),
              ]),
              ListView(padding: const EdgeInsets.all(16), children: [
                const Text('网站默认文案', style: TextStyle(fontWeight: FontWeight.w700)),
                const SizedBox(height: 12),
                TextFormField(initialValue: draft['Title'] as String, decoration: const InputDecoration(labelText: '站点标题'), onChanged: (v) => change(() => draft['Title'] = v)),
                TextFormField(initialValue: draft['Description'] as String, maxLines: 3, decoration: const InputDecoration(labelText: '简介'), onChanged: (v) => change(() => draft['Description'] = v)),
                TextFormField(initialValue: draft['Banner'] as String? ?? '', decoration: const InputDecoration(labelText: '首图 Banner URL'), onChanged: (v) => change(() => draft['Banner'] = v)),
                TextFormField(initialValue: draft['Color'] as String, decoration: const InputDecoration(labelText: '主题色'), onChanged: (v) => change(() => draft['Color'] = v)),
                if (isBlog) Padding(padding: const EdgeInsets.only(top: 12), child: OutlinedButton.icon(onPressed: changeTheme, icon: const Icon(Icons.palette_outlined), label: Text('博客主题：${blogThemes[draft['Theme']]?.$1 ?? '切换'}'))),
                const Padding(padding: EdgeInsets.only(top: 12), child: Text('文案和主题属性会随草稿自动保存。')),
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
        return Text(text, style: Theme.of(context).textTheme.titleLarge);
      case 'list':
        return Text(text.split('\n').map((line) => '• $line').join('\n'));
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
      default:
        return SelectableText(text);
    }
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
            if (busy || saving) const LinearProgressIndicator(),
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
                              if (value != null)
                                setState(() => pageIndex = value);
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
            const Divider(),
            Expanded(child: LayoutBuilder(builder: (context, size) {
              if (size.maxWidth >= 840) {
                return Row(children: [
                  Expanded(child: Row(children: [
                    Expanded(child: editing()),
                    const VerticalDivider(width: 1),
                    Expanded(child: rendered()),
                  ])),
                  const VerticalDivider(width: 1),
                  fileAndProperties(),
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
