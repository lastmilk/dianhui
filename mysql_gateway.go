package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	mysql "github.com/go-mysql-org/go-mysql/mysql"
	"github.com/go-mysql-org/go-mysql/server"
)

// The gateway intentionally exposes a small, safe SQL subset over the MySQL
// wire protocol. Identifiers are resolved against the selected Dianhui table;
// no SQL is forwarded to PostgreSQL and no cross-tenant query is possible.
type mysqlGatewayHandler struct {
	app             *App
	user, database  string
	dbID, mysqlUser string
}

type mysqlAuthHandler struct {
	app   *App
	query *mysqlGatewayHandler
}

func (h *mysqlAuthHandler) GetCredential(username string) (server.Credential, bool, error) {
	var credential MySQLCredential
	var secret string
	err := h.app.view(contextBackground(), func(s *State) error {
		credential = s.MySQLCredentials[username]
		if credential.Username == "" {
			return nil
		}
		account := s.Accounts[findAccountEmail(s, credential.Owner)]
		if !accountHasRemoteMySQL(account, time.Now()) {
			credential = MySQLCredential{}
			return nil
		}
		if blocked, _ := accountRestriction(s, credential.Owner, "databases"); blocked {
			credential = MySQLCredential{}
			return nil
		}
		if _, ok := dbOwner(s, credential.Owner, credential.DatabaseID); !ok {
			credential = MySQLCredential{}
			return nil
		}
		return nil
	})
	if err != nil || credential.Username == "" {
		return server.Credential{}, false, err
	}
	secret, err = h.app.openSecret(credential.PasswordEncrypted)
	if err != nil || secret == "" {
		return server.Credential{}, false, err
	}
	h.query.user, h.query.dbID = credential.Owner, credential.DatabaseID
	h.query.mysqlUser = credential.Username
	return server.Credential{Passwords: []string{secret}, AuthPluginName: mysql.AUTH_NATIVE_PASSWORD}, true, nil
}

func (h *mysqlAuthHandler) OnAuthSuccess(conn *server.Conn) error {
	if conn.GetUser() == "" || h.query.user == "" {
		return errors.New("access denied")
	}
	if _, ok := conn.Conn.Conn.(*tls.Conn); !ok {
		return errors.New("TLS is required for remote database connections")
	}
	var db UserDatabase
	err := h.query.app.view(contextBackground(), func(s *State) error { db, _ = dbOwner(s, h.query.user, h.query.dbID); return nil })
	if err != nil || db.ID == "" {
		return errors.New("database unavailable")
	}
	if h.query.database != "" && !strings.EqualFold(h.query.database, db.Slug) {
		return errors.New("access denied")
	}
	return nil
}
func (h *mysqlAuthHandler) OnAuthFailure(_ *server.Conn, _ error) {}

// contextBackground is kept local to avoid retaining a client-controlled
// context beyond an individual MySQL packet.
func contextBackground() context.Context { return context.Background() }

func (a *App) serveMySQL(address, certFile, keyFile string) error {
	if certFile == "" || keyFile == "" {
		return errors.New("MySQL gateway requires TLS certificate and key paths")
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return fmt.Errorf("load MySQL TLS certificate: %w", err)
	}
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	protocol := server.NewServer("8.0.36-dianhui", mysql.DEFAULT_COLLATION_ID, mysql.AUTH_NATIVE_PASSWORD, nil, tlsConfig)
	protocol.MaxAllowedPacket = 4 << 20
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		go func(raw net.Conn) {
			defer raw.Close()
			_ = raw.SetDeadline(time.Now().Add(10 * time.Minute))
			h := &mysqlGatewayHandler{app: a}
			auth := &mysqlAuthHandler{app: a, query: h}
			connection, err := protocol.NewCustomizedConn(raw, auth, h)
			if err != nil {
				return
			}
			for {
				if err := connection.HandleCommand(); err != nil {
					return
				}
				_ = raw.SetDeadline(time.Now().Add(10 * time.Minute))
			}
		}(conn)
	}
}

type mysqlToken struct {
	kind  byte
	value string
}

