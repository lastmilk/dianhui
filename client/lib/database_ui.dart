part of 'main.dart';

class DatabaseManager extends StatefulWidget {
  const DatabaseManager(
      {super.key,
      required this.api,
      required this.username,
      required this.onChanged});
  final Api api;
  final String username;
  final Future<void> Function() onChanged;
  @override
  State<DatabaseManager> createState() => _DatabaseManagerState();
}

class _DatabaseManagerState extends State<DatabaseManager> {
  List<Json> databases = [];
  bool busy = true;
  String? error;
  @override
  void initState() {
    super.initState();
    load();
  }

  Future<void> load() async {
    try {
      databases =
          (await widget.api.call('GET', 'databases') as List).cast<Json>();
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> create() async {
    final name = TextEditingController(),
        slug = TextEditingController(),
        desc = TextEditingController();
    final ws =
        (await widget.api.call('GET', 'workspaces') as List).cast<Json>();
    final personal = ws.cast<Json?>().firstWhere((x) => x?['Personal'] == true,
        orElse: () => ws.isEmpty ? null : ws.first);
    if (personal == null) return;
    if (!mounted) return;
    final ok = await showDialog<bool>(
        context: context,
        builder: (c) => AlertDialog(
                title: const Text('新建数据库'),
                content: Column(mainAxisSize: MainAxisSize.min, children: [
                  TextField(
                      controller: name,
                      decoration: const InputDecoration(labelText: '数据库名称')),
                  TextField(
                      controller: slug,
                      decoration: const InputDecoration(
                          labelText: '公开地址标识（如 contacts）')),
                  TextField(
                      controller: desc,
                      decoration: const InputDecoration(labelText: '简介'))
                ]),
                actions: [
                  TextButton(
                      onPressed: () => Navigator.pop(c, false),
                      child: const Text('取消')),
                  FilledButton(
                      onPressed: () => Navigator.pop(c, true),
                      child: const Text('创建'))
                ]));
    if (ok != true) return;
    setState(() => busy = true);
    try {
      await widget.api.call('POST', 'databases', {
        'Name': name.text,
        'Slug': slug.text,
        'Description': desc.text,
        'WorkspaceID': personal['ID']
      });
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> open(Json db) async {
    await Navigator.push(
        context,
        MaterialPageRoute(
            builder: (_) => DatabaseDetail(
                api: widget.api, username: widget.username, database: db)));
    await load();
  }

  @override
  Widget build(BuildContext context) =>
      ListView(padding: const EdgeInsets.all(24), children: [
        Wrap(
            alignment: WrapAlignment.spaceBetween,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              Text('数据库', style: Theme.of(context).textTheme.headlineMedium),
              FilledButton.icon(
                  onPressed: busy ? null : create,
                  icon: const Icon(Icons.add),
                  label: const Text('新建数据库'))
            ]),
        const SizedBox(height: 8),
        const Text('每个数据库可以包含多张表。先设计字段，再单独录入或导入 CSV。'),
        if (error != null) errorMessage(context, error!),
        if (busy) const LinearProgressIndicator(),
        for (final d in databases)
          Card(
              child: ListTile(
                  leading: const Icon(Icons.storage_outlined),
                  title: Text(d['Name'] ?? ''),
                  subtitle: Text(
                      '${d['Description'] ?? ''} · ${((d['Tables'] as List?) ?? []).length} 张表'),
                  trailing: const Icon(Icons.chevron_right),
                  onTap: () => open(d)))
      ]);
}

class DatabaseDetail extends StatefulWidget {
  const DatabaseDetail(
      {super.key,
      required this.api,
      required this.username,
      required this.database});
  final Api api;
  final String username;
  final Json database;
  @override
  State<DatabaseDetail> createState() => _DatabaseDetailState();
}

class _DatabaseDetailState extends State<DatabaseDetail> {
  late Json db = widget.database;
  bool busy = true;
  String? error;
  Json? mysqlCredentials;
  Json? oneTimeMySQLSecret;
  Future<void> load() async {
    try {
      db = await widget.api.call('GET', 'databases/${db['ID']}') as Json;
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> addTable() async {
    final name = TextEditingController();
    final fields = <Json>[
      {
        'ID': '',
        'Name': 'ID',
        'Type': 'autonumber',
        'Required': true,
        'Unique': true,
        'PrimaryKey': true,
        'Length': 0,
        'DefaultValue': '',
        'Options': <String>[]
      }
    ];
    final result = await showDialog<bool>(
        context: context,
        builder: (c) => StatefulBuilder(
            builder: (c, setD) => AlertDialog(
                    title: const Text('设计数据表'),
                    content: SizedBox(
                        width: 440,
                        child:
                            Column(mainAxisSize: MainAxisSize.min, children: [
                          TextField(
                              controller: name,
                              decoration:
                                  const InputDecoration(labelText: '表名称')),
                          const SizedBox(height: 8),
                          ...fields.map((f) => ListTile(
                              title: Text(f['Name']),
                              subtitle: Text(f['Type']),
                              trailing: IconButton(
                                  icon: const Icon(Icons.close),
                                  onPressed: () =>
                                      setD(() => fields.remove(f))))),
                          TextButton.icon(
                              icon: const Icon(Icons.add),
                              label: const Text('添加字段'),
                              onPressed: () {
                                final n = TextEditingController();
                                final opts = TextEditingController();
                                final defaultValue = TextEditingController();
                                final length =
                                    TextEditingController(text: '255');
                                var type = 'text';
                                var required = false;
                                var unique = false;
                                showDialog<void>(
                                    context: c,
                                    builder: (cc) => StatefulBuilder(
                                        builder: (cc, setField) => AlertDialog(
                                                title: const Text('添加文本字段'),
                                                content: Column(
                                                    mainAxisSize:
                                                        MainAxisSize.min,
                                                    children: [
                                                      TextField(
                                                          controller: n,
                                                          decoration:
                                                              const InputDecoration(
                                                                  labelText:
                                                                      '字段名称')),
                                                      DropdownButtonFormField<
                                                              String>(
                                                          initialValue: type,
                                                          decoration:
                                                              const InputDecoration(
                                                                  labelText:
                                                                      '字段类型'),
                                                          items: const [
                                                            DropdownMenuItem(
                                                                value: 'text',
                                                                child:
                                                                    Text('文本')),
                                                            DropdownMenuItem(
                                                                value:
                                                                    'longtext',
                                                                child: Text(
                                                                    '长文本')),
                                                            DropdownMenuItem(
                                                                value:
                                                                    'integer',
                                                                child:
                                                                    Text('整数')),
                                                            DropdownMenuItem(
                                                                value:
                                                                    'currency',
                                                                child:
                                                                    Text('货币')),
                                                            DropdownMenuItem(
                                                                value: 'number',
                                                                child:
                                                                    Text('数字')),
                                                            DropdownMenuItem(
                                                                value: 'date',
                                                                child:
                                                                    Text('日期')),
                                                            DropdownMenuItem(
                                                                value:
                                                                    'boolean',
                                                                child: Text(
                                                                    '是/否')),
                                                            DropdownMenuItem(
                                                                value: 'email',
                                                                child:
                                                                    Text('邮箱')),
                                                            DropdownMenuItem(
                                                                value: 'url',
                                                                child:
                                                                    Text('网址')),
                                                            DropdownMenuItem(
                                                                value: 'choice',
                                                                child:
                                                                    Text('单选'))
                                                          ],
                                                          onChanged: (v) =>
                                                              setField(() =>
                                                                  type = v ??
                                                                      'text')),
                                                      if (type == 'choice')
                                                        TextField(
                                                            controller: opts,
                                                            decoration:
                                                                const InputDecoration(
                                                                    labelText:
                                                                        '选项（逗号分隔）')),
                                                      if (type == 'text')
                                                        TextField(
                                                            controller: length,
                                                            keyboardType:
                                                                TextInputType
                                                                    .number,
                                                            decoration:
                                                                const InputDecoration(
                                                                    labelText:
                                                                        '文本长度（1–10000）')),
                                                      TextField(
                                                          controller:
                                                              defaultValue,
                                                          decoration:
                                                              const InputDecoration(
                                                                  labelText:
                                                                      '默认值')),
                                                      SwitchListTile(
                                                          value: required,
                                                          title:
                                                              const Text('必填'),
                                                          onChanged: (v) =>
                                                              setField(() =>
                                                                  required =
                                                                      v)),
                                                      SwitchListTile(
                                                          value: unique,
                                                          title:
                                                              const Text('值唯一'),
                                                          onChanged: (v) =>
                                                              setField(() =>
                                                                  unique = v)),
                                                    ]),
                                                actions: [
                                                  FilledButton(
                                                      onPressed: () {
                                                        if (n.text
                                                            .trim()
                                                            .isNotEmpty)
                                                          setD(
                                                              () => fields.add({
                                                                    'ID': '',
                                                                    'Name': n
                                                                        .text
                                                                        .trim(),
                                                                    'Type':
                                                                        type,
                                                                    'Required':
                                                                        required,
                                                                    'Unique':
                                                                        unique,
                                                                    'PrimaryKey':
                                                                        false,
                                                                    'Length': type ==
                                                                            'text'
                                                                        ? int.tryParse(length.text) ??
                                                                            255
                                                                        : 0,
                                                                    'Options': type ==
                                                                            'choice'
                                                                        ? opts
                                                                            .text
                                                                            .split(
                                                                                ',')
                                                                            .map((v) =>
                                                                                v.trim())
                                                                            .where((v) => v.isNotEmpty)
                                                                            .toList()
                                                                        : [],
                                                                    'DefaultValue':
                                                                        defaultValue
                                                                            .text,
                                                                  }));
                                                        Navigator.pop(cc);
                                                      },
                                                      child: const Text('添加'))
                                                ])));
                              }),
                          const Text('可在后续结构编辑中设置字段类型、必填和唯一性。')
                        ])),
                    actions: [
                      TextButton(
                          onPressed: () => Navigator.pop(c, false),
                          child: const Text('取消')),
                      FilledButton(
                          onPressed: () => Navigator.pop(c, true),
                          child: const Text('创建表'))
                    ])));
    if (result != true || name.text.trim().isEmpty) return;
    try {
      await widget.api.call('POST', 'databases/${db['ID']}/tables',
          {'Name': name.text.trim(), 'Fields': fields});
      await load();
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> sharing() async {
    final tables = (db['Tables'] as List).cast<Json>();
    final selected = (db['PublicTables'] as List? ?? []).cast<String>().toSet();
    var enabled = db['Public'] == true;
    if (!mounted) return;
    await showDialog<void>(
        context: context,
        builder: (c) => StatefulBuilder(
            builder: (c, setD) => AlertDialog(
                    title: const Text('公网查阅设置'),
                    content: Column(mainAxisSize: MainAxisSize.min, children: [
                      SwitchListTile(
                          value: enabled,
                          title: const Text('开启公开查阅'),
                          onChanged: (v) => setD(() => enabled = v)),
                      ...tables.map((t) => CheckboxListTile(
                          value: selected.contains(t['ID']),
                          title: Text(t['Name']),
                          onChanged: (v) => setD(() => v == true
                              ? selected.add(t['ID'])
                              : selected.remove(t['ID'])))),
                      SelectableText(
                          'https://${widget.username}.nbs.red/data/${db['Slug']}')
                    ]),
                    actions: [
                      TextButton(
                          onPressed: () => Navigator.pop(c),
                          child: const Text('取消')),
                      FilledButton(
                          onPressed: () async {
                            try {
                              await widget.api.call(
                                  'PUT', 'databases/${db['ID']}/sharing', {
                                'Public': enabled,
                                'PublicTables': selected.toList()
                              });
                              if (c.mounted) Navigator.pop(c);
                              await load();
                            } catch (e) {
                              setState(() => error = errorText(e));
                            }
                          },
                          child: const Text('保存'))
                    ])));
  }

  Future<void> mysqlAccess() async {
    try {
      mysqlCredentials = await widget.api
          .call('GET', 'databases/${db['ID']}/remote-access') as Json;
      if (!mounted) return;
      await showDialog<void>(
          context: context,
          builder: (c) => StatefulBuilder(
              builder: (c, setD) => AlertDialog(
                      title: const Text('MySQL 远程直连'),
                      content: SizedBox(
                          width: 480,
                          child: Column(
                              mainAxisSize: MainAxisSize.min,
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                const Text(
                                    '仅有效会员可用。连接使用 TLS；每个数据库单独授权，密码只在生成时显示一次。'),
                                const SizedBox(height: 12),
                                Text(
                                    '地址：${mysqlCredentials?['Host']}:${mysqlCredentials?['Port']}'),
                                Text('数据库：${db['Slug']}'),
                                Text('TLS：必需'),
                                for (final item
                                    in (mysqlCredentials?['Credentials']
                                            as List? ??
                                        []))
                                  Padding(
                                      padding: const EdgeInsets.only(top: 8),
                                      child: Text(
                                          '用户名：${(item as Json)['Username']}')),
                                if (oneTimeMySQLSecret != null) ...[
                                  const Divider(),
                                  const Text('请立即复制新密码，关闭后无法再次查看。'),
                                  SelectableText(
                                      '用户名：${oneTimeMySQLSecret!['Username']}'),
                                  SelectableText(
                                      '密码：${oneTimeMySQLSecret!['Password']}'),
                                  SelectableText(
                                      '主机：${oneTimeMySQLSecret!['Host']}  端口：${oneTimeMySQLSecret!['Port']}'),
                                ],
                              ])),
                      actions: [
                        TextButton(
                            onPressed: () async {
                              try {
                                await widget.api.call('DELETE',
                                    'databases/${db['ID']}/remote-access');
                                oneTimeMySQLSecret = null;
                                mysqlCredentials = await widget.api.call('GET',
                                        'databases/${db['ID']}/remote-access')
                                    as Json;
                                setD(() {});
                              } catch (e) {
                                if (mounted)
                                  setState(() => error = errorText(e));
                              }
                            },
                            child: const Text('撤销所有凭据')),
                        FilledButton(
                            onPressed: () async {
                              try {
                                oneTimeMySQLSecret = await widget.api.call(
                                        'POST',
                                        'databases/${db['ID']}/remote-access')
                                    as Json;
                                mysqlCredentials = await widget.api.call('GET',
                                        'databases/${db['ID']}/remote-access')
                                    as Json;
                                setD(() {});
                              } catch (e) {
                                if (mounted)
                                  setState(() => error = errorText(e));
                              }
                            },
                            child: const Text('生成/轮换密码')),
                        TextButton(
                            onPressed: () => Navigator.pop(c),
                            child: const Text('关闭')),
                      ])));
    } catch (e) {
      if (mounted) setState(() => error = errorText(e));
    }
  }

  Future<void> designTable(Json table) async {
    final name = TextEditingController(text: table['Name'] as String? ?? '');
    final fields = (table['Fields'] as List)
        .map((x) => Map<String, dynamic>.from(x as Map))
        .toList();
    await showDialog<void>(
        context: context,
        builder: (dialogContext) => StatefulBuilder(
            builder: (context, setDesigner) => AlertDialog(
                    title: const Text('表设计器'),
                    content: SizedBox(
                        width: 760,
                        child:
                            Column(mainAxisSize: MainAxisSize.min, children: [
                          TextField(
                              controller: name,
                              decoration:
                                  const InputDecoration(labelText: '表名称')),
                          const SizedBox(height: 12),
                          SizedBox(
                              height: 420,
                              child: ListView(children: [
                                for (var i = 0; i < fields.length; i++)
                                  Card(
                                      child: Padding(
                                          padding: const EdgeInsets.all(10),
                                          child: Column(children: [
                                            Row(children: [
                                              Expanded(
                                                  child: TextField(
                                                      controller:
                                                          TextEditingController(
                                                              text: fields[i]
                                                                  ['Name']),
                                                      decoration:
                                                          const InputDecoration(
                                                              labelText:
                                                                  '字段名称'),
                                                      onChanged: (v) =>
                                                          fields[i]['Name'] =
                                                              v)),
                                              const SizedBox(width: 12),
                                              Expanded(
                                                  child: DropdownButtonFormField<
                                                          String>(
                                                      initialValue: fields[i]
                                                                  ['Type']
                                                              as String? ??
                                                          'text',
                                                      decoration:
                                                          const InputDecoration(
                                                              labelText:
                                                                  '字段类型'),
                                                      items: const [
                                                        DropdownMenuItem(
                                                            value: 'autonumber',
                                                            child: Text(
                                                                '自动编号 / 主键')),
                                                        DropdownMenuItem(
                                                            value: 'text',
                                                            child: Text('文本')),
                                                        DropdownMenuItem(
                                                            value: 'longtext',
                                                            child: Text('长文本')),
                                                        DropdownMenuItem(
                                                            value: 'integer',
                                                            child: Text('整数')),
                                                        DropdownMenuItem(
                                                            value: 'currency',
                                                            child: Text('货币')),
                                                        DropdownMenuItem(
                                                            value: 'number',
                                                            child: Text('数字')),
                                                        DropdownMenuItem(
                                                            value: 'date',
                                                            child: Text('日期')),
                                                        DropdownMenuItem(
                                                            value: 'boolean',
                                                            child: Text('是/否')),
                                                        DropdownMenuItem(
                                                            value: 'email',
                                                            child: Text('邮箱')),
                                                        DropdownMenuItem(
                                                            value: 'url',
                                                            child: Text('网址')),
                                                        DropdownMenuItem(
                                                            value: 'choice',
                                                            child: Text('单选'))
                                                      ],
                                                      onChanged: (v) =>
                                                          setDesigner(() =>
                                                              fields[i]
                                                                      ['Type'] =
                                                                  v ??
                                                                      'text'))),
                                              IconButton(
                                                  tooltip: '删除字段',
                                                  onPressed: () => setDesigner(
                                                      () => fields.removeAt(i)),
                                                  icon: const Icon(
                                                      Icons.delete_outline))
                                            ]),
                                            if (fields[i]['Type'] == 'text')
                                              TextFormField(
                                                  initialValue:
                                                      '${fields[i]['Length'] ?? 255}',
                                                  keyboardType: TextInputType
                                                      .number,
                                                  decoration:
                                                      const InputDecoration(
                                                          labelText:
                                                              '短文本最大长度（1–10000）'),
                                                  onChanged: (v) => fields[i]
                                                          ['Length'] =
                                                      int.tryParse(v) ?? 255),
                                            TextField(
                                                decoration:
                                                    const InputDecoration(
                                                        labelText: '默认值'),
                                                controller: TextEditingController(
                                                    text: fields[i]
                                                                ['DefaultValue']
                                                            as String? ??
                                                        ''),
                                                onChanged: (v) => fields[i]
                                                    ['DefaultValue'] = v),
                                            if (fields[i]['Type'] == 'choice')
                                              TextField(
                                                  decoration:
                                                      const InputDecoration(
                                                          labelText:
                                                              '选项（逗号分隔）'),
                                                  controller: TextEditingController(
                                                      text: (fields[i][
                                                                      'Options']
                                                                  as List? ??
                                                              [])
                                                          .join(',')),
                                                  onChanged: (v) =>
                                                      fields[i]['Options'] = v
                                                          .split(',')
                                                          .map((s) => s.trim())
                                                          .where((s) =>
                                                              s.isNotEmpty)
                                                          .toList()),
                                            Wrap(children: [
                                              SizedBox(
                                                  width: 180,
                                                  child: SwitchListTile(
                                                      dense: true,
                                                      title: const Text('必填'),
                                                      value: fields[i]
                                                              ['Required'] ==
                                                          true,
                                                      onChanged: (v) =>
                                                          setDesigner(() => fields[
                                                                      i]
                                                                  ['Required'] =
                                                              v))),
                                              SizedBox(
                                                  width: 180,
                                                  child: SwitchListTile(
                                                      dense: true,
                                                      title: const Text('唯一值'),
                                                      value: fields[i]
                                                              ['Unique'] ==
                                                          true,
                                                      onChanged: (v) =>
                                                          setDesigner(() =>
                                                              fields[i][
                                                                      'Unique'] =
                                                                  v))),
                                              SizedBox(
                                                  width: 180,
                                                  child: SwitchListTile(
                                                      dense: true,
                                                      title: const Text('主键'),
                                                      value: fields[i][
                                                                  'PrimaryKey'] ==
                                                              true ||
                                                          fields[i]['Type'] ==
                                                              'autonumber',
                                                      onChanged: fields[i]
                                                                  ['Type'] ==
                                                              'autonumber'
                                                          ? null
                                                          : (v) =>
                                                              setDesigner(() {
                                                                if (v) {
                                                                  for (final field
                                                                      in fields) {
                                                                    field['PrimaryKey'] =
                                                                        false;
                                                                  }
                                                                  fields[i][
                                                                          'Required'] =
                                                                      true;
                                                                  fields[i][
                                                                          'Unique'] =
                                                                      true;
                                                                }
                                                                fields[i][
                                                                    'PrimaryKey'] = v;
                                                              })))
                                            ])
                                          ]))),
                                OutlinedButton.icon(
                                    onPressed: () =>
                                        setDesigner(() => fields.add({
                                              'ID': '',
                                              'Name': '新字段${fields.length + 1}',
                                              'Type': 'text',
                                              'Required': false,
                                              'Unique': false,
                                              'PrimaryKey': false,
                                              'Length': 255,
                                              'DefaultValue': '',
                                              'Options': []
                                            })),
                                    icon: const Icon(Icons.add),
                                    label: const Text('添加字段'))
                              ]))
                        ])),
                    actions: [
                      TextButton(
                          onPressed: () => Navigator.pop(dialogContext),
                          child: const Text('取消')),
                      FilledButton(
                          onPressed: () async {
                            try {
                              await widget.api.call(
                                  'PUT',
                                  'databases/${db['ID']}/tables/${table['ID']}',
                                  {'Name': name.text, 'Fields': fields});
                              if (dialogContext.mounted)
                                Navigator.pop(dialogContext);
                              await load();
                            } catch (e) {
                              setState(() => error = errorText(e));
                            }
                          },
                          child: const Text('保存表设计'))
                    ])));
  }

  @override
  Widget build(BuildContext context) => Scaffold(
      appBar: AppBar(title: Text(db['Name'] ?? '数据库'), actions: [
        IconButton(
            tooltip: '公网查阅', onPressed: sharing, icon: const Icon(Icons.public))
      ]),
      body: ListView(padding: const EdgeInsets.all(20), children: [
        if (error != null) errorMessage(context, error!),
        Wrap(spacing: 8, runSpacing: 8, children: [
          FilledButton.icon(
              onPressed: addTable,
              icon: const Icon(Icons.add),
              label: const Text('新建数据表')),
          OutlinedButton.icon(
              onPressed: sharing,
              icon: const Icon(Icons.share_outlined),
              label: const Text('分享设置')),
          OutlinedButton.icon(
              onPressed: mysqlAccess,
              icon: const Icon(Icons.lan_outlined),
              label: const Text('MySQL 远程连接'))
        ]),
        const SizedBox(height: 12),
        for (final t in (db['Tables'] as List? ?? []).cast<Json>())
          Card(
              child: ListTile(
                  leading: const Icon(Icons.table_chart_outlined),
                  title: Text(t['Name']),
                  subtitle: Text(
                      '${(t['Fields'] as List).length} 个字段 · ${t['RowCount'] ?? (t['Rows'] as List).length} 条记录'),
                  trailing: SizedBox(
                      width: 100,
                      child: Row(children: [
                        IconButton(
                            tooltip: '设计表结构',
                            onPressed: () => designTable(t),
                            icon: const Icon(Icons.design_services_outlined)),
                        const Icon(Icons.chevron_right)
                      ])),
                  onTap: () => Navigator.push(
                      context,
                      MaterialPageRoute(
                          builder: (_) => DatabaseTableView(
                              api: widget.api,
                              db: db,
                              table: t,
                              onDesign: designTable))).then((_) => load())))
      ]));
}

class DatabaseTableView extends StatefulWidget {
  const DatabaseTableView(
      {super.key,
      required this.api,
      required this.db,
      required this.table,
      required this.onDesign});
  final Api api;
  final Json db, table;
  final Future<void> Function(Json) onDesign;
  @override
  State<DatabaseTableView> createState() => _DatabaseTableViewState();
}

class _DatabaseTableViewState extends State<DatabaseTableView> {
  late Json table = widget.table;
  bool busy = true;
  bool formView = false;
  int offset = 0;
  String sortField = '';
  bool sortDesc = false;
  final search = TextEditingController();
  String? error;
  int get totalRows => table['RowCount'] as int? ?? rows.length;
  List<Json> get fields => (table['Fields'] as List).cast<Json>();
  List<Json> get rows => (table['Rows'] as List? ?? []).cast<Json>();
  @override
  void initState() {
    super.initState();
    load();
  }

  @override
  void dispose() {
    search.dispose();
    super.dispose();
  }

  Future<void> load({int? start}) async {
    if (start != null) offset = start;
    try {
      table = await widget.api.call('GET',
              'databases/${widget.db['ID']}/tables/${table['ID']}?limit=100&offset=$offset&q=${Uri.encodeQueryComponent(search.text.trim())}&sort=$sortField&desc=$sortDesc')
          as Json;
    } catch (e) {
      error = errorText(e);
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> addRow([Json? existing]) async {
    final ctrls = {
      for (final f in fields)
        f['ID'] as String: TextEditingController(
            text: existing?['Values']?[f['ID']] ?? f['DefaultValue'] ?? '')
    };
    if (!mounted) return;
    final ok = await showDialog<bool>(
        context: context,
        builder: (c) => AlertDialog(
                title: Text(existing == null ? '录入数据' : '编辑记录'),
                content: SizedBox(
                    width: 440,
                    child: SingleChildScrollView(
                        child:
                            Column(mainAxisSize: MainAxisSize.min, children: [
                      for (final f in fields)
                        if (f['Type'] == 'boolean')
                          SwitchListTile(
                            value: ['true', '是'].contains(ctrls[f['ID']]!.text),
                            title: Text(
                                '${f['Name']}${f['Required'] == true ? ' *' : ''}'),
                            onChanged: (v) =>
                                ctrls[f['ID']]!.text = v ? 'true' : 'false',
                          )
                        else if (f['Type'] == 'choice')
                          DropdownButtonFormField<String>(
                            initialValue:
                                ((f['Options'] as List? ?? []).cast<String>())
                                        .contains(ctrls[f['ID']]!.text)
                                    ? ctrls[f['ID']]!.text
                                    : null,
                            decoration: InputDecoration(
                                labelText:
                                    '${f['Name']}${f['Required'] == true ? ' *' : ''}'),
                            items: [
                              for (final v in (f['Options'] as List? ?? [])
                                  .cast<String>())
                                DropdownMenuItem(value: v, child: Text(v))
                            ],
                            onChanged: (v) => ctrls[f['ID']]!.text = v ?? '',
                          )
                        else
                          TextField(
                            controller: ctrls[f['ID']],
                            readOnly: f['Type'] == 'autonumber',
                            keyboardType: f['Type'] == 'number'
                                ? const TextInputType.numberWithOptions(
                                    decimal: true)
                                : f['Type'] == 'email'
                                    ? TextInputType.emailAddress
                                    : f['Type'] == 'url'
                                        ? TextInputType.url
                                        : f['Type'] == 'date'
                                            ? TextInputType.datetime
                                            : TextInputType.text,
                            decoration: InputDecoration(
                                labelText:
                                    '${f['Name']}${f['Required'] == true ? ' *' : ''}',
                                helperText: f['Type'] == 'autonumber'
                                    ? '主键由系统自动生成'
                                    : (f['Type'] == 'text'
                                        ? '最长 ${f['Length'] ?? 255} 个字符'
                                        : null),
                                hintText:
                                    f['Type'] == 'date' ? 'YYYY-MM-DD' : null),
                          )
                    ]))),
                actions: [
                  TextButton(
                      onPressed: () => Navigator.pop(c, false),
                      child: const Text('取消')),
                  FilledButton(
                      onPressed: () => Navigator.pop(c, true),
                      child: const Text('保存'))
                ]));
    if (ok != true) return;
    try {
      final values = {for (final f in fields) f['ID']: ctrls[f['ID']]!.text};
      final path =
          'databases/${widget.db['ID']}/tables/${table['ID']}/rows${existing == null ? '' : '/${existing['ID']}'}';
      await widget.api
          .call(existing == null ? 'POST' : 'PUT', path, {'Values': values});
      await load(start: 0);
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> importCsv() async {
    final file = await FilePicker.platform.pickFiles(
        type: FileType.custom, allowedExtensions: ['csv'], withData: true);
    if (file == null || file.files.single.bytes == null) return;
    try {
      final csv = utf8.decode(file.files.single.bytes!, allowMalformed: false);
      final result = await widget.api.call(
          'POST',
          'databases/${widget.db['ID']}/tables/${table['ID']}/import',
          {'CSV': csv}) as Json;
      await load(start: 0);
      if (mounted)
        ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(content: Text('已导入 ${result['Imported']} 行')));
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Future<void> exportCsv() async {
    try {
      final all = <Json>[];
      final total = (table['RowCount'] as int? ?? rows.length);
      for (var at = 0; at < total; at += 200) {
        final page = await widget.api.call('GET',
                'databases/${widget.db['ID']}/tables/${table['ID']}?limit=200&offset=$at&q=${Uri.encodeQueryComponent(search.text.trim())}')
            as Json;
        all.addAll((page['Rows'] as List).cast<Json>());
      }
      String cell(String value) => '"${value.replaceAll('"', '""')}"';
      final out = StringBuffer()
        ..writeln(fields.map((f) => cell(f['Name'] as String)).join(','));
      for (final row in all) {
        out.writeln(fields
            .map((f) => cell(row['Values']?[f['ID']]?.toString() ?? ''))
            .join(','));
      }
      await FilePicker.platform.saveFile(
          dialogTitle: '导出 CSV',
          fileName: '${table['Name']}.csv',
          bytes: utf8.encode('\uFEFF${out.toString()}'));
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  Widget recordFormCard(Json row) => Card(
          child: ListTile(
        title: Text(
            fields
                .map((f) => '${f['Name']}: ${row['Values']?[f['ID']] ?? ''}')
                .take(2)
                .join(' · '),
            maxLines: 2,
            overflow: TextOverflow.ellipsis),
        subtitle: Text(
            fields
                .skip(2)
                .map((f) => '${f['Name']}: ${row['Values']?[f['ID']] ?? ''}')
                .join(' · '),
            maxLines: 2,
            overflow: TextOverflow.ellipsis),
        onTap: () => addRow(row),
        trailing: IconButton(
            onPressed: () => addRow(row),
            icon: const Icon(Icons.edit_outlined)),
      ));

  @override
  Widget build(BuildContext context) => Scaffold(
      appBar: AppBar(title: Text(table['Name']), actions: [
        IconButton(
            tooltip: '设计视图',
            onPressed: () async {
              await widget.onDesign(table);
              await load();
            },
            icon: const Icon(Icons.design_services_outlined)),
        IconButton(
            tooltip: '导出 CSV',
            onPressed: exportCsv,
            icon: const Icon(Icons.download_outlined)),
        IconButton(
            tooltip: formView ? '切换到数据表视图' : '切换到记录表单视图',
            onPressed: () => setState(() => formView = !formView),
            icon: Icon(formView
                ? Icons.table_chart_outlined
                : Icons.view_agenda_outlined)),
        IconButton(
            tooltip: '导入 CSV',
            onPressed: importCsv,
            icon: const Icon(Icons.upload_file)),
        IconButton(
            tooltip: '录入记录',
            onPressed: () => addRow(),
            icon: const Icon(Icons.add))
      ]),
      body: Column(children: [
        if (error != null) errorMessage(context, error!),
        if (busy) const LinearProgressIndicator(),
        Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
            child: Row(children: [
              Expanded(
                  child: TextField(
                      controller: search,
                      decoration: InputDecoration(
                          labelText: '查找记录',
                          prefixIcon: const Icon(Icons.search),
                          suffixIcon: IconButton(
                              icon: const Icon(Icons.close),
                              onPressed: () {
                                search.clear();
                                load(start: 0);
                              }),
                          border: const OutlineInputBorder()),
                      onSubmitted: (_) => load(start: 0))),
              const SizedBox(width: 12),
              Text(
                  '${totalRows == 0 ? 0 : offset + 1}–${(offset + rows.length) > totalRows ? totalRows : offset + rows.length} / $totalRows'),
              IconButton(
                  tooltip: '上一页',
                  onPressed: offset > 0
                      ? () => load(start: (offset - 100) < 0 ? 0 : offset - 100)
                      : null,
                  icon: const Icon(Icons.chevron_left)),
              IconButton(
                  tooltip: '下一页',
                  onPressed: offset + rows.length < totalRows
                      ? () => load(start: offset + 100)
                      : null,
                  icon: const Icon(Icons.chevron_right))
            ])),
        Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
            child: Row(children: [
              ChoiceChip(
                  selected: !formView,
                  label: const Text('数据表视图'),
                  avatar: const Icon(Icons.grid_on, size: 18),
                  onSelected: (_) => setState(() => formView = false)),
              const SizedBox(width: 8),
              ChoiceChip(
                  selected: formView,
                  label: const Text('记录表单视图'),
                  avatar: const Icon(Icons.view_agenda_outlined, size: 18),
                  onSelected: (_) => setState(() => formView = true)),
              const Spacer(),
              TextButton.icon(
                  onPressed: () async {
                    await widget.onDesign(table);
                    await load();
                  },
                  icon: const Icon(Icons.design_services_outlined),
                  label: const Text('设计视图'))
            ])),
        Expanded(
            child: formView
                ? ListView(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    children: [for (final row in rows) recordFormCard(row)])
                : ListView(scrollDirection: Axis.horizontal, children: [
                    DataTable(columns: [
                      ...fields.map((f) => DataColumn(
                          label: Text(f['Name']),
                          onSort: (_, ascending) {
                            setState(() {
                              sortField = f['ID'];
                              sortDesc = !ascending;
                            });
                            load(start: 0);
                          })),
                      const DataColumn(label: Text('操作'))
                    ], rows: [
                      for (final row in rows)
                        DataRow(cells: [
                          ...fields.map((f) => DataCell(
                              ConstrainedBox(
                                  constraints:
                                      const BoxConstraints(maxWidth: 220),
                                  child: Text(row['Values']?[f['ID']] ?? '',
                                      maxLines: 2,
                                      overflow: TextOverflow.ellipsis)),
                              onTap: () => addRow(row))),
                          DataCell(
                              Row(mainAxisSize: MainAxisSize.min, children: [
                            IconButton(
                                onPressed: () => addRow(row),
                                icon: const Icon(Icons.edit_outlined)),
                            IconButton(
                                onPressed: () async {
                                  await widget.api.call('DELETE',
                                      'databases/${widget.db['ID']}/tables/${table['ID']}/rows/${row['ID']}');
                                  await load();
                                },
                                icon: const Icon(Icons.delete_outline))
                          ]))
                        ])
                    ])
                  ]))
      ]));
}
