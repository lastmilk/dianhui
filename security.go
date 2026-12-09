package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const safetyTermsVersion = "2026-12-07"

func envInt(key string, fallback int) int {
	v, err := strconv.Atoi(os.Getenv(key))
	if err != nil || v < 16 || v > 4096 {
		return fallback
	}
	return v
}

type GitPermission struct {
	Read  bool
	Write bool
}

type GitCredential struct {
	Username   string
	Salt       string
	Hash       string
	Scopes     map[string]GitPermission
	LockedDown bool
	Updated    time.Time
}

type MCPCredential struct {
	Salt      string
	Hash      string
	Hint      string
	CreatedAt time.Time
}

type Notice struct {
	ID        string
	Kind      string
	Message   string
	CreatedAt time.Time
	Read      bool
}

type ModerationWarning struct {
	At       time.Time
	Document string
	Reason   string
}

type ModerationState struct {
	Warnings            []ModerationWarning
	SuspendedUntil      time.Time
	AttestationRequired bool
	AttestedAt          time.Time
	GitLockedDown       bool
}

func normalizeState(s *State) {
	if s.Databases == nil {
		s.Databases = map[string]map[string]UserDatabase{}
	}
	if s.MySQLCredentials == nil {
		s.MySQLCredentials = map[string]MySQLCredential{}
	}
	if s.StaticSites == nil {
		s.StaticSites = map[string]map[string]StaticSite{}
	}
	if s.PaymentOrders == nil {
		s.PaymentOrders = map[string]MembershipOrder{}
	}
	if s.AdminSessions == nil {
		s.AdminSessions = map[string]Session{}
	}
	if s.CustomDomains == nil {
		s.CustomDomains = map[string]CustomDomain{}
	}
	if s.WorkspaceAppearance == nil {
		s.WorkspaceAppearance = map[string]WorkspaceAppearance{}
	}
	if s.MembershipPlans == nil {
		s.MembershipPlans = []MembershipPlan{}
	}
	if !s.MembershipInitialized {
		if len(s.MembershipPlans) == 0 {
			s.MembershipPlans = defaultMembershipPlans()
		} else {
			// The owner approved the saved commercial proposal. Activate its
			// already-reviewed tiers during the one-time migration.
			for i := range s.MembershipPlans {
				s.MembershipPlans[i].Active = true
			}
		}
		s.MembershipInitialized = true
	}
	if s.Accounts == nil {
		s.Accounts = map[string]Account{}
	}
	if s.Invites == nil {
		s.Invites = map[string]Invite{}
	}
	if s.Sessions == nil {
		s.Sessions = map[string]Session{}
	}
	if s.Documents == nil {
		s.Documents = map[string]map[string]Document{}
	}
	if s.GitCredentials == nil {
		s.GitCredentials = map[string]GitCredential{}
	}
	if s.MCPCredentials == nil {
		s.MCPCredentials = map[string]MCPCredential{}
	}
	if s.Notices == nil {
		s.Notices = map[string][]Notice{}
	}
	if s.Moderation == nil {
		s.Moderation = map[string]ModerationState{}
	}
	if s.Workspaces == nil {
		s.Workspaces = map[string]Workspace{}
	}
	if s.WorkspaceInvites == nil {
		s.WorkspaceInvites = map[string]WorkspaceInvite{}
	}
	if s.ProjectRoles == nil {
		s.ProjectRoles = map[string]map[string]string{}
	}
	if s.Histories == nil {
		s.Histories = map[string][]HistoryRevision{}
	}
	// Existing accounts and projects are migrated lazily into a personal workspace.
	for _, account := range s.Accounts {
		if account.Username == "" {
			continue
		}
		ensurePersonalWorkspace(s, account.Username)
	}
	for owner, docs := range s.Documents {
		ensurePersonalWorkspace(s, owner)
		for slug, doc := range docs {
			if doc.Owner == "" {
				doc.Owner = owner
			}
			if doc.WorkspaceID == "" {
				doc.WorkspaceID = personalWorkspaceID(owner)
			}
			if doc.Kind == "" {
				if doc.Draft.Theme != "" {
					doc.Kind = "blog"
				} else {
					doc.Kind = "document"
				}
			}
			docs[slug] = doc
		}
	}
}

