package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   any             `json:"error,omitempty"`
}

func (a *App) mcp(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method Not Allowed", 405)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "https://"+env("DIANHUI_APP_HOST", "dianhui.linjade.com") && origin != "https://"+r.Host {
		http.Error(w, "Forbidden", 403)
		return
	}
	if !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "Content-Type must be application/json", 415)
		return
	}
	if accept := r.Header.Get("Accept"); !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
		http.Error(w, "Accept must include application/json and text/event-stream", 406)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Request too large", 413)
		return
	}
	var req rpcRequest
	if json.Unmarshal(body, &req) != nil || req.JSONRPC != "2.0" || req.Method == "" {
		http.Error(w, "Invalid JSON-RPC request", 400)
		return
	}
	tokenValue, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || tokenValue == "" {
		http.Error(w, "Bearer token required", 401)
		return
	}
	var username string
	blocked := false
	err = a.view(r.Context(), func(s *State) error {
		for user, c := range s.MCPCredentials {
			if c.Hash != "" && gitPasswordMatches(tokenValue, GitCredential{Salt: c.Salt, Hash: c.Hash}) {
				username = user
				break
			}
		}
		if username != "" {
			blocked, _ = accountRestriction(s, username, "mcp/token")
		}
		return nil
	})
	if err != nil || username == "" {
		http.Error(w, "Invalid bearer token", 401)
		return
	}
	if blocked {
		http.Error(w, "MCP access is disabled for this account", 403)
		return
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result, rpcErr := a.mcpMethod(r, username, req.Method, req.Params)
	w.Header().Set("Content-Type", "application/json")
	if rpcErr != nil {
		_ = json.NewEncoder(w).Encode(rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: map[string]any{"code": -32602, "message": rpcErr.Error()}})
		return
	}
	_ = json.NewEncoder(w).Encode(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result})
}

func (a *App) mcpMethod(r *http.Request, user, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		return map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{"tools": map[string]any{"listChanged": false}}, "serverInfo": map[string]string{"name": "dianhui-documents", "version": "1.0.0"}}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": []any{
			map[string]any{"name": "create_project", "description": "在有权限的工作区创建文档站或知识库草稿", "inputSchema": map[string]any{"type": "object", "properties": map[string]string{"slug": "string", "title": "string", "description": "string", "workspaceId": "string", "kind": "string"}, "required": []string{"slug", "title"}}},
			map[string]any{"name": "list_projects", "description": "列出当前账户有权限访问的文档站、博客和知识库", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}},
			map[string]any{"name": "read_project", "description": "读取有权限的项目草稿", "inputSchema": map[string]any{"type": "object", "properties": map[string]string{"slug": "string", "owner": "string"}, "required": []string{"slug"}}},
			map[string]any{"name": "save_project", "description": "保存有编辑权限的项目 Markdown 页面", "inputSchema": map[string]any{"type": "object", "properties": map[string]string{"slug": "string", "owner": "string", "title": "string", "description": "string", "page": "string", "category": "string", "markdown": "string"}, "required": []string{"slug", "title", "page", "markdown"}}},
			map[string]any{"name": "publish_project", "description": "将有发布权限的项目送入受限构建队列", "inputSchema": map[string]any{"type": "object", "properties": map[string]string{"slug": "string", "owner": "string"}, "required": []string{"slug"}}},
		}}, nil
	case "tools/call":
		var in struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if json.Unmarshal(params, &in) != nil {
			return nil, bad(400, "tool arguments 无效")
		}
		text, err := a.callMCPTool(r, user, in.Name, in.Arguments)
		if err != nil {
			return map[string]any{"content": []any{map[string]string{"type": "text", "text": err.Error()}}, "isError": true}, nil
		}
		return map[string]any{"content": []any{map[string]string{"type": "text", "text": text}}, "isError": false}, nil
	default:
		return nil, bad(404, "Method not found")
	}
}

