package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type Block struct {
	Kind, Text, URL string
	Level           int
}
type Page struct {
	Slug, Title             string
	Blocks                  []Block
	Nav                     bool
	Date, Summary, Category string
	Tags                    []string
}
type Draft struct {
	Title, Description, Color, Banner string
	Pages                             []Page
	Theme                             string
	HomePageMode                      string
	HomeHeroName                      string
	HomeHeroText                      string
	HomeHeroTagline                   string
	HomeActionText                    string
	HomeActionLink                    string
}
type Document struct {
	ID, Slug                 string
	Owner, WorkspaceID, Kind string
	Draft                    Draft
	Version                  int
	Live, Previous, Status   string
	LiveTitle, PreviousTitle string
}
type Workspace struct {
	ID, Name, Owner string
	Personal        bool
	Members         map[string]string
	CreatedAt       time.Time
}
type WorkspaceInvite struct {
	ID, WorkspaceID, Email, Role, TokenHash string
	Expires                                 time.Time
}
type HistoryRevision struct {
	ID, Author, Source, Message string
	Version                     int
	Draft                       Draft
	CreatedAt                   time.Time
}
type Account struct {
	Username, Salt, Password         string
	Phone                            string
	MembershipTier, MembershipPlanID string
	MembershipUntil                  time.Time
	Banned, Deleted                  bool
	BlockedFeatures                  []string
	PublicRegistration               bool
	OnboardingCompleted              bool
}
type Invite struct {
	Email   string
	Expires time.Time
}
type Session struct {
	User    string
	Expires time.Time
}
type Job struct {
	ID, User, Slug, Document, Kind string
	Draft                          Draft
}
type State struct {
	Accounts              map[string]Account
	Invites               map[string]Invite
	Sessions              map[string]Session
	Documents             map[string]map[string]Document
	GitCredentials        map[string]GitCredential
	MCPCredentials        map[string]MCPCredential
	Notices               map[string][]Notice
	Moderation            map[string]ModerationState
	Workspaces            map[string]Workspace
	WorkspaceInvites      map[string]WorkspaceInvite
	ProjectRoles          map[string]map[string]string
	Histories             map[string][]HistoryRevision
	Databases             map[string]map[string]UserDatabase
	MySQLCredentials      map[string]MySQLCredential
	StaticSites           map[string]map[string]StaticSite
	MembershipPlans       []MembershipPlan
	PaymentOrders         map[string]MembershipOrder
	WeChat                WeChatConfig
	SecurityIntegrations  SecurityIntegrationsConfig
	AdminAuth             AdminCredential
	AdminSessions         map[string]Session
	MembershipInitialized bool
	CustomDomains         map[string]CustomDomain
	WorkspaceAppearance   map[string]WorkspaceAppearance
	Queue                 []Job
	Running               *Job
}
type App struct {
	DB                  *sql.DB
	Root, Domain, Image string
	StaticFileMu        sync.Mutex
	StaticPHPMu         sync.Mutex
	StaticPHPActive     int
	StaticPHPByOwner    map[string]int
	StaticPHPRequests   map[string][]time.Time
	AdminAttemptMu      sync.Mutex
	AdminAttempts       map[string]adminAttempt
	SMSAttemptMu        sync.Mutex
	SMSAttempts         map[string]time.Time
}
type Problem struct {
	Code   int
	Detail string
}

func (p Problem) Error() string         { return p.Detail }
func bad(code int, detail string) error { return Problem{code, detail} }

