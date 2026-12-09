package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type MembershipPlan struct {
	ID, Name                          string
	PriceFen, DurationDays, SiteLimit int
	StorageBytes                      int64
	HistoryDays, Seats                int
	CustomDomains                     bool
	Benefits                          []string
	Active                            bool
}
type MembershipOrder struct {
	OutTradeNo, User, PlanID, Status, TransactionID string
	AmountFen                                       int
	CreatedAt, PaidAt                               time.Time
}
type WeChatConfig struct {
	AppID, MerchantID, CertificateSerial, NotifyURL                      string
	APIV3KeyEncrypted, PrivateKeyEncrypted, PlatformCertificateEncrypted string
	Enabled                                                              bool
}
type GeeTestAdminConfig struct {
	Configured, Enabled            bool
	CaptchaID, CaptchaKeyEncrypted string
}
type AliyunSMSAdminConfig struct {
	Configured, Enabled                                                 bool
	AccessKeyIDEncrypted, AccessKeySecretEncrypted                      string
	SignName, TemplateCode, TemplateParam, SchemeName, Region, Endpoint string
}
type SecurityIntegrationsConfig struct {
	GeeTest   GeeTestAdminConfig
	AliyunSMS AliyunSMSAdminConfig
}
type AdminCredential struct {
	Username, Salt, Hash string
	MustChange           bool
}
type CustomDomain struct {
	Domain, Owner, Slug, Status, VerificationTarget string
	CreatedAt, VerifiedAt                           time.Time
}
type adminAttempt struct {
	Since time.Time
	Count int
}

func (a *App) adminLoginAllowed(ip string) bool {
	a.AdminAttemptMu.Lock()
	defer a.AdminAttemptMu.Unlock()
	if a.AdminAttempts == nil {
		a.AdminAttempts = map[string]adminAttempt{}
	}
	attempt := a.AdminAttempts[ip]
	if time.Since(attempt.Since) > 15*time.Minute {
		delete(a.AdminAttempts, ip)
		return true
	}
	return attempt.Count < 5
}
func (a *App) recordAdminLogin(ip string, success bool) {
	a.AdminAttemptMu.Lock()
	defer a.AdminAttemptMu.Unlock()
	if a.AdminAttempts == nil {
		a.AdminAttempts = map[string]adminAttempt{}
	}
	if success {
		delete(a.AdminAttempts, ip)
		return
	}
	attempt := a.AdminAttempts[ip]
	if time.Since(attempt.Since) > 15*time.Minute {
		attempt = adminAttempt{Since: time.Now()}
	}
	attempt.Count++
	a.AdminAttempts[ip] = attempt
}

func defaultMembershipPlans() []MembershipPlan {
	gib := int64(1 << 30)
	return []MembershipPlan{
		{ID: "creator-monthly", Name: "创作者月度会员", PriceFen: 1900, DurationDays: 30, SiteLimit: 10, StorageBytes: 5 * gib, HistoryDays: 90, Seats: 1, Active: true, Benefits: []string{"10 个公开站点", "5 GB 存储", "90 天版本保留"}},
		{ID: "creator-yearly", Name: "创作者年度会员", PriceFen: 16800, DurationDays: 365, SiteLimit: 10, StorageBytes: 5 * gib, HistoryDays: 90, Seats: 1, Active: true, Benefits: []string{"10 个公开站点", "5 GB 存储", "90 天版本保留"}},
		{ID: "pro-monthly", Name: "专业版月度会员", PriceFen: 3900, DurationDays: 30, SiteLimit: 30, StorageBytes: 20 * gib, HistoryDays: 365, Seats: 1, CustomDomains: true, Active: true, Benefits: []string{"30 个公开站点", "20 GB 存储", "365 天版本保留", "自定义域名"}},
		{ID: "pro-yearly", Name: "专业版年度会员", PriceFen: 38800, DurationDays: 365, SiteLimit: 30, StorageBytes: 20 * gib, HistoryDays: 365, Seats: 1, CustomDomains: true, Active: true, Benefits: []string{"30 个公开站点", "20 GB 存储", "365 天版本保留", "自定义域名"}},
		{ID: "team-monthly", Name: "团队版月度会员", PriceFen: 9900, DurationDays: 30, SiteLimit: 50, StorageBytes: 50 * gib, HistoryDays: 365, Seats: 5, CustomDomains: true, Active: true, Benefits: []string{"50 个公开站点", "50 GB 共享存储", "5 个成员席位", "成员权限与审核", "自定义域名"}},
		{ID: "team-yearly", Name: "团队版年度会员", PriceFen: 99000, DurationDays: 365, SiteLimit: 50, StorageBytes: 50 * gib, HistoryDays: 365, Seats: 5, CustomDomains: true, Active: true, Benefits: []string{"50 个公开站点", "50 GB 共享存储", "5 个成员席位", "成员权限与审核", "自定义域名"}},
	}
}

