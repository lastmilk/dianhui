package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Databases are persisted in the existing transactional state document. Fields
// have stable IDs so renaming a column never rewrites stored records.
type UserDatabase struct {
	ID, Name, Slug, Description, WorkspaceID string
	Tables                                   []DBTable
	PublicTables                             []string
	Public                                   bool
	CreatedAt, UpdatedAt                     time.Time
}
type DBTable struct {
	ID, Name             string
	Fields               []DBField
	Rows                 []DBRecord
	RowCount             int
	CreatedAt, UpdatedAt time.Time
}
type DBField struct {
	ID, Name, Type   string
	Required, Unique bool
	PrimaryKey       bool
	Length           int
	DefaultValue     string
	Options          []string
}
type DBRecord struct {
	ID                   string
	Values               map[string]string
	CreatedAt, UpdatedAt time.Time
}

type MySQLCredential struct {
	Username, Owner, DatabaseID, PasswordEncrypted string
	CreatedAt                                      time.Time
}

func dbToken() string { return token()[:20] }
func dbOwner(s *State, actor, id string) (UserDatabase, bool) {
	d, ok := s.Databases[actor][id]
	return d, ok
}
func dbRowsUsed(s *State, actor string) int {
	total := 0
	for _, d := range s.Databases[actor] {
		for _, t := range d.Tables {
			total += len(t.Rows)
		}
	}
	return total
}
func dbMetadata(d UserDatabase) UserDatabase {
	for i := range d.Tables {
		d.Tables[i].RowCount = len(d.Tables[i].Rows)
		d.Tables[i].Rows = []DBRecord{}
	}
	return d
}
func dbFieldType(t string) bool {
	switch t {
	case "text", "longtext", "integer", "number", "currency", "date", "boolean", "email", "url", "choice", "autonumber":
		return true
	}
	return false
}
func decodeCSVImport(w http.ResponseWriter, r *http.Request, in *struct{ CSV string }) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	d.DisallowUnknownFields()
	if e := d.Decode(in); e != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(e, &tooLarge) {
			return bad(413, "CSV 文件不能超过 4 MiB")
		}
		return bad(400, "CSV 请求格式无效")
	}
	if d.Decode(new(any)) != io.EOF {
		return bad(400, "CSV 请求格式无效")
	}
	if len(in.CSV) > 4<<20 {
		return bad(413, "CSV 文件不能超过 4 MiB")
	}
	return nil
}
func databasePrimaryField() DBField {
	return DBField{ID: dbToken(), Name: "ID", Type: "autonumber", Required: true, Unique: true, PrimaryKey: true}
}
func ensureDatabasePrimary(fields []DBField) []DBField {
	if len(fields) == 0 {
		return []DBField{databasePrimaryField()}
	}
	for _, f := range fields {
		if f.PrimaryKey || f.Type == "autonumber" {
			return fields
		}
	}
	return append([]DBField{databasePrimaryField()}, fields...)
}
func cleanFields(fields []DBField) error {
	if len(fields) > 100 {
		return bad(400, "每张表需要 1 至 100 个字段")
	}
	seen := map[string]bool{}
	names := map[string]bool{}
	primary := 0
	for i := range fields {
		f := &fields[i]
		f.Name = strings.TrimSpace(f.Name)
		if f.Name == "" || len(f.Name) > 80 || !dbFieldType(f.Type) {
			return bad(400, "字段名称或类型无效")
		}
		if f.ID == "" {
			f.ID = dbToken()
		}
		if seen[f.ID] {
			return bad(400, "字段标识重复")
		}
		seen[f.ID] = true
		if names[strings.ToLower(f.Name)] {
			return bad(400, "字段名称不能重复")
		}
		names[strings.ToLower(f.Name)] = true
		if f.Type == "choice" && len(f.Options) == 0 {
			return bad(400, "单选字段至少需要一个选项")
		}
		if len(f.Options) > 100 {
			return bad(400, "字段选项过多")
		}
		if f.Type == "autonumber" {
			f.PrimaryKey = true
			f.Required = true
			f.Unique = true
		}
		if f.PrimaryKey {
			primary++
			f.Required = true
			f.Unique = true
		}
		if f.Type == "text" {
			if f.Length == 0 {
				f.Length = 255
			}
			if f.Length < 1 || f.Length > 10000 {
				return bad(400, "短文本长度需为 1 至 10000："+f.Name)
			}
		}
		if f.Type == "autonumber" && f.ID == "" {
			f.ID = dbToken()
		}
		if f.Type == "longtext" {
			f.Length = 0
		}
	}
	if primary != 1 {
		return bad(400, "每张表必须且只能有一个主键")
	}
	for i := range fields {
		if fields[i].PrimaryKey && fields[i].Type != "autonumber" {
			fields[i].Required = true
			fields[i].Unique = true
		}
	}
	return nil
}
func validateRow(fields []DBField, values map[string]string, rows []DBRecord, except string) error {
	for _, f := range fields {
		v := strings.TrimSpace(values[f.ID])
		if f.Required && v == "" {
			return bad(400, "必填字段不能为空："+f.Name)
		}
		if len(v) > 10000 {
			return bad(400, "单元格内容不能超过 10000 个字符")
		}
		if f.Type == "text" && len([]rune(v)) > f.Length {
			return bad(400, "字段长度超出限制："+f.Name)
		}
		if v != "" {
			switch f.Type {
			case "number":
				if _, e := strconv.ParseFloat(v, 64); e != nil {
					return bad(400, "数字格式无效："+f.Name)
				}
			case "integer":
				if _, e := strconv.ParseInt(v, 10, 64); e != nil {
					return bad(400, "整数格式无效："+f.Name)
				}
			case "currency":
				if n, e := strconv.ParseFloat(v, 64); e != nil || n > 999999999999.99 || n < -999999999999.99 {
					return bad(400, "货币金额无效："+f.Name)
				}
			case "autonumber":
				if _, e := strconv.ParseUint(v, 10, 64); e != nil {
					return bad(400, "自动编号无效："+f.Name)
				}
			case "boolean":
				if v != "true" && v != "false" && v != "是" && v != "否" {
					return bad(400, "布尔值请填写是/否")
				}
			case "choice":
				found := false
				for _, o := range f.Options {
					if v == o {
						found = true
					}
				}
				if !found {
					return bad(400, "选项值无效："+f.Name)
				}
			case "date":
				if _, e := time.Parse("2006-01-02", v); e != nil {
					return bad(400, "日期格式请使用 YYYY-MM-DD："+f.Name)
				}
			case "email":
				if email(v) == "" {
					return bad(400, "邮箱格式无效："+f.Name)
				}
			case "url":
				u, e := url.ParseRequestURI(v)
				if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					return bad(400, "网址格式无效："+f.Name)
				}
			}
		}
		if f.Unique && v != "" {
			for _, r := range rows {
				if r.ID != except && r.Values[f.ID] == v {
					return bad(409, "唯一字段已存在相同值："+f.Name)
				}
			}
		}
	}
	return nil
}
func nextAutoNumber(fields []DBField, rows []DBRecord, batch []DBRecord, field DBField) string {
	max := uint64(0)
	scan := func(items []DBRecord) {
		for _, row := range items {
			n, e := strconv.ParseUint(row.Values[field.ID], 10, 64)
			if e == nil && n > max {
				max = n
			}
		}
	}
	scan(rows)
	scan(batch)
	return strconv.FormatUint(max+1, 10)
}
func (a *App) databaseAPI(w http.ResponseWriter, r *http.Request, s *State, actor, path string, out *any) (bool, error) {
	if path != "databases" && !strings.HasPrefix(path, "databases/") {
		return false, nil
	}
	parts := strings.Split(path, "/")
	now := time.Now().UTC()
	if s.Databases[actor] == nil {
		s.Databases[actor] = map[string]UserDatabase{}
	}
	if len(parts) == 1 {
		switch r.Method {
		case "GET":
			list := make([]UserDatabase, 0, len(s.Databases[actor]))
			for _, d := range s.Databases[actor] {
				list = append(list, dbMetadata(d))
			}
			*out = list
			return true, nil
		case "POST":
			var in struct{ Name, Slug, Description, WorkspaceID string }
			if e := decode(w, r, &in); e != nil {
				return true, e
			}
			in.Name = strings.TrimSpace(in.Name)
			in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
			if in.Name == "" || len(in.Name) > 100 || !validSlug(in.Slug) || len(s.Databases[actor]) >= 10 {
				return true, bad(400, "数据库名称、地址或数量无效")
			}
			if in.WorkspaceID == "" {
				for id, ws := range s.Workspaces {
					if ws.Personal && ws.Owner == actor {
						in.WorkspaceID = id
						break
					}
				}
			}
			if !workspaceAllows(s, actor, in.WorkspaceID, "create") {
				return true, bad(403, "没有此工作区的创建权限")
			}
			for _, d := range s.Databases[actor] {
				if d.Slug == in.Slug {
					return true, bad(409, "数据库地址已使用")
				}
			}
			d := UserDatabase{ID: dbToken(), Name: in.Name, Slug: in.Slug, Description: strings.TrimSpace(in.Description), WorkspaceID: in.WorkspaceID, Tables: []DBTable{}, PublicTables: []string{}, CreatedAt: now, UpdatedAt: now}
			s.Databases[actor][d.ID] = d
			*out = dbMetadata(d)
			return true, nil
		default:
			return true, bad(405, "不支持的请求方法")
		}
	}
	d, ok := dbOwner(s, actor, parts[1])
	if !ok {
		return true, bad(404, "数据库不存在")
	}
	if !workspaceAllows(s, actor, d.WorkspaceID, "read") {
		return true, bad(403, "没有访问权限")
	}
	if len(parts) == 2 {
		switch r.Method {
		case "GET":
			*out = dbMetadata(d)
			return true, nil
		case "PUT":
			if !workspaceAllows(s, actor, d.WorkspaceID, "write") {
				return true, bad(403, "没有编辑权限")
			}
			var in struct{ Name, Description string }
			if e := decode(w, r, &in); e != nil {
				return true, e
			}
			if strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 {
				return true, bad(400, "数据库名称无效")
			}
			d.Name = strings.TrimSpace(in.Name)
			d.Description = strings.TrimSpace(in.Description)
			d.UpdatedAt = now
			s.Databases[actor][d.ID] = d
			*out = d
			return true, nil
		case "DELETE":
			if !workspaceAllows(s, actor, d.WorkspaceID, "members") {
				return true, bad(403, "只有工作区管理员可以删除")
			}
			delete(s.Databases[actor], d.ID)
			return true, nil
		}
	}
	if len(parts) == 3 && parts[2] == "sharing" && r.Method == "PUT" {
		if !workspaceAllows(s, actor, d.WorkspaceID, "write") {
			return true, bad(403, "没有编辑权限")
		}
		var in struct {
			Public       bool
			PublicTables []string
		}
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		ids := map[string]bool{}
		for _, t := range d.Tables {
			ids[t.ID] = true
		}
		for _, id := range in.PublicTables {
			if !ids[id] {
				return true, bad(400, "公开表不存在")
			}
		}
		d.Public = in.Public
		d.PublicTables = in.PublicTables
		d.UpdatedAt = now
		s.Databases[actor][d.ID] = d
		*out = d
		return true, nil
	}
	if len(parts) == 3 && parts[2] == "remote-access" {
		if !workspaceAllows(s, actor, d.WorkspaceID, "read") {
			return true, bad(403, "没有访问权限")
		}
		account := s.Accounts[findAccountEmail(s, actor)]
		if account.MembershipTier != "member" || (!account.MembershipUntil.IsZero() && !account.MembershipUntil.After(now)) {
			return true, bad(403, "MySQL 远程直连仅对有效会员开放")
		}
		switch r.Method {
		case "GET":
			list := []map[string]any{}
			for _, c := range s.MySQLCredentials {
				if c.Owner == actor && c.DatabaseID == d.ID {
					list = append(list, map[string]any{"Username": c.Username, "Database": d.Slug, "CreatedAt": c.CreatedAt})
				}
			}
			*out = map[string]any{"Host": env("DIANHUI_MYSQL_PUBLIC_HOST", "dianhui.linjade.com"), "Port": env("DIANHUI_MYSQL_PUBLIC_PORT", "3307"), "TLS": true, "Credentials": list}
			return true, nil
		case "POST":
			if !accountHasRemoteMySQL(account, now) {
				return true, bad(403, "当前会员方案未开放 MySQL 远程连接")
			}
			for username, c := range s.MySQLCredentials {
				if c.Owner == actor && c.DatabaseID == d.ID {
					delete(s.MySQLCredentials, username)
				}
			}
			username, secret := "dh_"+token()[:16], token()
			sealed, err := a.sealSecret(secret)
			if err != nil {
				return true, bad(500, "凭据加密失败")
			}
			s.MySQLCredentials[username] = MySQLCredential{Username: username, Owner: actor, DatabaseID: d.ID, PasswordEncrypted: sealed, CreatedAt: now}
			*out = map[string]any{"Host": env("DIANHUI_MYSQL_PUBLIC_HOST", "dianhui.linjade.com"), "Port": env("DIANHUI_MYSQL_PUBLIC_PORT", "3307"), "Database": d.Slug, "Username": username, "Password": secret, "TLS": true}
			return true, nil
		case "DELETE":
			for username, c := range s.MySQLCredentials {
				if c.Owner == actor && c.DatabaseID == d.ID {
					delete(s.MySQLCredentials, username)
				}
			}
			*out = map[string]bool{"Revoked": true}
			return true, nil
		default:
			return true, bad(405, "不支持的请求方法")
		}
	}
	if len(parts) < 3 || parts[2] != "tables" {
		return true, bad(404, "接口不存在")
	}
	if len(parts) == 3 && r.Method == "POST" {
		if !workspaceAllows(s, actor, d.WorkspaceID, "write") {
			return true, bad(403, "没有编辑权限")
		}
		if len(d.Tables) >= 20 {
			return true, bad(400, "每个数据库最多支持 20 张表")
		}
		var in DBTable
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" || len(in.Name) > 100 {
			return true, bad(400, "表名称无效")
		}
		in.Fields = ensureDatabasePrimary(in.Fields)
		if e := cleanFields(in.Fields); e != nil {
			return true, e
		}
		in.ID = dbToken()
		in.Rows = []DBRecord{}
		in.CreatedAt = now
		in.UpdatedAt = now
		d.Tables = append(d.Tables, in)
		d.UpdatedAt = now
		s.Databases[actor][d.ID] = d
		*out = in
		return true, nil
	}
	if len(parts) < 4 {
		return true, bad(404, "接口不存在")
	}
	ti := -1
	for i := range d.Tables {
		if d.Tables[i].ID == parts[3] {
			ti = i
		}
	}
	if ti < 0 {
		return true, bad(404, "数据表不存在")
	}
	t := d.Tables[ti]
	if len(parts) == 4 {
		switch r.Method {
		case "GET":
			q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
			all := make([]DBRecord, 0, len(t.Rows))
			for _, row := range t.Rows {
				match := q == ""
				for _, v := range row.Values {
					if strings.Contains(strings.ToLower(v), q) {
						match = true
					}
				}
				if match {
					all = append(all, row)
				}
			}
			sortID := r.URL.Query().Get("sort")
			desc := r.URL.Query().Get("desc") == "true"
			if sortID != "" {
				sort.SliceStable(all, func(i, j int) bool {
					a, b := all[i].Values[sortID], all[j].Values[sortID]
					less := strings.ToLower(a) < strings.ToLower(b)
					if _, e := strconv.ParseFloat(a, 64); e == nil {
						if nb, e := strconv.ParseFloat(b, 64); e == nil {
							na, _ := strconv.ParseFloat(a, 64)
							less = na < nb
						}
					}
					if desc {
						return !less && a != b
					}
					return less
				})
			}
			offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			if offset < 0 {
				offset = 0
			}
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			if limit < 1 || limit > 200 {
				limit = 100
			}
			t.RowCount = len(all)
			end := offset + limit
			if offset > len(all) {
				offset = len(all)
			}
			if end > len(all) {
				end = len(all)
			}
			t.Rows = all[offset:end]
			*out = t
			return true, nil
		case "PUT":
			if !workspaceAllows(s, actor, d.WorkspaceID, "write") {
				return true, bad(403, "没有编辑权限")
			}
			var in DBTable
			if e := decode(w, r, &in); e != nil {
				return true, e
			}
			in.Name = strings.TrimSpace(in.Name)
			if in.Name == "" || len(in.Name) > 100 {
				return true, bad(400, "表名称无效")
			}
			in.Fields = ensureDatabasePrimary(in.Fields)
			if e := cleanFields(in.Fields); e != nil {
				return true, e
			}
			for _, row := range t.Rows {
				if e := validateRow(in.Fields, row.Values, nil, row.ID); e != nil {
					return true, bad(409, "字段调整后已有记录不符合新结构："+e.Error())
				}
			}
			for _, f := range in.Fields {
				if f.Unique {
					seen := map[string]bool{}
					for _, row := range t.Rows {
						v := row.Values[f.ID]
						if v != "" && seen[v] {
							return true, bad(409, "字段调整后现存数据违反唯一约束："+f.Name)
						}
						seen[v] = true
					}
				}
			}
			t.Name = in.Name
			t.Fields = in.Fields
			t.UpdatedAt = now
			d.Tables[ti] = t
			d.UpdatedAt = now
			s.Databases[actor][d.ID] = d
			*out = t
			return true, nil
		case "DELETE":
			if !workspaceAllows(s, actor, d.WorkspaceID, "write") {
				return true, bad(403, "没有编辑权限")
			}
			d.Tables = append(d.Tables[:ti], d.Tables[ti+1:]...)
			for i, id := range d.PublicTables {
				if id == t.ID {
					d.PublicTables = append(d.PublicTables[:i], d.PublicTables[i+1:]...)
					break
				}
			}
			s.Databases[actor][d.ID] = d
			return true, nil
		}
	}
	if len(parts) == 5 && parts[4] == "import" && r.Method == "POST" {
		if !workspaceAllows(s, actor, d.WorkspaceID, "write") {
			return true, bad(403, "没有编辑权限")
		}
		var in struct{ CSV string }
		if e := decodeCSVImport(w, r, &in); e != nil {
			return true, e
		}
		cr := csv.NewReader(strings.NewReader(strings.TrimPrefix(in.CSV, "\ufeff")))
		cr.FieldsPerRecord = -1
		header, e := cr.Read()
		if e != nil {
			return true, bad(400, "CSV 文件缺少标题行")
		}
		mapping := make([]int, len(t.Fields))
		for i := range mapping {
			mapping[i] = -1
		}
		for j, h := range header {
			for i, f := range t.Fields {
				if strings.EqualFold(strings.TrimSpace(h), f.Name) {
					mapping[i] = j
				}
			}
		}
		batch := []DBRecord{}
		for {
			record, e := cr.Read()
			if e == io.EOF {
				break
			}
			if e != nil {
				return true, bad(400, "CSV 格式错误")
			}
			if len(batch) >= 2000 {
				return true, bad(400, "单次最多导入 2000 行")
			}
			v := map[string]string{}
			for i, f := range t.Fields {
				if f.Type == "autonumber" {
					v[f.ID] = nextAutoNumber(t.Fields, t.Rows, batch, f)
				} else if mapping[i] >= 0 && mapping[i] < len(record) {
					v[f.ID] = record[mapping[i]]
				} else {
					v[f.ID] = f.DefaultValue
				}
			}
			for _, old := range t.Rows {
				if e := validateRow(t.Fields, v, append(t.Rows, batch...), ""); e != nil {
					return true, fmt.Errorf("CSV 第 %d 行：%w", len(batch)+2, e)
				}
				_ = old
			}
			batch = append(batch, DBRecord{ID: dbToken(), Values: v, CreatedAt: now, UpdatedAt: now})
		}
		if len(t.Rows)+len(batch) > 2000 || dbRowsUsed(s, actor)+len(batch) > 50000 {
			return true, bad(400, "每张表最多 2000 行，账户最多 50000 行")
		}
		t.Rows = append(t.Rows, batch...)
		t.UpdatedAt = now
		d.Tables[ti] = t
		s.Databases[actor][d.ID] = d
		*out = map[string]any{"Imported": len(batch)}
		return true, nil
	}
	if len(parts) == 5 && parts[4] == "rows" {
		if !workspaceAllows(s, actor, d.WorkspaceID, "read") {
			return true, bad(403, "没有查看权限")
		}
		switch r.Method {
		case "GET":
			q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
			rows := []DBRecord{}
			for _, row := range t.Rows {
				match := q == ""
				for _, v := range row.Values {
					if strings.Contains(strings.ToLower(v), q) {
						match = true
					}
				}
				if match {
					rows = append(rows, row)
				}
			}
			*out = rows
			return true, nil
		case "POST":
			if !workspaceAllows(s, actor, d.WorkspaceID, "write") {
				return true, bad(403, "没有编辑权限")
			}
			var in struct{ Values map[string]string }
			if e := decode(w, r, &in); e != nil {
				return true, e
			}
			if len(t.Rows) >= 2000 || dbRowsUsed(s, actor) >= 50000 {
				return true, bad(400, "每张表最多 2000 行，账户最多 50000 行")
			}
			if in.Values == nil {
				in.Values = map[string]string{}
			}
			for _, f := range t.Fields {
				if f.Type == "autonumber" {
					in.Values[f.ID] = nextAutoNumber(t.Fields, t.Rows, nil, f)
				}
			}
			if e := validateRow(t.Fields, in.Values, t.Rows, ""); e != nil {
				return true, e
			}
			row := DBRecord{ID: dbToken(), Values: in.Values, CreatedAt: now, UpdatedAt: now}
			t.Rows = append(t.Rows, row)
			d.Tables[ti] = t
			s.Databases[actor][d.ID] = d
			*out = row
			return true, nil
		}
	}
	if len(parts) == 6 && parts[4] == "rows" {
		if !workspaceAllows(s, actor, d.WorkspaceID, "write") {
			return true, bad(403, "没有编辑权限")
		}
		ri := -1
		for i := range t.Rows {
			if t.Rows[i].ID == parts[5] {
				ri = i
			}
		}
		if ri < 0 {
			return true, bad(404, "记录不存在")
		}
		switch r.Method {
		case "PUT":
			var in struct{ Values map[string]string }
			if e := decode(w, r, &in); e != nil {
				return true, e
			}
			if in.Values == nil {
				in.Values = map[string]string{}
			}
			for _, f := range t.Fields {
				if f.Type == "autonumber" {
					in.Values[f.ID] = t.Rows[ri].Values[f.ID]
				}
			}
			if e := validateRow(t.Fields, in.Values, t.Rows, t.Rows[ri].ID); e != nil {
				return true, e
			}
			t.Rows[ri].Values = in.Values
			t.Rows[ri].UpdatedAt = now
		case "DELETE":
			t.Rows = append(t.Rows[:ri], t.Rows[ri+1:]...)
		default:
			return true, bad(405, "不支持的请求方法")
		}
		d.Tables[ti] = t
		s.Databases[actor][d.ID] = d
		return true, nil
	}
	return true, bad(404, "接口不存在")
}

