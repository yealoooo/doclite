//go:build integration

// Package ittest 是连真 server 的集成测试共用的小工具（只在 `go test -tags integration` 时编译）：server 的地址、登录、
// 发请求、找项目。要设 DOCLITE_IT_SERVER（例如 http://127.0.0.1:29081）；账号默认 demo_scanner / demo123456
// （DOCLITE_IT_USERNAME、DOCLITE_IT_PASSWORD），项目默认第一个能进的（DOCLITE_IT_PROJECT 指定项目编码）。
package ittest

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"testing"

	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
)

// Server 是 DOCLITE_IT_SERVER；没设时跳过这个测试。
func Server(t *testing.T) string {
	t.Helper()
	server := os.Getenv("DOCLITE_IT_SERVER")
	if server == "" {
		t.Skip("没有设置 DOCLITE_IT_SERVER（连真 server 的集成测试）")
	}
	return server
}

// Fetch 经会话代理发一个请求（body 不为 nil 时是 JSON），2xx 时把响应解进 out（可为 nil），返回状态码。连不上时测试失败。
func Fetch(t *testing.T, p *proxy.Proxy, method, path string, body, out any) int {
	t.Helper()
	req := &proxy.Request{Method: method, Path: path, Headers: map[string]string{"accept": "application/json"}}
	if body != nil {
		raw, _ := json.Marshal(body)
		text := string(raw)
		req.Body = &text
		req.Headers["content-type"] = "application/json"
	}
	resp, err := p.Fetch(context.Background(), req)
	if err != nil {
		t.Fatalf("%s %s：%v", method, path, err)
	}
	if out != nil && resp.Status < 300 {
		if err := json.Unmarshal([]byte(resp.Body), out); err != nil {
			t.Fatalf("%s %s 的响应：%v", method, path, err)
		}
	}
	return resp.Status
}

// Login 用测试账号登录（会话记进 p 的 Cookie 罐）。
func Login(t *testing.T, p *proxy.Proxy) {
	t.Helper()
	user, pass := os.Getenv("DOCLITE_IT_USERNAME"), os.Getenv("DOCLITE_IT_PASSWORD")
	if user == "" {
		user, pass = "demo_scanner", "demo123456"
	}
	if st := Fetch(t, p, http.MethodPost, serverapi.LoginPath, map[string]string{"username": user, "password": pass}, nil); st != 200 {
		t.Fatalf("登录失败：HTTP %d", st)
	}
}

// Project 是 GET /api/projects 里一个项目用到的字段。
type Project struct {
	ID           string `json:"id"`
	ProjectCode  string `json:"project_code"`
	Status       string `json:"status"`
	RootFolderID string `json:"root_folder_id"`
}

// FindProject 是测试用的项目：DOCLITE_IT_PROJECT 指定的项目编码，没指定时第一个能进的（active）。没有时测试失败。
func FindProject(t *testing.T, p *proxy.Proxy) Project {
	t.Helper()
	var projects []Project
	Fetch(t, p, http.MethodGet, "/api/projects", nil, &projects)
	code := os.Getenv("DOCLITE_IT_PROJECT")
	idx := slices.IndexFunc(projects, func(pr Project) bool {
		if code != "" {
			return pr.ProjectCode == code
		}
		return pr.Status == "active"
	})
	if idx < 0 {
		t.Fatal("这个账号没有能进的项目")
	}
	return projects[idx]
}
