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

class UsageGuide extends StatefulWidget {
  const UsageGuide({super.key, required this.api, this.firstRun = false});
  final Api api;
  final bool firstRun;
  @override
  State<UsageGuide> createState() => _UsageGuideState();
}

class _UsageGuideState extends State<UsageGuide> {
  int page = 0;
  bool saving = false;
  static const guide = [
    ('创建内容', '在工作区创建文档站、个人博客或知识库。知识库可以加入分类、文章和标签。'),
    ('编辑与预览', '选择左侧文件开始写作。使用格式工具栏插入标题、列表、链接、图片、表格和代码块；属性面板可调整标题、简介与主题。'),
    ('历史版本', '编辑器的“历史版本”可预览历史草稿并恢复。恢复会生成新版本，不会自动覆盖已发布的网站。'),
    ('发布与协作', '发布者可以发布团队项目。工作区成员角色控制查看、编辑和发布权限；公开读者只能看到已发布内容。'),
  ];

  Future<void> finish() async {
    if (saving) return;
    setState(() => saving = true);
    try {
      if (widget.firstRun) await widget.api.call('POST', 'me/onboarding', {});
    } catch (_) {}
    if (mounted) Navigator.pop(context);
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(title: Text(widget.firstRun ? '欢迎使用点汇文档' : '使用指南')),
        body: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 720),
            child: Padding(
              padding: const EdgeInsets.all(24),
              child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    if (widget.firstRun)
                      const Text('几步完成第一次发布，也可以稍后从帮助入口重新查看。'),
                    const SizedBox(height: 18),
                    Expanded(
                        child: ListView(children: [
                      for (var i = 0; i < guide.length; i++)
                        Card(
                            child: ListTile(
                          leading: CircleAvatar(child: Text('${i + 1}')),
                          title: Text(guide[i].$1),
                          subtitle: Padding(
                              padding: const EdgeInsets.only(top: 6),
                              child: Text(guide[i].$2)),
                          selected: i == page,
                          onTap: () => setState(() => page = i),
                        )),
                      const Card(
                          child: Padding(
                              padding: EdgeInsets.all(18),
                              child: Text(
                                  '知识库使用建议：先创建分类，再为每篇文章填写标题、摘要和标签。公开发布后读者可以搜索已发布文章。'))),
                      const Card(
                          child: Padding(
                              padding: EdgeInsets.all(18),
                              child: Text(
                                  'Git 与 MCP：在个人中心为账户创建专用凭据；Git 权限可按项目配置，MCP 工具会遵循工作区和项目角色。'))),
                    ])),
                    Row(children: [
                      if (widget.firstRun)
                        TextButton(onPressed: finish, child: const Text('跳过')),
                      const Spacer(),
                      if (page > 0)
                        TextButton(
                            onPressed: () => setState(() => page--),
                            child: const Text('上一步')),
                      FilledButton(
                          onPressed: saving
                              ? null
                              : (page == guide.length - 1
                                  ? finish
                                  : () => setState(() => page++)),
                          child: Text(page == guide.length - 1 ? '完成' : '下一步')),
                    ]),
                  ]),
            ),
          ),
        ),
      );
}

class WorkspaceManager extends StatefulWidget {
  const WorkspaceManager(
      {super.key, required this.api, required this.username});
  final Api api;
  final String username;
  @override
  State<WorkspaceManager> createState() => _WorkspaceManagerState();
}

class _WorkspaceManagerState extends State<WorkspaceManager> {
  List<Json> workspaces = [];
  List<Json> projects = [];
  String? selected;
  bool busy = false;
  String? error;
  Json? get workspace {
    for (final item in workspaces) {
      if (item['ID'] == selected) return item;
    }
    return null;
  }

  String get myRole {
    for (final member
        in (workspace?['Members'] as List? ?? const []).cast<Json>()) {
      if (member['User'] == widget.username)
        return member['Role'] as String? ?? '';
    }
    return '';
  }

