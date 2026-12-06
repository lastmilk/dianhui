part of 'main.dart';

const blogThemes = {
  'mizuki': ('Mizuki', '双栏布局与卡片化文章展示'),
  'fuwari': ('Fuwari', '柔和配色与轻量文章列表'),
  'astropaper': ('AstroPaper', '强调内容与阅读层级的排版'),
  'anzhiyu': ('AnZhiYU', '卡片布局与个人品牌展示'),
  'papermod': ('PaperMod', '简洁的文章列表与归档'),
};

class LabeledInput extends StatelessWidget {
  const LabeledInput({
    super.key,
    required this.label,
    this.controller,
    this.initialValue,
    this.onChanged,
    this.password = false,
    this.inputType = TextInputType.text,
    this.maxLines = 1,
  });

  final String label;
  final TextEditingController? controller;
  final String? initialValue;
  final ValueChanged<String>? onChanged;
  final bool password;
  final TextInputType inputType;
  final int maxLines;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.only(bottom: 14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(label, style: Theme.of(context).textTheme.labelLarge),
            const SizedBox(height: 6),
            Semantics(
              label: label,
              child: td.TInput(
                controller: controller,
                initialValue: initialValue,
                onChanged: onChanged,
                hintText: label,
                inputType: inputType,
                obscureText: password,
                showPasswordToggle: password,
                maxLines: maxLines,
              ),
            ),
          ],
        ),
      );
}

class PersonalCenter extends StatefulWidget {
  const PersonalCenter({super.key, required this.api, required this.username});
  final Api api;
  final String username;
  @override
  State<PersonalCenter> createState() => _PersonalCenterState();
}

class _PersonalCenterState extends State<PersonalCenter> {
  Json me = {};
  Json git = {};
  Json mcp = {};
  List<Json> documents = [];
  List<Json> notices = [];
  final scopes = <String, bool>{};
  bool busy = true;
  String? error;
  String? oneTimeSecret;

  @override
  void initState() { super.initState(); load(); }

  Future<void> load() async {
    setState(() { busy = true; error = null; });
    try {
      me = await widget.api.call('GET', 'me') as Json;
      git = await widget.api.call('GET', 'git/credentials') as Json;
      mcp = await widget.api.call('GET', 'mcp/token') as Json;
      documents = (await widget.api.call('GET', 'documents') as List).cast<Json>();
      notices = ((await widget.api.call('GET', 'notices') as List?) ?? []).cast<Json>();
      scopes.clear();
      for (final project in git['Projects'] as List? ?? []) {
        final item = project as Json;
        scopes[item['Slug'] as String] = item['Read'] == true || item['Write'] == true;
      }
      for (final item in documents) { scopes.putIfAbsent(item['Slug'] as String, () => true); }
    } catch (e) { error = errorText(e); }
    if (mounted) setState(() => busy = false);
  }

  Future<void> saveGit() async {
    setState(() { busy = true; error = null; oneTimeSecret = null; });
    try {
      final selected = <String, Json>{};
      for (final e in scopes.entries) { if (e.value) selected[e.key] = {'Read': true, 'Write': true}; }
      final result = await widget.api.call('POST', 'git/credentials', {'Scopes': selected}) as Json;
      oneTimeSecret = result['Password'] as String;
      await load();
      if (mounted) await showDialog<void>(context: context, builder: (_) => AlertDialog(
        title: const Text('Git 专用账户已创建'),
        content: SelectableText('用户名：${result['Username']}\n密码（仅显示一次）：$oneTimeSecret\n\n克隆地址：${git['Endpoint']}/<项目地址>.git\n\n请立即复制密码并存入密码管理器。邮箱登录密码的 Git 兼容访问已关闭。'),
        actions: [TextButton(onPressed: () { Clipboard.setData(ClipboardData(text: '$oneTimeSecret')); Navigator.pop(context); }, child: const Text('复制密码')), TextButton(onPressed: () => Navigator.pop(context), child: const Text('关闭'))],
      ));
    } catch (e) { error = errorText(e); }
    if (mounted) setState(() => busy = false);
  }

