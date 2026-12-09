package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const phpRequestBodyLimit = 64 << 10
const phpResponseLimit = 1 << 20

func (a *App) beginStaticPHP(owner string) bool {
	a.StaticPHPMu.Lock()
	defer a.StaticPHPMu.Unlock()
	if a.StaticPHPByOwner == nil {
		a.StaticPHPByOwner = map[string]int{}
	}
	if a.StaticPHPRequests == nil {
		a.StaticPHPRequests = map[string][]time.Time{}
	}
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	requests := a.StaticPHPRequests[owner][:0]
	for _, at := range a.StaticPHPRequests[owner] {
		if at.After(cutoff) {
			requests = append(requests, at)
		}
	}
	if len(requests) >= 30 || a.StaticPHPActive >= 8 || a.StaticPHPByOwner[owner] >= 2 {
		a.StaticPHPRequests[owner] = requests
		return false
	}
	a.StaticPHPRequests[owner] = append(requests, now)
	a.StaticPHPActive++
	a.StaticPHPByOwner[owner]++
	return true
}

func (a *App) endStaticPHP(owner string) {
	a.StaticPHPMu.Lock()
	defer a.StaticPHPMu.Unlock()
	a.StaticPHPActive--
	a.StaticPHPByOwner[owner]--
}

type boundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, fmt.Errorf("PHP response exceeds limit")
	}
	return b.Buffer.Write(p)
}

func (a *App) runStaticPHP(w http.ResponseWriter, r *http.Request, owner, siteRoot, script, relative string) {
	if !a.beginStaticPHP(owner) {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "PHP request rate or concurrency limit exceeded", http.StatusTooManyRequests)
		return
	}
	defer a.endStaticPHP(owner)
	if len(r.URL.RawQuery) > 8<<10 {
		http.Error(w, "request query too large", http.StatusRequestURITooLong)
		return
	}
	var body []byte
	if r.Method == http.MethodPost {
		var err error
		body, err = io.ReadAll(io.LimitReader(r.Body, phpRequestBodyLimit+1))
		if err != nil || len(body) > phpRequestBodyLimit {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
	}
	if _, err := filepath.Rel(siteRoot, script); err != nil {
		http.NotFound(w, r)
		return
	}
	container := "dianhui-php-" + token()[:20]
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	image := env("DIANHUI_PHP_IMAGE", "dianhui-php-sandbox")
	args := []string{"run", "--rm", "--name", container, "--network", "none", "--read-only",
		"--memory", "128m", "--memory-swap", "128m", "--cpus", "0.25", "--pids-limit", "32",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--log-driver", "none",
		"--user", "65534:65534", "--tmpfs", "/tmp:rw,nosuid,nodev,noexec,size=8m,mode=1777",
		"--mount", "type=bind,source=" + siteRoot + ",target=/site,readonly",
		"--env", "QUERY_STRING=" + r.URL.RawQuery,
		"--env", "REQUEST_METHOD=" + r.Method,
		"--env", "REQUEST_URI=" + r.URL.RequestURI(),
		"--env", "SCRIPT_NAME=" + r.URL.EscapedPath(),
		"--env", "SCRIPT_FILENAME=/site/" + filepath.ToSlash(relative),
		"--env", "CONTENT_TYPE=" + r.Header.Get("Content-Type"),
		"--env", fmt.Sprintf("CONTENT_LENGTH=%d", len(body)),
		"--env", "HTTP_HOST=" + r.Host,
		"--env", "HTTP_COOKIE=" + r.Header.Get("Cookie"),
		"--env", "HTTP_USER_AGENT=" + r.UserAgent(),
		"--env", "HTTP_ACCEPT=" + r.Header.Get("Accept"),
		image,
		"-d", "open_basedir=/site:/tmp:/opt/dianhui",
		"-d", "disable_functions=exec,shell_exec,system,passthru,popen,proc_open,pcntl_exec,dl,putenv,mail,openlog,syslog,fsockopen,pfsockopen,stream_socket_client,stream_socket_server,socket_create,curl_exec,curl_multi_exec,apache_setenv",
		"-d", "allow_url_fopen=0",
		"-d", "allow_url_include=0",
		"-d", "display_errors=0",
		"-d", "log_errors=1",
		"-d", "error_log=/dev/stderr",
		"-d", "max_execution_time=2",
		"-d", "memory_limit=64M",
		"-d", "max_input_vars=100",
		"-d", "max_input_time=2",
		"-d", "upload_max_filesize=0",
		"-d", "post_max_size=64K",
		"-d", "session.save_path=/tmp",
		"-d", "phar.readonly=1",
		"-d", "auto_prepend_file=/opt/dianhui/bootstrap.php",
		"/site/" + filepath.ToSlash(relative)}
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = bytes.NewReader(body)
	result := &boundedBuffer{limit: phpResponseLimit}
	cmd.Stdout = result
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if ctx.Err() != nil {
		cleanup, stop := context.WithTimeout(context.Background(), 2*time.Second)
		_ = exec.CommandContext(cleanup, "docker", "rm", "-f", container).Run()
		stop()
		http.Error(w, "PHP execution timed out", http.StatusGatewayTimeout)
		return
	}
	if err != nil {
		if strings.Contains(err.Error(), "response exceeds limit") {
			http.Error(w, "PHP response too large", http.StatusInsufficientStorage)
			return
		}
		http.Error(w, "PHP execution unavailable", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Content-Security-Policy", "default-src 'self' data: https:; script-src 'self' 'unsafe-inline' https:; style-src 'self' 'unsafe-inline' https:; img-src 'self' data: https:; font-src 'self' data: https:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'")
	if r.Method != http.MethodHead {
		_, _ = w.Write(result.Bytes())
	}
}