func adminSessionKey(r *http.Request) string {
	if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return digest(v)
	}
	if c, e := r.Cookie("__Host-dianhui-admin"); e == nil {
		return digest(c.Value)
	}
	return ""
}
func adminCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: "__Host-dianhui-admin", Value: value, Path: "/", MaxAge: maxAge, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (a *App) adminHTTP(w http.ResponseWriter, r *http.Request, path string) error {
	w.Header().Set("Cache-Control", "no-store")
	if path == "admin/login" {
		if r.Method != "POST" {
			return bad(405, "请求方法不支持")
		}
		var in struct{ Username, Password string }
		if e := decode(w, r, &in); e != nil {
			return e
		}
		if len(in.Password) > 128 {
			return bad(400, "密码长度无效")
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		if ip == "" {
			ip = r.RemoteAddr
		}
		if !a.adminLoginAllowed(ip) {
			return bad(429, "登录尝试次数过多，请 15 分钟后再试")
		}
		value := token()
		var mustChange bool
		err := a.update(r.Context(), func(s *State) error {
			if s.AdminAuth.Username == "" {
				salt := token()
				s.AdminAuth = AdminCredential{Username: "admin", Salt: salt, Hash: password("123456", salt), MustChange: true}
			}
			if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(in.Username)), []byte(s.AdminAuth.Username)) != 1 || subtle.ConstantTimeCompare([]byte(password(in.Password, s.AdminAuth.Salt)), []byte(s.AdminAuth.Hash)) != 1 {
				return bad(401, "后台用户名或密码错误")
			}
			s.AdminSessions[digest(value)] = Session{User: s.AdminAuth.Username, Expires: time.Now().Add(12 * time.Hour)}
			mustChange = s.AdminAuth.MustChange
			return nil
		})
		if err != nil {
			a.recordAdminLogin(ip, false)
			return err
		}
		a.recordAdminLogin(ip, true)
		adminCookie(w, value, 12*60*60)
		reply(w, 200, map[string]any{"Username": "admin", "MustChange": mustChange})
		return nil
	}
	key := adminSessionKey(r)
	if key == "" {
		return bad(401, "请先登录管理后台")
	}
	if path == "admin/logout" && r.Method == "POST" {
		err := a.update(r.Context(), func(s *State) error { delete(s.AdminSessions, key); return nil })
		adminCookie(w, "", -1)
		reply(w, 200, map[string]bool{"LoggedOut": true})
		return err
	}
	var out any
	access := a.update
	if r.Method == "GET" {
		access = a.view
	}
	err := access(r.Context(), func(s *State) error {
		session := s.AdminSessions[key]
		if session.User == "" || time.Now().After(session.Expires) {
			return bad(401, "管理后台会话已过期")
		}
		if s.AdminAuth.MustChange && path != "admin/password" && path != "admin/status" {
			return bad(428, "首次登录必须先修改后台密码")
		}
		if path == "admin/password" {
			if r.Method != "PUT" {
				return bad(405, "请求方法不支持")
			}
			var in struct{ CurrentPassword, NewPassword string }
			if e := decode(w, r, &in); e != nil {
				return e
			}
			if subtle.ConstantTimeCompare([]byte(password(in.CurrentPassword, s.AdminAuth.Salt)), []byte(s.AdminAuth.Hash)) != 1 {
				return bad(401, "当前密码错误")
			}
			if len(in.NewPassword) < 12 || len(in.NewPassword) > 128 || in.NewPassword == "123456" {
				return bad(400, "新密码需为 12–128 位且不能使用默认密码")
			}
			salt := token()
			s.AdminAuth.Salt = salt
			s.AdminAuth.Hash = password(in.NewPassword, salt)
			s.AdminAuth.MustChange = false
			out = map[string]bool{"Changed": true}
			return nil
		}
		handled, e := a.adminAPI(w, r, s, "admin", path, &out)
		if !handled {
			return bad(404, "后台接口不存在")
		}
		return e
	})
	if err != nil {
		return err
	}
	if out == nil {
		reply(w, 204, nil)
	} else {
		reply(w, 200, out)
	}
	return nil
}

func (a *App) adminKey() ([]byte, error) {
	path := filepath.Join(a.Root, "admin-master.key")
	if b, e := os.ReadFile(path); e == nil {
		if len(b) == 32 {
			return b, nil
		}
		return nil, fmt.Errorf("invalid admin encryption key")
	}
	if e := os.MkdirAll(a.Root, 0700); e != nil {
		return nil, e
	}
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		if old, readErr := os.ReadFile(path); readErr == nil && len(old) == 32 {
			return old, nil
		}
		return nil, e
	}
	if _, e = f.Write(b); e != nil {
		f.Close()
		return nil, e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return nil, e
	}
	if e = f.Close(); e != nil {
		return nil, e
	}
	return b, nil
}
func (a *App) sealSecret(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	key, e := a.adminKey()
	if e != nil {
		return "", e
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return "", e
	}
	g, e := cipher.NewGCM(block)
	if e != nil {
		return "", e
	}
	nonce := make([]byte, g.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return "", e
	}
	out := g.Seal(nonce, nonce, []byte(value), nil)
	return base64.RawStdEncoding.EncodeToString(out), nil
}
func (a *App) openSecret(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	raw, e := base64.RawStdEncoding.DecodeString(value)
	if e != nil {
		return "", e
	}
	key, e := a.adminKey()
	if e != nil {
		return "", e
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return "", e
	}
	g, e := cipher.NewGCM(block)
	if e != nil {
		return "", e
	}
	if len(raw) < g.NonceSize() {
		return "", fmt.Errorf("invalid encrypted secret")
	}
	plain, e := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], nil)
	return string(plain), e
}