func (a *App) update(ctx context.Context, action func(*State) error) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw []byte
	if err = tx.QueryRowContext(ctx, "SELECT data FROM dianhui_state WHERE id=1 FOR UPDATE").Scan(&raw); err != nil {
		return err
	}
	s := State{Accounts: map[string]Account{}, Invites: map[string]Invite{}, Sessions: map[string]Session{}, Documents: map[string]map[string]Document{}}
	if err = json.Unmarshal(raw, &s); err != nil {
		return err
	}
	normalizeState(&s)
	if err = action(&s); err != nil {
		return err
	}
	raw, err = json.Marshal(s)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE dianhui_state SET data=$1 WHERE id=1", string(raw)); err != nil {
		return err
	}
	return tx.Commit()
}
func token() string          { b := make([]byte, 32); rand.Read(b); return hex.EncodeToString(b) }
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func password(s, salt string) string {
	b, err := pbkdf2.Key(sha256.New, s, []byte(salt), 600000, 32)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

var slug = regexp.MustCompile("^[a-z][a-z0-9-]{0,38}[a-z0-9]$")
var color = regexp.MustCompile("^#[0-9a-fA-F]{6}$")
var blogPaths = map[string]bool{
	"about": true, "archive": true, "archives": true, "atom": true, "categories": true,
	"pagefind": true, "posts": true, "rss": true, "search": true, "tags": true,
}

func validSlug(s string) bool {
	switch s {
	case "app", "api", "www", "admin", "mail", "assets", "index":
		return false
	}
	return slug.MatchString(s)
}

var emailPattern = regexp.MustCompile("^[a-z0-9.!#$%&'*+/=?^_{|}~-]+@[a-z0-9-]+(\\.[a-z0-9-]+)+$")

func email(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))

	if !emailPattern.MatchString(s) || len(s) > 254 {
		return ""
	}
	return s
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return bad(400, "请求格式错误或内容过大")
	}
	return nil
}
func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}
func cookie(w http.ResponseWriter, v string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "__Host-dianhui", Value: v, Path: "/", MaxAge: age, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}
func sessionKey(r *http.Request) string {
	if value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return digest(value)
	}
	if c, err := r.Cookie("__Host-dianhui"); err == nil {
		return digest(c.Value)
	}
	return ""
}
func (a *App) login(w http.ResponseWriter, r *http.Request, register bool) error {
	var in struct {
		Email, Username, Password, Invite string
		Phone, SMSCode                    string
		Captcha                           GeeTestResult
		Mobile                            bool
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	settings, err := a.securityIntegrationSettings(r.Context())
	if err != nil {
		return bad(500, "安全服务配置读取失败")
	}
	in.Email = email(in.Email)
	if in.Email == "" || len(in.Password) < 12 || len(in.Password) > 128 {
		return bad(400, "请输入有效邮箱及 12–128 字节的密码")
	}
	if err := verifyGeeTest(r.Context(), in.Captcha, settings.GeeTest); err != nil {
		return err
	}
	if register {
		if settings.SMS.Enabled && !settings.SMS.Ready() {
			return bad(503, "短信服务配置不完整，请联系管理员")
		}
		if settings.SMS.Enabled {
			if !phonePattern.MatchString(in.Phone) {
				return bad(400, "请输入有效的中国大陆手机号")
			}
			if err := verifyAliyunSMS(in.Phone, in.SMSCode, settings.SMS); err != nil {
				return err
			}
		}
	}
	if register && !validSlug(in.Username) {
		return bad(400, "用户名格式无效")
	}
	value := token()
	var username string
	err = a.update(r.Context(), func(s *State) error {
		user := s.Accounts[in.Email]
		if register {
			if user.Username != "" || s.Documents[in.Username] != nil {
				return bad(409, "邮箱或用户名已使用")
			}
			if in.Phone != "" {
				for _, existing := range s.Accounts {
					if existing.Phone == in.Phone {
						return bad(409, "手机号已绑定其他账户")
					}
				}
			}
			salt := token()
			user = Account{Username: in.Username, Phone: in.Phone, Salt: salt, Password: password(in.Password, salt), PublicRegistration: true, MembershipTier: "free"}
			s.Accounts[in.Email] = user
			s.Documents[user.Username] = map[string]Document{}
			addNotice(s, user.Username, "git_security", "Git 源码访问默认兼容邮箱前缀与账户密码，并拥有完整权限。请尽快在个人中心创建专用 Git 账户并按项目配置权限。")
		} else if subtle.ConstantTimeCompare([]byte(password(in.Password, user.Salt)), []byte(user.Password)) != 1 {
			return bad(401, "邮箱或密码错误")
		}
		if user.Banned || user.Deleted {
			return bad(403, "账户已被封禁或删除，请联系管理员")
		}
		username = user.Username
		ensurePersonalWorkspace(s, username)
		for key, sess := range s.Sessions {
			if time.Now().After(sess.Expires) {
				delete(s.Sessions, key)
			}
		}
		s.Sessions[digest(value)] = Session{username, time.Now().Add(7 * 24 * time.Hour)}
		return nil
	})
	if err != nil {
		return err
	}
	cookie(w, value, 7*24*60*60)
	result := map[string]string{"Username": username}
	if in.Mobile && r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") == "" {
		result["Token"] = value
	}
	reply(w, 200, result)
	return nil
}