func lexMySQL(q string) ([]mysqlToken, error) {
	if len(q) > 64<<10 {
		return nil, errors.New("query too large")
	}
	tokens := make([]mysqlToken, 0, 32)
	for i := 0; i < len(q); {
		c := q[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '#' || (c == '-' && i+1 < len(q) && q[i+1] == '-') || (c == '/' && i+1 < len(q) && q[i+1] == '*') {
			return nil, errors.New("SQL comments are not supported")
		}
		if c == '\'' || c == '"' {
			quote := c
			i++
			var b strings.Builder
			closed := false
			for i < len(q) {
				if q[i] == '\\' && i+1 < len(q) {
					i++
					b.WriteByte(q[i])
					i++
					continue
				}
				if q[i] == quote {
					if i+1 < len(q) && q[i+1] == quote {
						b.WriteByte(quote)
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				if q[i] == 0 {
					return nil, errors.New("invalid value")
				}
				b.WriteByte(q[i])
				i++
			}
			if !closed {
				return nil, errors.New("unterminated string")
			}
			tokens = append(tokens, mysqlToken{'s', b.String()})
			continue
		}
		if c == '`' {
			i++
			var b strings.Builder
			closed := false
			for i < len(q) {
				if q[i] == '`' {
					if i+1 < len(q) && q[i+1] == '`' {
						b.WriteByte('`')
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				b.WriteByte(q[i])
				i++
			}
			if !closed || b.Len() == 0 {
				return nil, errors.New("invalid identifier")
			}
			tokens = append(tokens, mysqlToken{'i', b.String()})
			continue
		}
		if isSQLWord(c) {
			start := i
			i++
			for i < len(q) && (isSQLWord(q[i]) || q[i] >= '0' && q[i] <= '9') {
				i++
			}
			tokens = append(tokens, mysqlToken{'i', q[start:i]})
			continue
		}
		if c >= '0' && c <= '9' {
			start := i
			i++
			for i < len(q) && ((q[i] >= '0' && q[i] <= '9') || q[i] == '.') {
				i++
			}
			v := q[start:i]
			if strings.Count(v, ".") > 1 {
				return nil, errors.New("invalid number")
			}
			tokens = append(tokens, mysqlToken{'n', v})
			continue
		}
		if strings.ContainsRune("(),.*=<>!?;", rune(c)) {
			if c == ';' && i+1 < len(q) {
				return nil, errors.New("multiple statements are not supported")
			}
			if i+1 < len(q) && (q[i:i+2] == "<=" || q[i:i+2] == ">=" || q[i:i+2] == "<>" || q[i:i+2] == "!=") {
				tokens = append(tokens, mysqlToken{'o', q[i : i+2]})
				i += 2
			} else {
				tokens = append(tokens, mysqlToken{'p', string(c)})
				i++
			}
			continue
		}
		return nil, errors.New("unsupported SQL character")
	}
	if len(tokens) > 500 {
		return nil, errors.New("too many SQL tokens")
	}
	if len(tokens) > 0 && tokens[len(tokens)-1].value == ";" {
		tokens = tokens[:len(tokens)-1]
	}
	return tokens, nil
}
func isSQLWord(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

type mysqlParser struct {
	t []mysqlToken
	i int
}

func (p *mysqlParser) peek() mysqlToken {
	if p.i >= len(p.t) {
		return mysqlToken{}
	}
	return p.t[p.i]
}
func (p *mysqlParser) take() mysqlToken {
	t := p.peek()
	if p.i < len(p.t) {
		p.i++
	}
	return t
}
func (p *mysqlParser) word(w string) bool {
	if strings.EqualFold(p.peek().value, w) {
		p.i++
		return true
	}
	return false
}
func (p *mysqlParser) expectWord(w string) error {
	if !p.word(w) {
		return fmt.Errorf("expected %s", w)
	}
	return nil
}
func (p *mysqlParser) punct(v string) bool {
	if p.peek().value == v {
		p.i++
		return true
	}
	return false
}
func (p *mysqlParser) expectPunct(v string) error {
	if !p.punct(v) {
		return fmt.Errorf("expected %s", v)
	}
	return nil
}
func (p *mysqlParser) ident() (string, error) {
	t := p.take()
	if t.kind != 'i' || t.value == "" {
		return "", errors.New("expected identifier")
	}
	return t.value, nil
}
func (p *mysqlParser) value() (string, error) {
	t := p.take()
	if t.kind == 's' || t.kind == 'n' {
		return t.value, nil
	}
	if t.kind == 'i' && (strings.EqualFold(t.value, "null") || strings.EqualFold(t.value, "true") || strings.EqualFold(t.value, "false")) {
		return strings.ToLower(t.value), nil
	}
	return "", errors.New("expected literal value")
}

type mysqlCondition struct{ field, op, value string }

func (p *mysqlParser) conditions() ([]mysqlCondition, error) {
	var out []mysqlCondition
	for {
		field, err := p.ident()
		if err != nil {
			return nil, err
		}
		op := p.take().value
		if op != "=" && op != "!=" && op != "<>" && op != "<" && op != "<=" && op != ">" && op != ">=" {
			return nil, errors.New("only simple comparisons are supported")
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		out = append(out, mysqlCondition{field, op, v})
		if !p.word("and") {
			break
		}
	}
	return out, nil
}
func (p *mysqlParser) tableName(selected string) (string, error) {
	name, err := p.ident()
	if err != nil {
		return "", err
	}
	if p.punct(".") {
		if !strings.EqualFold(name, selected) {
			return "", errors.New("cross-database access denied")
		}
		name, err = p.ident()
	}
	return name, err
}
func compareMySQL(a, b, op string) bool {
	cmp := strings.Compare(strings.ToLower(a), strings.ToLower(b))
	if na, e := strconv.ParseFloat(a, 64); e == nil {
		if nb, e := strconv.ParseFloat(b, 64); e == nil {
			if na < nb {
				cmp = -1
			} else if na > nb {
				cmp = 1
			} else {
				cmp = 0
			}
		}
	}
	switch op {
	case "=":
		return cmp == 0
	case "!=", "<>":
		return cmp != 0
	case "<":
		return cmp < 0
	case "<=":
		return cmp <= 0
	case ">":
		return cmp > 0
	case ">=":
		return cmp >= 0
	}
	return false
}
func mysqlOK(affected uint64) *mysql.Result { return &mysql.Result{AffectedRows: affected} }

func (h *mysqlGatewayHandler) UseDB(name string) error {
	if name != "" && !validSlug(strings.ToLower(name)) {
		return errors.New("database not found")
	}
	h.database = strings.ToLower(name)
	return nil
}
func (h *mysqlGatewayHandler) HandleQuery(query string) (*mysql.Result, error) {
	return h.execute(query, nil)
}
func (h *mysqlGatewayHandler) HandleFieldList(table, wildcard string) ([]*mysql.Field, error) {
	return nil, errors.New("field list not supported")
}
func (h *mysqlGatewayHandler) HandleStmtPrepare(query string) (int, int, any, error) {
	tokens, err := lexMySQL(query)
	if err != nil {
		return 0, 0, nil, err
	}
	count := 0
	for _, t := range tokens {
		if t.kind == 'p' && t.value == "?" {
			count++
		}
	}
	return count, 0, query, nil
}
func (h *mysqlGatewayHandler) HandleStmtExecute(_ any, query string, args []any) (*mysql.Result, error) {
	tokens, err := lexMySQL(query)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	ai := 0
	for _, t := range tokens {
		if t.value == "?" {
			if ai >= len(args) {
				return nil, errors.New("missing prepared parameter")
			}
			v := args[ai]
			ai++
			switch x := v.(type) {
			case nil:
				b.WriteString("NULL")
			case []byte:
				b.WriteString(mysqlQuote(string(x)))
			case string:
				b.WriteString(mysqlQuote(x))
			case int64, uint64, int32, uint32, int, uint, float64, float32:
				b.WriteString(fmt.Sprint(x))
			default:
				return nil, errors.New("unsupported prepared parameter type")
			}
			continue
		}
		if t.kind == 's' {
			b.WriteString(mysqlQuote(t.value))
		} else if t.kind == 'i' {
			if strings.ContainsAny(t.value, "` ") {
				b.WriteString("`" + strings.ReplaceAll(t.value, "`", "``") + "`")
			} else {
				b.WriteString(t.value)
			}
		} else {
			b.WriteString(t.value)
		}
		b.WriteByte(' ')
	}
	if ai != len(args) {
		return nil, errors.New("unexpected prepared parameter")
	}
	return h.execute(b.String(), nil)
}
func mysqlQuote(s string) string {
	return "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'", "\x00", "").Replace(s) + "'"
}
func (h *mysqlGatewayHandler) HandleStmtClose(any) error             { return nil }
func (h *mysqlGatewayHandler) HandleOtherCommand(byte, []byte) error { return nil }

func (h *mysqlGatewayHandler) loadDB(s *State) (UserDatabase, error) {
	if h.user == "" || h.database == "" {
		return UserDatabase{}, errors.New("select a database first")
	}
	if blocked, _ := accountRestriction(s, h.user, "databases"); blocked {
		return UserDatabase{}, errors.New("database access is suspended")
	}
	account := s.Accounts[findAccountEmail(s, h.user)]
	if account.Banned || account.Deleted || !accountHasRemoteMySQL(account, time.Now()) {
		return UserDatabase{}, errors.New("membership required")
	}
	validCredential := false
	for username, credential := range s.MySQLCredentials {
		if username == h.mysqlUser && credential.Owner == h.user && credential.DatabaseID == h.dbID {
			validCredential = true
			break
		}
	}
	if !validCredential {
		return UserDatabase{}, errors.New("database credential revoked")
	}
	for _, db := range s.Databases[h.user] {
		if db.ID == h.dbID && strings.EqualFold(db.Slug, h.database) {
			return db, nil
		}
	}
	return UserDatabase{}, errors.New("database not found")
}
func findSQLTable(db *UserDatabase, name string) (int, *DBTable, error) {
	for i := range db.Tables {
		if strings.EqualFold(db.Tables[i].Name, name) {
			return i, &db.Tables[i], nil
		}
	}
	return -1, nil, errors.New("table not found")
}
func sqlField(t *DBTable, name string) (DBField, error) {
	for _, f := range t.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, nil
		}
	}
	return DBField{}, errors.New("field not found")
}
func mysqlRows(fields []string, rows [][]any) (*mysql.Result, error) {
	rs, err := mysql.BuildSimpleTextResultset(fields, rows)
	if err != nil {
		return nil, err
	}
	return mysql.NewResult(rs), nil
}

func (h *mysqlGatewayHandler) execute(query string, _ []any) (*mysql.Result, error) {
	tokens, err := lexMySQL(query)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return mysqlOK(0), nil
	}
	p := &mysqlParser{t: tokens}
	if p.word("set") { // Common connector initialization, with no server-side session state.
		if p.word("names") || p.word("character") {
			return mysqlOK(0), nil
		}
		return nil, errors.New("session settings are not supported")
	}
	var db UserDatabase
	if err := h.app.view(contextBackground(), func(s *State) error { var e error; db, e = h.loadDB(s); return e }); err != nil {
		return nil, err
	}
	if p.word("show") {
		if p.word("databases") {
			return mysqlRows([]string{"Database"}, [][]any{{db.Slug}})
		}
		if p.word("tables") {
			if p.word("from") {
				name, _ := p.ident()
				if !strings.EqualFold(name, db.Slug) {
					return nil, errors.New("access denied")
				}
			}
			rows := [][]any{}
			for _, t := range db.Tables {
				rows = append(rows, []any{t.Name})
			}
			return mysqlRows([]string{"Tables_in_" + db.Slug}, rows)
		}
		return nil, errors.New("unsupported SHOW command")
	}
	if p.word("describe") || p.word("desc") {
		name, e := p.tableName(db.Slug)
		if e != nil {
			return nil, e
		}
		_, t, e := findSQLTable(&db, name)
		if e != nil {
			return nil, e
		}
		rows := [][]any{}
		for _, f := range t.Fields {
			key := ""
			if f.PrimaryKey {
				key = "PRI"
			}
			nullable := "YES"
			if f.Required {
				nullable = "NO"
			}
			rows = append(rows, []any{f.Name, f.Type, nullable, key, f.DefaultValue, ""})
		}
		return mysqlRows([]string{"Field", "Type", "Null", "Key", "Default", "Extra"}, rows)
	}
	if p.word("select") {
		return h.selectSQL(&db, p)
	}
	if p.word("insert") || p.word("replace") {
		return h.insertSQL(p)
	}
	if p.word("update") {
		return h.updateSQL(p)
	}
	if p.word("delete") {
		return h.deleteSQL(p)
	}
	return nil, errors.New("supported statements: SELECT, INSERT, UPDATE, DELETE, SHOW TABLES, DESCRIBE")
}

func (h *mysqlGatewayHandler) selectSQL(db *UserDatabase, p *mysqlParser) (*mysql.Result, error) {
	if p.word("database") && p.punct("(") && p.punct(")") {
		return mysqlRows([]string{"DATABASE()"}, [][]any{{db.Slug}})
	}
	columns := []string{}
	all := false
	if p.punct("*") {
		all = true
	} else {
		for {
			name, e := p.ident()
			if e != nil {
				return nil, e
			}
			columns = append(columns, name)
			if !p.punct(",") {
				break
			}
		}
	}
	if e := p.expectWord("from"); e != nil {
		return nil, e
	}
	tableName, e := p.tableName(db.Slug)
	if e != nil {
		return nil, e
	}
	_, table, e := findSQLTable(db, tableName)
	if e != nil {
		return nil, e
	}
	conds := []mysqlCondition{}
	if p.word("where") {
		conds, e = p.conditions()
		if e != nil {
			return nil, e
		}
	}
	orderField := ""
	descending := false
	if p.word("order") {
		if e = p.expectWord("by"); e != nil {
			return nil, e
		}
		orderField, e = p.ident()
		if e != nil {
			return nil, e
		}
		descending = p.word("desc")
		if !descending {
			p.word("asc")
		}
	}
	limit := 200
	if p.word("limit") {
		tok := p.take()
		if tok.kind != 'n' {
			return nil, errors.New("LIMIT must be an integer")
		}
		limit, e = strconv.Atoi(tok.value)
		if e != nil || limit < 0 {
			return nil, errors.New("invalid LIMIT")
		}
		if limit > 2000 {
			limit = 2000
		}
	}
	if p.i != len(p.t) {
		return nil, errors.New("unsupported SELECT clause")
	}
	if all {
		for _, f := range table.Fields {
			columns = append(columns, f.Name)
		}
	}
	fields := make([]DBField, len(columns))
	for i, n := range columns {
		fields[i], e = sqlField(table, n)
		if e != nil {
			return nil, e
		}
	}
	if orderField != "" {
		if _, e = sqlField(table, orderField); e != nil {
			return nil, e
		}
	}
	rows := append([]DBRecord(nil), table.Rows...)
	match := func(row DBRecord) bool {
		for _, c := range conds {
			f, er := sqlField(table, c.field)
			if er != nil {
				return false
			}
			if !compareMySQL(row.Values[f.ID], c.value, c.op) {
				return false
			}
		}
		return true
	}
	filtered := rows[:0]
	for _, r := range rows {
		if match(r) {
			filtered = append(filtered, r)
		}
	}
	rows = filtered
	if orderField != "" {
		f, _ := sqlField(table, orderField)
		sort.SliceStable(rows, func(i, j int) bool {
			a, b := rows[i].Values[f.ID], rows[j].Values[f.ID]
			if descending {
				return compareMySQL(a, b, ">")
			}
			return compareMySQL(a, b, "<")
		})
	}
	if limit < len(rows) {
		rows = rows[:limit]
	}
	out := make([][]any, 0, len(rows))
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.Name
	}
	for _, r := range rows {
		line := make([]any, len(fields))
		for i, f := range fields {
			line[i] = r.Values[f.ID]
		}
		out = append(out, line)
	}
	return mysqlRows(names, out)
}
func (h *mysqlGatewayHandler) insertSQL(p *mysqlParser) (*mysql.Result, error) {
	if !p.word("into") {
		return nil, errors.New("expected INTO")
	}
	tableName, e := p.ident()
	if e != nil {
		return nil, e
	}
	names := []string{}
	if p.punct("(") {
		for {
			n, er := p.ident()
			if er != nil {
				return nil, er
			}
			names = append(names, n)
			if p.punct(")") {
				break
			}
			if er = p.expectPunct(","); er != nil {
				return nil, er
			}
		}
	} else {
		return nil, errors.New("column list required")
	}
	if !p.word("values") {
		return nil, errors.New("VALUES required")
	}
	if e = p.expectPunct("("); e != nil {
		return nil, e
	}
	values := []string{}
	for {
		v, er := p.value()
		if er != nil {
			return nil, er
		}
		values = append(values, v)
		if p.punct(")") {
			break
		}
		if er = p.expectPunct(","); er != nil {
			return nil, er
		}
	}
	if len(names) != len(values) || p.i != len(p.t) {
		return nil, errors.New("column/value count mismatch")
	}
	var id string
	affected := uint64(0)
	now := time.Now().UTC()
	err := h.app.update(contextBackground(), func(s *State) error {
		db, e := h.loadDB(s)
		if e != nil {
			return e
		}
		di := db
		ti, t, e := findSQLTable(&di, tableName)
		if e != nil {
			return e
		}
		if len(t.Rows) >= 2000 || dbRowsUsed(s, h.user) >= 50000 {
			return errors.New("row quota exceeded")
		}
		v := map[string]string{}
		for i, n := range names {
			f, e := sqlField(t, n)
			if e != nil {
				return e
			}
			v[f.ID] = values[i]
		}
		for _, f := range t.Fields {
			if f.Type == "autonumber" {
				v[f.ID] = nextAutoNumber(t.Fields, t.Rows, nil, f)
			} else if _, ok := v[f.ID]; !ok {
				v[f.ID] = f.DefaultValue
			}
		}
		if e = validateRow(t.Fields, v, t.Rows, ""); e != nil {
			return e
		}
		record := DBRecord{ID: dbToken(), Values: v, CreatedAt: now, UpdatedAt: now}
		t.Rows = append(t.Rows, record)
		db.Tables[ti] = *t
		db.UpdatedAt = now
		s.Databases[h.user][db.ID] = db
		id = record.ID
		affected = 1
		return nil
	})
	if err != nil {
		return nil, err
	}
	res := mysqlOK(affected)
	res.InsertId = uint64(0)
	_ = id
	return res, nil
}
func (h *mysqlGatewayHandler) updateSQL(p *mysqlParser) (*mysql.Result, error) {
	tableName, e := p.ident()
	if e != nil {
		return nil, e
	}
	if e = p.expectWord("set"); e != nil {
		return nil, e
	}
	changes := map[string]string{}
	for {
		n, er := p.ident()
		if er != nil {
			return nil, er
		}
		if er = p.expectPunct("="); er != nil {
			return nil, er
		}
		v, er := p.value()
		if er != nil {
			return nil, er
		}
		changes[n] = v
		if !p.punct(",") {
			break
		}
	}
	if !p.word("where") {
		return nil, errors.New("UPDATE requires a WHERE clause")
	}
	conds, e := p.conditions()
	if e != nil {
		return nil, e
	}
	if p.i != len(p.t) {
		return nil, errors.New("unsupported UPDATE clause")
	}
	return h.mutateRows(tableName, conds, func(t *DBTable, ri int) error {
		values := map[string]string{}
		for k, v := range t.Rows[ri].Values {
			values[k] = v
		}
		for n, v := range changes {
			f, e := sqlField(t, n)
			if e != nil {
				return e
			}
			if f.PrimaryKey {
				return errors.New("primary key is immutable")
			}
			values[f.ID] = v
		}
		if e := validateRow(t.Fields, values, t.Rows, t.Rows[ri].ID); e != nil {
			return e
		}
		t.Rows[ri].Values = values
		t.Rows[ri].UpdatedAt = time.Now().UTC()
		return nil
	}, false)
}
func (h *mysqlGatewayHandler) deleteSQL(p *mysqlParser) (*mysql.Result, error) {
	if !p.word("from") {
		return nil, errors.New("expected FROM")
	}
	tableName, e := p.ident()
	if e != nil {
		return nil, e
	}
	if !p.word("where") {
		return nil, errors.New("DELETE requires a WHERE clause")
	}
	conds, e := p.conditions()
	if e != nil {
		return nil, e
	}
	if p.i != len(p.t) {
		return nil, errors.New("unsupported DELETE clause")
	}
	return h.mutateRows(tableName, conds, nil, true)
}
func (h *mysqlGatewayHandler) mutateRows(tableName string, conds []mysqlCondition, change func(*DBTable, int) error, remove bool) (*mysql.Result, error) {
	if len(conds) == 0 {
		return nil, errors.New("WHERE clause cannot be empty")
	}
	affected := uint64(0)
	err := h.app.update(contextBackground(), func(s *State) error {
		db, e := h.loadDB(s)
		if e != nil {
			return e
		}
		ti, t, e := findSQLTable(&db, tableName)
		if e != nil {
			return e
		}
		keep := t.Rows[:0]
		for ri := range t.Rows {
			matches := true
			for _, c := range conds {
				f, er := sqlField(t, c.field)
				if er != nil {
					return er
				}
				if !compareMySQL(t.Rows[ri].Values[f.ID], c.value, c.op) {
					matches = false
					break
				}
			}
			if !matches {
				keep = append(keep, t.Rows[ri])
				continue
			}
			if !remove {
				if e = change(t, ri); e != nil {
					return e
				}
				keep = append(keep, t.Rows[ri])
			}
			affected++
		}
		if affected > 100 {
			return errors.New("at most 100 matching rows may be changed per statement")
		}
		t.Rows = keep
		t.UpdatedAt = time.Now().UTC()
		db.Tables[ti] = *t
		s.Databases[h.user][db.ID] = db
		return nil
	})
	if err != nil {
		return nil, err
	}
	return mysqlOK(affected), nil
}