func (a *App) adminAPI(w http.ResponseWriter, r *http.Request, s *State, user, path string, out *any) (bool, error) {
	if path != "admin" && !strings.HasPrefix(path, "admin/") {
		return false, nil
	}
	parts := strings.Split(path, "/")
	switch {
	case path == "admin/status" && r.Method == "GET":
		*out = map[string]any{"Admin": true, "MembershipApproved": true, "MustChange": s.AdminAuth.MustChange}
		return true, nil
	case path == "admin/overview" && r.Method == "GET":
		members := []map[string]any{}
		for address, account := range s.Accounts {
			if account.Deleted {
				continue
			}
			until := any(nil)
			if !account.MembershipUntil.IsZero() {
				until = account.MembershipUntil
			}
			tier := account.MembershipTier
			if tier == "" {
				if account.PublicRegistration {
					tier = "free"
				} else {
					tier = "legacy"
				}
			}
			members = append(members, map[string]any{"Email": address, "Username": account.Username, "Tier": tier, "Until": until, "Banned": account.Banned, "BlockedFeatures": account.BlockedFeatures, "PlanID": account.MembershipPlanID})
		}
		orders := make([]MembershipOrder, 0, len(s.PaymentOrders))
		for _, order := range s.PaymentOrders {
			orders = append(orders, order)
		}
		*out = map[string]any{"Members": members, "Plans": s.MembershipPlans, "Orders": orders, "WeChatEnabled": s.WeChat.Enabled}
		return true, nil
	case path == "admin/users" && r.Method == "POST":
		var in struct{ Email, Username, Password string }
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		in.Email = email(in.Email)
		in.Username = strings.ToLower(strings.TrimSpace(in.Username))
		if in.Email == "" || !validSlug(in.Username) || len(in.Password) < 12 || len(in.Password) > 128 {
			return true, bad(400, "邮箱、用户名或 12–128 位密码无效")
		}
		if len(s.Accounts) >= 10000 {
			return true, bad(409, "账户容量已满")
		}
		for _, a := range s.Accounts {
			if a.Username == in.Username {
				return true, bad(409, "用户名已存在")
			}
		}
		if _, ok := s.Accounts[in.Email]; ok {
			return true, bad(409, "邮箱已注册")
		}
		salt := token()
		s.Accounts[in.Email] = Account{Username: in.Username, Salt: salt, Password: password(in.Password, salt), MembershipTier: "free", PublicRegistration: true}
		s.Documents[in.Username] = map[string]Document{}
		ensurePersonalWorkspace(s, in.Username)
		*out = map[string]string{"Username": in.Username, "Email": in.Email}
		return true, nil
	case len(parts) == 3 && parts[1] == "users" && r.Method == "PUT":
		user := parts[2]
		var target *Account
		var address string
		for emailAddress, a := range s.Accounts {
			if a.Username == user {
				copy := a
				target = &copy
				address = emailAddress
				break
			}
		}
		if target == nil || target.Deleted {
			return true, bad(404, "账户不存在")
		}
		var in struct {
			PlanID          string
			Until           time.Time
			Banned          bool
			BlockedFeatures []string
		}
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		allowed := map[string]bool{"database": true, "publish": true, "git": true, "mcp": true, "blog": true, "storage": true}
		for _, feature := range in.BlockedFeatures {
			if !allowed[feature] {
				return true, bad(400, "封禁功能标识无效")
			}
		}
		if in.PlanID != "" && in.PlanID != "free" {
			var plan *MembershipPlan
			for i := range s.MembershipPlans {
				if s.MembershipPlans[i].ID == in.PlanID {
					plan = &s.MembershipPlans[i]
					break
				}
			}
			if plan == nil {
				return true, bad(404, "会员档位不存在")
			}
			target.MembershipTier = "member"
			target.MembershipPlanID = plan.ID
			if in.Until.IsZero() {
				in.Until = time.Now().UTC().Add(time.Duration(plan.DurationDays) * 24 * time.Hour)
			}
		} else {
			target.MembershipTier = "free"
			target.MembershipPlanID = ""
			in.Until = time.Time{}
		}
		target.MembershipUntil = in.Until
		target.Banned = in.Banned
		target.BlockedFeatures = in.BlockedFeatures
		s.Accounts[address] = *target
		for k, sess := range s.Sessions {
			if sess.User == user && (target.Banned || target.Deleted) {
				delete(s.Sessions, k)
			}
		}
		*out = map[string]any{"Saved": true, "Username": user, "MembershipTier": target.MembershipTier, "MembershipUntil": target.MembershipUntil, "Banned": target.Banned, "BlockedFeatures": target.BlockedFeatures}
		return true, nil
	case len(parts) == 3 && parts[1] == "users" && r.Method == "DELETE":
		user := parts[2]
		found := false
		for emailAddress, a := range s.Accounts {
			if a.Username == user && !a.Deleted {
				a.Deleted = true
				a.Banned = true
				s.Accounts[emailAddress] = a
				found = true
			}
		}
		if !found {
			return true, bad(404, "账户不存在")
		}
		for k, sess := range s.Sessions {
			if sess.User == user {
				delete(s.Sessions, k)
			}
		}
		*out = map[string]bool{"Deleted": true}
		return true, nil
	case path == "admin/domains" && r.Method == "GET":
		list := make([]CustomDomain, 0, len(s.CustomDomains))
		for _, d := range s.CustomDomains {
			list = append(list, d)
		}
		*out = list
		return true, nil
	case path == "admin/integrations" && r.Method == "GET":
		gee := s.SecurityIntegrations.GeeTest
		sms := s.SecurityIntegrations.AliyunSMS
		geeView := map[string]any{"Enabled": gee.Enabled, "Configured": gee.Configured, "CaptchaID": gee.CaptchaID, "HasCaptchaKey": gee.CaptchaKeyEncrypted != ""}
		smsView := map[string]any{"Enabled": sms.Enabled, "Configured": sms.Configured, "SignName": sms.SignName, "TemplateCode": sms.TemplateCode, "TemplateParam": sms.TemplateParam, "SchemeName": sms.SchemeName, "Region": sms.Region, "Endpoint": sms.Endpoint, "HasAccessKeyID": sms.AccessKeyIDEncrypted != "", "HasAccessKeySecret": sms.AccessKeySecretEncrypted != ""}
		if gee.Configured {
			if gee.CaptchaID == "" {
				id, _, _ := geeTestConfig()
				geeView["CaptchaID"] = id
			}
			if gee.CaptchaKeyEncrypted == "" {
				_, key, _ := geeTestConfig()
				geeView["HasCaptchaKey"] = key != ""
			}
		}
		if !gee.Configured {
			id, key, envConfigured := geeTestConfig()
			geeView["Enabled"], geeView["Configured"], geeView["CaptchaID"], geeView["HasCaptchaKey"], geeView["Source"] = envConfigured, envConfigured, id, key != "", "environment"
		}
		if !sms.Configured {
			id, secret, sign, template, scheme, envConfigured, _ := smsSettings()
			smsView["Enabled"], smsView["Configured"], smsView["SignName"], smsView["TemplateCode"], smsView["SchemeName"] = envConfigured, envConfigured, sign, template, scheme
			smsView["HasAccessKeyID"], smsView["HasAccessKeySecret"], smsView["Source"] = id != "", secret != "", "environment"
		} else {
			id, secret, sign, template, scheme, _, _ := smsSettings()
			if sms.SignName == "" {
				smsView["SignName"] = sign
			}
			if sms.TemplateCode == "" {
				smsView["TemplateCode"] = template
			}
			if sms.SchemeName == "" {
				smsView["SchemeName"] = scheme
			}
			if sms.AccessKeyIDEncrypted == "" {
				smsView["HasAccessKeyID"] = id != ""
			}
			if sms.AccessKeySecretEncrypted == "" {
				smsView["HasAccessKeySecret"] = secret != ""
			}
		}
		*out = map[string]any{"GeeTest": geeView, "AliyunSMS": smsView}
		return true, nil
	case path == "admin/integrations" && r.Method == "PUT":
		var in struct {
			GeeTest struct {
				Enabled               bool
				CaptchaID, CaptchaKey string
			}
			AliyunSMS struct {
				Enabled                                                             bool
				AccessKeyID, AccessKeySecret                                        string
				SignName, TemplateCode, TemplateParam, SchemeName, Region, Endpoint string
			}
		}
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		gee := s.SecurityIntegrations.GeeTest
		gee.Configured = true
		gee.Enabled = in.GeeTest.Enabled
		gee.CaptchaID = strings.TrimSpace(in.GeeTest.CaptchaID)
		if in.GeeTest.CaptchaKey != "" {
			sealed, e := a.sealSecret(strings.TrimSpace(in.GeeTest.CaptchaKey))
			if e != nil {
				return true, e
			}
			gee.CaptchaKeyEncrypted = sealed
		}
		keyForValidation, e := a.openSecret(gee.CaptchaKeyEncrypted)
		if e != nil {
			return true, e
		}
		if keyForValidation == "" {
			_, keyForValidation, _ = geeTestConfig()
		}
		if gee.Enabled && (gee.CaptchaID == "" || keyForValidation == "") {
			return true, bad(400, "启用极验前请填写 captchaId 与服务端 Key")
		}
		sms := s.SecurityIntegrations.AliyunSMS
		sms.Configured = true
		sms.Enabled = in.AliyunSMS.Enabled
		sms.SignName = strings.TrimSpace(in.AliyunSMS.SignName)
		sms.TemplateCode = strings.TrimSpace(in.AliyunSMS.TemplateCode)
		sms.TemplateParam = strings.TrimSpace(in.AliyunSMS.TemplateParam)
		sms.SchemeName = strings.TrimSpace(in.AliyunSMS.SchemeName)
		sms.Region = strings.TrimSpace(in.AliyunSMS.Region)
		sms.Endpoint = strings.TrimSpace(in.AliyunSMS.Endpoint)
		if sms.TemplateParam == "" {
			sms.TemplateParam = `{"code":"##code##"}`
		}
		if len(sms.SignName) > 80 || len(sms.TemplateCode) > 100 || len(sms.TemplateParam) > 4096 || len(sms.SchemeName) > 20 || len(sms.Region) > 64 || len(sms.Endpoint) > 255 || !json.Valid([]byte(sms.TemplateParam)) {
			return true, bad(400, "阿里云短信配置格式无效，请检查签名、模板、方案和 JSON 模板参数")
		}
		if in.AliyunSMS.AccessKeyID != "" {
			sealed, e := a.sealSecret(strings.TrimSpace(in.AliyunSMS.AccessKeyID))
			if e != nil {
				return true, e
			}
			sms.AccessKeyIDEncrypted = sealed
		}
		if in.AliyunSMS.AccessKeySecret != "" {
			sealed, e := a.sealSecret(strings.TrimSpace(in.AliyunSMS.AccessKeySecret))
			if e != nil {
				return true, e
			}
			sms.AccessKeySecretEncrypted = sealed
		}
		id, e := a.openSecret(sms.AccessKeyIDEncrypted)
		if e != nil {
			return true, e
		}
		secret, e := a.openSecret(sms.AccessKeySecretEncrypted)
		if e != nil {
			return true, e
		}
		envID, envSecret, envSign, envTemplate, _, _, _ := smsSettings()
		if id == "" {
			id = envID
		}
		if secret == "" {
			secret = envSecret
		}
		if sms.SignName == "" {
			sms.SignName = envSign
		}
		if sms.TemplateCode == "" {
			sms.TemplateCode = envTemplate
		}
		if sms.Enabled && (id == "" || secret == "" || sms.SignName == "" || sms.TemplateCode == "") {
			return true, bad(400, "启用阿里云短信前请填写 AccessKey、短信签名和模板 Code")
		}
		s.SecurityIntegrations = SecurityIntegrationsConfig{GeeTest: gee, AliyunSMS: sms}
		*out = map[string]bool{"Saved": true}
		return true, nil
	case path == "admin/wechat" && r.Method == "GET":
		*out = map[string]any{"AppID": s.WeChat.AppID, "MerchantID": s.WeChat.MerchantID, "CertificateSerial": s.WeChat.CertificateSerial, "NotifyURL": s.WeChat.NotifyURL, "Enabled": s.WeChat.Enabled, "HasAPIV3Key": s.WeChat.APIV3KeyEncrypted != "", "HasPrivateKey": s.WeChat.PrivateKeyEncrypted != "", "HasPlatformCertificate": s.WeChat.PlatformCertificateEncrypted != ""}
		return true, nil
	case path == "admin/wechat" && r.Method == "PUT":
		var in struct {
			AppID, MerchantID, CertificateSerial, NotifyURL, APIV3Key, PrivateKeyPEM, PlatformCertificatePEM string
			Enabled                                                                                          bool
		}
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		in.NotifyURL = strings.TrimSpace(in.NotifyURL)
		if in.NotifyURL != "" {
			u, e := url.ParseRequestURI(in.NotifyURL)
			if e != nil || u.Scheme != "https" {
				return true, bad(400, "微信支付通知地址必须是 HTTPS")
			}
		}
		cfg := s.WeChat
		cfg.AppID = strings.TrimSpace(in.AppID)
		cfg.MerchantID = strings.TrimSpace(in.MerchantID)
		cfg.CertificateSerial = strings.TrimSpace(in.CertificateSerial)
		cfg.NotifyURL = in.NotifyURL
		cfg.Enabled = in.Enabled
		if in.APIV3Key != "" {
			if len(in.APIV3Key) != 32 {
				return true, bad(400, "微信 APIv3 密钥必须为 32 字节")
			}
			cfg.APIV3KeyEncrypted, _ = a.sealSecret(in.APIV3Key)
			if cfg.APIV3KeyEncrypted == "" {
				return true, bad(500, "安全存储初始化失败")
			}
		}
		if in.PrivateKeyPEM != "" {
			if _, e := parseRSAPrivateKey(in.PrivateKeyPEM); e != nil {
				return true, bad(400, "商户 RSA 私钥格式无效")
			}
			v, e := a.sealSecret(in.PrivateKeyPEM)
			if e != nil {
				return true, e
			}
			cfg.PrivateKeyEncrypted = v
		}
		if in.PlatformCertificatePEM != "" {
			if _, e := parsePlatformCert(in.PlatformCertificatePEM); e != nil {
				return true, bad(400, "微信支付平台证书格式无效")
			}
			v, e := a.sealSecret(in.PlatformCertificatePEM)
			if e != nil {
				return true, e
			}
			cfg.PlatformCertificateEncrypted = v
		}
		if cfg.Enabled && (cfg.AppID == "" || cfg.MerchantID == "" || cfg.CertificateSerial == "" || cfg.APIV3KeyEncrypted == "" || cfg.PrivateKeyEncrypted == "" || cfg.PlatformCertificateEncrypted == "") {
			return true, bad(400, "启用支付前请完整配置应用、商户、APIv3 密钥、商户私钥与平台证书")
		}
		s.WeChat = cfg
		*out = map[string]bool{"Saved": true}
		return true, nil
	case path == "admin/plans" && r.Method == "GET":
		*out = s.MembershipPlans
		return true, nil
	case path == "admin/plans" && r.Method == "POST":
		var in MembershipPlan
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		if len(s.MembershipPlans) >= 10 || strings.TrimSpace(in.Name) == "" || len(in.Name) > 80 || in.PriceFen < 1 || in.PriceFen > 10000000 || in.DurationDays < 1 || in.DurationDays > 3650 || in.SiteLimit < 0 || in.SiteLimit > 10000 {
			return true, bad(400, "会员方案参数无效（最多 10 档，价格不高于 100000 元，周期 1–3650 天）")
		}
		in.ID = dbToken()
		if in.StorageBytes < 0 || in.StorageBytes > 1<<50 || in.HistoryDays < 0 || in.HistoryDays > 3650 || in.Seats < 1 || in.Seats > 500 {
			return true, bad(400, "会员方案空间、历史保留或席位参数无效")
		}
		s.MembershipPlans = append(s.MembershipPlans, in)
		*out = in
		return true, nil
	case len(parts) == 3 && parts[1] == "plans" && r.Method == "PUT":
		id := parts[2]
		var in MembershipPlan
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		for i, p := range s.MembershipPlans {
			if p.ID != id {
				continue
			}
			if strings.TrimSpace(in.Name) == "" || in.PriceFen < 1 || in.PriceFen > 10000000 || in.DurationDays < 1 || in.DurationDays > 3650 || in.SiteLimit < 0 || in.SiteLimit > 10000 {
				return true, bad(400, "会员方案参数无效")
			}
			in.ID = id
			s.MembershipPlans[i] = in
			*out = in
			return true, nil
		}
		return true, bad(404, "会员方案不存在")
	case len(parts) == 3 && parts[1] == "plans" && r.Method == "DELETE":
		for i, p := range s.MembershipPlans {
			if p.ID == parts[2] {
				if p.Active {
					return true, bad(409, "请先停用方案")
				}
				s.MembershipPlans = append(s.MembershipPlans[:i], s.MembershipPlans[i+1:]...)
				return true, nil
			}
		}
		return true, bad(404, "会员方案不存在")
	default:
		return true, bad(404, "后台接口不存在")
	}
}

