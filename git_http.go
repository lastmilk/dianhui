package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (a *App) gitHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/git/"), "/"), "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	user := parts[0] // Git credential owner / authenticated actor.
	owner, name := user, parts[1]
	shared := !strings.HasSuffix(parts[1], ".git")
	if shared {
		if len(parts) < 3 {
			http.NotFound(w, r)
			return
		}
		owner, name = parts[1], parts[2]
	}
	slug, ok := strings.CutSuffix(name, ".git")
	if !ok || !validSlug(user) || !validSlug(owner) || (slug != blogSlug && !validSlug(slug)) {
		http.NotFound(w, r)
		return
	}
	var credential GitCredential
	var account Account
	var emailKey string
	allowed := false
	legacyLocked := false
	projectRead, projectWrite := false, false
	err := a.view(r.Context(), func(s *State) error {
		if blocked, reason := accountRestriction(s, user, "git"); blocked {
			return bad(403, reason)
		}
		credential = s.GitCredentials[user]
		legacyLocked = s.Moderation[user].GitLockedDown
		for email, acct := range s.Accounts {
			if acct.Username == user {
				account = acct
				emailKey = email
				break
			}
		}
		projectRead = projectPermission(s, user, owner, slug, "read")
		projectWrite = projectPermission(s, user, owner, slug, "write")
		return nil
	})
	if err != nil {
		http.Error(w, "Service unavailable", 503)
		return
	}
	basicUser, basicPass, hasBasic := r.BasicAuth()
	authenticated := false
	if credential.Hash != "" {
		authenticated = hasBasic && basicUser == credential.Username && gitPasswordMatches(basicPass, credential)
	} else if !legacyLocked && !credential.LockedDown {
		authenticated = hasBasic && account.Username != "" && strings.EqualFold(basicUser, strings.Split(emailKey, "@")[0]) && subtlePassword(basicPass, account)
	}
	if !authenticated {
		if !hasBasic {
			w.Header().Set("WWW-Authenticate", `Basic realm="Dianhui Git"`)
		}
		http.Error(w, "Git authentication failed", 401)
		return
	}
	writeService := r.URL.Query().Get("service") == "git-receive-pack" || strings.HasSuffix(r.URL.Path, "/git-receive-pack")
	readService := r.URL.Query().Get("service") == "git-upload-pack" || strings.HasSuffix(r.URL.Path, "/git-upload-pack")
	if credential.Hash != "" {
		p := credential.Scopes[projectKey(owner, slug)]
		if owner == user && !p.Read && !p.Write {
			p = credential.Scopes[slug]
		}
		if writeService || r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/git-receive-pack") {
			allowed = p.Write && projectWrite
		} else if readService || r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/git-upload-pack") {
			allowed = p.Read && projectRead
		} else {
			allowed = p.Read && projectRead
		}
	} else {
		allowed = owner == user && !legacyLocked && (r.Method == "GET" || r.Method == "HEAD" || r.Method == "POST")
	}
	if !allowed {
		http.Error(w, "Git permission denied", 403)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && r.Method != "POST" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	if r.Method == "POST" && !strings.HasSuffix(r.URL.Path, "/git-receive-pack") && !strings.HasSuffix(r.URL.Path, "/git-upload-pack") {
		http.Error(w, "Unsupported Git service", 405)
		return
	}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
		select {
		case uploadSlot <- struct{}{}:
			defer func() { <-uploadSlot }()
		default:
			http.Error(w, "Git upload busy", 429)
			return
		}
	}
	repo := filepath.Join(a.Root, "git", owner, slug+".git")
	if err := os.MkdirAll(filepath.Dir(repo), 0700); err != nil {
		http.Error(w, "Storage unavailable", 503)
		return
	}
	if _, err := os.Stat(filepath.Join(repo, "HEAD")); os.IsNotExist(err) {
		if err := a.seedGitRepo(r.Context(), owner, slug, repo); err != nil {
			http.Error(w, "Unable to initialize source repository", 500)
			return
		}
	}
	oldRef := gitOutput(repo, "rev-parse", "--verify", "refs/heads/main")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Git request too large", 413)
		return
	}
	pathInfo := strings.TrimPrefix(r.URL.Path, "/git")
	if shared {
		pathInfo = strings.TrimPrefix(pathInfo, "/"+user)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "http-backend")
	cmd.Stdin = bytes.NewReader(body)
	cmd.Stderr = io.Discard
	cmd.Env = append(os.Environ(), "GIT_PROJECT_ROOT="+filepath.Join(a.Root, "git"), "GIT_HTTP_EXPORT_ALL=1", "PATH_INFO="+pathInfo, "QUERY_STRING="+r.URL.RawQuery, "REQUEST_METHOD="+r.Method, "CONTENT_TYPE="+r.Header.Get("Content-Type"), "CONTENT_LENGTH="+fmt.Sprint(len(body)), "GIT_PROTOCOL="+r.Header.Get("Git-Protocol"), "REMOTE_USER="+user, "REMOTE_ADDR="+r.RemoteAddr, "SERVER_PROTOCOL="+r.Proto, "SERVER_NAME="+r.Host, "SERVER_PORT="+portOf(r), "HTTPS=on", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/dev/null", "GIT_HTTP_MAX_REQUEST_BUFFER=10m")
	out, err := cmd.Output()
	if err != nil {
		http.Error(w, "Git service failed", 502)
		return
	}
	sep := bytes.Index(out, []byte("\r\n\r\n"))
	skip := 4
	if sep < 0 {
		sep = bytes.Index(out, []byte("\n\n"))
		skip = 2
	}
	if sep < 0 {
		http.Error(w, "Invalid Git service response", 502)
		return
	}
	status := http.StatusOK
	for _, line := range strings.Split(strings.ReplaceAll(string(out[:sep]), "\r\n", "\n"), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if strings.EqualFold(k, "Status") {
			var code int
			_, _ = fmt.Sscanf(v, "%d", &code)
			if code >= 200 && code <= 599 {
				status = code
			}
		} else {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(status)
	if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/git-receive-pack") {
		if !a.importGitHead(user, owner, slug, repo) {
			resetGitRef(repo, oldRef)
			http.Error(w, "Push rejected by Dianhui safety checks; see your in-site notices", 422)
			return
		}
		var docs map[string]Document
		var histories map[string][]HistoryRevision
		var databases map[string]map[string]UserDatabase
		var quota int64
		_ = a.view(r.Context(), func(s *State) error {
			docs = s.Documents[owner]
			histories = s.Histories
			databases = s.Databases
			quota = s.accountQuotaBytes(owner)
			return nil
		})
		if used, e := accountUsage(a, r.Context(), owner, docs, histories, databases); e != nil || used > quota {
			resetGitRef(repo, oldRef)
			_ = gitRun(a.Root, "--git-dir", repo, "gc", "--prune=now")
			http.Error(w, "Account storage quota exceeded", 413)
			return
		}
	}
	_, _ = w.Write(out[sep+skip:])
}

func portOf(r *http.Request) string {
	if _, p, ok := strings.Cut(r.Host, ":"); ok {
		return p
	}
	return "443"
}
func subtlePassword(candidate string, a Account) bool {
	return subtle.ConstantTimeCompare([]byte(password(candidate, a.Salt)), []byte(a.Password)) == 1
}

type gitManifest struct {
	Title       string
	Description string
	Color       string
	Banner      string
	Theme       string
	Pages       map[string]gitPageMeta
}

type gitPageMeta struct {
	Title, Category, Summary, Date string
	Tags                           []string
	Nav                            bool
}

func (a *App) seedGitRepo(ctx context.Context, user, slug, repo string) error {
	var doc Document
	if err := a.view(ctx, func(s *State) error {
		var ok bool
		doc, ok = s.Documents[user][slug]
		if !ok {
			return bad(404, "site not found")
		}
		return nil
	}); err != nil {
		return err
	}
	work, err := os.MkdirTemp(a.Root, "git-seed-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	meta := make(map[string]gitPageMeta, len(doc.Draft.Pages))
	for _, p := range doc.Draft.Pages {
		meta[p.Slug] = gitPageMeta{Title: p.Title, Category: p.Category, Summary: p.Summary, Date: p.Date, Tags: p.Tags, Nav: p.Nav}
	}
	manifest, _ := json.MarshalIndent(gitManifest{Title: doc.Draft.Title, Description: doc.Draft.Description, Color: doc.Draft.Color, Banner: doc.Draft.Banner, Theme: doc.Draft.Theme, Pages: meta}, "", "  ")
	if err = os.WriteFile(filepath.Join(work, "dianhui.json"), manifest, 0600); err != nil {
		return err
	}
	pagesDir := filepath.Join(work, "pages")
	if err = os.MkdirAll(pagesDir, 0700); err != nil {
		return err
	}
	for _, p := range doc.Draft.Pages {
		if p.Slug != "index" && !validSlug(p.Slug) {
			continue
		}
		if err = os.WriteFile(filepath.Join(pagesDir, p.Slug+".md"), []byte(blocksMarkdown(p.Blocks)), 0600); err != nil {
			return err
		}
	}
	if err = gitRun(work, "init", "-q"); err != nil {
		return err
	}
	_ = gitRun(work, "config", "user.name", "Dianhui Cloud")
	_ = gitRun(work, "config", "user.email", "git@dianhui.invalid")
	if err = gitRun(work, "add", "."); err != nil {
		return err
	}
	if err = gitRun(work, "commit", "-qm", "Initialize Dianhui source"); err != nil {
		return err
	}
	if err = gitRun(work, "branch", "-M", "main"); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(repo), 0700); err != nil {
		return err
	}
	if err = gitRun(a.Root, "init", "--bare", "--initial-branch=main", "-q", repo); err != nil {
		return err
	}
	if err = gitRun(work, "push", "-q", repo, "main:main"); err != nil {
		return err
	}
	return nil
}
func gitRun(dir string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/dev/null")
	return cmd.Run()
}
func gitOutput(repo string, args ...string) string {
	cmd := exec.Command("git", append([]string{"--git-dir", repo}, args...)...)
	b, e := cmd.Output()
	if e != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func resetGitRef(repo, ref string) {
	if ref != "" {
		_ = gitRun(filepath.Dir(repo), "--git-dir", repo, "update-ref", "refs/heads/main", ref)
	} else {
		_ = gitRun(filepath.Dir(repo), "--git-dir", repo, "update-ref", "-d", "refs/heads/main")
	}
	_ = gitRun(filepath.Dir(repo), "--git-dir", repo, "gc", "--prune=now")
}
func blocksMarkdown(blocks []Block) string {
	var b strings.Builder
	for _, v := range blocks {
		switch v.Kind {
		case "heading":
			level := v.Level
			if level < 1 || level > 6 {
				level = 2
			}
			fmt.Fprintf(&b, "%s %s\n\n", strings.Repeat("#", level), v.Text)
		case "list":
			fmt.Fprintf(&b, "- %s\n", v.Text)
		case "code":
			fmt.Fprintf(&b, "```\n%s\n```\n\n", v.Text)
		case "tip":
			fmt.Fprintf(&b, "> %s\n\n", v.Text)
		case "asset":
			fmt.Fprintf(&b, "![%s](/media/%s.png)\n\n", v.Text, v.URL)
		default:
			fmt.Fprintf(&b, "%s\n\n", v.Text)
		}
	}
	return b.String()
}

func (a *App) importGitHead(actor, owner, slug, repo string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	read := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Env = append(os.Environ(), "GIT_DIR="+repo, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/dev/null")
		return cmd.Output()
	}
	paths, err := read("ls-tree", "-rz", "-r", "refs/heads/main")
	if err != nil {
		return false
	}
	if len(paths) > 4000*256 {
		a.warnGit(actor, owner, slug, "文件数量超过 4,000 个")
		return false
	}
	files := map[string][]byte{}
	var total int64
	entries := bytes.Split(paths, []byte{0})
	if len(entries) > 4001 {
		a.warnGit(actor, owner, slug, "文件数量超过 4,000 个")
		return false
	}
	for _, raw := range entries {
		if len(raw) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(raw), "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 3 || fields[0] != "100644" && fields[0] != "100755" {
			a.warnGit(actor, owner, slug, "不允许符号链接或 Git 子模块")
			return false
		}
		p := path
		if strings.HasPrefix(p, "/") || strings.Contains(p, "..") || strings.HasPrefix(p, ".") || strings.ContainsAny(p, "\\\t\r\n") {
			a.warnGit(actor, owner, slug, "非法文件路径")
			return false
		}
		if p != "dianhui.json" && p != "README.md" && (!strings.HasPrefix(p, "pages/") || !strings.HasSuffix(strings.ToLower(p), ".md")) {
			a.warnGit(actor, owner, slug, "源码仓库仅接受 dianhui.json 和 pages/*.md 文档文件")
			return false
		}
		v, e := read("show", "refs/heads/main:"+p)
		if e != nil {
			return false
		}
		total += int64(len(v))
		if total > 50<<20 {
			a.warnGit(actor, owner, slug, "源码超过 50 MiB")
			return false
		}
		s := strings.ToLower(string(v))
		for _, needle := range []string{"<script", "javascript:", "eval(atob(", "child_process.exec", "curl | sh", "xmrig", "reverse shell", "/dev/tcp/", "process.env."} {
			if strings.Contains(s, needle) {
				a.warnGit(actor, owner, slug, "检测到脚本注入或恶意代码特征")
				return false
			}
		}
		files[p] = v
	}
	var manifest gitManifest
	if json.Unmarshal(files["dianhui.json"], &manifest) != nil {
		a.warnGit(actor, owner, slug, "点汇源文件配置无效")
		return false
	}
	err = a.update(context.Background(), func(s *State) error {
		d, ok := s.Documents[owner][slug]
		if !ok {
			return bad(404, "project missing")
		}
		if !projectPermission(s, actor, owner, slug, "write") {
			return bad(403, "permission denied")
		}
		previous := d.Draft
		d.Draft.Title = manifest.Title
		d.Draft.Description = manifest.Description
		d.Draft.Color = manifest.Color
		d.Draft.Banner = manifest.Banner
		if d.Slug == blogSlug {
			d.Draft.Theme = manifest.Theme
		}
		pages := []Page{}
		for p, content := range files {
			if !strings.HasPrefix(p, "pages/") || !strings.HasSuffix(p, ".md") {
				continue
			}
			name := strings.TrimSuffix(strings.TrimPrefix(p, "pages/"), ".md")
			if name != "index" && !validSlug(name) {
				return bad(400, "invalid page slug")
			}
			meta := manifest.Pages[name]
			title := meta.Title
			if title == "" {
				title = name
			}
			pages = append(pages, Page{Slug: name, Title: title, Summary: meta.Summary, Date: meta.Date, Category: meta.Category, Tags: meta.Tags, Nav: meta.Nav, Blocks: markdownBlocks(string(content))})
		}
		if len(pages) == 0 {
			return bad(400, "no Markdown pages found")
		}
		d.Draft.Pages = pages
		if validateDraft(d.Draft) != nil || checkDraftQuota(d.Draft) != nil {
			return bad(413, "project source is invalid or too large")
		}
		recordHistory(s, owner, slug, actor, "git", "Git push", d.Version, previous)
		if err := checkAccountDraftQuota(a, context.Background(), owner, s.Documents[owner], previous, d.Draft, s.accountQuotaBytes(owner), s.Histories, s.Databases); err != nil {
			return err
		}
		d.Version++
		s.Documents[owner][slug] = d
		return nil
	})
	return err == nil
}
func (a *App) warnGit(actor, owner, slug, reason string) {
	_ = a.update(context.Background(), func(s *State) error {
		recordSecurityWarning(s, actor, "", reason)
		if actor != owner {
			s.cancel(owner, slug)
			doc, ok := s.Documents[owner][slug]
			if ok {
				if doc.Live != "" {
					doc.Previous, doc.PreviousTitle = doc.Live, doc.LiveTitle
				}
				doc.Live, doc.LiveTitle, doc.Status = "", "", "suspended"
				s.Documents[owner][slug] = doc
				m := s.Moderation[owner]
				m.AttestationRequired = true
				s.Moderation[owner] = m
				addNotice(s, owner, "security_warning", "协作者的 Git 推送触发安全拦截，关联站点已临时下线。请检查源文件并签署安全保证书后再发布。")
			}
		}
		return nil
	})
}