func personalWorkspaceID(user string) string { return "personal-" + user }

func ensurePersonalWorkspace(s *State, user string) {
	id := personalWorkspaceID(user)
	w, ok := s.Workspaces[id]
	if !ok {
		w = Workspace{ID: id, Name: user + " 的个人工作区", Owner: user, Personal: true, Members: map[string]string{}, CreatedAt: time.Now().UTC()}
	}
	if w.Members == nil {
		w.Members = map[string]string{}
	}
	w.Members[user] = "owner"
	s.Workspaces[id] = w
}

func accountQuotaBytes() int64 {
	return int64(envInt("DIANHUI_ACCOUNT_QUOTA_MIB", 250)) << 20
}

func (s *State) accountQuotaBytes(username string) int64 {
	for _, account := range s.Accounts {
		if account.Username != username {
			continue
		}
		if account.MembershipTier == "member" && (account.MembershipUntil.IsZero() || account.MembershipUntil.After(time.Now())) {
			for _, plan := range s.MembershipPlans {
				if plan.ID == account.MembershipPlanID && plan.StorageBytes > 0 {
					return plan.StorageBytes
				}
			}
		}
	}
	return accountQuotaBytes()
}

func accountRestriction(s *State, username, path string) (bool, string) {
	var account Account
	for _, candidate := range s.Accounts {
		if candidate.Username == username {
			account = candidate
			break
		}
	}
	if account.Banned || account.Deleted {
		return true, "账号已被停用，请联系管理员"
	}
	feature := ""
	switch {
	case strings.HasPrefix(path, "databases"):
		feature = "database"
	case strings.HasPrefix(path, "mcp/"):
		feature = "mcp"
	case strings.HasPrefix(path, "git/"):
		feature = "git"
	case strings.Contains(path, "/assets"):
		feature = "storage"
	case strings.Contains(path, "publish") || strings.HasSuffix(path, "/attest"):
		feature = "publish"
	case strings.Contains(path, "blog"):
		feature = "blog"
	}
	for _, blocked := range account.BlockedFeatures {
		if blocked == feature && feature != "" {
			return true, "此账号暂时无法使用该功能"
		}
	}
	return false, ""
}

func accountUsage(a *App, ctx context.Context, username string, docs map[string]Document, histories map[string][]HistoryRevision, databases map[string]map[string]UserDatabase) (int64, error) {
	var used int64
	repoRoot := filepath.Join(a.Root, "git", username)
	if n, err := directorySize(repoRoot); err != nil {
		return 0, err
	} else {
		used += n
	}
	seen := map[string]bool{}
	for _, d := range docs {
		if len(d.Draft.Pages) > 0 {
			b, err := json.Marshal(d.Draft)
			if err != nil {
				return 0, err
			}
			used += int64(len(b))
		}
		for _, rev := range []string{d.Live, d.Previous} {
			if rev == "" || seen[rev] {
				continue
			}
			seen[rev] = true
			n, err := directorySize(filepath.Join(a.Root, "releases", rev))
			if err != nil {
				return 0, err
			}
			used += n
		}
		if d.ID != "" {
			var n int64
			if err := a.DB.QueryRowContext(ctx, "SELECT COALESCE(sum(octet_length(payload)),0) FROM dianhui_assets WHERE document=$1", d.ID).Scan(&n); err != nil {
				return 0, err
			}
			used += n
		}
	}
	if len(histories) > 0 {
		prefix := username + "/"
		for key, revisions := range histories {
			if strings.HasPrefix(key, prefix) {
				b, err := json.Marshal(revisions)
				if err != nil {
					return 0, err
				}
				used += int64(len(b))
			}
		}
	}
	if b, err := json.Marshal(databases[username]); err != nil {
		return 0, err
	} else {
		used += int64(len(b))
	}
	staticBytes, err := directorySize(filepath.Join(a.Root, "static", username))
	if err != nil {
		return 0, err
	}
	used += staticBytes
	return used, nil
}