func (a *App) publicDatabase(w http.ResponseWriter, r *http.Request, owner, slug string) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "method not allowed", 405)
		return
	}
	var state []byte
	if a.DB.QueryRowContext(r.Context(), "SELECT data FROM dianhui_state WHERE id=1").Scan(&state) != nil {
		http.NotFound(w, r)
		return
	}
	var s State
	if json.Unmarshal(state, &s) != nil {
		http.NotFound(w, r)
		return
	}
	if blocked, _ := accountRestriction(&s, owner, "databases"); blocked {
		http.NotFound(w, r)
		return
	}
	var d UserDatabase
	for _, v := range s.Databases[owner] {
		if v.Slug == slug && v.Public {
			d = v
			break
		}
	}
	if d.ID == "" {
		http.NotFound(w, r)
		return
	}
	allowed := map[string]bool{}
	for _, id := range d.PublicTables {
		allowed[id] = true
	}
	tables := []DBTable{}
	for _, t := range d.Tables {
		if allowed[t.ID] {
			tables = append(tables, t)
		}
	}
	selected := ""
	if len(tables) > 0 {
		selected = tables[0].ID
	}
	for _, t := range tables {
		if r.URL.Query().Get("table") == t.ID {
			selected = t.ID
		}
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	var current *DBTable
	for i := range tables {
		if tables[i].ID == selected {
			current = &tables[i]
		}
	}
	rows := []DBRecord{}
	if current != nil {
		for _, row := range current.Rows {
			match := q == ""
			for _, v := range row.Values {
				if strings.Contains(strings.ToLower(v), strings.ToLower(q)) {
					match = true
				}
			}
			if match {
				rows = append(rows, row)
			}
		}
	}
	if len(rows) > 200 {
		rows = rows[:200]
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'")
	if r.Method == "HEAD" {
		return
	}
	publicDatabaseRender(w, d, tables, selected, q, current, rows)
}

// publicDatabaseFeed exposes only rows from a table explicitly enabled for
// public sharing. It is designed for blog embeds, so it always reflects the
// latest saved records rather than the static-site build snapshot.
func (a *App) publicDatabaseFeed(w http.ResponseWriter, r *http.Request, owner, slug, tableID string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var result any
	err := a.view(r.Context(), func(s *State) error {
		if blocked, _ := accountRestriction(s, owner, "databases"); blocked {
			return bad(http.StatusNotFound, "not found")
		}
		for _, db := range s.Databases[owner] {
			if db.Slug != slug || !db.Public {
				continue
			}
			allowed := false
			for _, id := range db.PublicTables {
				if id == tableID {
					allowed = true
					break
				}
			}
			if !allowed {
				break
			}
			for _, table := range db.Tables {
				if table.ID == tableID {
					rows := table.Rows
					if len(rows) > 500 {
						rows = rows[:500]
					}
					result = map[string]any{"Database": db.Name, "Table": table.Name, "Fields": table.Fields, "Records": rows}
					return nil
				}
			}
		}
		return bad(http.StatusNotFound, "not found")
	})
	if err != nil || result == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}
func publicDatabaseRender(w io.Writer, d UserDatabase, tables []DBTable, selected, q string, t *DBTable, rows []DBRecord) {
	type viewrow map[string]string
	vr := []viewrow{}
	for _, r := range rows {
		vr = append(vr, viewrow(r.Values))
	}
	const tmpl = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.DB.Name}} · 数据查阅</title><style>body{font:16px system-ui,sans-serif;background:#f4f6fb;color:#182338;margin:0;padding:28px}main{max-width:1080px;margin:auto;background:white;border-radius:16px;padding:28px;box-shadow:0 8px 32px #18233812}h1{margin-top:0}form{display:flex;gap:10px;flex-wrap:wrap;margin:20px 0}input,select,button{font:inherit;padding:10px 12px;border:1px solid #ccd3e0;border-radius:8px}button{background:#2458d3;color:white;border:0}div{overflow:auto}table{border-collapse:collapse;width:100%}th,td{text-align:left;padding:12px;border-bottom:1px solid #e6e9f0;max-width:420px;word-break:break-word}th{background:#f8f9fc}p{color:#667085}</style><main><h1>{{.DB.Name}}</h1><p>{{.DB.Description}}</p><form method="get"><select name="table">{{range .Tables}}<option value="{{.ID}}" {{if eq .ID $.Selected}}selected{{end}}>{{.Name}}</option>{{end}}</select><input name="q" value="{{.Query}}" placeholder="查找记录"><button>搜索</button></form>{{if .Current}}<div><table><thead><tr>{{range .Current.Fields}}<th>{{.Name}}</th>{{end}}</tr></thead><tbody>{{range .Rows}}<tr>{{ $row := . }}{{range $.Current.Fields}}<td>{{index $row .ID}}</td>{{end}}</tr>{{else}}<tr><td colspan="20">没有找到记录</td></tr>{{end}}</tbody></table></div>{{else}}<p>暂未开放可查阅的数据表</p>{{end}}</main></html>`
	template.Must(template.New("db").Funcs(template.FuncMap{"eq": func(a, b string) bool { return a == b }}).Parse(tmpl)).Execute(w, map[string]any{"DB": d, "Tables": tables, "Selected": selected, "Query": q, "Current": t, "Rows": vr})
}