  Future<void> rotateMcp() async {
    setState(() { busy = true; error = null; });
    try {
      final result = await widget.api.call('POST', 'mcp/token') as Json;
      mcp = result;
      oneTimeSecret = result['Secret'] as String;
      if (mounted) await showDialog<void>(context: context, builder: (_) => AlertDialog(
        title: const Text('MCP 访问令牌'),
        content: SelectableText('服务地址：${result['Endpoint']}\n\nBearer Token（仅显示一次）：\n$oneTimeSecret\n\n此令牌可管理并发布你的项目，请妥善保管。'),
        actions: [TextButton(onPressed: () { Clipboard.setData(ClipboardData(text: oneTimeSecret!)); Navigator.pop(context); }, child: const Text('复制令牌')), TextButton(onPressed: () => Navigator.pop(context), child: const Text('关闭'))],
      ));
      await load();
    } catch (e) { error = errorText(e); }
    if (mounted) setState(() => busy = false);
  }

  Future<void> signSafetyPledge() async {
    final accepted = await showDialog<bool>(context: context, builder: (_) => AlertDialog(
      title: const Text('安全使用保证书'),
      content: const SingleChildScrollView(child: Text('我承诺仅上传合法且拥有使用权的内容，不上传恶意代码、挖矿程序、钓鱼页面、恶意重定向、凭据窃取或攻击脚本；不利用点汇文档服务危害他人或规避平台安全措施。我理解违反承诺可能导致网站下线及发布权限冻结。保证书版本：2026-12-07。')),
      actions: [TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('暂不签署')), FilledButton(onPressed: () => Navigator.pop(context, true), child: const Text('我已阅读并签署'))],
    ));
    if (accepted != true) return;
    try { await widget.api.call('POST', 'me/attest', {'Accepted': true, 'Version': '2026-12-07'}); await load(); }
    catch (e) { setState(() => error = errorText(e)); }
  }

  Widget gitTab() => ListView(padding: const EdgeInsets.all(20), children: [
    const Text('通过标准 Git over HTTPS 克隆、拉取和推送 Markdown 源码。推送会触发扫描和配额检查；发布仍由点汇的隔离构建服务完成。'),
    const SizedBox(height: 12),
    if (me['LegacyGitAccess'] == true && git['Configured'] != true)
      Card(color: const Color(0xfffff4df), child: const Padding(padding: EdgeInsets.all(14), child: Text('安全提醒：当前兼容使用邮箱前缀和账户密码，并拥有完整 Git 权限。创建专用账户后会关闭旧方式。'))),
    Text('Git 用户名：${git['Username'] ?? '尚未设置'}'),
    const SizedBox(height: 8),
    for (final project in documents) CheckboxListTile(
      value: scopes[project['Slug']] ?? false,
      onChanged: busy ? null : (value) => setState(() => scopes[project['Slug'] as String] = value ?? false),
      title: Text(project['Draft']['Title'] as String), subtitle: Text('${git['Endpoint'] ?? ''}/${project['Slug']}.git'),
      controlAffinity: ListTileControlAffinity.leading,
    ),
    FilledButton.icon(onPressed: busy || scopes.values.every((v) => !v) ? null : saveGit, icon: const Icon(Icons.key), label: Text(git['Configured'] == true ? '更新账户与项目权限' : '生成专用 Git 账户')),
    if (git['Configured'] == true) TextButton(onPressed: () async { await widget.api.call('DELETE','git/credentials'); await load(); }, child: const Text('撤销 Git 凭据（旧式登录不会恢复）')),
  ]);

  Widget mcpTab() => ListView(padding: const EdgeInsets.all(20), children: [
    const Text('连接兼容 MCP Streamable HTTP 的 AI 客户端。AI 可创建草稿、读取和修改 Markdown 页面，并将项目送入受限发布队列。'),
    const SizedBox(height: 16), SelectableText('端点：${mcp['Endpoint'] ?? ''}\n协议：2025-11-25\n令牌：${mcp['Configured'] == true ? '••••••••${mcp['Hint'] ?? ''}' : '未创建'}'),
    const SizedBox(height: 12), FilledButton.icon(onPressed: busy ? null : rotateMcp, icon: const Icon(Icons.auto_awesome), label: Text(mcp['Configured'] == true ? '轮换 MCP 令牌' : '生成 MCP 令牌')),
    if (mcp['Configured'] == true) TextButton(onPressed: () async { await widget.api.call('DELETE','mcp/token'); await load(); }, child: const Text('撤销令牌')),
  ]);

  Widget noticesTab() => ListView(padding: const EdgeInsets.all(16), children: [
    Card(child: ListTile(leading: const Icon(Icons.storage_outlined), title: const Text('账户存储空间'), subtitle: Text('${((me['UsedBytes'] as num? ?? 0) / (1024 * 1024)).toStringAsFixed(1)} MiB / ${((me['QuotaBytes'] as num? ?? 0) / (1024 * 1024)).toStringAsFixed(0)} MiB'))),
    Card(child: ListTile(leading: const Icon(Icons.shield_outlined), title: Text('近 30 天安全警告：${me['WarningCount30Days'] ?? 0} / 3'), subtitle: const Text('风险源文件会被拦截并下线；累计 3 次将下线全部站点并冻结发布 7 天。'))),
    if (me['AttestationRequired'] == true) Card(color: const Color(0xfffff4df), child: ListTile(title: const Text('需要签署安全保证书'), subtitle: const Text('签署后若仍在 7 日冻结期内，请等待冻结结束再发布。'), trailing: TextButton(onPressed: signSafetyPledge, child: const Text('阅读并签署')))),
    if ((me['SuspendedUntil'] as String? ?? '').isNotEmpty) ListTile(title: const Text('发布权限冻结'), subtitle: Text('截至 ${me['SuspendedUntil']}')),
    for (final notice in notices.reversed) Card(child: ListTile(leading: Icon(notice['Read'] == true ? Icons.mark_email_read_outlined : Icons.mark_email_unread_outlined), title: Text(notice['Kind'] as String), subtitle: Text('${notice['Message']}\n${notice['CreatedAt']}'), onTap: () async { await widget.api.call('POST','notices/${notice['ID']}/read'); await load(); })),
  ]);

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('个人中心'), actions: [IconButton(onPressed: busy ? null : load, icon: const Icon(Icons.refresh))]),
    body: busy ? const Center(child: CircularProgressIndicator()) : Column(children: [
      if (error != null) ListTile(title: Text(error!), trailing: IconButton(onPressed: load, icon: const Icon(Icons.refresh))),
      ListTile(leading: const Icon(Icons.person_outline), title: Text(widget.username), subtitle: const Text('账户与安全设置')),
      Expanded(child: DefaultTabController(length: 3, child: Column(children: [const TabBar(tabs: [Tab(text: '通知与配额'), Tab(text: 'Git 源码'), Tab(text: 'MCP / AI')]), Expanded(child: TabBarView(children: [noticesTab(), gitTab(), mcpTab()]))]))),
    ]),
  );
}

