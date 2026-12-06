package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDraftValidation(t *testing.T) {
	draft := Draft{Title: "点汇", Color: "#3454d1", Pages: []Page{{Slug: "index", Title: "首页", Blocks: []Block{{Kind: "paragraph", Text: "{示例}"}}}}}
	if err := validateDraft(draft); err != nil {
		t.Fatal(err)
	}
	draft.Pages[0].Blocks = []Block{{Kind: "link", URL: "javascript:alert(1)"}}
	if validateDraft(draft) == nil {
		t.Fatal("unexpected link approval")
	}
	if email("writer@example.com") != "writer@example.com" {
		t.Fatal("standard email rejected")
	}
}

func TestVitePressPublishFixture(t *testing.T) {
	if os.Getenv("DIANHUI_TEST_VITEPRESS") != "1" {
		t.Skip("enable with DIANHUI_TEST_VITEPRESS=1 and npm ci in builder")
	}
	root, err := filepath.Abs("builder")
	if err != nil {
		t.Fatal(err)
	}
	site, err := os.MkdirTemp(root, "publish-fixture-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(site)
	draft := Draft{Title: "点汇 <strong>演示</strong>", Color: "#3454d1", Pages: []Page{
		{Slug: "index", Title: "首页", Blocks: []Block{
			{Kind: "paragraph", Text: "{{ 3 + 4 }}"},
			{Kind: "code", Text: "<!--@include: ./private.md-->\n<script>alert(1)</script>"},
		}},
		{Slug: "guide", Title: "入门 <em>标题</em>", Nav: true},
	}}
	if err = source(site, Job{Slug: "my-docs", Draft: draft}); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(site, ".vitepress", "config.mjs")
	raw, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	local := strings.NewReplacer("\"/out\"", "\"dist\"", "\"/tmp/vitepress-cache\"", "\".cache\"").Replace(string(raw))
	if err = os.WriteFile(config, []byte(local), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", filepath.Join(root, "node_modules", "vitepress", "bin", "vitepress.js"), "build", site)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	html, err := os.ReadFile(filepath.Join(site, "dist", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(html)
	for _, script := range regexp.MustCompile("(?i)<script\\b[^>]*>").FindAllString(text, -1) {
		if !strings.Contains(script, " src=") {
			t.Errorf("inline script is incompatible with the published CSP: %s", script)
		}
	}
	for _, markup := range []string{"<strong>演示</strong>", "<em>标题</em>"} {
		if strings.Contains(text, markup) {
			t.Errorf("theme rendered author-supplied markup: %q", markup)
		}
	}
	for _, expected := range []string{"/my-docs/assets/", "/my-docs/guide.html", "{{ 3 + 4 }}", "&lt;script&gt;alert(1)&lt;/script&gt;"} {
		if !strings.Contains(text, expected) {
			t.Errorf("generated page missing %q", expected)
		}
	}
}
