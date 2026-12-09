package main

import (
	"archive/tar"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func validateDraft(d Draft) error {
	if err := validateBlogMetadata(d); err != nil {
		return err
	}
	if d.HomePageMode != "" && d.HomePageMode != "home" && d.HomePageMode != "docs" {
		return bad(400, "VitePress 首页模式无效")
	}
	if len(d.HomeHeroName) > 120 || len(d.HomeHeroText) > 180 || len(d.HomeHeroTagline) > 500 || len(d.HomeActionText) > 100 || len(d.HomeActionLink) > 300 {
		return bad(400, "VitePress 首页文案长度超出限制")
	}
	if d.HomeActionLink != "" && !validHomeActionLink(d.HomeActionLink) {
		return bad(400, "首页按钮链接必须是站内绝对路径或 HTTPS 地址")
	}
	if d.Banner != "" {
		u, err := url.Parse(d.Banner)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(d.Banner) > 2048 || strings.ContainsAny(d.Banner, "<>\\ \t\r\n") {
			return bad(400, "首图请使用有效的 HTTPS 图片地址")
		}
	}
	if strings.TrimSpace(d.Title) == "" || len(d.Title) > 160 || len(d.Description) > 600 || !color.MatchString(d.Color) || len(d.Pages) < 1 || len(d.Pages) > 50 || d.Pages[0].Slug != "index" {
		return bad(400, "请检查文档标题、简介、主题色和页数")
	}
	seen := map[string]bool{}
	for _, p := range d.Pages {
		if (p.Slug != "index" && !validSlug(p.Slug)) || seen[p.Slug] || strings.TrimSpace(p.Title) == "" || len(p.Title) > 160 || len(p.Blocks) > 300 {
			return bad(400, "页面地址、标题或内容数量无效")
		}
		seen[p.Slug] = true
		for _, b := range p.Blocks {
			if b.Kind == "heading" && b.Level != 0 && (b.Level < 1 || b.Level > 6) {
				return bad(400, "标题层级必须在 1 到 6 之间")
			}
			if len(b.Text) > 16384 {
				return bad(400, "内容块超过 16 KiB")
			}
			switch b.Kind {
			case "paragraph", "heading", "list", "table", "code", "tip", "rule":
				if b.URL != "" {
					return bad(400, "该内容块不接受链接")
				}
			case "link", "image":
				u, err := url.Parse(b.URL)
				if err != nil || len(b.URL) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(b.URL, "<>\\ \t\r\n") {
					return bad(400, "请输入有效的 HTTPS 链接")
				}
			case "asset":
				if !assetID.MatchString(b.URL) {
					return bad(400, "请先上传图片")
				}
			case "database":
				if strings.TrimSpace(d.Theme) == "" || !validSlug(b.Text) || !regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`).MatchString(b.URL) {
					return bad(400, "数据库嵌入仅支持博客中的已共享数据表")
				}
			default:
				return bad(400, "不支持的内容块")
			}
		}
	}
	return nil
}

func validHomeActionLink(value string) bool {
	if strings.ContainsAny(value, "\\\r\n\t<>") || strings.HasPrefix(value, "//") {
		return false
	}
	if strings.HasPrefix(value, "/") {
		for _, segment := range strings.Split(value, "/") {
			if segment == ".." {
				return false
			}
		}
		return true
	}
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func literal(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch {
		case r > 127 || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ':
			out.WriteRune(r)
		case r == '\n':
			out.WriteString(" ")
		default:
			fmt.Fprintf(&out, "&#%d;", r)
		}
	}
	return out.String()
}

var themeText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "&#39;", "{", "&#123;", "}", "&#125;")

// safeInline preserves a small set of formatting tokens while escaping all
// user text. Raw HTML, links, Vue expressions and arbitrary Markdown remain text.
func safeInline(s string) string {
	tokens := []struct{ open, close, htmlOpen, htmlClose string }{
		{"**", "**", "", ""}, {"~~", "~~", "", ""}, {"++", "++", "<u>", "</u>"},
		{"^{", "}", "<sup>", "</sup>"}, {"~{", "}", "<sub>", "</sub>"}, {"*", "*", "", ""}, {"`", "`", "", ""},
	}
	var out strings.Builder
	for len(s) > 0 {
		best, at, end := -1, len(s), -1
		for i, token := range tokens {
			p := strings.Index(s, token.open)
			if p >= 0 && p < at {
				q := strings.Index(s[p+len(token.open):], token.close)
				if q > 0 {
					best, at, end = i, p, p+len(token.open)+q
				}
			}
		}
		if best < 0 {
			out.WriteString(themeText.Replace(s))
			break
		}
		t := tokens[best]
		out.WriteString(themeText.Replace(s[:at]))
		out.WriteString(t.htmlOpen)
		if t.htmlOpen == "" {
			out.WriteString(t.open)
		}
		inner := s[at+len(t.open) : end]
		out.WriteString(themeText.Replace(inner))
		if t.htmlClose == "" {
			out.WriteString(t.close)
		}
		out.WriteString(t.htmlClose)
		s = s[end+len(t.close):]
	}
	return strings.ReplaceAll(out.String(), "\n", " ")
}

func markdown(page Page) string {
	return renderMarkdown(page, false)
}

func renderMarkdown(page Page, blog bool) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# %s\n\n", literal(page.Title))
	for _, b := range page.Blocks {
		switch b.Kind {
		case "heading":
			level := b.Level
			if level < 1 || level > 6 {
				level = 2
			}
			fmt.Fprintf(&out, "%s %s\n", strings.Repeat("#", level), safeInline(b.Text))
		case "list":
			for _, line := range strings.Split(b.Text, "\n") {
				trimmed := strings.TrimSpace(line)
				if matched, _ := regexp.MatchString(`^\d+\.\s+`, trimmed); matched {
					prefix := trimmed[:strings.Index(trimmed, ".")+1]
					fmt.Fprintf(&out, "%s %s\n", prefix, safeInline(strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))))
				} else if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ ") {
					fmt.Fprintf(&out, "- %s\n", safeInline(strings.TrimSpace(trimmed[2:])))
				} else {
					fmt.Fprintf(&out, "- %s\n", safeInline(line))
				}
			}
		case "rule":
			out.WriteString("---\n")
		case "table":
			rows := strings.Split(b.Text, "\n")
			columns := len(strings.Split(rows[0], "\t"))
			for i, row := range rows {
				cells := strings.Split(row, "\t")
				out.WriteString("|")
				for j := 0; j < columns; j++ {
					if j < len(cells) {
						out.WriteString(literal(cells[j]))
					}
					out.WriteString("|")
				}
				out.WriteString("\n")
				if i == 0 {
					fmt.Fprintf(&out, "|%s\n", strings.Repeat("---|", columns))
				}
			}
		case "code":
			code := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "{", "&#123;", "}", "&#125;", "\n", "&#10;").Replace(b.Text)
			fmt.Fprintf(&out, "<pre v-pre><code>%s</code></pre>\n", code)
		case "tip":
			if blog {
				fmt.Fprintf(&out, "> %s\n", safeInline(b.Text))
			} else {
				fmt.Fprintf(&out, "::: tip\n%s\n:::\n", safeInline(b.Text))
			}
		case "link", "image":
			target := strings.NewReplacer("(", "%28", ")", "%29", "{", "%7B", "}", "%7D").Replace(b.URL)
			if b.Kind == "image" {
				out.WriteByte('!')
			}
			fmt.Fprintf(&out, "[%s](<%s>)\n", literal(b.Text), target)
		case "asset":
			base := ""
			if blog {
				base = "/" + blogSlug
			}
			fmt.Fprintf(&out, "![%s](%s/media/%s.png)\n", literal(b.Text), base, b.URL)
		case "database":
			if blog && validSlug(b.Text) && regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`).MatchString(b.URL) {
				fmt.Fprintf(&out, "{{dianhui-data:%s/%s}}\n", b.Text, b.URL)
			}
		default:
			for _, line := range strings.Split(b.Text, "\n") {
				fmt.Fprintf(&out, "%s\n", safeInline(line))
			}
		}
		out.WriteString("\n")
	}
	return out.String()
}

func source(site string, j Job) error {
	if j.Kind == "knowledge" {
		return knowledgeSource(site, j)
	}
	theme := filepath.Join(site, ".vitepress", "theme")
	if err := os.MkdirAll(theme, 0755); err != nil {
		return err
	}
	sidebar := make([]map[string]string, 0, len(j.Draft.Pages))
	nav := make([]map[string]string, 0, len(j.Draft.Pages))
	knowledgeGroups := map[string][]map[string]string{}
	knowledgeOrder := []string{}
	for _, p := range j.Draft.Pages {
		link := "/" + p.Slug
		if p.Slug == "index" {
			link = "/"
		}
		entry := map[string]string{"text": themeText.Replace(p.Title), "link": link}
		sidebar = append(sidebar, entry)
		if j.Kind == "knowledge" {
			category := strings.TrimSpace(p.Category)
			if category == "" {
				category = "未分类"
			}
			if _, exists := knowledgeGroups[category]; !exists {
				knowledgeOrder = append(knowledgeOrder, category)
			}
			knowledgeGroups[category] = append(knowledgeGroups[category], entry)
		}
		if p.Slug == "index" || p.Nav {
			nav = append(nav, entry)
		}
		content := markdown(p)
		if j.Kind == "document" && p.Slug == "index" && j.Draft.HomePageMode != "docs" {
			content = vitePressHomeFrontmatter(j.Draft) + content
		}
		if err := os.WriteFile(filepath.Join(site, p.Slug+".md"), []byte(content), 0644); err != nil {
			return err
		}
	}
	var sidebarConfig any = sidebar
	if j.Kind == "knowledge" {
		groups := make([]map[string]any, 0, len(knowledgeOrder))
		for _, category := range knowledgeOrder {
			groups = append(groups, map[string]any{"text": themeText.Replace(category), "items": knowledgeGroups[category]})
		}
		sidebarConfig = groups
	}
	themeConfig := map[string]any{"siteTitle": themeText.Replace(j.Draft.Title), "sidebar": sidebarConfig, "nav": nav}
	if j.Kind == "knowledge" {
		themeConfig["search"] = map[string]any{"provider": "local"}
	}
	settings, err := json.Marshal(map[string]any{
		"title": j.Draft.Title, "description": themeText.Replace(j.Draft.Description), "base": "/" + j.Slug + "/",
		"outDir": "/out", "cacheDir": "/tmp/vitepress-cache", "metaChunk": true, "lang": "zh-CN",
		"themeConfig": themeConfig,
	})
	if err != nil {
		return err
	}
	config := "const settings = " + string(settings) +
		"\nsettings.markdown = { config(md) { const render = md.renderer.rules.text; md.renderer.rules.text = (...args) => render(...args).replaceAll('{','&#123;').replaceAll('}','&#125;'); } };" +
		"\nsettings.transformHtml = html => html.replace(/<script id=\"(?:check-dark-mode|check-mac-os)\">[\\s\\S]*?<\\/script>/g, '').replace('</head>', '<script src=\"' + settings.base + 'dianhui-appearance.js\"></script></head>');\nexport default settings;\n"
	if err := os.WriteFile(filepath.Join(site, ".vitepress", "config.mjs"), []byte(config), 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(theme, "index.js"), []byte("import theme from 'vitepress/theme'; import './style.css'; export default theme;"), 0644); err != nil {
		return err
	}
	public := filepath.Join(site, "public")
	if err := os.MkdirAll(public, 0755); err != nil {
		return err
	}
	appearance := "const preference = localStorage.getItem('vitepress-theme-appearance') || 'auto';\n" +
		"document.documentElement.classList.toggle('dark', preference === 'auto' ? matchMedia('(prefers-color-scheme: dark)').matches : preference === 'dark');\n" +
		"document.documentElement.classList.toggle('mac', /Mac|iPhone|iPod|iPad/i.test(navigator.platform));\n"
	if err := os.WriteFile(filepath.Join(public, "dianhui-appearance.js"), []byte(appearance), 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(theme, "style.css"), []byte(":root { --vp-c-brand-1: "+j.Draft.Color+"; }"), 0644)
}

func knowledgeSource(site string, j Job) error {
	if err := os.MkdirAll(site, 0755); err != nil {
		return err
	}
	for _, p := range j.Draft.Pages {
		name := p.Slug
		if name == "index" {
			name = "index"
		}
		var content strings.Builder
		content.WriteString("---\ntitle: ")
		content.WriteString(yamlQuoted(p.Title))
		if strings.TrimSpace(p.Category) != "" {
			content.WriteString("\ncategory: ")
			content.WriteString(yamlQuoted(p.Category))
		}
		if len(p.Tags) > 0 {
			content.WriteString("\ntags:\n")
			for _, tag := range p.Tags {
				content.WriteString("  - ")
				content.WriteString(yamlQuoted(tag))
				content.WriteByte('\n')
			}
		}
		content.WriteString("---\n\n")
		content.WriteString(markdown(p))
		if err := os.WriteFile(filepath.Join(site, name+".md"), []byte(content.String()), 0644); err != nil {
			return err
		}
	}
	return nil
}

func vitePressHomeFrontmatter(d Draft) string {
	name := strings.TrimSpace(d.HomeHeroName)
	if name == "" {
		name = d.Title
	}
	text := strings.TrimSpace(d.HomeHeroText)
	if text == "" {
		text = "文档与知识，一站式发布"
	}
	tagline := strings.TrimSpace(d.HomeHeroTagline)
	if tagline == "" {
		tagline = d.Description
	}
	var out strings.Builder
	out.WriteString("---\nlayout: home\nhero:\n  name: ")
	out.WriteString(yamlQuoted(name))
	out.WriteString("\n  text: ")
	out.WriteString(yamlQuoted(text))
	out.WriteString("\n  tagline: ")
	out.WriteString(yamlQuoted(tagline))
	if strings.TrimSpace(d.HomeActionText) != "" {
		link := strings.TrimSpace(d.HomeActionLink)
		if link == "" {
			link = "/"
		}
		out.WriteString("\n  actions:\n    - theme: brand\n      text: ")
		out.WriteString(yamlQuoted(strings.TrimSpace(d.HomeActionText)))
		out.WriteString("\n      link: ")
		out.WriteString(yamlQuoted(link))
	}
	out.WriteString("\n---\n\n")
	return out.String()
}

func yamlQuoted(value string) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func (a *App) build(j Job) error {
	releases := filepath.Join(a.Root, "releases")
	if err := os.MkdirAll(releases, 0750); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(a.Root, "build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	site, out := filepath.Join(stage, "site"), filepath.Join(stage, "out")
	prepare := source
	image, memory, scratch, timeout := a.Image, "512m", "128m", 120*time.Second
	if j.Draft.Theme != "" {
		if !blogThemes[j.Draft.Theme] {
			return fmt.Errorf("unknown blog theme")
		}
		prepare = a.blogSource
		image = env("DIANHUI_BLOG_IMAGE", "dianhui-blog-builder")
		memory, scratch, timeout = "1024m", "256m", 180*time.Second
	}
	if j.Kind == "knowledge" {
		prepare = knowledgeSource
	}
	if err = prepare(site, j); err != nil {
		return err
	}
	if err = a.stageAssets(j, site); err != nil {
		return err
	}
	// The parent staging directory stays private. The read-only mount exposes
	// only these inputs to the container's distinct, unprivileged UID.
	if err = filepath.WalkDir(site, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.Chmod(path, 0755)
		}
		return os.Chmod(path, 0644)
	}); err != nil {
		return err
	}
	if err = os.Mkdir(out, 0755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	name := "dianhui-" + j.ID
	args := []string{"run", "--rm", "--name", name,
		"--network", "none", "--read-only",
		"--memory", memory, "--memory-swap", memory, "--cpus", "1", "--pids-limit", "64", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges", "--log-driver", "none",
		"--tmpfs", "/tmp:rw,nosuid,nodev,size=" + scratch + ",mode=1777",
		"--tmpfs", "/out:rw,nosuid,nodev,size=256m,mode=1777"}
	if j.Draft.Theme != "" {
		themes := env("DIANHUI_BLOG_THEMES", "/opt/dianhui/blog-themes")
		args = append(args, "--mount", "type=bind,source="+filepath.Join(themes, j.Draft.Theme)+",target=/opt/theme,readonly",
			"--env", "DIANHUI_THEME="+j.Draft.Theme, "--env", "DIANHUI_HUGO=/opt/theme/tools/hugo")
	}
	args = append(args, "--mount", "type=bind,source="+site+",target=/work/source,readonly",
		"--env", "DIANHUI_BUILD_KIND="+j.Kind, "--env", "DIANHUI_SITE_SLUG="+j.Slug, "--env", "DIANHUI_SITE_TITLE="+j.Draft.Title, image)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stderr = io.Discard
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	extractErr := extractRelease(stream, out)
	if extractErr != nil {
		cancel()
	} else {
		_, _ = io.Copy(io.Discard, stream)
	}
	if err = cmd.Wait(); err != nil || extractErr != nil {
		killCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_ = exec.CommandContext(killCtx, "docker", "rm", "-f", name).Run()
		if extractErr != nil {
			return extractErr
		}
		return fmt.Errorf("%s build: %w", image, err)
	}
	var total int64
	err = filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unexpected output: %s", d.Name())
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		total += i.Size()
		if total > 50<<20 {
			return fmt.Errorf("build exceeds 50 MiB")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err = os.Stat(filepath.Join(out, "index.html")); err != nil {
		return err
	}
	return os.Rename(out, filepath.Join(releases, j.ID))
}

func extractRelease(stream io.Reader, root string) error {
	archive := tar.NewReader(stream)
	var total int64
	for count := 0; count < 4000; count++ {
		header, err := archive.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(header.Name)
		if name == "." && header.Typeflag == tar.TypeDir {
			continue
		}
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:") {
			return fmt.Errorf("invalid release path")
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0750); err != nil {
				return err
			}
		case tar.TypeReg:
			total += header.Size
			if total > 50<<20 {
				return fmt.Errorf("build exceeds 50 MiB")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0750); err != nil {
				return err
			}
			file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
			if err != nil {
				return err
			}
			_, err = io.Copy(file, archive)
			closeErr := file.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("unsupported release entry")
		}
	}
	return fmt.Errorf("too many release files")
}