Widget siteStatus(String status) => td.TTag(
      statuses[status] ?? status,
      variant: td.TTagVariant.light,
      colorPreset: switch (status) {
        'published' => td.TTagColorPreset.success,
        'failed' => td.TTagColorPreset.danger,
        'building' || 'queued' => td.TTagColorPreset.primary,
        _ => td.TTagColorPreset.defaultTheme,
      },
    );

Future<String?> pickBlogTheme(BuildContext context) => showDialog<String>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('选择博客主题'),
        content: SizedBox(
          width: 520,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                for (final theme in blogThemes.entries)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: ListTile(
                      leading: const Icon(Icons.brush_outlined),
                      title: Text(theme.value.$1),
                      subtitle: Text(theme.value.$2),
                      trailing: const Icon(Icons.chevron_right),
                      tileColor: const Color(0xfff2f5fa),
                      shape: RoundedRectangleBorder(
                          borderRadius: BorderRadius.circular(8)),
                      onTap: () => Navigator.pop(context, theme.key),
                    ),
                  ),
              ],
            ),
          ),
        ),
        actions: [
          td.TButton(
            variant: td.TButtonVariant.text,
            onPressed: () => Navigator.pop(context),
            child: const Text('取消'),
          ),
        ],
      ),
    );

class WorkspaceView extends StatelessWidget {
  const WorkspaceView({super.key, required this.state});
  final _WorkspaceState state;

