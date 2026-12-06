package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const blogSlug = "_blog"

var blogThemes = map[string]bool{
	"mizuki": true, "fuwari": true, "astropaper": true, "anzhiyu": true, "papermod": true,
}

func validateBlogMetadata(d Draft) error {
	if d.Theme != "" && !blogThemes[d.Theme] {
		return bad(400, "请选择支持的博客主题")
	}
	for _, page := range d.Pages {
		if len(page.Summary) > 500 || len(page.Tags) > 8 {
			return bad(400, "文章摘要或标签数量超出限制")
		}
		for _, tag := range page.Tags {
			if len(tag) == 0 || len(tag) > 48 {
				return bad(400, "每个标签须使用 1–48 字节")
			}
		}
		if page.Date != "" {
			if _, err := time.Parse(time.DateOnly, page.Date); err != nil {
				return bad(400, "文章日期格式应为 YYYY-MM-DD")
			}
		}
	}
	return nil
}

type blogArticle struct {
	Slug, Title, Summary, Date, Body string
	Tags                             []string
}
type blogDocumentLink struct{ Title, Path string }
type blogBuildManifest struct {
	Theme, Title, Description, Color, Banner, Author, Origin, Introduction string
	Posts                                                                  []blogArticle
	Documents                                                              []blogDocumentLink
}

func (a *App) blogSource(site string, job Job) error {
	if !blogThemes[job.Draft.Theme] {
		return fmt.Errorf("unknown blog theme")
	}
	host := job.User + "." + a.Domain
	if port := env("DIANHUI_PUBLIC_PORT", "8443"); port != "443" {
		host = net.JoinHostPort(host, port)
	}
	blog := blogBuildManifest{
		Theme: job.Draft.Theme, Title: job.Draft.Title, Description: job.Draft.Description,
		Color: job.Draft.Color, Banner: job.Draft.Banner, Author: job.User, Origin: "https://" + host,
		Introduction: renderMarkdown(job.Draft.Pages[0], true),
		Posts:        []blogArticle{}, Documents: []blogDocumentLink{},
	}
	for _, page := range job.Draft.Pages[1:] {
		date := page.Date
		if date == "" {
			date = time.Now().UTC().Format(time.DateOnly)
		}
		blog.Posts = append(blog.Posts, blogArticle{
			Slug: page.Slug, Title: page.Title, Summary: page.Summary, Date: date,
			Tags: append([]string{}, page.Tags...), Body: renderMarkdown(page, true),
		})
	}
	links, err := a.publicDocuments(context.Background(), job.User)
	if err != nil {
		return err
	}
	blog.Documents = links
	raw, err := json.Marshal(blog)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(site, 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(site, "blog.json"), raw, 0644)
}

func (a *App) publicDocuments(ctx context.Context, user string) ([]blogDocumentLink, error) {
	links := []blogDocumentLink{}
	err := a.view(ctx, func(s *State) error {
		for slug, doc := range s.Documents[user] {
			if slug != blogSlug && doc.Live != "" {
				title := doc.LiveTitle
				if title == "" {
					title = slug
				}
				links = append(links, blogDocumentLink{title, "/" + slug + "/"})
			}
		}
		return nil
	})
	sort.Slice(links, func(i, j int) bool { return links[i].Path < links[j].Path })
	return links, err
}
