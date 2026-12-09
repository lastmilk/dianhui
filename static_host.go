package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type StaticSite struct {
	ID, Name, Slug, LiveRev        string
	Bytes                          int64
	AllowSourceDownload, Suspended bool
	PHPEnabled                     bool
	CreatedAt, UpdatedAt           time.Time
}

const (
	staticArchiveLimit  = 32 << 20
	staticExpandedLimit = 128 << 20
	staticFileLimit     = 4000
)

func suspiciousStaticSource(data []byte) string {
	s := strings.ToLower(string(data))
	for _, needle := range []string{"eval(atob(", "child_process.exec", "curl | sh", "xmrig", "reverse shell", "/dev/tcp/", "process.env.", "powershell -enc", "base64_decode($_", "document.cookie", "credential harvesting"} {
		if strings.Contains(s, needle) {
			return "检测到恶意脚本或凭据窃取特征"
		}
	}
	return ""
}

func extractStaticArchive(raw []byte, dest string, allowPHP bool) (int64, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return 0, errors.New("ZIP 文件损坏")
	}
	if len(zr.File) == 0 || len(zr.File) > staticFileLimit {
		return 0, errors.New("文件数量须为 1–4000")
	}
	if err = os.MkdirAll(dest, 0750); err != nil {
		return 0, err
	}
	var total int64
	hasIndex := false
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		clean := path.Clean(name)
		if name == "" || strings.HasPrefix(name, "/") || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) || clean == "_dianhui-source.zip" {
			return 0, errors.New("ZIP 中包含非法文件路径")
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 || (!f.FileInfo().IsDir() && !mode.IsRegular()) {
			return 0, errors.New("静态站点只允许普通文件和目录")
		}
		if f.UncompressedSize64 > staticExpandedLimit || total+int64(f.UncompressedSize64) > staticExpandedLimit {
			return 0, errors.New("解压后内容不能超过 128 MiB")
		}
		ext := strings.ToLower(filepath.Ext(clean))
		switch ext {
		case ".php":
			if !allowPHP {
				return 0, errors.New("启用会员版 PHP 后才可上传 .php 文件")
			}
		case ".phtml", ".cgi", ".pl", ".py", ".rb", ".jsp", ".asp", ".aspx", ".exe", ".dll", ".so", ".sh", ".bat", ".cmd", ".ps1", ".pem", ".key", ".p12", ".pfx":
			return 0, errors.New("静态托管不接受服务器端脚本、可执行文件或密钥文件")
		}
		if !f.FileInfo().IsDir() {
			rc, e := f.Open()
			if e != nil {
				return 0, e
			}
			content, e := io.ReadAll(io.LimitReader(rc, int64(f.UncompressedSize64)+1))
			_ = rc.Close()
			if e != nil || uint64(len(content)) != f.UncompressedSize64 {
				return 0, errors.New("ZIP 文件内容长度无效")
			}
			if reason := suspiciousStaticSource(content); reason != "" {
				return 0, fmt.Errorf("SECURITY:%s", reason)
			}
			total += int64(len(content))
			if clean == "index.html" {
				hasIndex = true
			}
			file := filepath.Join(dest, filepath.FromSlash(clean))
			if !filepath.IsLocal(filepath.FromSlash(clean)) {
				return 0, errors.New("非法文件路径")
			}
			if e = os.MkdirAll(filepath.Dir(file), 0750); e != nil {
				return 0, e
			}
			if e = os.WriteFile(file, content, 0640); e != nil {
				return 0, e
			}
			continue
		}
		dir := filepath.Join(dest, filepath.FromSlash(clean))
		if !filepath.IsLocal(filepath.FromSlash(clean)) {
			return 0, errors.New("非法目录路径")
		}
		if err = os.MkdirAll(dir, 0750); err != nil {
			return 0, err
		}
	}
	if !hasIndex {
		return 0, errors.New("ZIP 根目录必须包含 index.html")
	}
	return total, nil
}