  @override
  Widget build(BuildContext context) {
    if (state.user == null) return signIn(context);
    return LayoutBuilder(
      builder: (context, bounds) {
        final wide = bounds.maxWidth >= 940;
        return Scaffold(
          appBar: AppBar(
            title: const Text('点汇工作台',
                style: TextStyle(fontWeight: FontWeight.w700)),
            actions: [
              IconButton(
                tooltip: '个人中心',
                onPressed: state.openPersonalCenter,
                icon: const Icon(Icons.account_circle_outlined),
              ),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 14),
                child: PopupMenuButton<bool>(
                  tooltip: '账户设置',
                  onSelected: state.endSession,
                  itemBuilder: (_) => const [
                    PopupMenuItem(value: false, child: Text('退出登录')),
                    PopupMenuItem(value: true, child: Text('删除账户')),
                  ],
                  child: td.TTag(state.user!, variant: td.TTagVariant.light),
                ),
              ),
            ],
          ),
          body: Row(
            children: [
              if (wide)
                Container(
                  width: 210,
                  color: Colors.white,
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      for (var i = 0; i < labels.length; i++)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 8),
                          child: navigation(i),
                        ),
                    ],
                  ),
                ),
              Expanded(
                child: Center(
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 1200),
                    child: projects(context, wide),
                  ),
                ),
              ),
            ],
          ),
        );
      },
    );
  }

  static const labels = ['全部站点', '文档站', '个人博客'];
  static const icons = [
    Icons.space_dashboard_outlined,
    Icons.description_outlined,
    Icons.auto_stories_outlined
  ];

  Widget navigation(int i) => td.TButton(
        variant: state.selection == i
            ? td.TButtonVariant.fill
            : td.TButtonVariant.text,
        colorPreset: state.selection == i
            ? td.TButtonColorPreset.light
            : td.TButtonColorPreset.defaultTheme,
        icon: Icon(icons[i], size: 18),
        onPressed: () => state.setSelection(i),
        child: Text(labels[i]),
      );

  Widget signIn(BuildContext context) => Scaffold(
        body: SafeArea(
          child: LayoutBuilder(
            builder: (context, size) {
              final wide = size.maxWidth > 860;
              return Row(
                children: [
                  if (wide)
                    Expanded(
                      child: Container(
                        height: double.infinity,
                        decoration: const BoxDecoration(
                          gradient: LinearGradient(
                            colors: [Color(0xff102447), Color(0xff0756d4)],
                            begin: Alignment.bottomLeft,
                            end: Alignment.topRight,
                          ),
                        ),
                        alignment: Alignment.centerLeft,
                        padding: const EdgeInsets.symmetric(horizontal: 56),
                        child: const Column(
                          mainAxisSize: MainAxisSize.min,
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Icon(Icons.layers_outlined,
                                size: 48, color: Colors.white),
                            SizedBox(height: 20),
                            Text('点汇工作台',
                                style: TextStyle(
                                    fontSize: 41,
                                    fontWeight: FontWeight.w800,
                                    color: Colors.white)),
                            SizedBox(height: 12),
                            Text('编写、管理和发布文档站和个人博客。',
                                style: TextStyle(
                                    fontSize: 17, color: Color(0xffd7e6ff))),
                          ],
                        ),
                      ),
                    ),
                  Expanded(
                    child: Center(
                      child: ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 465),
                        child: SingleChildScrollView(
                          padding: const EdgeInsets.all(24),
                          child: Card(
                            color: Colors.white,
                            elevation: 0,
                            child: Padding(
                              padding: const EdgeInsets.all(25),
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.stretch,
                                children: [
                                  Text(state.registering ? '创建点汇账户' : '登录点汇工作台',
                                      style: Theme.of(context)
                                          .textTheme
                                          .headlineSmall
                                          ?.copyWith(
                                              fontWeight: FontWeight.w700)),
                                  const SizedBox(height: 22),
                                  if (state.busy)
                                    const LinearProgressIndicator(),
                                  if (state.error != null)
                                    errorMessage(context, state.error!),
                                  LabeledInput(
                                      label: '邮箱',
                                      controller: state.email,
                                      inputType: TextInputType.emailAddress),
                                  LabeledInput(
                                      label: '密码',
                                      controller: state.password,
                                      password: true),
                                  if (state.registering) ...[
                                    LabeledInput(
                                        label: '用户名',
                                        controller: state.username),
                                    LabeledInput(
                                        label: '邀请码（选填）',
                                        controller: state.invite),
                                    const Padding(
                                      padding: EdgeInsets.only(bottom: 16),
                                      child: Text(
                                          '直接注册可同时部署 3 个站点。持邀请码注册可部署不限数量的站点。'),
                                    ),
                                  ],
                                  td.TButton(
                                    colorPreset: td.TButtonColorPreset.primary,
                                    size: td.TButtonSize.large,
                                    onPressed:
                                        state.busy ? null : state.authenticate,
                                    child:
                                        Text(state.registering ? '创建账户' : '登录'),
                                  ),
                                  td.TButton(
                                    variant: td.TButtonVariant.text,
                                    onPressed:
                                        state.busy ? null : state.switchAuth,
                                    child: Text(state.registering
                                        ? '已有账户，返回登录'
                                        : '注册账户'),
                                  ),
                                ],
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                ],
              );
            },
          ),
        ),
      );

  Widget projects(BuildContext context, bool wide) {
    final list = state.documents.where((doc) => switch (state.selection) {
          1 => doc['Slug'] != '_blog',
          2 => doc['Slug'] == '_blog',
          _ => true,
        });
    final hasBlog = state.documents.any((doc) => doc['Slug'] == '_blog');
    return ListView(
      padding: EdgeInsets.all(wide ? 34 : 18),
      children: [
        if (!wide)
          Padding(
            padding: const EdgeInsets.only(bottom: 18),
            child: Wrap(spacing: 6, runSpacing: 6, children: [
              for (var i = 0; i < labels.length; i++) navigation(i)
            ]),
          ),
        Text(labels[state.selection],
            style: Theme.of(context)
                .textTheme
                .headlineMedium
                ?.copyWith(fontWeight: FontWeight.w700)),
        const SizedBox(height: 6),
        const Text('查看发布状态，或打开站点继续编辑。'),
        const SizedBox(height: 18),
        Wrap(
          spacing: 10,
          runSpacing: 10,
          children: [
            if (state.selection != 2)
              td.TButton(
                icon: const Icon(Icons.add),
                colorPreset: td.TButtonColorPreset.primary,
                onPressed: state.busy ? null : state.create,
                child: const Text('创建文档站'),
              ),
            if (state.selection != 1 && !hasBlog)
              td.TButton(
                icon: const Icon(Icons.auto_stories_outlined),
                variant: state.selection == 2
                    ? td.TButtonVariant.fill
                    : td.TButtonVariant.outline,
                colorPreset: td.TButtonColorPreset.primary,
                onPressed: state.busy ? null : state.createBlog,
                child: const Text('创建个人博客'),
              ),
          ],
        ),
        const SizedBox(height: 18),
        if (state.busy) const LinearProgressIndicator(),
        if (state.error != null) errorMessage(context, state.error!),
        if (!state.busy && list.isEmpty)
          Card(
            color: Colors.white,
            elevation: 0,
            child: Padding(
              padding: const EdgeInsets.all(32),
              child: Column(children: [
                const Icon(Icons.dashboard_customize_outlined,
                    size: 34, color: Color(0xff53678e)),
                const SizedBox(height: 10),
                Text(state.selection == 2 ? '还没有个人博客' : '还没有站点'),
              ]),
            ),
          ),
        for (final doc in list)
          Card(
            color: Colors.white,
            elevation: 0,
            margin: const EdgeInsets.only(bottom: 10),
            child: ListTile(
              minVerticalPadding: 14,
              leading: Icon(doc['Slug'] == '_blog'
                  ? Icons.auto_stories_outlined
                  : Icons.description_outlined),
              title: Text(doc['Draft']['Title'] as String,
                  maxLines: 1, overflow: TextOverflow.ellipsis),
              subtitle: Text(doc['Slug'] == '_blog'
                  ? '个人博客 · ${blogThemes[doc['Draft']['Theme']]?.$1 ?? ''}'
                  : '文档站 · /${doc['Slug']}/'),
              trailing: siteStatus(doc['Status'] as String),
              onTap: state.busy ? null : () => state.open(doc),
            ),
          ),
      ],
    );
  }
}

Widget errorMessage(BuildContext context, String message) => Padding(
      padding: const EdgeInsets.symmetric(vertical: 10),
      child: Text(message,
          style: TextStyle(color: Theme.of(context).colorScheme.error)),
    );
