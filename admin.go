package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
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

func isDianhuiAdmin(user string) bool {
	for _, value := range strings.Split(env("DIANHUI_ADMIN_USERS", ""), ",") {
		if strings.EqualFold(strings.TrimSpace(value), user) {
			return true
		}
	}
	return false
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
	if !isDianhuiAdmin(user) {
		return true, bad(403, "此账户未获后台管理授权")
	}
	parts := strings.Split(path, "/")
	switch {
	case path == "admin/status" && r.Method == "GET":
		*out = map[string]any{"Admin": true, "MembershipApproved": env("DIANHUI_MEMBERSHIP_APPROVED", "") == "1"}
		return true, nil
	case path == "admin/overview" && r.Method == "GET":
		members := []map[string]any{}
		for address, account := range s.Accounts {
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
			members = append(members, map[string]any{"Email": address, "Username": account.Username, "Tier": tier, "Until": until})
		}
		orders := make([]MembershipOrder, 0, len(s.PaymentOrders))
		for _, order := range s.PaymentOrders {
			orders = append(orders, order)
		}
		*out = map[string]any{"Members": members, "Plans": s.MembershipPlans, "Orders": orders, "WeChatEnabled": s.WeChat.Enabled}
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
		in.Active = false
		in.Benefits = []string{}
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
			if in.Active && env("DIANHUI_MEMBERSHIP_APPROVED", "") != "1" {
				return true, bad(409, "会员权益方案尚待站点所有者审阅，暂不可启用会员销售")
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
		*out = map[string]any{"Tier": tier, "PlanID": account.MembershipPlanID, "Until": until, "Plans": activeMembershipPlans(s)}
		return true, nil
	case "membership/orders":
		if r.Method != "POST" {
			return true, bad(405, "请求方法不支持")
		}
		if env("DIANHUI_MEMBERSHIP_APPROVED", "") != "1" {
			return true, bad(409, "会员商业方案正在审阅，暂未开放购买")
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
	if env("DIANHUI_MEMBERSHIP_APPROVED", "") != "1" {
		return out
	}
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

