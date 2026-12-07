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
  bool busy = false;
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
  bool busy = false;
  String? error;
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
    final fields = <Json>[];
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
                                var type = 'text';
                                var required = false;
                                var unique = false;
                                showDialog<void>(
                                    context: c,
                                    builder: (cc) => StatefulBuilder(builder: (cc, setField) => AlertDialog(
                                            title: const Text('添加文本字段'),
                                            content: Column(mainAxisSize: MainAxisSize.min, children: [
                                              TextField(controller: n, decoration: const InputDecoration(labelText: '字段名称')),
                                              DropdownButtonFormField<String>(initialValue: type, decoration: const InputDecoration(labelText: '字段类型'), items: const [DropdownMenuItem(value:'text',child:Text('文本')),DropdownMenuItem(value:'number',child:Text('数字')),DropdownMenuItem(value:'date',child:Text('日期')),DropdownMenuItem(value:'boolean',child:Text('是/否')),DropdownMenuItem(value:'email',child:Text('邮箱')),DropdownMenuItem(value:'url',child:Text('网址')),DropdownMenuItem(value:'choice',child:Text('单选'))], onChanged:(v)=>setField(()=>type=v??'text')),
                                              SwitchListTile(value: required, title: const Text('必填'), onChanged:(v)=>setField(()=>required=v)),
                                              SwitchListTile(value: unique, title: const Text('值唯一'), onChanged:(v)=>setField(()=>unique=v)),
                                            ]),
                                            actions: [
                                              FilledButton(
                                                  onPressed: () {
                                                    if (n.text
                                                        .trim()
                                                        .isNotEmpty)
                                                      setD(() => fields.add({
                                                            'ID': '',
                                                            'Name':
                                                                n.text.trim(),
                                                            'Type': type,
                                                            'Required': required,
                                                            'Unique': unique,
                                                            'Options': []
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
    if (result != true || name.text.trim().isEmpty || fields.isEmpty) return;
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
              label: const Text('分享设置'))
        ]),
        const SizedBox(height: 12),
        for (final t in (db['Tables'] as List? ?? []).cast<Json>())
          Card(
              child: ListTile(
                  leading: const Icon(Icons.table_chart_outlined),
                  title: Text(t['Name']),
                  subtitle: Text(
                      '${(t['Fields'] as List).length} 个字段 · ${t['RowCount'] ?? (t['Rows'] as List).length} 条记录'),
                  trailing: const Icon(Icons.chevron_right),
                  onTap: () => Navigator.push(
                      context,
                      MaterialPageRoute(
                          builder: (_) => DatabaseTableView(
                              api: widget.api,
                              db: db,
                              table: t))).then((_) => load())))
      ]));
}

class DatabaseTableView extends StatefulWidget {
  const DatabaseTableView(
      {super.key, required this.api, required this.db, required this.table});
  final Api api;
  final Json db, table;
  @override
  State<DatabaseTableView> createState() => _DatabaseTableViewState();
}

class _DatabaseTableViewState extends State<DatabaseTableView> {
  late Json table = widget.table;
  bool busy = false;
  String? error;
  List<Json> get fields => (table['Fields'] as List).cast<Json>();
  List<Json> get rows => (table['Rows'] as List? ?? []).cast<Json>();
  @override
  void initState() { super.initState(); load(); }
  Future<void> load() async {
    try {
      table = await widget.api.call(
          'GET', 'databases/${widget.db['ID']}/tables/${table['ID']}') as Json;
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
                        TextField(
                            controller: ctrls[f['ID']],
                            decoration: InputDecoration(
                                labelText:
                                    '${f['Name']}${f['Required'] == true ? ' *' : ''}'))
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
      await load();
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
      await load();
      if (mounted)
        ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(content: Text('已导入 ${result['Imported']} 行')));
    } catch (e) {
      setState(() => error = errorText(e));
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
      appBar: AppBar(title: Text(table['Name']), actions: [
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
        Expanded(
            child: ListView(scrollDirection: Axis.horizontal, children: [
          DataTable(columns: [
            ...fields.map((f) => DataColumn(label: Text(f['Name']))),
            const DataColumn(label: Text('操作'))
          ], rows: [
            for (final row in rows)
              DataRow(cells: [
                ...fields.map((f) => DataCell(ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 220),
                    child: Text(row['Values']?[f['ID']] ?? '',
                        maxLines: 2, overflow: TextOverflow.ellipsis)))),
                DataCell(Row(mainAxisSize: MainAxisSize.min, children: [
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

