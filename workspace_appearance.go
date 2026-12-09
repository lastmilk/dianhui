package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// WorkspaceAppearance contains the premium user's dashboard presentation.
// The free workspace continues to use the existing default Flutter theme.
type WorkspaceAppearance struct {
	Accent     string
	Background string
	Opacity    float64
	Brand      string
	Welcome    string
	Navigation string
}

var validAppearanceColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (a *App) workspaceAppearanceAPI(w http.ResponseWriter, r *http.Request, s *State, user, path string, out *any) (bool, error) {
	if path != "me/ui" {
		return false, nil
	}
	if !accountHasActiveMembershipState(s, user) {
		return true, bad(403, "会员专属界面仅对有效会员开放")
	}
	switch r.Method {
	case "GET":
		appearance := s.WorkspaceAppearance[user]
		if appearance.Accent == "" {
			appearance = WorkspaceAppearance{Accent: "#3454d1", Opacity: 0.92, Brand: "点汇工作台", Welcome: "编写、管理和发布你的内容", Navigation: "项目空间"}
		}
		*out = appearance
		return true, nil
	case "PUT":
		var appearance WorkspaceAppearance
		if err := decode(w, r, &appearance); err != nil {
			return true, err
		}
		if !validAppearanceColor.MatchString(appearance.Accent) || appearance.Opacity < 0.68 || appearance.Opacity > 1 ||
			len(appearance.Brand) > 48 || len(appearance.Welcome) > 120 || len(appearance.Navigation) > 32 {
			return true, bad(400, "请检查主题颜色、透明度或文案长度")
		}
		appearance.Brand = strings.TrimSpace(appearance.Brand)
		appearance.Welcome = strings.TrimSpace(appearance.Welcome)
		appearance.Navigation = strings.TrimSpace(appearance.Navigation)
		if appearance.Background != "" {
			u, err := url.Parse(appearance.Background)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(appearance.Background) > 2048 || strings.ContainsAny(appearance.Background, "<>\\ \t\r\n") {
				return true, bad(400, "背景图片必须是有效的 HTTPS 图片地址")
			}
		}
		s.WorkspaceAppearance[user] = appearance
		*out = map[string]any{"Saved": true, "Appearance": appearance}
		return true, nil
	default:
		return true, bad(405, "请求方法不支持")
	}
}

func accountHasActiveMembershipState(s *State, username string) bool {
	for _, account := range s.Accounts {
		if account.Username == username {
			return account.MembershipTier == "member" && (account.MembershipUntil.IsZero() || account.MembershipUntil.After(time.Now()))
		}
	}
	return false
}