func (a *App) staticHostingAPI(w http.ResponseWriter, r *http.Request, owner, pathName string) error {
	parts := strings.Split(pathName, "/")
	now := time.Now().UTC()
	if len(parts) == 1 {
		if r.Method == http.MethodGet {
			var list []StaticSite
			err := a.view(r.Context(), func(s *State) error {
				for _, site := range s.StaticSites[owner] {
					list = append(list, site)
				}
				return nil
			})
			if err != nil {
				return err
			}
			reply(w, 200, list)
			return nil
		}
		if r.Method != http.MethodPost {
			return bad(405, "不支持的请求方法")
		}
		return a.createStaticSite(w, r, owner, now)
	}
	if len(parts) < 2 {
		return bad(404, "接口不存在")
	}
	id := parts[1]
	var current StaticSite
	if err := a.view(r.Context(), func(s *State) error {
		current = s.StaticSites[owner][id]
		if current.ID == "" {
			return bad(404, "静态站点不存在")
		}
		return nil
	}); err != nil {
		return err
	}
	if len(parts) == 3 && parts[2] == "php" && r.Method == http.MethodPut {
		var in struct{ Enabled bool }
		if e := decode(w, r, &in); e != nil {
			return e
		}
		if in.Enabled && !a.accountHasActiveMembership(owner) {
			return bad(403, "受限 PHP 运行仅对有效会员开放；完整 PHP 环境请联系客服开通")
		}
		return a.update(r.Context(), func(s *State) error {
			site := s.StaticSites[owner][id]
			if site.ID == "" {
				return bad(404, "静态站点不存在")
			}
			if in.Enabled && !accountHasRemoteMySQL(s.Accounts[findAccountEmail(s, owner)], now) {
				return bad(403, "受限 PHP 运行仅对有效会员开放")
			}
			site.PHPEnabled = in.Enabled
			site.UpdatedAt = now
			s.StaticSites[owner][id] = site
			reply(w, 200, site)
			return nil
		})
	}
	if len(parts) == 3 && parts[2] == "files" && r.Method == http.MethodGet {
		files, err := listStaticFiles(a.Root, owner, current)
		if err != nil {
			return err
		}
		reply(w, 200, map[string]any{"Files": files, "PHPEnabled": current.PHPEnabled})
		return nil
	}
	if len(parts) == 3 && parts[2] == "file" {
		return a.staticFileAPI(w, r, owner, current, now)
	}
	if len(parts) == 3 && parts[2] == "upload" && r.Method == http.MethodPost {
		return a.updateStaticSite(w, r, owner, current, now)
	}
	if len(parts) == 3 && parts[2] == "source" && r.Method == http.MethodPut {
		var in struct{ Enabled bool }
		if e := decode(w, r, &in); e != nil {
			return e
		}
		return a.update(r.Context(), func(s *State) error {
			site := s.StaticSites[owner][id]
			if site.ID == "" {
				return bad(404, "静态站点不存在")
			}
			site.AllowSourceDownload = in.Enabled
			site.UpdatedAt = now
			s.StaticSites[owner][id] = site
			reply(w, 200, site)
			return nil
		})
	}
	if len(parts) == 2 && r.Method == http.MethodDelete {
		err := a.update(r.Context(), func(s *State) error {
			site := s.StaticSites[owner][id]
			if site.ID == "" {
				return bad(404, "静态站点不存在")
			}
			delete(s.StaticSites[owner], id)
			return nil
		})
		if err == nil {
			_ = os.RemoveAll(filepath.Join(a.Root, "static", owner, current.Slug))
		}
		return err
	}
	return bad(404, "接口不存在")
}

