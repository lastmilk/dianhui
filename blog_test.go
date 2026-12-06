package main

import (
	"strings"
	"testing"
)

func TestBlogDraftAndMarkdown(t *testing.T) {
	page := Page{Slug: "index", Title: "关于我", Date: "2026-12-06", Tags: []string{"点汇"}}
	draft := Draft{Title: "博客", Color: "#0052d9", Pages: []Page{page}, Theme: "fuwari"}
	if err := validateDraft(draft); err != nil {
		t.Fatal(err)
	}
	draft.Theme = "shell"
	if validateDraft(draft) == nil {
		t.Fatal("unknown theme accepted")
	}
	draft.Theme = "mizuki"
	draft.Pages[0].Date = "2026-02-30"
	if validateDraft(draft) == nil {
		t.Fatal("invalid date accepted")
	}
	page.Blocks = []Block{
		{Kind: "paragraph", Text: "{% not executed %}<img>"},
		{Kind: "asset", URL: strings.Repeat("a", 64)},
	}
	result := renderMarkdown(page, true)
	if strings.Contains(result, "{%") || strings.Contains(result, "<img>") {
		t.Fatal("article markup was not escaped")
	}
	if !strings.Contains(result, "/_blog/media/") {
		t.Fatal("blog asset URL overlaps existing document paths")
	}
}