func (a *App) api(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	origin := r.Header.Get("Origin")
	localOrigin := r.Host == "localhost:8080" && origin == "http://localhost:8080"
	trustedOrigin := false
	if origin != "" {
		if parsed, err := url.Parse(origin); err == nil {
			trustedOrigin = parsed.Scheme == "https" && strings.EqualFold(parsed.Hostname(), env("DIANHUI_APP_HOST", "dianhui.linjade.com"))
		}
	}
	if r.Method != "GET" && origin != "" && !trustedOrigin && !localOrigin {
		return bad(403, "请求来源无效")
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	if r.Method == "POST" && path == "wechat/notify" {
		return a.wechatNotify(w, r)
	}
	if r.Method == "GET" && path == "captcha/config" {
		settings, err := a.securityIntegrationSettings(r.Context())
		if err != nil {
			return bad(500, "安全服务配置读取失败")
		}
		geeTest := settings.GeeTest
		if geeTest.Enabled {
			if geeTest.CaptchaID == "" || geeTest.CaptchaKey == "" {
				return bad(503, "极验配置不完整，请联系管理员")
			}
		}
		if settings.SMS.Enabled && !settings.SMS.Ready() {
			return bad(503, "短信服务配置不完整，请联系管理员")
		}
		reply(w, 200, map[string]any{"GeeTestRequired": geeTest.Enabled, "CaptchaID": geeTest.CaptchaID, "SMSRegistrationRequired": settings.SMS.Enabled})
		return nil
	}
	// Session discovery is intentionally anonymous-safe so first-time visitors
	// do not generate a noisy 401 while the app decides whether to show sign-in.
	if r.Method == "GET" && path == "session" {
		key := sessionKey(r)
		var username string
		if key != "" {
			_ = a.view(r.Context(), func(s *State) error {
				sess := s.Sessions[key]
				if sess.User != "" && time.Now().Before(sess.Expires) {
					username = sess.User
				}
				return nil
			})
		}
		reply(w, http.StatusOK, map[string]any{"Authenticated": username != "", "Username": username})
		return nil
	}
	if r.Method == "POST" && path == "sms/send" {
		var in struct {
			Phone   string        `json:"Phone"`
			Captcha GeeTestResult `json:"Captcha"`
		}
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if !phonePattern.MatchString(in.Phone) {
			return bad(400, "请输入有效的中国大陆手机号")
		}
		settings, err := a.securityIntegrationSettings(r.Context())
		if err != nil {
			return bad(500, "安全服务配置读取失败")
		}
		if err := verifyGeeTest(r.Context(), in.Captcha, settings.GeeTest); err != nil {
			return err
		}
		if err := a.sendRegistrationSMS(in.Phone, settings.SMS); err != nil {
			return err
		}
		reply(w, 200, map[string]bool{"Sent": true})
		return nil
	}
	if strings.HasPrefix(path, "admin/") {
		return a.adminHTTP(w, r, path)
	}
	if r.Method == "POST" && (path == "login" || path == "register") {
		return a.login(w, r, path == "register")
	}
	key := sessionKey(r)
	if key == "" {
		return bad(401, "请登录")
	}
	if path == "static-sites" || strings.HasPrefix(path, "static-sites/") {
		var actor string
		if err := a.view(r.Context(), func(s *State) error {
			sess := s.Sessions[key]
			if sess.User == "" || time.Now().After(sess.Expires) {
				return bad(401, "请登录")
			}
			if blocked, reason := accountRestriction(s, sess.User, "publish"); blocked {
				return bad(403, reason)
			}
			actor = sess.User
			return nil
		}); err != nil {
			return err
		}
		return a.staticHostingAPI(w, r, actor, path)
	}
	if parts := strings.Split(path, "/"); len(parts) >= 3 && parts[0] == "documents" {
		owner, slug, assetAt := "", "", -1
		if len(parts) >= 3 && parts[2] == "assets" {
			owner, slug, assetAt = "", parts[1], 2
		}
		if len(parts) >= 4 && parts[3] == "assets" {
			owner, slug, assetAt = parts[1], parts[2], 3
		}
		if assetAt >= 0 {
			if len(parts) == assetAt+1 {
				return docAssets(a, w, r, key, owner, slug)
			}
			if len(parts) == assetAt+2 && r.Method == "GET" {
				return readAsset(a, w, r, key, owner, slug, parts[assetAt+1])
			}
			return bad(404, "接口不存在")
		}
	}
	var out any
	access := a.update
	if r.Method == "GET" {
		access = a.view
		if path == "me" {
			access = a.update
		}
	}
	err := access(r.Context(), func(s *State) error {
		sess := s.Sessions[key]
		if sess.User == "" || time.Now().After(sess.Expires) {
			return bad(401, "请登录")
		}
		if accountBlocked, reason := accountRestriction(s, sess.User, path); accountBlocked {
			return bad(403, reason)
		}
		docs := s.Documents[sess.User]
		if handled, err := a.domainAPI(w, r, s, sess.User, path, &out); handled {
			return err
		}
		if handled, err := a.workspaceAPI(w, r, s, sess.User, path, &out); handled {
			return err
		}
		if handled, err := a.databaseAPI(w, r, s, sess.User, path, &out); handled {
			if err != nil {
				return err
			}
			if r.Method != "GET" && r.Method != "DELETE" {
				used, quotaErr := accountUsage(a, r.Context(), sess.User, s.Documents[sess.User], s.Histories, s.Databases)
				if quotaErr != nil {
					return quotaErr
				}
				if used > s.accountQuotaBytes(sess.User) {
					return bad(413, "账户存储空间已达上限，请删除不再使用的站点、数据库或文件")
				}
			}
			return nil
		}
		if handled, err := a.membershipAPI(w, r, s, sess.User, path, &out); handled {
			return err
		}
		if handled, err := a.workspaceAppearanceAPI(w, r, s, sess.User, path, &out); handled {
			return err
		}
		if handled, err := a.historyAPI(w, r, s, sess.User, path, &out); handled {
			return err
		}
		switch {
		case path == "me" && r.Method == "GET":
			if !s.Moderation[sess.User].GitLockedDown {
				found := false
				for _, n := range s.Notices[sess.User] {
					if n.Kind == "git_security" {
						found = true
						break
					}
				}
				if !found {
					addNotice(s, sess.User, "git_security", "Git 源码访问默认兼容邮箱前缀与账户密码，并拥有完整权限。请尽快在个人中心创建专用 Git 账户并按项目配置权限。")
				}
			}
			used, usageErr := accountUsage(a, r.Context(), sess.User, docs, s.Histories, s.Databases)
			if usageErr != nil {
				return usageErr
			}
			m := s.Moderation[sess.User]
			var suspended any
			if !m.SuspendedUntil.IsZero() {
				suspended = m.SuspendedUntil
			}
			account := s.Accounts[findAccountEmail(s, sess.User)]
			out = map[string]any{"Username": sess.User, "SiteLimit": s.siteLimit(sess.User), "UsedBytes": used, "QuotaBytes": s.accountQuotaBytes(sess.User), "GitConfigured": s.GitCredentials[sess.User].Username != "", "LegacyGitAccess": !m.GitLockedDown, "MCPConfigured": s.MCPCredentials[sess.User].Hash != "", "AttestationRequired": m.AttestationRequired, "WarningCount30Days": len(recentWarnings(m, time.Now().UTC())), "SuspendedUntil": suspended, "OnboardingCompleted": account.OnboardingCompleted}
		case path == "git/credentials":
			return a.gitSettings(w, r, s, sess.User, "credentials", &out)
		case path == "mcp/token":
			return a.mcpSettings(w, r, s, sess.User, "token", &out)
		case path == "notices" && r.Method == "GET":
			out = s.Notices[sess.User]
		case strings.HasPrefix(path, "notices/") && strings.HasSuffix(path, "/read") && r.Method == "POST":
			id := strings.TrimSuffix(strings.TrimPrefix(path, "notices/"), "/read")
			for i := range s.Notices[sess.User] {
				if s.Notices[sess.User][i].ID == id {
					s.Notices[sess.User][i].Read = true
				}
			}
		case path == "me/attest" && r.Method == "POST":
			var in struct {
				Accepted bool
				Version  string
			}
			if err := decode(w, r, &in); err != nil {
				return err
			}
			if !in.Accepted || in.Version != safetyTermsVersion {
				return bad(400, "请确认并签署当前版本的安全保证书")
			}
			m := s.Moderation[sess.User]
			m.AttestationRequired = false
			m.AttestedAt = time.Now().UTC()
			s.Moderation[sess.User] = m
			addNotice(s, sess.User, "attestation_signed", "安全使用保证书已签署。若账号仍处于 7 日冻结期，冻结到期后可恢复发布。")
			out = map[string]any{"Accepted": true, "SuspendedUntil": m.SuspendedUntil}
		case path == "me/onboarding" && r.Method == "POST":
			for address, account := range s.Accounts {
				if account.Username == sess.User {
					account.OnboardingCompleted = true
					s.Accounts[address] = account
				}
			}
			out = map[string]any{"Completed": true}
		case path == "logout" && r.Method == "POST":
			delete(s.Sessions, key)
		case path == "me" && r.Method == "DELETE":
			for _, workspace := range s.Workspaces {
				if !workspace.Personal && workspace.Owner == sess.User {
					return bad(409, "请先将你拥有的团队工作区转让给其他成员，再删除账户")
				}
			}
			delete(s.GitCredentials, sess.User)
			delete(s.MCPCredentials, sess.User)
			delete(s.Notices, sess.User)
			delete(s.Moderation, sess.User)
			for e, u := range s.Accounts {
				if u.Username == sess.User {
					delete(s.Accounts, e)
				}
			}
			for k, u := range s.Sessions {
				if u.User == sess.User {
					delete(s.Sessions, k)
				}
			}
			s.cancel(sess.User, "")
			// Reserve retired hostnames to prevent takeover of existing links.
			s.Documents[sess.User] = map[string]Document{}
		case path == "documents" && r.Method == "GET":
			out = accessibleProjects(s, sess.User)
		case path == "documents" && r.Method == "POST":
			var in struct {
				Slug, Kind, WorkspaceID string
				Draft                   Draft
			}
			if err := decode(w, r, &in); err != nil {
				return err
			}
			workspaceID := in.WorkspaceID
			if workspaceID == "" {
				workspaceID = personalWorkspaceID(sess.User)
			}
			ws, ok := s.Workspaces[workspaceID]
			if !ok || !workspaceAllows(s, sess.User, workspaceID, "create") {
				return bad(403, "没有在此工作区创建项目的权限")
			}
			owner := ws.Owner
			blog := in.Draft.Theme != ""
			if blog {
				in.Slug = blogSlug
			} else if !validSlug(in.Slug) {
				return bad(400, "文档地址名称无效")
			}
			ownerDocs := s.Documents[owner]
			if ownerDocs == nil {
				ownerDocs = map[string]Document{}
				s.Documents[owner] = ownerDocs
			}
			if _, exists := ownerDocs[in.Slug]; exists {
				if blog {
					return bad(409, "每个账户只能创建一个个人博客")
				}
				return bad(409, "文档地址已使用")
			}
			if blog {
				for slug, doc := range ownerDocs {
					if doc.Live != "" && blogPaths[slug] {
						return bad(409, "请先下线占用博客主题路径的文档站")
					}
				}
			}
			documentCount := len(ownerDocs)
			if _, hasBlog := ownerDocs[blogSlug]; hasBlog {
				documentCount--
			}
			limit := s.siteLimit(owner)
			if !blog && limit > 0 && documentCount >= limit {
				return bad(429, fmt.Sprintf("当前账户最多保留 %d 个站点项目，请删除不再使用的项目或升级会员", limit))
			}
			if err := validateDraft(in.Draft); err != nil {
				return err
			}
			if err := checkDraftQuota(in.Draft); err != nil {
				return err
			}
			if in.Kind == "" {
				in.Kind = "document"
			}
			if in.Kind != "document" && in.Kind != "blog" && in.Kind != "knowledge" {
				return bad(400, "项目类型无效")
			}
			if blog {
				in.Kind = "blog"
			}
			if in.Kind == "blog" && !blog {
				return bad(400, "博客主题不能为空")
			}
			doc := Document{ID: token(), Slug: in.Slug, Owner: owner, WorkspaceID: workspaceID, Kind: in.Kind, Draft: in.Draft, Version: 1, Status: "draft"}
			ownerDocs[in.Slug] = doc
			recordHistory(s, owner, in.Slug, sess.User, "create", "项目初始版本", doc.Version, doc.Draft)
			if err := checkAccountDraftQuota(a, r.Context(), owner, ownerDocs, Draft{}, in.Draft, s.accountQuotaBytes(owner), s.Histories, s.Databases); err != nil {
				return err
			}
			out = doc
		case strings.HasPrefix(path, "documents/"):
			doc, err := a.document(w, r, s, sess.User, strings.Split(path, "/"))
			if err != nil {
				return err
			}
			out = doc
		default:
			return bad(404, "接口不存在")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if path == "logout" || (path == "me" && r.Method == "DELETE") {
		cookie(w, "", -1)
	}
	if out == nil {
		reply(w, 204, nil)
	} else {
		reply(w, 200, out)
	}
	return nil
}

func (a *App) document(w http.ResponseWriter, r *http.Request, s *State, user string, parts []string) (*Document, error) {
	owner, slug, tail := user, parts[1], 2
	if len(parts) >= 3 && parts[2] != "publish" && parts[2] != "unpublish" && parts[2] != "rollback" && parts[2] != "assets" {
		owner, slug, tail = parts[1], parts[2], 3
	}
	docs := s.Documents[owner]
	doc, ok := docs[slug]
	if !ok {
		return nil, bad(404, "文档不存在")
	}
	if doc.Owner == "" {
		doc.Owner = owner
	}
	if doc.WorkspaceID == "" {
		doc.WorkspaceID = personalWorkspaceID(owner)
	}
	switch {
	case len(parts) == tail && r.Method == "GET":
		if !projectPermission(s, user, owner, slug, "read") {
			return nil, bad(404, "文档不存在")
		}
	case len(parts) == tail && r.Method == "PUT":
		if !projectPermission(s, user, owner, slug, "write") {
			return nil, bad(403, "没有编辑项目的权限")
		}
		var in struct {
			Version int
			Draft   Draft
			Source  string
			Message string
		}
		if err := decode(w, r, &in); err != nil {
			return nil, err
		}
		if doc.Version != in.Version {
			return nil, bad(409, "草稿已在其他设备更新")
		}
		if (doc.Kind == "blog" || doc.Slug == blogSlug) != (in.Draft.Theme != "") {
			return nil, bad(400, "站点类型不可修改")
		}
		if err := validateDraft(in.Draft); err != nil {
			return nil, err
		}
		if err := checkDraftQuota(in.Draft); err != nil {
			return nil, err
		}
		source := in.Source
		if source != "manual" && source != "autosave" && source != "git" && source != "mcp" {
			source = "save"
		}
		recordHistory(s, owner, slug, user, source, strings.TrimSpace(in.Message), doc.Version, doc.Draft)
		if err := checkAccountDraftQuota(a, r.Context(), owner, docs, doc.Draft, in.Draft, s.accountQuotaBytes(owner), s.Histories, s.Databases); err != nil {
			return nil, err
		}
		doc.Draft = in.Draft
		doc.Version++
	case len(parts) == tail && r.Method == "DELETE":
		if !projectPermission(s, user, owner, slug, "admin") {
			return nil, bad(403, "只有项目管理员可以删除项目")
		}
		s.cancel(owner, doc.Slug)
		delete(docs, doc.Slug)
		delete(s.Histories, projectKey(owner, slug))
		delete(s.ProjectRoles, projectKey(owner, slug))
		credential := s.GitCredentials[owner]
		delete(credential.Scopes, doc.Slug)
		s.GitCredentials[owner] = credential
		_ = os.RemoveAll(filepath.Join(a.Root, "git", owner, doc.Slug+".git"))
		return nil, nil
	case len(parts) == tail+1 && r.Method == "POST":
		switch parts[tail] {
		case "publish":
			if !projectPermission(s, user, owner, slug, "publish") {
				return nil, bad(403, "没有发布项目的权限")
			}
			if err := publicationAllowed(s, user); err != nil {
				return nil, err
			}
			if err := publicationAllowed(s, owner); err != nil {
				return nil, err
			}
			var in struct{ Version int }
			if err := decode(w, r, &in); err != nil {
				return nil, err
			}
			if in.Version != doc.Version {
				return nil, bad(409, "草稿已在其他设备更新")
			}
			if doc.Slug != blogSlug && blogPaths[doc.Slug] {
				if blog, ok := s.Documents[owner][blogSlug]; ok && blog.Live != "" {
					return nil, bad(409, "文档地址与个人博客主题路径冲突")
				}
			}
			if err := s.checkDeploymentLimit(owner, doc); err != nil {
				return nil, err
			}
			if !storageAvailable(a.Root) {
				return nil, bad(503, "发布存储空间不足，请稍后重试")
			}
			if len(s.Queue) >= 10 {
				return nil, bad(429, "发布队列已满")
			}
			if s.Running != nil && s.Running.User == owner {
				return nil, bad(429, "已有正在构建的任务")
			}
			for _, j := range s.Queue {
				if j.User == owner {
					return nil, bad(429, "已有等待构建的任务")
				}
			}
			s.Queue = append(s.Queue, Job{ID: token(), User: owner, Slug: doc.Slug, Document: doc.ID, Kind: doc.Kind, Draft: doc.Draft})
			doc.Status = "queued"
		case "unpublish":
			if !projectPermission(s, user, owner, slug, "publish") {
				return nil, bad(403, "没有下线项目的权限")
			}
			s.cancel(owner, doc.Slug)
			if doc.Live != "" {
				doc.Previous = doc.Live
				doc.PreviousTitle = doc.LiveTitle
			}
			doc.Live = ""
			doc.LiveTitle = ""
			doc.Status = "draft"
		case "rollback":
			if !projectPermission(s, user, owner, slug, "publish") {
				return nil, bad(403, "没有发布项目的权限")
			}
			if err := publicationAllowed(s, user); err != nil {
				return nil, err
			}
			if err := publicationAllowed(s, owner); err != nil {
				return nil, err
			}
			if doc.Previous == "" {
				return nil, bad(409, "没有可恢复的版本")
			}
			if err := s.checkDeploymentLimit(owner, doc); err != nil {
				return nil, err
			}
			s.cancel(owner, doc.Slug)
			doc.Live, doc.Previous = doc.Previous, doc.Live
			doc.LiveTitle, doc.PreviousTitle = doc.PreviousTitle, doc.LiveTitle
			doc.Status = "published"
		default:
			return nil, bad(404, "接口不存在")
		}
	default:
		return nil, bad(405, "请求方法不支持")
	}
	docs[doc.Slug] = doc
	return &doc, nil
}

func (s *State) siteLimit(username string) int {
	for _, account := range s.Accounts {
		if account.Username == username {
			if account.MembershipTier == "" {
				if account.PublicRegistration {
					return 3
				}
				return 0 // retain the legacy allowance for invited accounts
			}
			if account.MembershipTier == "free" {
				return 3
			}
			if account.MembershipTier == "legacy" {
				return 0
			}
			if account.MembershipTier != "" && account.MembershipTier != "free" {
				if !account.MembershipUntil.IsZero() && !time.Now().Before(account.MembershipUntil) {
					return 3
				}
				for _, plan := range s.MembershipPlans {
					if plan.ID == account.MembershipPlanID {
						return plan.SiteLimit
					}
				}
				return 3
			}
			return 3
		}
	}
	return 3
}

func (s *State) checkDeploymentLimit(username string, target Document) error {
	limit := s.siteLimit(username)
	if limit == 0 || target.Live != "" || target.Status == "queued" || target.Status == "building" {
		return nil
	}
	used := 0
	for _, doc := range s.Documents[username] {
		if doc.Live != "" || doc.Status == "queued" || doc.Status == "building" {
			used++
		}
	}
	if used >= limit {
		return bad(429, "普通账户最多同时部署 3 个站点，请先下线一个站点")
	}
	return nil
}
func (s *State) cancel(user, name string) {
	kept := s.Queue[:0]
	for _, j := range s.Queue {
		if j.User != user || (name != "" && j.Slug != name) {
			kept = append(kept, j)
		}
	}
	s.Queue = kept
}

func (a *App) view(ctx context.Context, use func(*State) error) error {
	var raw []byte
	if err := a.DB.QueryRowContext(ctx, "SELECT data FROM dianhui_state WHERE id=1").Scan(&raw); err != nil {
		return err
	}
	var s State
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	normalizeState(&s)
	return use(&s)
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	host := strings.ToLower(r.Host)
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	if host == "localhost" && r.URL.Path == "/health" && r.Method == "GET" {
		available := storageAvailable(a.Root)
		status := 200
		var pending int
		var running bool
		err := a.view(r.Context(), func(s *State) error {
			pending, running = len(s.Queue), s.Running != nil
			return nil
		})
		if !available || err != nil {
			status = 503
		}
		reply(w, status, map[string]any{"pending": pending, "building": running, "storageAvailable": available, "databaseAvailable": err == nil})
		return
	}
	if host == env("DIANHUI_APP_HOST", "dianhui.linjade.com") || host == "localhost" {
		if strings.HasPrefix(r.URL.Path, "/git/") {
			a.gitHTTP(w, r)
			return
		}
		if r.URL.Path == "/mcp" {
			a.mcp(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if err := a.api(w, r); err != nil {
				var p Problem
				if !errors.As(err, &p) {
					log.Print(err)
					p = Problem{500, "服务暂时不可用"}
				}
				reply(w, p.Code, map[string]string{"Error": p.Detail})
			}
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/app" || r.URL.Path == "/app/" || r.URL.Path == "/app/index.html" || r.URL.Path == "/app/flutter_bootstrap.js" || r.URL.Path == "/app/flutter_service_worker.js" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if r.URL.Path == "/app" {
			http.Redirect(w, r, "/app/", http.StatusPermanentRedirect)
			return
		}
		if r.URL.Path == "/admin" {
			http.Redirect(w, r, "/admin/", http.StatusPermanentRedirect)
			return
		}
		if r.URL.Path == "/admin/" {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, filepath.Join(env("DIANHUI_SITE", "site/dist"), "index.html"))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/app/") {
			http.StripPrefix("/app", http.FileServer(http.Dir(env("DIANHUI_WEB", "client/build/web")))).ServeHTTP(w, r)
			return
		}
		http.FileServer(http.Dir(env("DIANHUI_SITE", "site/dist"))).ServeHTTP(w, r)
		return
	}
	owner, ok := strings.CutSuffix(host, "."+a.Domain)
	custom := false
	var customSlug string
	if !ok {
		_ = a.view(r.Context(), func(s *State) error {
			if binding, exists := s.CustomDomains[host]; exists && (binding.Status == "active" || binding.Status == "dns_verified_tls_pending") {
				owner, customSlug, custom = binding.Owner, binding.Slug, true
			}
			return nil
		})
		if custom {
			ok = true
		}
	}
	if custom {
		blocked := false
		_ = a.view(r.Context(), func(s *State) error { blocked, _ = accountRestriction(s, owner, "publish"); return nil })
		if blocked {
			http.NotFound(w, r)
			return
		}
		if customSlug != blogSlug {
			if r.URL.Path == "/" {
				r.URL.Path = "/" + customSlug + "/"
			} else {
				r.URL.Path = "/" + customSlug + strings.TrimSuffix(r.URL.Path, "/")
			}
		}
	}
	if ok && validSlug(owner) {
		blocked := false
		_ = a.view(r.Context(), func(s *State) error { blocked, _ = accountRestriction(s, owner, "publish"); return nil })
		if blocked {
			http.NotFound(w, r)
			return
		}
	}
	if ok && validSlug(owner) && strings.HasPrefix(r.URL.Path, "/data/") {
		shareSlug := strings.Trim(strings.TrimPrefix(r.URL.Path, "/data/"), "/")
		if strings.Contains(shareSlug, "/") || !validSlug(shareSlug) {
			http.NotFound(w, r)
			return
		}
		a.publicDatabase(w, r, owner, shareSlug)
		return
	}
	if ok && validSlug(owner) && strings.HasPrefix(r.URL.Path, "/_dianhui/data/") {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/_dianhui/data/"), "/")
		if len(parts) != 2 || !validSlug(parts[0]) || !strings.HasSuffix(parts[1], ".json") {
			http.NotFound(w, r)
			return
		}
		tableID := strings.TrimSuffix(parts[1], ".json")
		if tableID == "" || len(tableID) > 64 {
			http.NotFound(w, r)
			return
		}
		a.publicDatabaseFeed(w, r, owner, parts[0], tableID)
		return
	}
	if ok && validSlug(owner) && strings.HasPrefix(r.URL.Path, "/_sites/") {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/_sites/"), "/")
		if len(parts) < 1 || !validSlug(parts[0]) {
			http.NotFound(w, r)
			return
		}
		if a.serveStaticSite(w, r, owner, parts[0]) {
			return
		}
	}
	prefix, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	blog := r.URL.Path == "/" || prefix == blogSlug || blogPaths[prefix]
	if custom {
		blog = customSlug == blogSlug
		if !blog {
			prefix = customSlug
		}
	}
	if !ok || !validSlug(owner) || (!blog && !validSlug(prefix)) || (r.Method != "GET" && r.Method != "HEAD") {
		http.NotFound(w, r)
		return
	}
	if blog {
		blocked := false
		_ = a.view(r.Context(), func(s *State) error { blocked, _ = accountRestriction(s, owner, blogSlug); return nil })
		if blocked {
			http.NotFound(w, r)
			return
		}
	}
	if r.URL.Path != "/" && filepath.ToSlash(filepath.Clean(r.URL.Path)) != strings.TrimSuffix(r.URL.Path, "/") {
		http.NotFound(w, r)
		return
	}
	if blog {
		prefix = blogSlug
	}
	var rev string
	if !blog {
		_ = a.DB.QueryRowContext(r.Context(), "SELECT COALESCE(data->'Documents'->$1::text->$2::text->>'Live','') FROM dianhui_state WHERE id=1", owner, prefix).Scan(&rev)
		if rev == "" {
			blog = true
			prefix = blogSlug
		}
	}
	err := a.DB.QueryRowContext(r.Context(), "SELECT COALESCE(data->'Documents'->$1::text->$2::text->>'Live','') FROM dianhui_state WHERE id=1", owner, prefix).Scan(&rev)
	if err != nil || rev == "" {
		http.NotFound(w, r)
		return
	}
	if blog && r.URL.Path == "/_blog/_dianhui/docs.json" {
		links, err := a.publicDocuments(r.Context(), owner)
		if err != nil {
			http.Error(w, "暂时无法读取公开文档", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		reply(w, 200, links)
		return
	}
	if blog && (r.URL.Path == "/"+blogSlug || r.URL.Path == "/"+blogSlug+"/") {
		http.Redirect(w, r, "/", http.StatusPermanentRedirect)
		return
	}
	if !blog && r.URL.Path == "/"+prefix {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusPermanentRedirect)
		return
	}
	relative := strings.TrimPrefix(r.URL.Path, "/"+prefix+"/")
	if r.URL.Path == "/" {
		relative = ""
	}
	if strings.HasSuffix(r.URL.Path, "/") {
		relative += "index.html"
	}
	release := filepath.Join(a.Root, "releases", rev)
	file, err := os.Open(filepath.Join(release, filepath.FromSlash(relative)))
	if blog && err == nil && !strings.HasSuffix(r.URL.Path, "/") {
		if info, statErr := file.Stat(); statErr == nil && info.IsDir() {
			file.Close()
			http.Redirect(w, r, r.URL.Path+"/", http.StatusPermanentRedirect)
			return
		}
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' https:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func main() {
	if os.Getenv("DATABASE_URL") == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec("CREATE TABLE IF NOT EXISTS dianhui_state(id integer primary key, data jsonb not null); INSERT INTO dianhui_state VALUES (1,'{}') ON CONFLICT (id) DO NOTHING; CREATE TABLE IF NOT EXISTS dianhui_assets(document text, id text, payload bytea NOT NULL, PRIMARY KEY(document,id))")
	if err != nil {
		log.Fatal(err)
	}
	root, err := filepath.Abs(env("DIANHUI_DATA", "data"))
	if err != nil {
		log.Fatal(err)
	}
	a := &App{DB: db, Root: root, Domain: env("DIANHUI_DOMAIN", "nbs.red"), Image: env("DIANHUI_BUILDER_IMAGE", "dianhui-builder")}
	if err := os.MkdirAll(root, 0750); err != nil {
		log.Fatal(err)
	}
	go a.worker()
	if listen := strings.TrimSpace(os.Getenv("DIANHUI_MYSQL_LISTEN")); listen != "" {
		go func() {
			if err := a.serveMySQL(listen, env("DIANHUI_MYSQL_TLS_CERT", ""), env("DIANHUI_MYSQL_TLS_KEY", "")); err != nil {
				log.Printf("MySQL gateway stopped: %v", err)
			}
		}()
	}
	server := &http.Server{Addr: env("DIANHUI_LISTEN", "127.0.0.1:8080"), Handler: a, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	log.Fatal(server.ListenAndServe())
}
