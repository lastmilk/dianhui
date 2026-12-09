part of 'main.dart';

class StaticHostingManager extends StatefulWidget {
  const StaticHostingManager(
      {super.key, required this.api, required this.username});
  final Api api;
  final String username;
  @override
  State<StaticHostingManager> createState() => _StaticHostingManagerState();
}

class _StaticHostingManagerState extends State<StaticHostingManager> {
  List<Json> sites = [];
  bool busy = true;
  String? error;

  String get origin {
    final uri = kIsWeb ? Uri.base : Uri.parse(Api.origin);
    return 'https://${widget.username}.nbs.red${uri.port == 443 ? '' : ':${uri.port}'}';
  }

  @override
  void initState() {
    super.initState();
    load();
  }

  Future<void> load() async {
    setState(() {
      busy = true;
      error = null;
    });
    try {
      sites =
          (await widget.api.call('GET', 'static-sites') as List).cast<Json>();
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<Uint8List?> pickZip() async {
    final pick = await FilePicker.platform.pickFiles(
        type: FileType.custom, allowedExtensions: ['zip'], withData: true);
    if (pick == null) return null;
    final file = pick.files.single;
    if (file.size > 32 * 1024 * 1024 || file.bytes == null)
      throw StateError('ZIP 包不能超过 32 MiB');
    return file.bytes;
  }

  Future<void> create() async {
    final values = await fields(context, '新建静态站点', [
      ('站点名称', ''),
      ('网址标识（小写字母、数字和连字符）', ''),
    ]);
    if (values == null ||
        values.first.trim().isEmpty ||
        values.last.trim().isEmpty) return;
    try {
      final data = await pickZip();
      if (data == null) return;
      setState(() {
        busy = true;
        error = null;
      });
      await widget.api.call('POST', 'static-sites', {
        'Name': values.first.trim(),
        'Slug': values.last.trim().toLowerCase(),
        'Archive': base64Encode(data),
      });
      await load();
    } catch (e) {
      if (mounted)
        setState(() {
          error = errorText(e);
          busy = false;
        });
    }
  }

  Future<void> replaceBundle(Json site) async {
    try {
      final data = await pickZip();
      if (data == null) return;
      setState(() {
        busy = true;
        error = null;
      });
      await widget.api.call('POST', 'static-sites/${site['ID']}/upload',
          {'Archive': base64Encode(data)});
      await load();
    } catch (e) {
      if (mounted)
        setState(() {
          error = errorText(e);
          busy = false;
        });
    }
  }

  Future<void> sourceDownload(Json site, bool enabled) async {
    try {
      await widget.api.call(
          'PUT', 'static-sites/${site['ID']}/source', {'Enabled': enabled});
      await load();
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  Future<void> phpRuntime(Json site, bool enabled) async {
    try {
      await widget.api
          .call('PUT', 'static-sites/${site['ID']}/php', {'Enabled': enabled});
      await load();
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  Future<void> editCode(Json site) async {
    await Navigator.of(context).push(MaterialPageRoute<void>(
        builder: (_) => StaticCodeEditorPage(
              api: widget.api,
              username: widget.username,
              site: site,
            )));
    if (mounted) await load();
  }

  Future<void> remove(Json site) async {
    if (!await confirm(context, '删除静态站点', '此操作会下线公开地址并删除该站点的所有版本文件。')) return;
    try {
      await widget.api.call('DELETE', 'static-sites/${site['ID']}');
      await load();
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  @override
  Widget build(BuildContext context) => ListView(
        padding: const EdgeInsets.all(24),
        children: [
          Wrap(
              alignment: WrapAlignment.spaceBetween,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                Text('静态网页托管',
                    style: Theme.of(context).textTheme.headlineMedium),
                FilledButton.icon(
                    onPressed: busy ? null : create,
                    icon: const Icon(Icons.upload_file),
                    label: const Text('上传 ZIP 并发布')),
              ]),
          const SizedBox(height: 8),
          const Text(
              'ZIP 根目录必须包含 index.html。支持 HTML、CSS、JavaScript、图片和字体；单包不超过 32 MiB，解压后不超过 128 MiB。'),
          if (error != null) errorMessage(context, error!),
          if (busy) const LinearProgressIndicator(),
          if (!busy && sites.isEmpty)
            const Card(
                child: Padding(
                    padding: EdgeInsets.all(24), child: Text('还没有静态站点'))),
          for (final site in sites)
            Card(
                child: Padding(
              padding: const EdgeInsets.all(12),
              child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    ListTile(
                      contentPadding: EdgeInsets.zero,
                      leading: const Icon(Icons.language),
                      title: Text(site['Name'] as String? ?? ''),
                      subtitle:
                          SelectableText('$origin/_sites/${site['Slug']}/'),
                      trailing: Wrap(children: [
                        IconButton(
                            tooltip: '在线编辑代码',
                            onPressed: busy ? null : () => editCode(site),
                            icon: const Icon(Icons.code)),
                        IconButton(
                            tooltip: '更新站点文件',
                            onPressed: busy ? null : () => replaceBundle(site),
                            icon: const Icon(Icons.upload_outlined)),
                        IconButton(
                            tooltip: '删除站点',
                            onPressed: busy ? null : () => remove(site),
                            icon: const Icon(Icons.delete_outline)),
                      ]),
                    ),
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      value: site['PHPEnabled'] == true,
                      title: const Text('会员 PHP（受限运行）'),
                      subtitle: const Text(
                          '仅有效会员可启用。无网络、只读文件系统、禁用命令执行函数；完整 PHP 环境请联系客服。'),
                      onChanged:
                          busy ? null : (enabled) => phpRuntime(site, enabled),
                    ),
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      value: site['AllowSourceDownload'] == true,
                      title: const Text('允许访客下载 ZIP 源码包'),
                      subtitle: const Text('启用后，公开源码包下载地址会随站点一同开放。'),
                      onChanged: busy
                          ? null
                          : (enabled) => sourceDownload(site, enabled),
                    ),
                    if (site['AllowSourceDownload'] == true)
                      SelectableText(
                          '$origin/_sites/${site['Slug']}/_source.zip'),
                    Text(
                        '当前版本：${site['LiveRev'] ?? ''} · ${((site['Bytes'] as num?)?.toInt() ?? 0) ~/ 1024} KiB'),
                  ]),
            )),
        ],
      );
}

class StaticCodeEditorPage extends StatefulWidget {
  const StaticCodeEditorPage({
    super.key,
    required this.api,
    required this.username,
    required this.site,
  });
  final Api api;
  final String username;
  final Json site;

  @override
  State<StaticCodeEditorPage> createState() => _StaticCodeEditorPageState();
}

class _StaticCodeEditorPageState extends State<StaticCodeEditorPage> {
  List<Json> files = [];
  CodeController? controller;
  String? currentPath;
  String? error;
  bool busy = false;
  bool saving = false;
  bool dirty = false;
  Timer? saveTimer;

  String get siteId => widget.site['ID'] as String;
  String get siteSlug => widget.site['Slug'] as String;
  String get siteName => widget.site['Name'] as String? ?? siteSlug;

  @override
  void initState() {
    super.initState();
    loadFiles();
  }

  @override
  void dispose() {
    saveTimer?.cancel();
    controller?.removeListener(changed);
    controller?.dispose();
    super.dispose();
  }

  dynamic languageFor(String file) {
    final ext = file.split('.').last.toLowerCase();
    return switch (ext) {
      'html' || 'htm' || 'svg' => hl_xml.xml,
      'css' => hl_css.css,
      'js' || 'mjs' || 'cjs' || 'ts' => hl_js.javascript,
      'json' || 'webmanifest' => hl_json.json,
      'md' || 'mdx' => hl_markdown.markdown,
      'php' => hl_php.php,
      'yaml' || 'yml' => hl_yaml.yaml,
      'sh' => hl_bash.bash,
      _ => hl_text.plaintext,
    };
  }

  void changed() {
    if (!dirty && mounted) setState(() => dirty = true);
    saveTimer?.cancel();
    saveTimer = Timer(const Duration(milliseconds: 1400), saveFile);
  }

  Future<void> loadFiles({String? openPath}) async {
    setState(() {
      busy = true;
      error = null;
    });
    try {
      final result =
          await widget.api.call('GET', 'static-sites/$siteId/files') as Json;
      files = (result['Files'] as List).cast<Json>();
      final selected = openPath ??
          currentPath ??
          (files.any((file) => file['Path'] == 'index.html')
              ? 'index.html'
              : files.isNotEmpty
                  ? files.first['Path'] as String
                  : null);
      if (selected != null && files.any((file) => file['Path'] == selected)) {
        await openFile(selected, force: true);
      }
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<bool> confirmDiscard() async {
    if (!dirty) return true;
    return await showDialog<bool>(
            context: context,
            builder: (context) => AlertDialog(
                  title: const Text('放弃未保存的修改？'),
                  content: const Text('当前文件有尚未保存的更改。'),
                  actions: [
                    TextButton(
                        onPressed: () => Navigator.pop(context, false),
                        child: const Text('继续编辑')),
                    FilledButton(
                        onPressed: () => Navigator.pop(context, true),
                        child: const Text('放弃修改')),
                  ],
                )) ??
        false;
  }

  Future<void> openFile(String file, {bool force = false}) async {
    if (!force && file == currentPath) return;
    if (!force && !await confirmDiscard()) return;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      final result = await widget.api.call('GET',
              'static-sites/$siteId/file?path=${Uri.encodeQueryComponent(file)}')
          as Json;
      controller?.removeListener(changed);
      controller?.dispose();
      currentPath = result['Path'] as String;
      controller = CodeController(
          text: result['Content'] as String,
          language: languageFor(currentPath!));
      controller!.addListener(changed);
      dirty = false;
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> saveFile() async {
    final code = controller;
    final path = currentPath;
    if (saving || !dirty || code == null || path == null) return;
    setState(() => saving = true);
    try {
      await widget.api.call('PUT', 'static-sites/$siteId/file', {
        'Path': path,
        'Content': code.fullText,
      });
      dirty = false;
      error = null;
      await loadFiles(openPath: path);
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => saving = false);
  }

  Future<void> createFile() async {
    final input = await fields(context, '新建文件', [
      ('文件路径，例如 assets/site.css', ''),
    ]);
    if (input == null || input.first.trim().isEmpty) return;
    final path = input.first.trim().replaceAll('\\', '/');
    try {
      await widget.api.call('PUT', 'static-sites/$siteId/file', {
        'Path': path,
        'Content': '',
      });
      await loadFiles(openPath: path);
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  Future<void> deleteFile() async {
    final path = currentPath;
    if (path == null || path == 'index.html') return;
    if (!await confirm(context, '删除文件', '确定删除 $path 吗？') || !mounted) return;
    try {
      await widget.api
          .call('DELETE', 'static-sites/$siteId/file', {'Path': path});
      controller?.removeListener(changed);
      controller?.dispose();
      controller = null;
      currentPath = null;
      dirty = false;
      await loadFiles();
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  Future<void> preview() async {
    final segments = ['_sites', siteSlug];
    if (currentPath != null && currentPath!.isNotEmpty) {
      segments.addAll(currentPath!.split('/'));
    }
    final port = Uri.base.port;
    final url = Uri(
      scheme: 'https',
      host: '${widget.username}.nbs.red',
      port: port == 443 ? null : port,
      pathSegments: segments,
    );
    await Clipboard.setData(ClipboardData(text: url.toString()));
    if (await canLaunchUrl(url)) {
      await launchUrl(url, mode: LaunchMode.externalApplication);
    } else if (mounted) {
      ScaffoldMessenger.of(context)
          .showSnackBar(const SnackBar(content: Text('预览地址已复制到剪贴板')));
    }
  }

  Widget fileTree() => Column(
        children: [
          ListTile(
            dense: true,
            title: const Text('网站文件'),
            trailing: IconButton(
                tooltip: '新建文件',
                onPressed: busy ? null : createFile,
                icon: const Icon(Icons.note_add_outlined)),
          ),
          const Divider(height: 1),
          Expanded(
              child: ListView.builder(
            itemCount: files.length,
            itemBuilder: (context, index) {
              final file = files[index];
              final path = file['Path'] as String;
              return ListTile(
                dense: true,
                selected: currentPath == path,
                leading: Icon(path.endsWith('.html')
                    ? Icons.html
                    : path.endsWith('.css')
                        ? Icons.palette_outlined
                        : Icons.code),
                title: Text(path, maxLines: 1, overflow: TextOverflow.ellipsis),
                subtitle: Text(
                    '${((file['Bytes'] as num).toInt() / 1024).toStringAsFixed(1)} KiB'),
                onTap: busy ? null : () => openFile(path),
              );
            },
          )),
        ],
      );

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(
          title: Text('$siteName · ${currentPath ?? '代码编辑器'}'),
          actions: [
            if (dirty)
              const Padding(
                  padding: EdgeInsets.symmetric(horizontal: 6),
                  child: Center(child: Text('未保存'))),
            if (saving)
              const Padding(
                  padding: EdgeInsets.symmetric(horizontal: 8),
                  child: Center(
                      child: SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2)))),
            IconButton(
                tooltip: '保存',
                onPressed: dirty && !saving ? saveFile : null,
                icon: const Icon(Icons.save_outlined)),
            IconButton(
                tooltip: '在浏览器预览',
                onPressed: currentPath == null ? null : preview,
                icon: const Icon(Icons.open_in_new)),
            if (currentPath != null && currentPath != 'index.html')
              IconButton(
                  tooltip: '删除文件',
                  onPressed: deleteFile,
                  icon: const Icon(Icons.delete_outline)),
            if (MediaQuery.sizeOf(context).width < 760)
              PopupMenuButton<String>(
                tooltip: '文件列表',
                icon: const Icon(Icons.folder_outlined),
                onSelected: (path) => openFile(path),
                itemBuilder: (_) => [
                  for (final file in files)
                    PopupMenuItem<String>(
                        value: file['Path'] as String,
                        child: Text(file['Path'] as String)),
                ],
              ),
          ],
        ),
        body: Column(children: [
          if (error != null) errorMessage(context, error!),
          if (busy) const LinearProgressIndicator(minHeight: 2),
          Expanded(
            child: Row(children: [
              if (MediaQuery.sizeOf(context).width >= 760)
                SizedBox(width: 280, child: fileTree()),
              const VerticalDivider(width: 1),
              Expanded(
                  child: controller == null
                      ? const Center(child: Text('从文件列表打开一个文件'))
                      : CodeTheme(
                          data: CodeThemeData(styles: githubTheme),
                          child: CodeField(
                            controller: controller!,
                            expands: true,
                            wrap: false,
                            textStyle: const TextStyle(
                                fontFamily: 'monospace', fontSize: 13),
                            padding: const EdgeInsets.all(16),
                          ),
                        )),
            ]),
          ),
        ]),
      );
}