func (a *App) callMCPTool(r *http.Request, user, name string, args map[string]any) (string, error) {
	slug, _ := args["slug"].(string)
	owner, _ := args["owner"].(string)
	if owner == "" {
		owner = user
	}
	var answer string
	err := a.update(r.Context(), func(s *State) error {
		docs := s.Documents[owner]
		switch name {
		case "list_projects":
			b, _ := json.Marshal(accessibleProjects(s, user))
			answer = string(b)
			return nil
		case "create_project":
			workspaceID, _ := args["workspaceId"].(string)
			if workspaceID == "" {
				workspaceID = personalWorkspaceID(user)
			}
			ws, ok := s.Workspaces[workspaceID]
			if !ok || !workspaceAllows(s, user, workspaceID, "create") {
				return bad(403, "没有在此工作区创建项目的权限")
			}
			owner = ws.Owner
			docs = s.Documents[owner]
			if len(docs) >= 5 && s.siteLimit(owner) > 0 {
				return bad(429, "站点项目数量已达上限")
			}
			slug, _ := args["slug"].(string)
			title, _ := args["title"].(string)
			description, _ := args["description"].(string)
			if !validSlug(slug) || title == "" || len(title) > 160 {
				return bad(400, "项目名称或地址无效")
			}
			if _, ok := docs[slug]; ok {
				return bad(409, "项目已存在")
			}
			kind, _ := args["kind"].(string)
			if kind == "" {
				kind = "document"
			}
			if kind != "document" && kind != "knowledge" {
				return bad(400, "项目类型无效")
			}
			d := Document{ID: token(), Slug: slug, Owner: owner, WorkspaceID: workspaceID, Kind: kind, Version: 1, Status: "draft", Draft: Draft{Title: title, Description: description, Color: "#3454d1", Pages: []Page{{Slug: "index", Title: "首页", Blocks: []Block{}}}}}
			docs[slug] = d
			recordHistory(s, owner, slug, user, "create", "项目初始版本", d.Version, d.Draft)
			if err := checkAccountDraftQuota(a, r.Context(), owner, docs, Draft{}, d.Draft, s.accountQuotaBytes(owner), s.Histories, s.Databases); err != nil {
				return err
			}
			answer = "已创建草稿项目：" + slug
			return nil
		case "read_project":
			d, ok := docs[slug]
			if !ok || !projectPermission(s, user, owner, slug, "read") {
				return bad(404, "站点不存在")
			}
			b, _ := json.Marshal(d)
			answer = string(b)
			return nil
		case "save_project":
			d, ok := docs[slug]
			if !ok || !projectPermission(s, user, owner, slug, "write") {
				return bad(404, "站点不存在")
			}
			oldBytes, _ := json.Marshal(d.Draft)
			var oldDraft Draft
			_ = json.Unmarshal(oldBytes, &oldDraft)
			title, _ := args["title"].(string)
			pageSlug, _ := args["page"].(string)
			category, _ := args["category"].(string)
			md, _ := args["markdown"].(string)
			if title == "" || !validSlug(pageSlug) || len(md) > 200000 {
				return bad(400, "标题、页面地址或 Markdown 无效")
			}
			found := false
			for i := range d.Draft.Pages {
				if d.Draft.Pages[i].Slug == pageSlug {
					d.Draft.Pages[i].Title = title
					if category != "" {
						d.Draft.Pages[i].Category = category
					}
					d.Draft.Pages[i].Blocks = markdownBlocks(md)
					found = true
				}
			}
			if !found {
				d.Draft.Pages = append(d.Draft.Pages, Page{Slug: pageSlug, Title: title, Category: category, Blocks: markdownBlocks(md)})
			}
			if description, ok := args["description"].(string); ok {
				d.Draft.Description = description
			}
			if err := validateDraft(d.Draft); err != nil {
				return err
			}
			if err := checkDraftQuota(d.Draft); err != nil {
				return err
			}
			recordHistory(s, owner, slug, user, "mcp", "MCP 内容更新", d.Version, oldDraft)
			if err := checkAccountDraftQuota(a, r.Context(), owner, docs, oldDraft, d.Draft, s.accountQuotaBytes(owner), s.Histories, s.Databases); err != nil {
				return err
			}
			d.Version++
			docs[slug] = d
			answer = "已保存，版本 " + fmt.Sprint(d.Version)
			return nil
		case "publish_project":
			d, ok := docs[slug]
			if !ok || !projectPermission(s, user, owner, slug, "publish") {
				return bad(404, "站点不存在")
			}
			if err := publicationAllowed(s, user); err != nil {
				return err
			}
			if err := publicationAllowed(s, owner); err != nil {
				return err
			}
			if err := s.checkDeploymentLimit(owner, d); err != nil {
				return err
			}
			if d.Slug != blogSlug && blogPaths[d.Slug] {
				if blog, ok := s.Documents[owner][blogSlug]; ok && blog.Live != "" {
					return bad(409, "文档地址与个人博客主题路径冲突")
				}
			}
			if !storageAvailable(a.Root) {
				return bad(503, "发布存储空间不足")
			}
			if len(s.Queue) >= 10 {
				return bad(429, "发布队列已满")
			}
			if s.Running != nil && s.Running.User == owner {
				return bad(429, "已有正在构建的任务")
			}
			for _, j := range s.Queue {
				if j.User == owner {
					return bad(429, "已有等待构建的任务")
				}
			}
			s.Queue = append(s.Queue, Job{ID: token(), User: owner, Slug: d.Slug, Document: d.ID, Kind: d.Kind, Draft: d.Draft})
			d.Status = "queued"
			docs[slug] = d
			answer = "已进入安全构建队列"
			return nil
		default:
			return bad(404, "未知工具")
		}
	})
	return answer, err
}

