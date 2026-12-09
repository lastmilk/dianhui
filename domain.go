package main

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func accountHasRemoteMySQL(account Account, now time.Time) bool {
	return account.MembershipTier == "member" && (account.MembershipUntil.IsZero() || account.MembershipUntil.After(now))
}

func (a *App) accountHasActiveMembership(owner string) bool {
	active := false
	_ = a.view(context.Background(), func(s *State) error {
		active = accountHasRemoteMySQL(s.Accounts[findAccountEmail(s, owner)], time.Now())
		return nil
	})
	return active
}

func (a *App) domainAPI(w http.ResponseWriter, r *http.Request, s *State, user, path string, out *any) (bool, error) {
	if path != "custom-domains" && !strings.HasPrefix(path, "custom-domains/") {
		return false, nil
	}
	account := s.Accounts[findAccountEmail(s, user)]
	allowed := false
	if account.MembershipTier == "member" && (account.MembershipUntil.IsZero() || account.MembershipUntil.After(time.Now())) {
		for _, plan := range s.MembershipPlans {
			if plan.ID == account.MembershipPlanID && plan.CustomDomains {
				allowed = true
			}
		}
	}
	if !allowed {
		return true, bad(403, "自定义域名仅对专业版及团队版会员开放")
	}
	if path == "custom-domains" {
		switch r.Method {
		case "GET":
			list := []CustomDomain{}
			for _, domain := range s.CustomDomains {
				if domain.Owner == user {
					list = append(list, domain)
				}
			}
			*out = list
			return true, nil
		case "POST":
			var in struct{ Domain, Slug string }
			if err := decode(w, r, &in); err != nil {
				return true, err
			}
			host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Domain), "."))
			if host == "" || len(host) > 253 || strings.Contains(host, ":") || strings.Contains(host, "/") || strings.Contains(host, "*") || net.ParseIP(host) != nil || host == a.Domain || strings.HasSuffix(host, "."+a.Domain) || host == env("DIANHUI_APP_HOST", "dianhui.linjade.com") {
				return true, bad(400, "请输入有效的域名，不含协议、端口和路径")
			}
			if _, err := url.Parse("https://" + host); err != nil || !strings.Contains(host, ".") {
				return true, bad(400, "域名格式无效")
			}
			for _, label := range strings.Split(host, ".") {
				if len(label) == 0 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
					return true, bad(400, "域名格式无效")
				}
				for _, c := range label {
					if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
						return true, bad(400, "当前仅支持 ASCII 域名；国际化域名请先转换为 punycode")
					}
				}
			}
			if in.Slug != blogSlug && !validSlug(in.Slug) {
				return true, bad(400, "请指定有效的博客或文档站点标识")
			}
			if _, exists := s.Documents[user][in.Slug]; !exists {
				return true, bad(404, "没有找到该站点")
			}
			for reserved := range s.CustomDomains {
				if reserved == host {
					return true, bad(409, "该域名已绑定")
				}
			}
			count := 0
			for _, d := range s.CustomDomains {
				if d.Owner == user {
					count++
				}
			}
			if count >= 5 {
				return true, bad(409, "每个会员最多绑定 5 个自定义域名")
			}
			target := strings.TrimSpace(env("DIANHUI_CUSTOM_CNAME_TARGET", env("DIANHUI_APP_HOST", "dianhui.linjade.com")))
			if h, _, err := net.SplitHostPort(target); err == nil {
				target = h
			}
			d := CustomDomain{Domain: host, Owner: user, Slug: in.Slug, Status: "pending_dns", VerificationTarget: target, CreatedAt: time.Now().UTC()}
			s.CustomDomains[host] = d
			*out = d
			return true, nil
		default:
			return true, bad(405, "请求方法不支持")
		}
	}
	parts := strings.Split(path, "/")
	if len(parts) == 3 && parts[2] == "verify" && r.Method == "POST" {
		host := strings.ToLower(strings.TrimSuffix(parts[1], "."))
		d, ok := s.CustomDomains[host]
		if !ok || d.Owner != user {
			return true, bad(404, "自定义域名不存在")
		}
		actual, err := net.LookupCNAME(host)
		if err != nil {
			return true, bad(409, "尚未检测到 CNAME，请检查 DNS 并等待解析生效")
		}
		actual = strings.ToLower(strings.TrimSuffix(actual, "."))
		expected := strings.ToLower(strings.TrimSuffix(d.VerificationTarget, "."))
		if actual != expected {
			return true, bad(409, "CNAME 目标不匹配，请指向 "+d.VerificationTarget)
		}
		d.Status = "dns_verified_tls_pending"
		d.VerifiedAt = time.Now().UTC()
		s.CustomDomains[host] = d
		*out = d
		return true, nil
	}
	if len(parts) == 2 && r.Method == "DELETE" {
		host := strings.ToLower(strings.TrimSuffix(parts[1], "."))
		d, ok := s.CustomDomains[host]
		if !ok || d.Owner != user {
			return true, bad(404, "自定义域名不存在")
		}
		delete(s.CustomDomains, host)
		*out = map[string]bool{"Deleted": true}
		return true, nil
	}
	return true, bad(404, "接口不存在")
}
