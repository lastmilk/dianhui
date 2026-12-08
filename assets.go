package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	_ "golang.org/x/image/webp"
)

var assetID = regexp.MustCompile("^[a-f0-9]{64}$")
var uploadSlot = make(chan struct{}, 1)

func docAssets(a *App, w http.ResponseWriter, r *http.Request, key, owner, slug string) error {
	if r.Method != "POST" {
		return bad(405, "请求方法不支持")
	}
	var actor string
	if err := a.view(r.Context(), func(s *State) error {
		session := s.Sessions[key]
		if session.User == "" || time.Now().After(session.Expires) {
			return bad(401, "请登录")
		}
		actor = session.User
		if blocked, reason := accountRestriction(s, actor, "documents/assets"); blocked {
			return bad(403, reason)
		}
		if owner == "" {
			owner = actor
		}
		var ok bool
		_, ok = s.Documents[owner][slug]
		if !ok || !projectPermission(s, actor, owner, slug, "write") {
			return bad(403, "没有编辑项目的权限")
		}
		return nil
	}); err != nil {
		return err
	}
	select {
	case uploadSlot <- struct{}{}:
		defer func() { <-uploadSlot }()
	default:
		return bad(429, "正在处理其他图片，请稍后重试")
	}
	var in struct{ Data string }
	r.Body = http.MaxBytesReader(w, r.Body, 7<<20)
	data, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(data, &in) != nil {
		return bad(400, "图片请求无效或超出大小限制")
	}
	payload, err := base64.StdEncoding.Strict().DecodeString(in.Data)
	if err != nil || len(payload) > 5<<20 {
		return bad(400, "图片原文件超过 5 MiB 或编码错误")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(payload))
	if err != nil || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > 4_000_000 {
		return bad(400, "请上传不超过 400 万像素的 PNG、JPEG 或 WebP")
	}
	img, _, err := image.Decode(bytes.NewReader(payload))
	if err != nil {
		return bad(400, "无法读取图片")
	}
	var clean bytes.Buffer
	if err = png.Encode(&clean, img); err != nil {
		return err
	}
	if clean.Len() > 5<<20 {
		return bad(400, "重新编码后的图片超过 5 MiB")
	}
	if !storageAvailable(a.Root) {
		return bad(503, "素材存储空间不足，请稍后重试")
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var docID string
	err = tx.QueryRowContext(r.Context(), `
  SELECT COALESCE(data->'Documents'->$2::text->$3::text->>'ID','')
  FROM dianhui_state
	WHERE (data->'Sessions'->$1::text->>'Expires')::timestamptz > now()
	FOR UPDATE`, key, owner, slug).Scan(&docID)
	if errors.Is(err, sql.ErrNoRows) {
		return bad(401, "请登录")
	}
	if err != nil {
		return err
	}
	if docID == "" {
		return bad(404, "文档不存在")
	}
	var docs map[string]Document
	var histories map[string][]HistoryRevision
	var databases map[string]map[string]UserDatabase
	var quota int64
	if err = a.view(r.Context(), func(s *State) error {
		docs = s.Documents[owner]
		histories = s.Histories
		databases = s.Databases
		quota = s.accountQuotaBytes(owner)
		return nil
	}); err != nil {
		return err
	}
	accountBytes, err := accountUsage(a, r.Context(), owner, docs, histories, databases)
	if err != nil {
		return err
	}
	if accountBytes+int64(clean.Len()) > quota {
		return bad(413, "账户存储空间已达上限，请删除不再使用的站点或文件")
	}
	var used int64
	if err = tx.QueryRowContext(r.Context(), "SELECT COALESCE(sum(octet_length(payload)),0) FROM dianhui_assets WHERE document=$1", docID).Scan(&used); err != nil {
		return err
	}
	id := token()
	if used+int64(clean.Len()) > 20<<20 {
		return bad(429, "素材总量已达到 20 MiB")
	}
	if _, err = tx.ExecContext(r.Context(), "INSERT INTO dianhui_assets VALUES ($1,$2,$3)", docID, id, clean.Bytes()); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	reply(w, 201, map[string]string{"ID": id})
	return nil
}

func readAsset(a *App, w http.ResponseWriter, r *http.Request, key, owner, slug, id string) error {
	if !assetID.MatchString(id) {
		return bad(404, "图片不存在")
	}
	var actor, docID string
	err := a.view(r.Context(), func(s *State) error {
		session := s.Sessions[key]
		if session.User == "" || time.Now().After(session.Expires) {
			return bad(401, "请登录")
		}
		actor = session.User
		if owner == "" {
			owner = actor
		}
		doc, ok := s.Documents[owner][slug]
		if !ok || !projectPermission(s, actor, owner, slug, "read") {
			return bad(404, "图片不存在")
		}
		docID = doc.ID
		return nil
	})
	if err != nil {
		return err
	}
	var payload []byte
	err = a.DB.QueryRowContext(r.Context(), "SELECT payload FROM dianhui_assets WHERE document=$1 AND id=$2", docID, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return bad(404, "图片不存在")
	}
	if err != nil {
		return err
	}
	reply(w, 200, map[string]string{"Data": base64.StdEncoding.EncodeToString(payload)})
	return nil
}

func (a *App) stageAssets(j Job, site string) error {
	seen := map[string]bool{}
	for _, page := range j.Draft.Pages {
		for _, block := range page.Blocks {
			id := block.URL
			if block.Kind != "asset" || seen[id] {
				continue
			}
			seen[id] = true
			var data []byte
			if err := a.DB.QueryRowContext(context.Background(), "SELECT payload FROM dianhui_assets WHERE document=$1 AND id=$2", j.Document, id).Scan(&data); err != nil {
				return err
			}
			folder := filepath.Join(site, "public", "media")
			if err := os.MkdirAll(folder, 0755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(folder, id+".png"), data, 0644); err != nil {
				return err
			}
		}
	}
	return nil
}
