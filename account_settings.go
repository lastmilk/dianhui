package main

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"
)

func (a *App) gitSettings(w http.ResponseWriter, r *http.Request, s *State, user, action string, out *any) error {
	credential, configured := s.GitCredentials[user]
	switch {
	case action == "credentials" && r.Method == "GET":
		available := accessibleProjects(s, user)
		projects := make([]map[string]any, 0, len(available))
		legacyUsername := ""
		for address, account := range s.Accounts {
			if account.Username == user {
				legacyUsername = strings.SplitN(address, "@", 2)[0]
				break
			}
		}
		for _, doc := range available {
			owner := doc.Owner
			if owner == "" {
				owner = user
			}
			key := projectKey(owner, doc.Slug)
			p := credential.Scopes[key]
			if owner == user && !p.Read && !p.Write {
				p = credential.Scopes[doc.Slug]
			}
			projects = append(projects, map[string]any{"Owner": owner, "Slug": doc.Slug, "ResourceKey": key, "Title": doc.Draft.Title, "Read": p.Read, "Write": p.Write})
		}
		if credential.Username == "" {
			if s.Moderation[user].GitLockedDown {
				credential.Username = ""
			} else {
				credential.Username = legacyUsername
			}
		}
		*out = map[string]any{"Configured": configured, "LockedDown": s.Moderation[user].GitLockedDown, "LegacyGitAccess": !s.Moderation[user].GitLockedDown, "Username": credential.Username, "Endpoint": appBaseURL() + "/git/" + user, "Projects": projects}
	case action == "credentials" && r.Method == "POST":
		var in struct{ Scopes map[string]GitPermission }
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if len(in.Scopes) == 0 || len(in.Scopes) > 100 {
			return bad(400, "至少选择一个项目权限")
		}
		for slug, permission := range in.Scopes {
			owner, projectSlug := user, slug
			if a, b, ok := strings.Cut(slug, "/"); ok {
				owner, projectSlug = a, b
			}
			if _, ok := s.Documents[owner][projectSlug]; !ok || permission.Read && !projectPermission(s, user, owner, projectSlug, "read") || permission.Write && !projectPermission(s, user, owner, projectSlug, "write") {
				return bad(400, "权限中包含你无权访问或编辑的项目")
			}
			key := projectKey(owner, projectSlug)
			if key != slug {
				delete(in.Scopes, slug)
				in.Scopes[key] = permission
				slug = key
			}
			if !permission.Read && !permission.Write {
				delete(in.Scopes, slug)
			}
			if permission.Write {
				permission.Read = true
				in.Scopes[slug] = permission
			}
		}
		if len(in.Scopes) == 0 {
			return bad(400, "至少授予一个项目读取或写入权限")
		}
		secret := token()
		salt := token()
		moderation := s.Moderation[user]
		moderation.GitLockedDown = true
		s.Moderation[user] = moderation
		credential = GitCredential{Username: "git-" + user, Salt: salt, Hash: password(secret, salt), Scopes: in.Scopes, LockedDown: true, Updated: time.Now().UTC()}
		s.GitCredentials[user] = credential
		*out = map[string]any{"Username": credential.Username, "Password": secret, "Warning": "密码只显示一次。此专用账户创建后，邮箱前缀/登录密码的旧式 Git 登录将被永久关闭。"}
	case action == "credentials" && r.Method == "DELETE":
		delete(s.GitCredentials, user)
		moderation := s.Moderation[user]
		moderation.GitLockedDown = true
		s.Moderation[user] = moderation
		*out = map[string]any{"LockedDown": true, "Configured": false}
	default:
		return bad(404, "Git 设置接口不存在")
	}
	return nil
}

func (a *App) mcpSettings(w http.ResponseWriter, r *http.Request, s *State, user, action string, out *any) error {
	credential, configured := s.MCPCredentials[user]
	switch {
	case action == "token" && r.Method == "GET":
		*out = map[string]any{"Configured": configured, "Hint": credential.Hint, "Endpoint": appBaseURL() + "/mcp", "Protocol": "2025-11-25"}
	case action == "token" && r.Method == "POST":
		secret := "dhmcp_" + token()
		salt := token()
		credential = MCPCredential{Salt: salt, Hash: password(secret, salt), Hint: secret[len(secret)-8:], CreatedAt: time.Now().UTC()}
		s.MCPCredentials[user] = credential
		*out = map[string]any{"Secret": secret, "Hint": credential.Hint, "Endpoint": appBaseURL() + "/mcp", "Message": "访问令牌仅显示一次；可在此页面随时撤销并重新生成。"}
	case action == "token" && r.Method == "DELETE":
		delete(s.MCPCredentials, user)
		*out = map[string]any{"Configured": false}
	default:
		return bad(404, "MCP 设置接口不存在")
	}
	return nil
}

func appBaseURL() string {
	return "https://" + env("DIANHUI_APP_HOST", "dianhui.linjade.com") + ":" + env("DIANHUI_PUBLIC_PORT", "8443")
}

func gitPasswordMatches(input string, credential GitCredential) bool {
	return subtle.ConstantTimeCompare([]byte(password(input, credential.Salt)), []byte(credential.Hash)) == 1
}