func (a *App) membershipAPI(w http.ResponseWriter, r *http.Request, s *State, user, path string, out *any) (bool, error) {
	switch path {
	case "membership":
		if r.Method != "GET" {
			return true, bad(405, "请求方法不支持")
		}
		account := Account{}
		for _, v := range s.Accounts {
			if v.Username == user {
				account = v
				break
			}
		}
		tier := account.MembershipTier
		if tier == "" {
			if account.PublicRegistration {
				tier = "free"
			} else {
				tier = "legacy"
			}
		}
		var until any
		if !account.MembershipUntil.IsZero() {
			until = account.MembershipUntil
		}
		active := account.MembershipTier == "member" && (account.MembershipUntil.IsZero() || account.MembershipUntil.After(time.Now()))
		*out = map[string]any{"Tier": tier, "Active": active, "PlanID": account.MembershipPlanID, "Until": until, "Plans": activeMembershipPlans(s)}
		return true, nil
	case "membership/orders":
		if r.Method != "POST" {
			return true, bad(405, "请求方法不支持")
		}
		pending := 0
		recent := time.Time{}
		for _, old := range s.PaymentOrders {
			if old.User == user && old.Status == "pending" {
				pending++
				if old.CreatedAt.After(recent) {
					recent = old.CreatedAt
				}
			}
		}
		if pending >= 3 {
			return true, bad(429, "最多保留 3 笔待支付订单")
		}
		if !recent.IsZero() && time.Since(recent) < 30*time.Second {
			return true, bad(429, "请稍后再创建新的支付订单")
		}
		var in struct{ PlanID string }
		if e := decode(w, r, &in); e != nil {
			return true, e
		}
		var plan *MembershipPlan
		for i := range s.MembershipPlans {
			if s.MembershipPlans[i].ID == in.PlanID && s.MembershipPlans[i].Active {
				plan = &s.MembershipPlans[i]
			}
		}
		if plan == nil {
			return true, bad(404, "会员方案不存在或尚未启用")
		}
		if !s.WeChat.Enabled {
			return true, bad(503, "微信支付尚未配置")
		}
		order := MembershipOrder{OutTradeNo: "DH" + strings.ToUpper(token()[:24]), User: user, PlanID: plan.ID, AmountFen: plan.PriceFen, Status: "creating", CreatedAt: time.Now().UTC()}
		payURL, e := a.createH5Order(r, s.WeChat, order, *plan)
		if e != nil {
			return true, e
		}
		order.Status = "pending"
		s.PaymentOrders[order.OutTradeNo] = order
		*out = map[string]any{"OutTradeNo": order.OutTradeNo, "H5URL": payURL, "AmountFen": order.AmountFen}
		return true, nil
	default:
		return false, nil
	}
}
func activeMembershipPlans(s *State) []MembershipPlan {
	out := []MembershipPlan{}
	for _, p := range s.MembershipPlans {
		if p.Active {
			out = append(out, p)
		}
	}
	return out
}