func (a *App) createStaticSite(w http.ResponseWriter, r *http.Request, owner string, now time.Time) error {
	var in struct{ Name, Slug, Archive string }
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 44<<20))
	d.DisallowUnknownFields()
	if e := d.Decode(&in); e != nil {
		return bad(400, "静态站点上传请求无效")
	}
	if d.Decode(new(any)) != io.EOF {
		return bad(400, "静态站点上传请求无效")
	}
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 {
		return bad(400, "站点名称无效")
	}
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	if !validSlug(in.Slug) {
		return bad(400, "站点标识无效")
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(in.Archive)
	if e != nil || len(raw) == 0 {
		return bad(400, "请上传有效的 ZIP 压缩包")
	}
	if len(raw) > staticArchiveLimit {
		return bad(413, "ZIP 压缩包不能超过 32 MiB")
	}
	if reason := suspiciousStaticSource(raw); reason != "" {
		a.warnStatic(owner, in.Slug, reason)
		return bad(403, "上传因安全特征被拦截，站点已暂停，请查看站内通知")
	}
	return a.installStaticBundle(w, r, owner, "", in.Name, in.Slug, raw, now, false)
}

func (a *App) updateStaticSite(w http.ResponseWriter, r *http.Request, owner string, site StaticSite, now time.Time) error {
	var in struct{ Archive string }
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 44<<20))
	d.DisallowUnknownFields()
	if e := d.Decode(&in); e != nil {
		return bad(400, "静态站点上传请求无效")
	}
	if d.Decode(new(any)) != io.EOF {
		return bad(400, "静态站点上传请求无效")
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(in.Archive)
	if e != nil || len(raw) == 0 {
		return bad(400, "请上传有效的 ZIP 压缩包")
	}
	if len(raw) > staticArchiveLimit {
		return bad(413, "ZIP 压缩包不能超过 32 MiB")
	}
	if reason := suspiciousStaticSource(raw); reason != "" {
		a.warnStatic(owner, site.Slug, reason)
		return bad(403, "上传因安全特征被拦截，站点已暂停，请查看站内通知")
	}
	return a.installStaticBundle(w, r, owner, site.ID, site.Name, site.Slug, raw, now, site.PHPEnabled && a.accountHasActiveMembership(owner))
}

func (a *App) installStaticBundle(w http.ResponseWriter, r *http.Request, owner, id, name, slug string, raw []byte, now time.Time, allowPHP bool) error {
	rev := token()[:20]
	userRoot := filepath.Join(a.Root, "static", owner)
	stage := filepath.Join(userRoot, ".staging-"+rev)
	defer os.RemoveAll(stage)
	n, err := extractStaticArchive(raw, stage, allowPHP)
	if err != nil {
		if strings.HasPrefix(err.Error(), "SECURITY:") {
			reason := strings.TrimPrefix(err.Error(), "SECURITY:")
			a.warnStatic(owner, slug, reason)
			return bad(403, "上传因安全特征被拦截，站点已暂停，请查看站内通知")
		}
		return bad(400, err.Error())
	}
	if err = os.WriteFile(filepath.Join(stage, "_dianhui-source.zip"), raw, 0600); err != nil {
		return bad(500, "无法保存源码包")
	}
	dest := filepath.Join(userRoot, slug, rev)
	if err = os.MkdirAll(filepath.Dir(dest), 0750); err != nil {
		return err
	}
	if err = os.Rename(stage, dest); err != nil {
		return err
	}
	newSite := StaticSite{ID: id, Name: name, Slug: slug, LiveRev: rev, Bytes: n, CreatedAt: now, UpdatedAt: now}
	err = a.update(r.Context(), func(s *State) error {
		if s.StaticSites[owner] == nil {
			s.StaticSites[owner] = map[string]StaticSite{}
		}
		var old StaticSite
		if id != "" {
			old = s.StaticSites[owner][id]
			if old.ID == "" {
				return bad(404, "静态站点不存在")
			}
			newSite.AllowSourceDownload = old.AllowSourceDownload
			newSite.CreatedAt = old.CreatedAt
		} else {
			if len(s.StaticSites[owner]) >= 10 {
				return bad(400, "每个账户最多创建 10 个静态站点")
			}
			for _, x := range s.StaticSites[owner] {
				if x.Slug == slug {
					return bad(409, "站点标识已使用")
				}
			}
			for _, doc := range s.Documents[owner] {
				if doc.Slug == slug {
					return bad(409, "该地址已被其他项目使用")
				}
			}
			newSite.ID = dbToken()
		}
		used, e := accountUsage(a, r.Context(), owner, s.Documents[owner], s.Histories, s.Databases)
		if e != nil {
			return e
		}
		if used > s.accountQuotaBytes(owner) {
			return bad(413, "账户存储空间已达上限")
		}
		s.StaticSites[owner][newSite.ID] = newSite
		if id == "" {
			id = newSite.ID
		}
		return nil
	})
	if err != nil {
		_ = os.RemoveAll(dest)
		return err
	}
	_ = os.Chmod(filepath.Join(dest, "_dianhui-source.zip"), 0640)
	newSite.ID = id
	reply(w, http.StatusOK, newSite)
	return nil
}