func (a *App) worker() {
	ctx := context.Background()
	conn, err := a.DB.Conn(ctx)
	if err != nil {
		log.Printf("worker: %v", err)
		return
	}
	defer conn.Close()
	var acquired bool
	if err = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(741025)").Scan(&acquired); err != nil || !acquired {
		log.Printf("worker lock unavailable: %v", err)
		return
	}
	if err = a.update(ctx, func(s *State) error {
		if s.Running != nil {
			j := s.Running
			if d, ok := s.Documents[j.User][j.Slug]; ok && d.Status == "building" {
				d.Status = "failed"
				s.Documents[j.User][j.Slug] = d
			}
			s.Running = nil
		}
		return nil
	}); err != nil {
		log.Printf("worker recovery: %v", err)
		return
	}
	nextCollection := time.Now()
	for {
		time.Sleep(time.Second)
		if time.Now().After(nextCollection) {
			a.collectReleases()
			a.collectDeletedAssets()
			nextCollection = time.Now().Add(time.Minute)
		}
		var next *Job
		err = a.update(ctx, func(s *State) error {
			if len(s.Queue) == 0 {
				return sql.ErrNoRows
			}
			job := s.Queue[0]
			s.Queue = s.Queue[1:]
			d := s.Documents[job.User][job.Slug]
			d.Status = "building"
			s.Documents[job.User][job.Slug] = d
			s.Running = &job
			next = &job
			return nil
		})
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			log.Print(err)
			continue
		}
		buildErr := a.build(*next)
		if buildErr != nil {
			log.Printf("build %s: %v", next.ID, buildErr)
		}
		for {
			err = a.update(ctx, func(s *State) error {
				s.Running = nil
				docs := s.Documents[next.User]
				if d, ok := docs[next.Slug]; ok && d.Status == "building" {
					if buildErr == nil {
						if d.Live != "" {
							d.Previous = d.Live
							d.PreviousTitle = d.LiveTitle
						}
						d.Live = next.ID
						d.LiveTitle = next.Draft.Title
						d.Status = "published"
					} else {
						d.Status = "failed"
					}
					docs[next.Slug] = d
				}
				return nil
			})
			if err == nil {
				break
			}
			log.Print(err)
			time.Sleep(time.Second)
		}
		a.collectReleases()
	}
}

func (a *App) collectReleases() {
	var raw []byte
	if err := a.DB.QueryRow("SELECT data FROM dianhui_state WHERE id=1").Scan(&raw); err != nil {
		return
	}
	var s State
	if json.Unmarshal(raw, &s) != nil {
		return
	}
	keep := map[string]bool{}
	for _, docs := range s.Documents {
		for _, d := range docs {
			keep[d.Live] = true
			keep[d.Previous] = true
		}
	}
	root := filepath.Join(a.Root, "releases")
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if !keep[e.Name()] && len(e.Name()) == 64 {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}

func (a *App) collectDeletedAssets() {
	_, err := a.DB.Exec("DELETE FROM dianhui_assets asset WHERE NOT EXISTS (SELECT 1 FROM dianhui_state s CROSS JOIN LATERAL jsonb_each(COALESCE(s.data->'Documents','{}')) owner CROSS JOIN LATERAL jsonb_each(owner.value) doc WHERE doc.value->>'ID'=asset.document)")
	if err != nil {
		log.Printf("asset cleanup: %v", err)
	}
}
