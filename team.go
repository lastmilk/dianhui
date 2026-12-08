package main

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

const maxProjectHistory = 30
const projectHistoryRetention = 90 * 24 * time.Hour

func projectKey(owner, slug string) string { return owner + "/" + slug }

func validWorkspaceRole(role string) bool {
	switch role {
	case "owner", "admin", "publisher", "editor", "viewer":
		return true
	default:
		return false
	}
}

func roleAllows(role, action string) bool {
	switch role {
	case "owner", "admin":
		return true
	case "publisher":
		return action == "read" || action == "write" || action == "publish" || action == "create"
	case "editor":
		return action == "read" || action == "write" || action == "create"
	case "viewer":
		return action == "read"
	default:
		return false
	}
}

func (a *App) historyAPI(w http.ResponseWriter, r *http.Request, s *State, actor, path string, out *any) (bool, error) {
	parts := strings.Split(path, "/")
	if len(parts) < 4 || parts[0] != "projects" || parts[3] != "history" {
		return false, nil
	}
	owner, slug := parts[1], parts[2]
	doc, ok := s.Documents[owner][slug]
	if !ok || !projectPermission(s, actor, owner, slug, "read") {
		return true, bad(404, "项目不存在")
	}
	items := s.Histories[projectKey(owner, slug)]
	if len(parts) == 4 && r.Method == http.MethodGet {
		list := make([]map[string]any, 0, len(items))
		for _, item := range items {
			list = append(list, map[string]any{"ID": item.ID, "Version": item.Version, "Author": item.Author, "Source": item.Source, "Message": item.Message, "CreatedAt": item.CreatedAt})
		}
		*out = list
		return true, nil
	}
	if len(parts) == 5 && r.Method == http.MethodGet {
		for _, item := range items {
			if item.ID == parts[4] {
				*out = item
				return true, nil
			}
		}
		return true, bad(404, "历史版本不存在")
	}
	if len(parts) == 4 && r.Method == http.MethodPost {
		if !projectPermission(s, actor, owner, slug, "write") {
			return true, bad(403, "没有编辑项目的权限")
		}
		var in struct {
			Version int
			Message string
		}
		if err := decode(w, r, &in); err != nil {
			return true, err
		}
		if in.Version != doc.Version {
			return true, bad(409, "草稿已在其他设备更新")
		}
		recordHistory(s, owner, slug, actor, "manual", strings.TrimSpace(in.Message), doc.Version, doc.Draft)
		*out = map[string]any{"Created": true, "Version": doc.Version}
		return true, nil
	}
	if len(parts) == 6 && parts[5] == "restore" && r.Method == http.MethodPost {
		if !projectPermission(s, actor, owner, slug, "write") {
			return true, bad(403, "没有编辑项目的权限")
		}
		var in struct{ Version int }
		if err := decode(w, r, &in); err != nil {
			return true, err
		}
		if in.Version != doc.Version {
			return true, bad(409, "草稿已在其他设备更新")
		}
		var target *HistoryRevision
		for i := range items {
			if items[i].ID == parts[4] {
				target = &items[i]
				break
			}
		}
		if target == nil {
			return true, bad(404, "历史版本不存在")
		}
		if err := validateDraft(target.Draft); err != nil {
			return true, bad(409, "历史版本已不符合当前内容规则，无法恢复")
		}
		docs := s.Documents[owner]
		if err := checkDraftQuota(target.Draft); err != nil {
			return true, err
		}
		recordHistory(s, owner, slug, actor, "restore", "恢复至版本 "+strings.TrimSpace(target.ID[:8]), doc.Version, doc.Draft)
		if err := checkAccountDraftQuota(a, r.Context(), owner, docs, doc.Draft, target.Draft, s.accountQuotaBytes(owner), s.Histories, s.Databases); err != nil {
			return true, err
		}
		doc.Draft = target.Draft
		doc.Version++
		doc.Status = "draft"
		docs[slug] = doc
		*out = doc
		return true, nil
	}
	return true, bad(405, "请求方法不支持")
}