func (a *App) warnStatic(owner, slug, reason string) {
	_ = a.update(context.Background(), func(s *State) error {
		recordSecurityWarning(s, owner, slug, reason)
		for id, site := range s.StaticSites[owner] {
			if site.Slug == slug || len(recentWarnings(s.Moderation[owner], time.Now())) >= 3 {
				site.Suspended = true
				s.StaticSites[owner][id] = site
			}
		}
		return nil
	})
}

func (a *App) serveStaticSite(w http.ResponseWriter, r *http.Request, owner, slug string) bool {
	var site StaticSite
	_ = a.view(r.Context(), func(s *State) error {
		for _, candidate := range s.StaticSites[owner] {
			if candidate.Slug == slug {
				site = candidate
				break
			}
		}
		return nil
	})
	requested := strings.TrimPrefix(r.URL.Path, "/_sites/"+slug+"/")
	phpRequest := strings.EqualFold(filepath.Ext(path.Clean(requested)), ".php")
	methodOK := r.Method == http.MethodGet || r.Method == http.MethodHead || phpRequest && r.Method == http.MethodPost
	if site.ID == "" || site.Suspended || site.LiveRev == "" || !methodOK {
		http.NotFound(w, r)
		return true
	}
	blocked := false
	_ = a.view(r.Context(), func(s *State) error { blocked, _ = accountRestriction(s, owner, "publish"); return nil })
	if blocked {
		http.NotFound(w, r)
		return true
	}
	if r.URL.Path == "/_sites/"+slug+"/_source.zip" {
		if !site.AllowSourceDownload {
			http.NotFound(w, r)
			return true
		}
		file := filepath.Join(a.Root, "static", owner, slug, site.LiveRev, "_dianhui-source.zip")
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+slug+`.zip"`)
		http.ServeFile(w, r, file)
		return true
	}
	rel := strings.TrimPrefix(r.URL.Path, "/_sites/"+slug+"/")
	if rel == r.URL.Path {
		http.NotFound(w, r)
		return true
	}
	if rel == "" {
		rel = "index.html"
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "\\") {
		http.NotFound(w, r)
		return true
	}
	if strings.HasSuffix(r.URL.Path, "/") {
		clean = path.Join(clean, "index.html")
	}
	if clean == "_dianhui-source.zip" || strings.Contains(clean, "/..") {
		http.NotFound(w, r)
		return true
	}
	root := filepath.Join(a.Root, "static", owner, slug, site.LiveRev)
	target := filepath.Join(root, filepath.FromSlash(clean))
	if !filepath.IsLocal(filepath.FromSlash(clean)) {
		http.NotFound(w, r)
		return true
	}
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return true
	}
	if strings.EqualFold(filepath.Ext(clean), ".php") {
		if !site.PHPEnabled || !a.accountHasActiveMembership(owner) {
			http.NotFound(w, r)
			return true
		}
		a.runStaticPHP(w, r, owner, root, target, clean)
		return true
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("Content-Security-Policy", "default-src 'self' data: https:; script-src 'self' 'unsafe-inline' https:; style-src 'self' 'unsafe-inline' https:; img-src 'self' data: https:; font-src 'self' data: https:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'")
	if typ := mime.TypeByExtension(filepath.Ext(target)); typ != "" {
		w.Header().Set("Content-Type", typ)
	}
	f, e := os.Open(target)
	if e != nil {
		http.NotFound(w, r)
		return true
	}
	defer f.Close()
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}