func parseRSAPrivateKey(value string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, fmt.Errorf("invalid private key")
	}
	if k, e := x509.ParsePKCS8PrivateKey(block.Bytes); e == nil {
		if key, ok := k.(*rsa.PrivateKey); ok {
			return key, nil
		}
	}
	return x509.ParsePKCS1PrivateKey(block.Bytes)
}
func parsePlatformCert(value string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, fmt.Errorf("invalid certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}
func (a *App) createH5Order(r *http.Request, cfg WeChatConfig, o MembershipOrder, p MembershipPlan) (string, error) {
	apiKey, e := a.openSecret(cfg.APIV3KeyEncrypted)
	if e != nil {
		return "", bad(500, "支付配置密钥不可读取")
	}
	_ = apiKey
	privatePEM, e := a.openSecret(cfg.PrivateKeyEncrypted)
	if e != nil {
		return "", bad(500, "支付配置私钥不可读取")
	}
	private, e := parseRSAPrivateKey(privatePEM)
	if e != nil {
		return "", bad(500, "支付私钥无效")
	}
	notify := cfg.NotifyURL
	if notify == "" {
		notify = "https://" + env("DIANHUI_APP_HOST", "dianhui.linjade.com") + "/api/wechat/notify"
	}
	clientIP := r.Header.Get("X-Real-IP")
	if clientIP == "" {
		clientIP = strings.Split(r.RemoteAddr, ":")[0]
	}
	if len(clientIP) > 64 {
		clientIP = "127.0.0.1"
	}
	body, _ := json.Marshal(map[string]any{"appid": cfg.AppID, "mchid": cfg.MerchantID, "description": p.Name, "out_trade_no": o.OutTradeNo, "notify_url": notify, "amount": map[string]any{"total": o.AmountFen, "currency": "CNY"}, "scene_info": map[string]any{"payer_client_ip": clientIP, "h5_info": map[string]string{"type": "Wap", "wap_url": "https://" + env("DIANHUI_APP_HOST", "dianhui.linjade.com"), "wap_name": "点汇文档会员"}}})
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := token()[:32]
	message := "POST\n/v3/pay/transactions/h5\n" + timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	digest := sha256.Sum256([]byte(message))
	signature, e := rsa.SignPKCS1v15(rand.Reader, private, cryptoHashSHA256, digest[:])
	if e != nil {
		return "", e
	}
	auth := fmt.Sprintf(`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",timestamp="%s",serial_no="%s",signature="%s"`, cfg.MerchantID, nonce, timestamp, cfg.CertificateSerial, base64.StdEncoding.EncodeToString(signature))
	req, e := http.NewRequestWithContext(r.Context(), "POST", "https://api.mch.weixin.qq.com/v3/pay/transactions/h5", bytes.NewReader(body))
	if e != nil {
		return "", e
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", auth)
	client := http.Client{Timeout: 12 * time.Second}
	resp, e := client.Do(req)
	if e != nil {
		return "", bad(502, "暂时无法连接微信支付")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", bad(502, "微信支付未接受订单，请检查商户配置")
	}
	var result struct {
		H5URL string `json:"h5_url"`
	}
	if json.Unmarshal(raw, &result) != nil || !strings.HasPrefix(result.H5URL, "https://") {
		return "", bad(502, "微信支付返回地址无效")
	}
	return result.H5URL, nil
}

const cryptoHashSHA256 = 5 // crypto.SHA256
func (a *App) wechatNotify(w http.ResponseWriter, r *http.Request) error {
	if r.Method != "POST" {
		return bad(405, "请求方法不支持")
	}
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if e != nil {
		return bad(413, "通知内容过大")
	}
	var cfg WeChatConfig
	if e = a.view(r.Context(), func(s *State) error { cfg = s.WeChat; return nil }); e != nil {
		return e
	}
	if !cfg.Enabled {
		return bad(503, "支付尚未启用")
	}
	certPEM, e := a.openSecret(cfg.PlatformCertificateEncrypted)
	if e != nil {
		return bad(500, "支付证书不可读取")
	}
	cert, e := parsePlatformCert(certPEM)
	if e != nil {
		return bad(500, "支付证书无效")
	}
	serial := r.Header.Get("Wechatpay-Serial")
	if !strings.EqualFold(serial, cert.SerialNumber.Text(16)) && !strings.EqualFold(serial, strings.TrimLeft(cert.SerialNumber.Text(16), "0")) {
		return bad(401, "微信证书序列号无效")
	}
	ts, nonce, signature := r.Header.Get("Wechatpay-Timestamp"), r.Header.Get("Wechatpay-Nonce"), r.Header.Get("Wechatpay-Signature")
	unix, e := strconv.ParseInt(ts, 10, 64)
	if e != nil || time.Since(time.Unix(unix, 0)) > 5*time.Minute || time.Until(time.Unix(unix, 0)) > 5*time.Minute {
		return bad(401, "支付通知时间戳无效")
	}
	sig, e := base64.StdEncoding.DecodeString(signature)
	if e != nil {
		return bad(401, "支付签名格式错误")
	}
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return bad(500, "平台证书公钥类型无效")
	}
	digest := sha256.Sum256([]byte(ts + "\n" + nonce + "\n" + string(body) + "\n"))
	if rsa.VerifyPKCS1v15(key, cryptoHashSHA256, digest[:], sig) != nil {
		return bad(401, "支付通知签名校验失败")
	}
	var envelope struct {
		Resource struct {
			Ciphertext, Nonce, AssociatedData string `json:"ciphertext"`
		} `json:"resource"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return bad(400, "通知格式错误")
	} // decoded below with explicit aliases
	var root map[string]json.RawMessage
	_ = json.Unmarshal(body, &root)
	var resource struct {
		Ciphertext     string `json:"ciphertext"`
		Nonce          string `json:"nonce"`
		AssociatedData string `json:"associated_data"`
	}
	_ = json.Unmarshal(root["resource"], &resource)
	apiKey, e := a.openSecret(cfg.APIV3KeyEncrypted)
	if e != nil || len(apiKey) != 32 {
		return bad(500, "支付密钥无效")
	}
	rawCipher, e := base64.StdEncoding.DecodeString(resource.Ciphertext)
	if e != nil {
		return bad(400, "通知密文格式错误")
	}
	block, e := aes.NewCipher([]byte(apiKey))
	if e != nil {
		return e
	}
	g, e := cipher.NewGCM(block)
	if e != nil {
		return e
	}
	plain, e := g.Open(nil, []byte(resource.Nonce), rawCipher, []byte(resource.AssociatedData))
	if e != nil {
		return bad(401, "支付通知解密失败")
	}
	var result struct {
		AppID         string `json:"appid"`
		MerchantID    string `json:"mchid"`
		OutTradeNo    string `json:"out_trade_no"`
		TradeState    string `json:"trade_state"`
		TransactionID string `json:"transaction_id"`
		Amount        struct {
			Total    int    `json:"total"`
			Currency string `json:"currency"`
		} `json:"amount"`
	}
	if json.Unmarshal(plain, &result) != nil {
		return bad(400, "支付数据格式错误")
	}
	if result.AppID != cfg.AppID || result.MerchantID != cfg.MerchantID || result.TradeState != "SUCCESS" {
		return bad(400, "支付单信息不匹配")
	}
	return a.update(r.Context(), func(s *State) error {
		o, ok := s.PaymentOrders[result.OutTradeNo]
		if !ok {
			return bad(404, "订单不存在")
		}
		if o.AmountFen != result.Amount.Total || result.Amount.Currency != "CNY" {
			return bad(400, "订单金额不匹配")
		}
		if o.Status == "paid" {
			reply(w, 200, map[string]string{"code": "SUCCESS", "message": "成功"})
			return nil
		}
		var plan *MembershipPlan
		for i := range s.MembershipPlans {
			if s.MembershipPlans[i].ID == o.PlanID {
				plan = &s.MembershipPlans[i]
				break
			}
		}
		if plan == nil {
			return bad(409, "会员方案已删除")
		}
		now := time.Now().UTC()
		o.Status = "paid"
		o.TransactionID = result.TransactionID
		o.PaidAt = now
		s.PaymentOrders[o.OutTradeNo] = o
		for email, account := range s.Accounts {
			if account.Username == o.User {
				account.MembershipTier = "member"
				account.MembershipPlanID = plan.ID
				if account.MembershipUntil.After(now) {
					account.MembershipUntil = account.MembershipUntil.Add(time.Duration(plan.DurationDays) * 24 * time.Hour)
				} else {
					account.MembershipUntil = now.Add(time.Duration(plan.DurationDays) * 24 * time.Hour)
				}
				s.Accounts[email] = account
			}
		}
		reply(w, 200, map[string]string{"code": "SUCCESS", "message": "成功"})
		return nil
	})
}