  bool get canManage => myRole == 'owner' || myRole == 'admin';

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
      workspaces =
          (await widget.api.call('GET', 'workspaces') as List).cast<Json>();
      projects =
          (await widget.api.call('GET', 'documents') as List).cast<Json>();
      if (!workspaces.any((w) => w['ID'] == selected))
        selected = workspaces.isEmpty ? null : workspaces.first['ID'] as String;
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> createWorkspace() async {
    final values = await fields(context, '创建团队工作区', [('工作区名称', '')]);
    if (values == null || values.first.trim().isEmpty) return;
    try {
      final created = await widget.api
          .call('POST', 'workspaces', {'Name': values.first.trim()}) as Json;
      selected = created['ID'] as String;
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> invite() async {
    if (workspace == null) return;
    final emailController = TextEditingController();
    var role = 'editor';
    final result = await showDialog<bool>(
        context: context,
        builder: (context) => StatefulBuilder(
            builder: (context, refresh) => AlertDialog(
                  title: const Text('邀请协作者'),
                  content: Column(mainAxisSize: MainAxisSize.min, children: [
                    TextField(
                        controller: emailController,
                        keyboardType: TextInputType.emailAddress,
                        decoration: const InputDecoration(labelText: '账户邮箱')),
                    DropdownButtonFormField<String>(
                        initialValue: role,
                        decoration: const InputDecoration(labelText: '工作区角色'),
                        items: const [
                          DropdownMenuItem(value: 'viewer', child: Text('只读者')),
                          DropdownMenuItem(value: 'editor', child: Text('编辑者')),
                          DropdownMenuItem(
                              value: 'publisher', child: Text('发布者'))
                        ],
                        onChanged: (v) => refresh(() => role = v ?? 'editor')),
                  ]),
                  actions: [
                    TextButton(
                        onPressed: () => Navigator.pop(context, false),
                        child: const Text('取消')),
                    FilledButton(
                        onPressed: () => Navigator.pop(context, true),
                        child: const Text('生成邀请'))
                  ],
                )));
    if (result != true) {
      emailController.dispose();
      return;
    }
    try {
      final created = await widget.api.call(
          'POST',
          'workspaces/$selected/invites',
          {'Email': emailController.text.trim(), 'Role': role}) as Json;
      if (mounted)
        await showDialog<void>(
            context: context,
            builder: (_) => AlertDialog(
                    title: const Text('邀请已生成'),
                    content: SelectableText(
                        '将以下邀请码发给受邀者。邀请绑定邮箱并在 48 小时后过期：\n\n${created['Code']}'),
                    actions: [
                      TextButton(
                          onPressed: () {
                            Clipboard.setData(
                                ClipboardData(text: created['Code'] as String));
                            Navigator.pop(context);
                          },
                          child: const Text('复制邀请码')),
                      FilledButton(
                          onPressed: () => Navigator.pop(context),
                          child: const Text('关闭'))
                    ]));
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
    emailController.dispose();
  }

  Future<void> acceptInvite() async {
    final values = await fields(context, '接受工作区邀请', [('邀请码', '')]);
    if (values == null || values.first.trim().isEmpty) return;
    try {
      await widget.api.call(
          'POST', 'workspace-invites/accept', {'Code': values.first.trim()});
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> removeMember(Json member) async {
    final name = member['User'] as String;
    if (!await confirm(context, '移除成员', '移除 $name 后，他将失去此工作区内容访问权限。')) return;
    try {
      await widget.api.call('DELETE', 'workspaces/$selected/members/$name');
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> changeRole(Json member) async {
    final name = member['User'] as String;
    final role = await showDialog<String>(
        context: context,
        builder: (context) =>
            SimpleDialog(title: Text('设置 $name 的角色'), children: [
              for (final item in const {
                'admin': '管理员',
                'publisher': '发布者',
                'editor': '编辑者',
                'viewer': '只读者'
              }.entries)
                SimpleDialogOption(
                    onPressed: () => Navigator.pop(context, item.key),
                    child: Text(item.value)),
            ]));
    if (role == null) return;
    try {
      await widget.api
          .call('PUT', 'workspaces/$selected/members/$name', {'Role': role});
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> projectPermissions(Json project) async {
    final owner = project['Owner'] as String? ?? widget.username;
    final slug = project['Slug'] as String;
    final roles = <Json>[];
    try {
      roles.addAll((await widget.api
              .call('GET', 'projects/$owner/$slug/permissions') as List)
          .cast<Json>());
    } catch (e) {
      setState(() => error = errorText(e));
      return;
    }
    if (!mounted) return;
    final person = TextEditingController();
    var role = 'viewer';
    await showDialog<void>(
        context: context,
        builder: (context) => StatefulBuilder(
            builder: (context, refresh) => AlertDialog(
                  title: Text('项目权限 · ${project['Draft']['Title']}'),
                  content: SizedBox(
                      width: 460,
                      child: Column(mainAxisSize: MainAxisSize.min, children: [
                        for (final item in roles)
                          ListTile(
                              title: Text(item['User'] as String),
                              subtitle: Text(item['Role'] as String),
                              trailing: IconButton(
                                  tooltip: '移除项目权限',
                                  icon: const Icon(Icons.remove_circle_outline),
                                  onPressed: () async {
                                    await widget.api.call(
                                        'PUT',
                                        'projects/$owner/$slug/permissions',
                                        {'User': item['User'], 'Role': ''});
                                    roles.remove(item);
                                    refresh(() {});
                                  })),
                        TextField(
                            controller: person,
                            decoration:
                                const InputDecoration(labelText: '成员用户名')),
                        DropdownButtonFormField<String>(
                            initialValue: role,
                            decoration:
                                const InputDecoration(labelText: '项目角色'),
                            items: const [
                              DropdownMenuItem(
                                  value: 'viewer', child: Text('只读者')),
                              DropdownMenuItem(
                                  value: 'editor', child: Text('编辑者')),
                              DropdownMenuItem(
                                  value: 'publisher', child: Text('发布者'))
                            ],
                            onChanged: (v) =>
                                refresh(() => role = v ?? 'viewer')),
                      ])),
                  actions: [
                    TextButton(
                        onPressed: () => Navigator.pop(context),
                        child: const Text('关闭')),
                    FilledButton(
                        onPressed: () async {
                          try {
                            await widget.api.call(
                                'PUT',
                                'projects/$owner/$slug/permissions',
                                {'User': person.text.trim(), 'Role': role});
                            if (context.mounted) Navigator.pop(context);
                          } catch (e) {
                            if (mounted) setState(() => error = errorText(e));
                          }
                        },
                        child: const Text('保存授权'))
                  ],
                )));
    person.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(title: const Text('团队与访问控制'), actions: [
          IconButton(
              onPressed: load, tooltip: '刷新', icon: const Icon(Icons.refresh))
        ]),
        body: busy
            ? const Center(child: CircularProgressIndicator())
            : ListView(padding: const EdgeInsets.all(18), children: [
                if (error != null) ListTile(title: Text(error!)),
                Wrap(spacing: 8, children: [
                  FilledButton.icon(
                      onPressed: createWorkspace,
                      icon: const Icon(Icons.group_add_outlined),
                      label: const Text('创建工作区')),
                  OutlinedButton.icon(
                      onPressed: acceptInvite,
                      icon: const Icon(Icons.mail_outline),
                      label: const Text('接受邀请码'))
                ]),
                const SizedBox(height: 16),
                if (workspaces.isEmpty)
                  const Card(child: ListTile(title: Text('尚无工作区'))),
                for (final ws in workspaces)
                  Card(
                      child: ExpansionTile(
                    initiallyExpanded: ws['ID'] == selected,
                    onExpansionChanged: (open) {
                      if (open) setState(() => selected = ws['ID'] as String);
                    },
                    leading: Icon(ws['Personal'] == true
                        ? Icons.person_outline
                        : Icons.groups_2_outlined),
                    title: Text(ws['Name'] as String),
                    subtitle: Text(
                        '所有者：${ws['Owner']} · 我的角色：${(ws['ID'] == selected) ? myRole : ''}'),
                    children: [
                      if (ws['Personal'] != true &&
                          (ws['ID'] == selected) &&
                          canManage)
                        Align(
                            alignment: Alignment.centerLeft,
                            child: TextButton.icon(
                                onPressed: invite,
                                icon: const Icon(Icons.person_add_alt),
                                label: const Text('邀请成员'))),
                      for (final member in (ws['Members'] as List).cast<Json>())
                        ListTile(
                            leading: const Icon(Icons.person_outline),
                            title: Text(member['User'] as String),
                            subtitle: Text(member['Role'] as String),
                            trailing: (ws['ID'] == selected &&
                                    canManage &&
                                    member['User'] != ws['Owner'])
                                ? PopupMenuButton<String>(
                                    onSelected: (value) {
                                      if (value == 'remove')
                                        removeMember(member);
                                      if (value == 'role') changeRole(member);
                                    },
                                    itemBuilder: (_) => const [
                                          PopupMenuItem(
                                              value: 'role',
                                              child: Text('更改角色')),
                                          PopupMenuItem(
                                              value: 'remove',
                                              child: Text('移除成员'))
                                        ])
                                : null),
                      if (ws['ID'] == selected && canManage)
                        for (final project in projects
                            .where((p) => p['WorkspaceID'] == ws['ID']))
                          ListTile(
                              leading: const Icon(Icons.tune),
                              title: Text(project['Draft']['Title'] as String),
                              subtitle: Text('项目级权限覆盖工作区默认角色'),
                              trailing: IconButton(
                                  tooltip: '管理项目权限',
                                  onPressed: () => projectPermissions(project),
                                  icon: const Icon(
                                      Icons.manage_accounts_outlined))),
                    ],
                  )),
              ]),
      );
}

class _PersonalCenterState extends State<PersonalCenter> {
  Json me = {};
  Json git = {};
  Json mcp = {};
  Json membership = {};
  Json appearance = {};
  List<Json> customDomains = [];
  List<Json> documents = [];
  List<Json> notices = [];
  final scopes = <String, bool>{};
  final accentController = TextEditingController(text: '#3454d1');
  final backgroundController = TextEditingController();
  final brandController = TextEditingController(text: '点汇工作台');
  final welcomeController = TextEditingController(text: '编写、管理和发布你的内容');
  final navigationController = TextEditingController(text: '项目空间');
  double uiOpacity = 0.92;
  bool busy = true;
  String? error;
  String? oneTimeSecret;

  @override
  void initState() {
    super.initState();
    load();
  }

  @override
  void dispose() {
    for (final controller in [
      accentController,
      backgroundController,
      brandController,
      welcomeController,
      navigationController
    ]) {
      controller.dispose();
    }
    super.dispose();
  }

  Future<void> load() async {
    setState(() {
      busy = true;
      error = null;
    });
    try {
      me = await widget.api.call('GET', 'me') as Json;
      git = await widget.api.call('GET', 'git/credentials') as Json;
      mcp = await widget.api.call('GET', 'mcp/token') as Json;
      membership = await widget.api.call('GET', 'membership') as Json;
      if (membership['Active'] == true) {
        appearance = await widget.api.call('GET', 'me/ui') as Json;
        accentController.text = appearance['Accent'] as String? ?? '#3454d1';
        backgroundController.text = appearance['Background'] as String? ?? '';
        brandController.text = appearance['Brand'] as String? ?? '点汇工作台';
        welcomeController.text =
            appearance['Welcome'] as String? ?? '编写、管理和发布你的内容';
        navigationController.text =
            appearance['Navigation'] as String? ?? '项目空间';
        uiOpacity = (appearance['Opacity'] as num?)?.toDouble() ?? 0.92;
      }
      try {
        customDomains =
            ((await widget.api.call('GET', 'custom-domains') as List?) ?? [])
                .cast<Json>();
      } catch (_) {
        customDomains = [];
      }
      documents =
          (await widget.api.call('GET', 'documents') as List).cast<Json>();
      notices = ((await widget.api.call('GET', 'notices') as List?) ?? [])
          .cast<Json>();
      scopes.clear();
      for (final project in git['Projects'] as List? ?? []) {
        final item = project as Json;
        scopes[item['Slug'] as String] =
            item['Read'] == true || item['Write'] == true;
      }
      for (final item in documents) {
        scopes.putIfAbsent(item['Slug'] as String, () => true);
      }
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> saveGit() async {
    setState(() {
      busy = true;
      error = null;
      oneTimeSecret = null;
    });
    try {
      final selected = <String, Json>{};
      for (final e in scopes.entries) {
        if (e.value) selected[e.key] = {'Read': true, 'Write': true};
      }
      final result = await widget.api
          .call('POST', 'git/credentials', {'Scopes': selected}) as Json;
      oneTimeSecret = result['Password'] as String;
      await load();
      if (mounted)
        await showDialog<void>(
            context: context,
            builder: (_) => AlertDialog(
                  title: const Text('Git 专用账户已创建'),
                  content: SelectableText(
                      '用户名：${result['Username']}\n密码（仅显示一次）：$oneTimeSecret\n\n克隆地址：${git['Endpoint']}/<项目地址>.git\n\n请立即复制密码并存入密码管理器。邮箱登录密码的 Git 兼容访问已关闭。'),
                  actions: [
                    TextButton(
                        onPressed: () {
                          Clipboard.setData(
                              ClipboardData(text: '$oneTimeSecret'));
                          Navigator.pop(context);
                        },
                        child: const Text('复制密码')),
                    TextButton(
                        onPressed: () => Navigator.pop(context),
                        child: const Text('关闭'))
                  ],
                ));
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> rotateMcp() async {
    setState(() {
      busy = true;
      error = null;
    });
    try {
      final result = await widget.api.call('POST', 'mcp/token') as Json;
      mcp = result;
      oneTimeSecret = result['Secret'] as String;
      if (mounted)
        await showDialog<void>(
            context: context,
            builder: (_) => AlertDialog(
                  title: const Text('MCP 访问令牌'),
                  content: SelectableText(
                      '服务地址：${result['Endpoint']}\n\nBearer Token（仅显示一次）：\n$oneTimeSecret\n\n此令牌可管理并发布你的项目，请妥善保管。'),
                  actions: [
                    TextButton(
                        onPressed: () {
                          Clipboard.setData(
                              ClipboardData(text: oneTimeSecret!));
                          Navigator.pop(context);
                        },
                        child: const Text('复制令牌')),
                    TextButton(
                        onPressed: () => Navigator.pop(context),
                        child: const Text('关闭'))
                  ],
                ));
      await load();
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> addCustomDomain() async {
    final domain = TextEditingController();
    final eligible = documents
        .where((d) => d['Kind'] == 'blog' || d['Kind'] == 'document')
        .toList();
    if (eligible.isEmpty) {
      setState(() => error = '先创建并保存一个博客或文档站，再绑定域名。');
      return;
    }
    var selected = eligible.first['Slug'] as String;
    final result = await showDialog<bool>(
        context: context,
        builder: (c) => StatefulBuilder(
            builder: (c, setD) => AlertDialog(
                    title: const Text('绑定自定义域名（CNAME）'),
                    content: Column(mainAxisSize: MainAxisSize.min, children: [
                      TextField(
                          controller: domain,
                          decoration: const InputDecoration(
                              labelText: '域名', hintText: 'docs.example.com')),
                      DropdownButtonFormField<String>(
                          initialValue: selected,
                          decoration: const InputDecoration(labelText: '绑定站点'),
                          items: eligible
                              .map((d) => DropdownMenuItem(
                                  value: d['Slug'] as String,
                                  child: Text(d['Draft']['Title'] as String)))
                              .toList(),
                          onChanged: (v) =>
                              setD(() => selected = v ?? selected)),
                      const Text('添加后按提示设置 CNAME，再点击验证。HTTPS 证书需由域名托管侧配置。')
                    ]),
                    actions: [
                      TextButton(
                          onPressed: () => Navigator.pop(c, false),
                          child: const Text('取消')),
                      FilledButton(
                          onPressed: () => Navigator.pop(c, true),
                          child: const Text('添加'))
                    ])));
    if (result != true) return;
    try {
      await widget.api.call('POST', 'custom-domains',
          {'Domain': domain.text.trim(), 'Slug': selected});
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> saveAppearance() async {
    setState(() {
      busy = true;
      error = null;
    });
    try {
      appearance = await widget.api.call('PUT', 'me/ui', {
        'Accent': accentController.text.trim(),
        'Background': backgroundController.text.trim(),
        'Opacity': uiOpacity,
        'Brand': brandController.text.trim(),
        'Welcome': welcomeController.text.trim(),
        'Navigation': navigationController.text.trim(),
      }) as Json;
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('会员界面设置已保存，返回工作台后生效')),
        );
      }
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Widget appearanceTab() =>
      ListView(padding: const EdgeInsets.all(20), children: [
        const Text('专业版会员可自定义工作台主题色、背景图、内容透明度和常用文案。修改仅影响你的工作台。'),
        const SizedBox(height: 18),
        LabeledInput(label: '主题色（HEX）', controller: accentController),
        LabeledInput(
            label: '背景图片 HTTPS 地址（可留空）', controller: backgroundController),
        LabeledInput(label: '工作台名称', controller: brandController),
        LabeledInput(label: '欢迎文案', controller: welcomeController),
        LabeledInput(label: '侧栏标题', controller: navigationController),
        Row(children: [
          const Text('界面透明度'),
          Expanded(
            child: Slider(
              value: uiOpacity.clamp(0.68, 1),
              min: 0.68,
              max: 1,
              divisions: 16,
              label: '${(uiOpacity * 100).round()}%',
              onChanged: (value) => setState(() => uiOpacity = value),
            ),
          ),
          Text('${(uiOpacity * 100).round()}%'),
        ]),
        FilledButton.icon(
          onPressed: busy ? null : saveAppearance,
          icon: const Icon(Icons.palette_outlined),
          label: const Text('保存工作台外观'),
        ),
      ]);

  Future<void> verifyCustomDomain(Json item) async {
    try {
      await widget.api.call('POST',
          'custom-domains/${Uri.encodeComponent(item['Domain'] as String)}/verify');
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Widget domainsTab() => ListView(padding: const EdgeInsets.all(20), children: [
        const Text(
            '自定义域名由专业版及团队版会员使用。添加后将目标解析到平台 CNAME，再进行 DNS 验证。域名 HTTPS 证书需在域名接入层配置。'),
        const SizedBox(height: 12),
        FilledButton.icon(
            onPressed: addCustomDomain,
            icon: const Icon(Icons.add),
            label: const Text('添加自定义域名')),
        for (final item in customDomains)
          Card(
              child: ListTile(
                  title: Text(item['Domain'] as String),
                  subtitle: Text(
                      'CNAME → ${item['VerificationTarget']} · ${item['Status']} · 站点 ${item['Slug']}'),
                  trailing: Wrap(spacing: 4, children: [
                    if (item['Status'] != 'dns_verified_tls_pending')
                      IconButton(
                          tooltip: '验证 DNS',
                          onPressed: () => verifyCustomDomain(item),
                          icon: const Icon(Icons.verified_outlined)),
                    IconButton(
                        tooltip: '解绑',
                        onPressed: () async {
                          await widget.api.call('DELETE',
                              'custom-domains/${Uri.encodeComponent(item['Domain'] as String)}');
                          await load();
                        },
                        icon: const Icon(Icons.link_off_outlined))
                  ])))
      ]);

  Future<void> signSafetyPledge() async {
    final accepted = await showDialog<bool>(
        context: context,
        builder: (_) => AlertDialog(
              title: const Text('安全使用保证书'),
              content: const SingleChildScrollView(
                  child: Text(
                      '我承诺仅上传合法且拥有使用权的内容，不上传恶意代码、挖矿程序、钓鱼页面、恶意重定向、凭据窃取或攻击脚本；不利用点汇文档服务危害他人或规避平台安全措施。我理解违反承诺可能导致网站下线及发布权限冻结。保证书版本：2026-12-07。')),
              actions: [
                TextButton(
                    onPressed: () => Navigator.pop(context, false),
                    child: const Text('暂不签署')),
                FilledButton(
                    onPressed: () => Navigator.pop(context, true),
                    child: const Text('我已阅读并签署'))
              ],
            ));
    if (accepted != true) return;
    try {
      await widget.api.call(
          'POST', 'me/attest', {'Accepted': true, 'Version': '2026-12-07'});
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Widget gitTab() => ListView(padding: const EdgeInsets.all(20), children: [
        const Text(
            '通过标准 Git over HTTPS 克隆、拉取和推送 Markdown 源码。推送会触发扫描和配额检查；发布仍由点汇的隔离构建服务完成。'),
        const SizedBox(height: 12),
        if (me['LegacyGitAccess'] == true && git['Configured'] != true)
          Card(
              color: const Color(0xfffff4df),
              child: const Padding(
                  padding: EdgeInsets.all(14),
                  child: Text(
                      '安全提醒：当前兼容使用邮箱前缀和账户密码，并拥有完整 Git 权限。创建专用账户后会关闭旧方式。'))),
        Text('Git 用户名：${git['Username'] ?? '尚未设置'}'),
        const SizedBox(height: 8),
        for (final project in documents)
          CheckboxListTile(
            value: scopes[project['Slug']] ?? false,
            onChanged: busy
                ? null
                : (value) => setState(
                    () => scopes[project['Slug'] as String] = value ?? false),
            title: Text(project['Draft']['Title'] as String),
            subtitle: Text('${git['Endpoint'] ?? ''}/${project['Slug']}.git'),
            controlAffinity: ListTileControlAffinity.leading,
          ),
        FilledButton.icon(
            onPressed: busy || scopes.values.every((v) => !v) ? null : saveGit,
            icon: const Icon(Icons.key),
            label:
                Text(git['Configured'] == true ? '更新账户与项目权限' : '生成专用 Git 账户')),
        if (git['Configured'] == true)
          TextButton(
              onPressed: () async {
                await widget.api.call('DELETE', 'git/credentials');
                await load();
              },
              child: const Text('撤销 Git 凭据（旧式登录不会恢复）')),
      ]);

  Widget mcpTab() => ListView(padding: const EdgeInsets.all(20), children: [
        const Text(
            '连接兼容 MCP Streamable HTTP 的 AI 客户端。AI 可创建草稿、读取和修改 Markdown 页面，并将项目送入受限发布队列。'),
        const SizedBox(height: 16),
        SelectableText(
            '端点：${mcp['Endpoint'] ?? ''}\n协议：2025-11-25\n令牌：${mcp['Configured'] == true ? '••••••••${mcp['Hint'] ?? ''}' : '未创建'}'),
        const SizedBox(height: 12),
        FilledButton.icon(
            onPressed: busy ? null : rotateMcp,
            icon: const Icon(Icons.auto_awesome),
            label: Text(mcp['Configured'] == true ? '轮换 MCP 令牌' : '生成 MCP 令牌')),
        if (mcp['Configured'] == true)
          TextButton(
              onPressed: () async {
                await widget.api.call('DELETE', 'mcp/token');
                await load();
              },
              child: const Text('撤销令牌')),
      ]);

  Widget noticesTab() => ListView(padding: const EdgeInsets.all(16), children: [
        Card(
            child: ListTile(
                leading: const Icon(Icons.storage_outlined),
                title: const Text('账户存储空间'),
                subtitle: Text(
                    '${((me['UsedBytes'] as num? ?? 0) / (1024 * 1024)).toStringAsFixed(1)} MiB / ${((me['QuotaBytes'] as num? ?? 0) / (1024 * 1024)).toStringAsFixed(0)} MiB'))),
        Card(
            child: ListTile(
                leading: const Icon(Icons.shield_outlined),
                title: Text('近 30 天安全警告：${me['WarningCount30Days'] ?? 0} / 3'),
                subtitle: const Text('风险源文件会被拦截并下线；累计 3 次将下线全部站点并冻结发布 7 天。'))),
        if (me['AttestationRequired'] == true)
          Card(
              color: const Color(0xfffff4df),
              child: ListTile(
                  title: const Text('需要签署安全保证书'),
                  subtitle: const Text('签署后若仍在 7 日冻结期内，请等待冻结结束再发布。'),
                  trailing: TextButton(
                      onPressed: signSafetyPledge,
                      child: const Text('阅读并签署')))),
        if ((me['SuspendedUntil'] as String? ?? '').isNotEmpty)
          ListTile(
              title: const Text('发布权限冻结'),
              subtitle: Text('截至 ${me['SuspendedUntil']}')),
        for (final notice in notices.reversed)
          Card(
              child: ListTile(
                  leading: Icon(notice['Read'] == true
                      ? Icons.mark_email_read_outlined
                      : Icons.mark_email_unread_outlined),
                  title: Text(notice['Kind'] as String),
                  subtitle:
                      Text('${notice['Message']}\n${notice['CreatedAt']}'),
                  onTap: () async {
                    await widget.api
                        .call('POST', 'notices/${notice['ID']}/read');
                    await load();
                  })),
      ]);

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(title: const Text('个人中心'), actions: [
          IconButton(
              onPressed: busy ? null : load, icon: const Icon(Icons.refresh))
        ]),
        body: busy
            ? const Center(child: CircularProgressIndicator())
            : Column(children: [
                if (error != null)
                  ListTile(
                      title: Text(error!),
                      trailing: IconButton(
                          onPressed: load, icon: const Icon(Icons.refresh))),
                ListTile(
                    leading: const Icon(Icons.person_outline),
                    title: Text(widget.username),
                    subtitle: const Text('账户与安全设置')),
                Expanded(
                    child: DefaultTabController(
                        length: membership['Active'] == true ? 6 : 5,
                        child: Column(children: [
                          TabBar(tabs: [
                            Tab(text: '会员中心'),
                            Tab(text: '通知与配额'),
                            Tab(text: 'Git 源码'),
                            Tab(text: 'MCP / AI'),
                            Tab(text: '自定义域名'),
                            if (membership['Active'] == true) Tab(text: '界面定制'),
                          ]),
                          Expanded(
                              child: TabBarView(children: [
                            membershipTab(),
                            noticesTab(),
                            gitTab(),
                            mcpTab(),
                            domainsTab(),
                            if (membership['Active'] == true) appearanceTab(),
                          ]))
                        ]))),
              ]),
      );

  Widget membershipTab() =>
      ListView(padding: const EdgeInsets.all(16), children: [
        Card(
            child: ListTile(
                leading: const Icon(Icons.workspace_premium_outlined),
                title: Text('当前档位：${membership['Tier'] ?? 'free'}'),
                subtitle: Text(membership['Until'] == null
                    ? '免费账户可部署 3 个站点。专业版和团队版还包含自定义域名。'
                    : '有效期至 ${membership['Until']}'))),
        for (final plan in (membership['Plans'] as List? ?? []).cast<Json>())
          Card(
              child: ListTile(
                  title: Text(plan['Name']),
                  subtitle: Text(
                      '¥${((plan['PriceFen'] as int) / 100).toStringAsFixed(2)} · ${plan['DurationDays']} 天'),
                  trailing: FilledButton(
                      onPressed: () async {
                        try {
                          final order = await widget.api.call(
                              'POST',
                              'membership/orders',
                              {'PlanID': plan['ID']}) as Json;
                          if (!context.mounted) return;
                          await showDialog<void>(
                              context: context,
                              builder: (c) => AlertDialog(
                                      title: const Text('微信支付订单已创建'),
                                      content: SelectableText(
                                          '订单号：${order['OutTradeNo']}\n支付链接：${order['H5URL']}\n\n请复制链接到手机浏览器完成微信 H5 支付。'),
                                      actions: [
                                        TextButton(
                                            onPressed: () {
                                              Clipboard.setData(ClipboardData(
                                                  text: order['H5URL']));
                                              Navigator.pop(c);
                                            },
                                            child: const Text('复制支付链接')),
                                        TextButton(
                                            onPressed: () => Navigator.pop(c),
                                            child: const Text('关闭'))
                                      ]));
                        } catch (e) {
                          setState(() => error = errorText(e));
                        }
                      },
                      child: const Text('购买')))),
        if ((membership['Plans'] as List? ?? []).isEmpty)
          const Padding(
              padding: EdgeInsets.all(20), child: Text('暂无开放购买的会员档位。'))
      ]);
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
    final rawAccent = (state.appearance['Accent'] as String? ?? '#3454d1')
        .replaceFirst('#', '');
    final accent =
        Color(0xff000000 | (int.tryParse(rawAccent, radix: 16) ?? 0x3454d1));
    return LayoutBuilder(
      builder: (context, bounds) {
        final wide = bounds.maxWidth >= 940;
        return Theme(
          data: Theme.of(context).copyWith(
            colorScheme:
                Theme.of(context).colorScheme.copyWith(primary: accent),
          ),
          child: Scaffold(
            backgroundColor: state.isPremium &&
                    (state.appearance['Background'] as String? ?? '').isNotEmpty
                ? Colors.transparent
                : null,
            appBar: AppBar(
              title: Text(
                  state.isPremium
                      ? (state.appearance['Brand'] as String? ?? '点汇工作台')
                      : '点汇工作台',
                  style: const TextStyle(fontWeight: FontWeight.w700)),
              actions: [
                PopupMenuButton<String>(
                  tooltip: '切换工作区',
                  icon: const Icon(Icons.business_outlined),
                  onSelected: state.setWorkspace,
                  itemBuilder: (_) => [
                    for (final ws in state.workspaces)
                      PopupMenuItem(
                          value: ws['ID'] as String,
                          child: Text(ws['Name'] as String))
                  ],
                ),
                IconButton(
                    tooltip: '团队与访问控制',
                    onPressed: state.openWorkspaces,
                    icon: const Icon(Icons.groups_outlined)),
                IconButton(
                    tooltip: '使用指南',
                    onPressed: state.openGuide,
                    icon: const Icon(Icons.help_outline)),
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
            body: Stack(fit: StackFit.expand, children: [
              if (state.isPremium &&
                  (state.appearance['Background'] as String? ?? '').isNotEmpty)
                Image.network(state.appearance['Background'] as String,
                    fit: BoxFit.cover,
                    errorBuilder: (_, __, ___) =>
                        const ColoredBox(color: Color(0xffeef2f8))),
              if (state.isPremium &&
                  (state.appearance['Background'] as String? ?? '').isNotEmpty)
                ColoredBox(
                    color: Colors.white.withValues(
                        alpha: (state.appearance['Opacity'] as num? ?? 0.92)
                                .toDouble() *
                            0.45)),
              Row(
                children: [
                  if (wide)
                    Container(
                      width: 210,
                      color: state.isPremium
                          ? Colors.white.withValues(
                              alpha:
                                  (state.appearance['Opacity'] as num? ?? 0.92)
                                      .toDouble())
                          : Colors.white,
                      padding: const EdgeInsets.all(16),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          if (state.isPremium)
                            Padding(
                              padding: const EdgeInsets.only(bottom: 14),
                              child: Text(
                                  state.appearance['Navigation'] as String? ??
                                      '项目空间',
                                  style: Theme.of(context)
                                      .textTheme
                                      .titleSmall
                                      ?.copyWith(fontWeight: FontWeight.w700)),
                            ),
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
            ]),
          ),
        );
      },
    );
  }

  static const labels = ['全部内容', '文档站', '个人博客', '知识库', '数据库', '静态托管'];
  static const icons = [
    Icons.space_dashboard_outlined,
    Icons.description_outlined,
    Icons.auto_stories_outlined,
    Icons.library_books_outlined,
    Icons.table_chart_outlined,
    Icons.web_asset_outlined,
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
                                    if (state.authConfig[
                                            'SMSRegistrationRequired'] ==
                                        true) ...[
                                      LabeledInput(
                                          label: '中国大陆手机号',
                                          controller: state.phone,
                                          inputType: TextInputType.phone),
                                      Row(
                                        children: [
                                          Expanded(
                                            child: LabeledInput(
                                                label: '短信验证码',
                                                controller: state.smsCode,
                                                inputType:
                                                    TextInputType.number),
                                          ),
                                          const SizedBox(width: 10),
                                          Padding(
                                            padding:
                                                const EdgeInsets.only(top: 8),
                                            child: td.TButton(
                                              variant:
                                                  td.TButtonVariant.outline,
                                              onPressed: state.busy
                                                  ? null
                                                  : state.sendRegistrationCode,
                                              child: const Text('发送验证码'),
                                            ),
                                          ),
                                        ],
                                      ),
                                    ],
                                    const Padding(
                                      padding: EdgeInsets.only(bottom: 16),
                                      child: Text(
                                          '注册即开通免费会员，可部署 3 个站点。会员档位与权益方案将在审阅后开放。'),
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
    if (state.selection == 4)
      return DatabaseManager(
          api: state.api, username: state.user!, onChanged: state.refresh);
    if (state.selection == 5)
      return StaticHostingManager(api: state.api, username: state.user!);
    final list = state.documents.where((doc) => switch (state.selection) {
          1 => doc['Kind'] != 'blog' &&
              doc['Kind'] != 'knowledge' &&
              doc['Slug'] != '_blog',
          2 => doc['Kind'] == 'blog' || doc['Slug'] == '_blog',
          3 => doc['Kind'] == 'knowledge',
          _ => true,
        });
    final hasBlog = state.documents
        .any((doc) => doc['Kind'] == 'blog' || doc['Slug'] == '_blog');
    return ListView(
      padding: EdgeInsets.all(wide ? 34 : 18),
      children: [
        if (!wide)
          Padding(
            padding: const EdgeInsets.only(bottom: 18),
            child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  DropdownButtonFormField<String>(
                      initialValue: state.activeWorkspaceId,
                      decoration: const InputDecoration(labelText: '工作区'),
                      items: [
                        for (final ws in state.workspaces)
                          DropdownMenuItem(
                              value: ws['ID'] as String,
                              child: Text(ws['Name'] as String))
                      ],
                      onChanged: state.setWorkspace),
                  const SizedBox(height: 8),
                  Wrap(spacing: 6, runSpacing: 6, children: [
                    for (var i = 0; i < labels.length; i++) navigation(i)
                  ]),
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
            if (state.selection == 0 || state.selection == 1)
              td.TButton(
                icon: const Icon(Icons.add),
                colorPreset: td.TButtonColorPreset.primary,
                onPressed: state.busy ? null : state.create,
                child: const Text('创建文档站'),
              ),
            if (state.selection == 3)
              td.TButton(
                  icon: const Icon(Icons.library_add_outlined),
                  colorPreset: td.TButtonColorPreset.primary,
                  onPressed: state.busy ? null : state.createKnowledgeBase,
                  child: const Text('创建知识库')),
            if ((state.selection == 0 || state.selection == 2) && !hasBlog)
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
                Text(switch (state.selection) {
                  2 => '还没有个人博客',
                  3 => '还没有知识库',
                  _ => '还没有站点'
                }),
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
              subtitle: Text((doc['Kind'] == 'blog' || doc['Slug'] == '_blog')
                  ? '个人博客 · ${blogThemes[doc['Draft']['Theme']]?.$1 ?? ''}'
                  : doc['Kind'] == 'knowledge'
                      ? '知识库 · /${doc['Slug']}/'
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