const staticTextFileLimit = 1 << 20

func cleanStaticPath(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	clean := path.Clean(name)
	if name == "" || path.IsAbs(name) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || !filepath.IsLocal(filepath.FromSlash(clean)) {
		return "", errors.New("文件路径无效")
	}
	for _, segment := range strings.Split(clean, "/") {
		lower := strings.ToLower(segment)
		if segment == "" || segment == "." || segment == ".." || lower == ".git" || lower == ".dianhui" || lower == "_dianhui-source.zip" || strings.HasPrefix(lower, ".env") || lower == ".htaccess" || lower == ".user.ini" {
			return "", errors.New("该文件路径为保留或敏感路径")
		}
	}
	return clean, nil
}

func forbiddenStaticExtension(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".phtml", ".cgi", ".pl", ".py", ".rb", ".jsp", ".asp", ".aspx", ".exe", ".dll", ".so", ".sh", ".bat", ".cmd", ".ps1", ".pem", ".key", ".p12", ".pfx":
		return true
	}
	return false
}

func staticRevisionRoot(root, owner string, site StaticSite) string {
	return filepath.Join(root, "static", owner, site.Slug, site.LiveRev)
}

func listStaticFiles(root, owner string, site StaticSite) ([]map[string]any, error) {
	base := staticRevisionRoot(root, owner, site)
	files := []map[string]any{}
	err := filepath.WalkDir(base, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if full == base || entry.IsDir() {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return errors.New("站点包含不安全文件")
		}
		rel, err := filepath.Rel(base, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "_dianhui-source.zip" || strings.HasPrefix(rel, ".source-") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files = append(files, map[string]any{"Path": rel, "Bytes": info.Size(), "Editable": info.Size() <= staticTextFileLimit})
		if len(files) > staticFileLimit {
			return errors.New("站点文件数量超过限制")
		}
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i]["Path"].(string) < files[j]["Path"].(string) })
	return files, err
}

func (a *App) staticFileAPI(w http.ResponseWriter, r *http.Request, owner string, site StaticSite, now time.Time) error {
	base := staticRevisionRoot(a.Root, owner, site)
	switch r.Method {
	case http.MethodGet:
		rel, err := cleanStaticPath(r.URL.Query().Get("path"))
		if err != nil {
			return bad(400, err.Error())
		}
		full := filepath.Join(base, filepath.FromSlash(rel))
		if !filepath.IsLocal(filepath.FromSlash(rel)) {
			return bad(400, "文件路径无效")
		}
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0 {
			return bad(404, "文件不存在")
		}
		if info.Size() > staticTextFileLimit {
			return bad(413, "在线编辑只支持不超过 1 MiB 的文本文件")
		}
		data, err := os.ReadFile(full)
		if err != nil || !utf8.Valid(data) {
			return bad(415, "该文件不是可在线编辑的 UTF-8 文本")
		}
		reply(w, 200, map[string]any{"Path": rel, "Content": string(data), "Bytes": len(data)})
		return nil
	case http.MethodPut:
		var in struct{ Path, Content string }
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, staticTextFileLimit+(64<<10)))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&in); err != nil || decoder.Decode(new(any)) != io.EOF {
			return bad(400, "文件保存请求无效")
		}
		rel, err := cleanStaticPath(in.Path)
		if err != nil {
			return bad(400, err.Error())
		}
		if len(in.Content) > staticTextFileLimit || !utf8.ValidString(in.Content) {
			return bad(413, "在线编辑文件不能超过 1 MiB，且必须为 UTF-8 文本")
		}
		if forbiddenStaticExtension(rel) {
			return bad(400, "不允许在线创建服务器脚本、可执行文件或密钥文件")
		}
		if strings.EqualFold(filepath.Ext(rel), ".php") && (!site.PHPEnabled || !a.accountHasActiveMembership(owner)) {
			return bad(403, "启用会员版 PHP 后才可编辑 .php 文件")
		}
		if reason := suspiciousStaticSource([]byte(in.Content)); reason != "" {
			a.warnStatic(owner, site.Slug, reason)
			return bad(403, "内容因安全特征被拦截，站点已暂停，请查看站内通知")
		}
		return a.writeStaticTextFile(w, r, owner, site, rel, []byte(in.Content), now)
	case http.MethodDelete:
		var in struct{ Path string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
			return bad(400, "文件删除请求无效")
		}
		rel, err := cleanStaticPath(in.Path)
		if err != nil {
			return bad(400, err.Error())
		}
		if rel == "index.html" {
			return bad(400, "不能删除站点根目录 index.html")
		}
		return a.deleteStaticTextFile(w, r, owner, site, rel, now)
	default:
		return bad(405, "不支持的请求方法")
	}
}