func projectPermission(s *State, actor, owner, slug, action string) bool {
	doc, ok := s.Documents[owner][slug]
	if !ok {
		return false
	}
	if doc.Owner == "" {
		doc.Owner = owner
	}
	if actor == doc.Owner {
		return true
	}
	role := ""
	if ws, exists := s.Workspaces[doc.WorkspaceID]; exists {
		role = ws.Members[actor]
		if role == "owner" || role == "admin" {
			return true
		}
	}
	if override, ok := s.ProjectRoles[projectKey(owner, slug)][actor]; ok {
		role = override
	}
	return roleAllows(role, action)
}

func workspaceAllows(s *State, actor, workspaceID, action string) bool {
	ws, ok := s.Workspaces[workspaceID]
	if !ok {
		return false
	}
	role := ws.Members[actor]
	if role == "owner" || role == "admin" {
		return true
	}
	return roleAllows(role, action)
}

func accessibleProjects(s *State, actor string) []Document {
	items := make([]Document, 0)
	for owner, docs := range s.Documents {
		for slug, doc := range docs {
			if projectPermission(s, actor, owner, slug, "read") {
				if doc.Owner == "" {
					doc.Owner = owner
				}
				items = append(items, doc)
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Owner == items[j].Owner {
			return items[i].Slug < items[j].Slug
		}
		return items[i].Owner < items[j].Owner
	})
	return items
}

func recordHistory(s *State, owner, slug, actor, source, message string, version int, draft Draft) {
	key := projectKey(owner, slug)
	items := s.Histories[key]
	now := time.Now().UTC()
	if source == "autosave" && len(items) > 0 {
		last := items[len(items)-1]
		if last.Source == "autosave" && now.Sub(last.CreatedAt) < time.Minute {
			return
		}
	}
	items = append(items, HistoryRevision{ID: token(), Author: actor, Source: source, Message: message, Version: version, Draft: draft, CreatedAt: now})
	cutoff := now.Add(-projectHistoryRetention)
	kept := items[:0]
	for _, revision := range items {
		if revision.CreatedAt.After(cutoff) {
			kept = append(kept, revision)
		}
	}
	if len(kept) > maxProjectHistory {
		kept = append([]HistoryRevision(nil), kept[len(kept)-maxProjectHistory:]...)
	}
	s.Histories[key] = kept
}

func findAccountEmail(s *State, user string) string {
	for address, account := range s.Accounts {
		if account.Username == user {
			return address
		}
	}
	return ""
}

func workspaceResponse(ws Workspace) map[string]any {
	members := make([]map[string]string, 0, len(ws.Members))
	for user, role := range ws.Members {
		members = append(members, map[string]string{"User": user, "Role": role})
	}
	sort.Slice(members, func(i, j int) bool { return members[i]["User"] < members[j]["User"] })
	return map[string]any{"ID": ws.ID, "Name": ws.Name, "Owner": ws.Owner, "Personal": ws.Personal, "Members": members, "CreatedAt": ws.CreatedAt}
}

// workspaceAPI is called inside the normal serialized-state transaction.
func (a *App) workspaceAPI(w http.ResponseWriter, r *http.Request, s *State, actor, path string, out *any) (bool, error) {
	parts := strings.Split(path, "/")
	if path == "workspaces" && r.Method == http.MethodGet {
		items := make([]map[string]any, 0)
		for _, ws := range s.Workspaces {
			if _, member := ws.Members[actor]; member {
				items = append(items, workspaceResponse(ws))
			}
		}
		*out = items
		return true, nil
	}
	if path == "workspaces" && r.Method == http.MethodPost {
		var in struct{ Name string }
		if err := decode(w, r, &in); err != nil {
			return true, err
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" || len(in.Name) > 100 {
			return true, bad(400, "工作区名称须为 1–100 个字符")
		}
		id := "team-" + token()[:16]
		ws := Workspace{ID: id, Name: in.Name, Owner: actor, Members: map[string]string{actor: "owner"}, CreatedAt: time.Now().UTC()}
		s.Workspaces[id] = ws
		*out = workspaceResponse(ws)
		return true, nil
	}
	if len(parts) == 2 && parts[0] == "workspaces" && r.Method == http.MethodGet {
		ws, ok := s.Workspaces[parts[1]]
		if !ok || ws.Members[actor] == "" {
			return true, bad(404, "工作区不存在")
		}
		*out = workspaceResponse(ws)
		return true, nil
	}
	if len(parts) == 3 && parts[0] == "workspaces" && parts[2] == "invites" && r.Method == http.MethodPost {
		ws, ok := s.Workspaces[parts[1]]
		if !ok || !workspaceAllows(s, actor, parts[1], "members") {
			return true, bad(403, "没有管理成员的权限")
		}
		var in struct{ Email, Role string }
		if err := decode(w, r, &in); err != nil {
			return true, err
		}
		in.Email, in.Role = email(in.Email), strings.ToLower(strings.TrimSpace(in.Role))
		if in.Email == "" || (in.Role != "viewer" && in.Role != "editor" && in.Role != "publisher") {
			return true, bad(400, "邀请邮箱或角色无效")
		}
		if accountEmail := findAccountEmail(s, actor); accountEmail == in.Email {
			return true, bad(400, "不能邀请自己")
		}
		code := token()
		id := token()[:16]
		expires := time.Now().UTC().Add(48 * time.Hour)
		s.WorkspaceInvites[id] = WorkspaceInvite{ID: id, WorkspaceID: ws.ID, Email: in.Email, Role: in.Role, TokenHash: digest(code), Expires: expires}
		*out = map[string]any{"ID": id, "Code": code, "Email": in.Email, "Role": in.Role, "Expires": expires}
		return true, nil
	}
	if len(parts) == 4 && parts[0] == "workspaces" && parts[2] == "members" && r.Method == http.MethodDelete {
		ws, ok := s.Workspaces[parts[1]]
		if !ok {
			return true, bad(404, "工作区不存在")
		}
		target := parts[3]
		if target == ws.Owner {
			return true, bad(409, "请先转移工作区所有权")
		}
		actorRole := ws.Members[actor]
		if actor != target && actorRole != "owner" && actorRole != "admin" {
			return true, bad(403, "没有移除成员的权限")
		}
		if actorRole == "admin" && ws.Members[target] == "admin" {
			return true, bad(403, "管理员不能移除其他管理员")
		}
		delete(ws.Members, target)
		s.Workspaces[ws.ID] = ws
		for owner, docs := range s.Documents {
			for slug, doc := range docs {
				if doc.WorkspaceID == ws.ID {
					delete(s.ProjectRoles[projectKey(owner, slug)], target)
				}
			}
		}
		*out = workspaceResponse(ws)
		return true, nil
	}
	if len(parts) == 4 && parts[0] == "workspaces" && parts[2] == "members" && r.Method == http.MethodPut {
		ws, ok := s.Workspaces[parts[1]]
		if !ok || !workspaceAllows(s, actor, parts[1], "members") {
			return true, bad(403, "没有管理成员的权限")
		}
		var in struct{ Role string }
		if err := decode(w, r, &in); err != nil {
			return true, err
		}
		in.Role = strings.ToLower(strings.TrimSpace(in.Role))
		if parts[3] == ws.Owner || (in.Role != "admin" && in.Role != "publisher" && in.Role != "editor" && in.Role != "viewer") {
			return true, bad(400, "成员角色无效")
		}
		if ws.Members[parts[3]] == "" {
			return true, bad(404, "成员不存在")
		}
		if ws.Members[actor] == "admin" && in.Role == "admin" {
			return true, bad(403, "只有工作区所有者可以授予管理员角色")
		}
		ws.Members[parts[3]] = in.Role
		s.Workspaces[ws.ID] = ws
		*out = workspaceResponse(ws)
		return true, nil
	}
	if len(parts) == 3 && parts[0] == "workspaces" && parts[2] == "transfer" && r.Method == http.MethodPost {
		ws, ok := s.Workspaces[parts[1]]
		if !ok || ws.Owner != actor {
			return true, bad(403, "只有工作区所有者可以转让所有权")
		}
		var in struct{ User string }
		if err := decode(w, r, &in); err != nil {
			return true, err
		}
		if in.User == actor || ws.Members[in.User] == "" {
			return true, bad(400, "新所有者必须是其他工作区成员")
		}
		targetDocs := s.Documents[in.User]
		if targetDocs == nil {
			targetDocs = map[string]Document{}
		}
		for _, docs := range s.Documents {
			for slug, doc := range docs {
				if doc.WorkspaceID == ws.ID {
					if existing, exists := targetDocs[slug]; exists && existing.ID != doc.ID {
						return true, bad(409, "新所有者已有相同项目地址，无法转让")
					}
				}
			}
		}
		oldOwner := ws.Owner
		for slug, doc := range s.Documents[oldOwner] {
			if doc.WorkspaceID != ws.ID {
				continue
			}
			delete(s.Documents[oldOwner], slug)
			doc.Owner = in.User
			targetDocs[slug] = doc
			oldKey, newKey := projectKey(oldOwner, slug), projectKey(in.User, slug)
			if roles := s.ProjectRoles[oldKey]; roles != nil {
				s.ProjectRoles[newKey] = roles
				delete(s.ProjectRoles, oldKey)
			}
			if history := s.Histories[oldKey]; history != nil {
				s.Histories[newKey] = history
				delete(s.Histories, oldKey)
			}
		}
		s.Documents[in.User] = targetDocs
		ws.Owner = in.User
		ws.Members[in.User] = "owner"
		ws.Members[actor] = "admin"
		s.Workspaces[ws.ID] = ws
		*out = workspaceResponse(ws)
		return true, nil
	}
	if path == "workspace-invites/accept" && r.Method == http.MethodPost {
		var in struct{ Code string }
		if err := decode(w, r, &in); err != nil {
			return true, err
		}
		var found *WorkspaceInvite
		var foundKey string
		for key, invite := range s.WorkspaceInvites {
			if subtleStringEqual(invite.TokenHash, digest(in.Code)) {
				copy := invite
				found = &copy
				foundKey = key
				break
			}
		}
		if found == nil || time.Now().After(found.Expires) {
			return true, bad(404, "邀请不存在或已过期")
		}
		if findAccountEmail(s, actor) != found.Email {
			return true, bad(403, "请使用受邀邮箱对应的点汇账户接受邀请")
		}
		ws, ok := s.Workspaces[found.WorkspaceID]
		if !ok {
			return true, bad(404, "工作区不存在")
		}
		if ws.Members == nil {
			ws.Members = map[string]string{}
		}
		ws.Members[actor] = found.Role
		s.Workspaces[ws.ID] = ws
		delete(s.WorkspaceInvites, foundKey)
		*out = workspaceResponse(ws)
		return true, nil
	}
	if len(parts) == 4 && parts[0] == "projects" && parts[3] == "permissions" {
		owner, slug := parts[1], parts[2]
		if _, ok := s.Documents[owner][slug]; !ok {
			return true, bad(404, "项目不存在")
		}
		if r.Method == http.MethodGet {
			if !projectPermission(s, actor, owner, slug, "admin") {
				return true, bad(403, "没有查看项目成员权限")
			}
			items := make([]map[string]string, 0)
			for user, role := range s.ProjectRoles[projectKey(owner, slug)] {
				items = append(items, map[string]string{"User": user, "Role": role})
			}
			*out = items
			return true, nil
		}
		if r.Method == http.MethodPut {
			if !projectPermission(s, actor, owner, slug, "admin") {
				return true, bad(403, "没有管理项目权限的权限")
			}
			var in struct{ User, Role string }
			if err := decode(w, r, &in); err != nil {
				return true, err
			}
			in.User, in.Role = strings.TrimSpace(in.User), strings.ToLower(strings.TrimSpace(in.Role))
			if in.User == "" {
				return true, bad(400, "成员用户名不能为空")
			}
			if in.Role != "" && in.Role != "viewer" && in.Role != "editor" && in.Role != "publisher" {
				return true, bad(400, "项目角色无效")
			}
			if findAccountEmail(s, in.User) == "" {
				return true, bad(404, "用户不存在")
			}
			key := projectKey(owner, slug)
			if s.ProjectRoles[key] == nil {
				s.ProjectRoles[key] = map[string]string{}
			}
			if in.Role == "" {
				delete(s.ProjectRoles[key], in.User)
			} else {
				s.ProjectRoles[key][in.User] = in.Role
			}
			*out = map[string]string{"User": in.User, "Role": in.Role}
			return true, nil
		}
	}
	return false, nil
}

func subtleStringEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}