func directorySize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return fs.SkipAll
		}
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink in account storage")
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if strings.TrimSpace(root) == "" {
		return 0, fmt.Errorf("empty storage path")
	}
	return total, err
}

func checkDraftQuota(d Draft) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if len(b) > 20<<20 {
		return bad(413, "单个站点草稿不能超过 20 MiB")
	}
	return nil
}

func checkAccountDraftQuota(a *App, ctx context.Context, username string, docs map[string]Document, old, next Draft, quota int64, histories map[string][]HistoryRevision, databases map[string]map[string]UserDatabase) error {
	used, err := accountUsage(a, ctx, username, docs, histories, databases)
	if err != nil {
		return err
	}
	if len(old.Pages) > 0 {
		if oldBytes, e := json.Marshal(old); e == nil {
			used -= int64(len(oldBytes))
		}
	}
	nextBytes, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if quota <= 0 {
		quota = accountQuotaBytes()
	}
	if used+int64(len(nextBytes)) > quota {
		return bad(413, "账户存储空间已达上限，请删除不再使用的站点或文件")
	}
	return nil
}

func addNotice(s *State, username, kind, message string) {
	s.Notices[username] = append(s.Notices[username], Notice{ID: token(), Kind: kind, Message: message, CreatedAt: time.Now().UTC()})
	if len(s.Notices[username]) > 200 {
		s.Notices[username] = append([]Notice{}, s.Notices[username][len(s.Notices[username])-200:]...)
	}
}

func recentWarnings(m ModerationState, now time.Time) []ModerationWarning {
	cutoff := now.Add(-30 * 24 * time.Hour)
	active := make([]ModerationWarning, 0, len(m.Warnings))
	for _, warning := range m.Warnings {
		if warning.At.After(cutoff) {
			active = append(active, warning)
		}
	}
	return active
}

func recordSecurityWarning(s *State, username, slug, reason string) int {
	now := time.Now().UTC()
	m := s.Moderation[username]
	m.Warnings = append(recentWarnings(m, now), ModerationWarning{At: now, Document: slug, Reason: reason})
	m.AttestationRequired = true
	if len(m.Warnings) >= 3 {
		s.cancel(username, "")
	} else {
		s.cancel(username, slug)
	}
	for key, doc := range s.Documents[username] {
		if key == slug || len(m.Warnings) >= 3 {
			if doc.Live != "" {
				doc.Previous, doc.PreviousTitle = doc.Live, doc.LiveTitle
			}
			doc.Live, doc.LiveTitle = "", ""
			doc.Status = "suspended"
			s.Documents[username][key] = doc
		}
	}
	if len(m.Warnings) >= 3 {
		m.SuspendedUntil = now.Add(7 * 24 * time.Hour)
		addNotice(s, username, "account_suspended", "30 天内累计收到 3 次安全警告，所有公开站点已下线，上架权限冻结 7 天。签署安全保证书后，冻结期结束可重新发布。")
	} else {
		addNotice(s, username, "security_warning", "检测到不安全的源文件（"+reason+"），相关站点已临时下线。请移除风险内容并签署安全使用保证书后再发布。")
	}
	s.Moderation[username] = m
	return len(m.Warnings)
}

func publicationAllowed(s *State, username string) error {
	m := s.Moderation[username]
	if m.SuspendedUntil.After(time.Now()) {
		return bad(423, "账号发布权限暂时冻结至 "+m.SuspendedUntil.UTC().Format(time.RFC3339))
	}
	if m.AttestationRequired {
		return bad(403, "请先阅读并签署站内的安全使用保证书")
	}
	return nil
}