func (a *App) writeStaticTextFile(w http.ResponseWriter, r *http.Request, owner string, site StaticSite, rel string, data []byte, now time.Time) error {
	a.StaticFileMu.Lock()
	defer a.StaticFileMu.Unlock()
	base := staticRevisionRoot(a.Root, owner, site)
	if err := os.MkdirAll(base, 0750); err != nil {
		return err
	}
	full := filepath.Join(base, filepath.FromSlash(rel))
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return bad(400, "文件路径无效")
	}
	if err := ensureNoStaticSymlinks(base, filepath.Dir(full)); err != nil {
		return bad(400, "文件路径无效")
	}
	old, oldErr := os.ReadFile(full)
	if oldErr != nil && !os.IsNotExist(oldErr) {
		return bad(400, "无法读取原文件")
	}
	if oldErr == nil && !utf8.Valid(old) {
		return bad(415, "该文件不是可在线编辑的 UTF-8 文本")
	}
	if oldErr != nil && os.IsNotExist(oldErr) {
		files, err := listStaticFiles(a.Root, owner, site)
		if err != nil {
			return err
		}
		if len(files) >= staticFileLimit {
			return bad(413, "站点最多包含 4,000 个文件")
		}
	}
	archivePath := filepath.Join(base, "_dianhui-source.zip")
	oldArchive, _ := os.ReadFile(archivePath)
	stage := full + ".tmp-" + token()[:10]
	if err := os.MkdirAll(filepath.Dir(full), 0750); err != nil {
		return err
	}
	if err := os.WriteFile(stage, data, 0640); err != nil {
		return err
	}
	if err := os.Rename(stage, full); err != nil {
		_ = os.Remove(stage)
		return err
	}
	restore := func() {
		if oldErr == nil {
			_ = os.WriteFile(full, old, 0640)
		} else {
			_ = os.Remove(full)
		}
		if oldArchive != nil {
			_ = os.WriteFile(archivePath, oldArchive, 0640)
		}
	}
	if err := rebuildStaticSourceArchive(base); err != nil {
		restore()
		return bad(413, "源码包无法安全生成，请检查文件数量和站点总体积")
	}
	var next StaticSite
	err := a.update(r.Context(), func(s *State) error {
		used, e := accountUsage(a, r.Context(), owner, s.Documents[owner], s.Histories, s.Databases)
		if e != nil {
			return e
		}
		if used > s.accountQuotaBytes(owner) {
			return bad(413, "账户存储空间已达上限")
		}
		next = s.StaticSites[owner][site.ID]
		if next.ID == "" || next.LiveRev != site.LiveRev {
			return bad(409, "站点版本已变化，请刷新文件列表")
		}
		next.Bytes, e = staticContentSize(base)
		if e != nil {
			return e
		}
		next.UpdatedAt = now
		s.StaticSites[owner][site.ID] = next
		return nil
	})
	if err != nil {
		restore()
		return err
	}
	reply(w, 200, map[string]any{"Saved": true, "Site": next})
	return nil
}