func markdownBlocks(source string) []Block {
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	blocks := []Block{}
	inCode := false
	code := []string{}
	table := []string{}
	tableSeparator := regexp.MustCompile(`^\|[\s:|-]+\|$`)
	orderedList := regexp.MustCompile(`^\d+\. `)
	flushTable := func() {
		if len(table) == 0 {
			return
		}
		cells := make([][]string, 0, len(table))
		for _, row := range table {
			trimmed := strings.TrimSpace(row)
			if tableSeparator.MatchString(trimmed) {
				continue
			}
			trimmed = strings.TrimPrefix(trimmed, "|")
			trimmed = strings.TrimSuffix(trimmed, "|")
			parts := strings.Split(trimmed, "|")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			cells = append(cells, parts)
		}
		if len(cells) > 0 {
			columns := len(cells[0])
			rows := make([]string, 0, len(cells))
			for _, row := range cells {
				row = append(row, make([]string, max(0, columns-len(row)))...)
				rows = append(rows, strings.Join(row[:columns], "\t"))
			}
			blocks = append(blocks, Block{Kind: "table", Text: strings.Join(rows, "\n")})
		}
		table = nil
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "```") {
			if inCode {
				blocks = append(blocks, Block{Kind: "code", Text: strings.Join(code, "\n")})
				code = nil
			}
			inCode = !inCode
			continue
		}
		if inCode {
			code = append(code, line)
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "|") && strings.HasSuffix(strings.TrimSpace(line), "|") {
			table = append(table, line)
			continue
		}
		flushTable()
		if strings.TrimSpace(line) == "" {
			continue
		}
		switch {
		case strings.TrimSpace(line) == "---" || strings.TrimSpace(line) == "***":
			blocks = append(blocks, Block{Kind: "rule"})
		case strings.HasPrefix(line, "![") && strings.Contains(line, "](") && strings.HasSuffix(line, ")"):
			closeLabel := strings.Index(line, "](")
			label, target := line[2:closeLabel], strings.TrimSuffix(line[closeLabel+2:], ")")
			if strings.HasPrefix(target, "https://") {
				blocks = append(blocks, Block{Kind: "image", Text: label, URL: target})
			} else if i := strings.LastIndex(target, "/media/"); i >= 0 {
				id := strings.TrimSuffix(target[i+7:], ".png")
				if assetID.MatchString(id) {
					blocks = append(blocks, Block{Kind: "asset", Text: label, URL: id})
				} else {
					blocks = append(blocks, Block{Kind: "paragraph", Text: line})
				}
			} else {
				blocks = append(blocks, Block{Kind: "paragraph", Text: line})
			}
		case strings.HasPrefix(line, "[") && strings.Contains(line, "](") && strings.HasSuffix(line, ")"):
			closeLabel := strings.Index(line, "](")
			label, target := line[1:closeLabel], strings.TrimSuffix(line[closeLabel+2:], ")")
			if strings.HasPrefix(target, "https://") {
				blocks = append(blocks, Block{Kind: "link", Text: label, URL: target})
			} else {
				blocks = append(blocks, Block{Kind: "paragraph", Text: line})
			}
		case regexp.MustCompile(`^#{1,6}(?:[ \t]+|\S)`).MatchString(line):
			m := regexp.MustCompile(`^(#{1,6})[ \t]*(.*?)[ \t]*#*[ \t]*$`).FindStringSubmatch(line)
			blocks = append(blocks, Block{Kind: "heading", Text: m[2], Level: len(m[1])})
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ") || orderedList.MatchString(line):
			blocks = append(blocks, Block{Kind: "list", Text: line})
		case strings.HasPrefix(line, "> "):
			blocks = append(blocks, Block{Kind: "tip", Text: strings.TrimPrefix(line, "> ")})
		default:
			blocks = append(blocks, Block{Kind: "paragraph", Text: line})
		}
	}
	flushTable()
	if inCode {
		blocks = append(blocks, Block{Kind: "code", Text: strings.Join(code, "\n")})
	}
	return blocks
}