func (a *App) deleteStaticTextFile(w http.ResponseWriter, r *http.Request, owner string, site StaticSite, rel string, now time.Time) error {
	a.StaticFileMu.Lock()
	defer a.StaticFileMu.Unlock()
	base := staticRevisionRoot(a.Root, owner, site)
	full := filepath.Join(base, filepath.FromSlash(rel))
	if !filepath.IsLocal(filepath.FromSlash(rel)) || ensureNoStaticSymlinks(base, filepath.Dir(full)) != nil {
		return bad(400, "文件路径无效")
	}
	old, err := os.ReadFile(full)
	if err != nil {
		return bad(404, "文件不存在")
	}
	archivePath := filepath.Join(base, "_dianhui-source.zip")
	oldArchive, _ := os.ReadFile(archivePath)
	if err = os.Remove(full); err != nil {
		return err
	}
	if err = rebuildStaticSourceArchive(base); err != nil {
		_ = os.WriteFile(full, old, 0640)
		return bad(413, "源码包无法安全生成，请检查文件数量和站点总体积")
	}
	var next StaticSite
	err = a.update(r.Context(), func(s *State) error {
		used, e := accountUsage(a, r.Context(), owner, s.Documents[owner], s.Histories, s.Databases)
		if e != nil {
			return e
		}
		if used > s.accountQuotaBytes(owner) {
			return bad(413, "账户存储空间已达上限")
		}
		next = s.StaticSites[owner][site.ID]
		if next.ID == "" || next.LiveRev != site.LiveRev {
			return bad(409, "站点版本已变化，请刷新文件列表")
		}
		next.Bytes, e = staticContentSize(base)
		if e != nil {
			return e
		}
		next.UpdatedAt = now
		s.StaticSites[owner][site.ID] = next
		return nil
	})
	if err != nil {
		_ = os.WriteFile(full, old, 0640)
		if oldArchive != nil {
			_ = os.WriteFile(archivePath, oldArchive, 0640)
		}
		return err
	}
	reply(w, 200, map[string]any{"Deleted": true, "Site": next})
	return nil
}

func ensureNoStaticSymlinks(root, targetDir string) error {
	rel, err := filepath.Rel(root, targetDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return errors.New("path escapes root")
	}
	cursor := root
	if rel == "." {
		return nil
	}
	for _, segment := range strings.Split(rel, string(os.PathSeparator)) {
		cursor = filepath.Join(cursor, segment)
		info, e := os.Lstat(cursor)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil || info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
			return errors.New("unsafe directory")
		}
	}
	return nil
}

func staticContentSize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return errors.New("站点包含不安全文件")
		}
		if entry.Name() == "_dianhui-source.zip" || strings.HasPrefix(entry.Name(), ".source-") || strings.Contains(entry.Name(), ".tmp-") {
			return nil
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		total += info.Size()
		if total > staticExpandedLimit {
			return errors.New("站点内容不能超过 128 MiB")
		}
		return nil
	})
	return total, err
}

func rebuildStaticSourceArchive(root string) error {
	temp := filepath.Join(root, ".source-"+token()[:10]+".zip")
	f, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	count := 0
	err = filepath.WalkDir(root, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return errors.New("站点包含不安全文件")
		}
		if entry.Name() == "_dianhui-source.zip" || strings.HasPrefix(entry.Name(), ".source-") {
			return nil
		}
		count++
		if count > staticFileLimit {
			return errors.New("站点文件数量超过限制")
		}
		rel, e := filepath.Rel(root, full)
		if e != nil {
			return e
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		header, e := zip.FileInfoHeader(info)
		if e != nil {
			return e
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		writer, e := zw.CreateHeader(header)
		if e != nil {
			return e
		}
		input, e := os.Open(full)
		if e != nil {
			return e
		}
		_, copyErr := io.Copy(writer, input)
		closeErr := input.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if closeErr := zw.Close(); err == nil {
		err = closeErr
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(temp)
		return err
	}
	info, err := os.Stat(temp)
	if err != nil {
		_ = os.Remove(temp)
		return err
	}
	if info.Size() > staticArchiveLimit {
		_ = os.Remove(temp)
		return errors.New("regenerated source archive exceeds limit")
	}
	if err = os.Rename(temp, filepath.Join(root, "_dianhui-source.zip")); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return os.Chmod(filepath.Join(root, "_dianhui-source.zip"), 0640)
}
