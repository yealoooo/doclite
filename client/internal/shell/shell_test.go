package shell

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"

	"doclite/client/internal/bridge"
	"doclite/client/internal/proxy"
	"doclite/imaging/membudget"
)

// newTestShell 建测试用的壳（同 Run 的 newShell，不起 Wails 的应用）：数据目录在临时目录里，server 是已配置的服务器地址
// （空：还没配置）。命令表是空的，测试按需登记。
func newTestShell(t *testing.T, server string) *Shell {
	t.Helper()
	dir := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	px := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(dir, "cookies.json"), server), log)
	s := newShell(Config{Version: "0.3.0", DataDir: dir, Log: log, Proxy: px})
	s.commands = commands{}
	return s
}

// withServices 打开壳里的业务（上传队列、图片缓存、修图）并登记全部命令，测试结束时关掉。
func (s *Shell) withServices(t *testing.T) *Shell {
	t.Helper()
	s.openServices(membudget.New(1 << 30))
	s.registerCommands()
	t.Cleanup(func() {
		s.edit.Shutdown()
		s.stopUploads()
		s.images.Close()
	})
	return s
}

// invoke 经桥调一个命令（同页面）。
func (s *Shell) invoke(cmd, args string) (any, error) {
	return (&Bridge{commands: s.commands, log: s.log}).Invoke(context.Background(), cmd, json.RawMessage(args))
}

// kindCode 是给页面的错误的 kind/code/message（不是 *bridge.Error 时为 "?"）。
func kindCode(err error) string {
	var be *bridge.Error
	if !errors.As(err, &be) {
		return "?"
	}
	return be.Kind + "/" + be.Code + "/" + be.Message
}

// 修图的命令经桥：参数解不了是"参数格式不对"；id 不对、还没配置服务器按命令自己的说法；大写的 UUID 照收（转小写）；结果的
// JSON 和约定一样（没有结果是 null，取消的输出文件夹是 null 的编号和路径）；没有的命令是 unsupported。
func TestEditCommandsOverBridge(t *testing.T) {
	s := newTestShell(t, "http://127.0.0.1:1").withServices(t)
	s.desk.pickOutputDir = func() (string, error) { return "", nil }
	const upper = "0190A5B2-0000-7000-8000-0000000001A1"
	for _, c := range []struct{ cmd, args, want string }{
		{"imageops_preview", `{"source":1}`, "invalid_request//命令 imageops_preview 的参数格式不对"},
		{"imageops_save", `{"fileId":"nope","expectedVersionNo":1,"ops":[]}`, "invalid_request//文件 id 不对"},
		{"imageops_save", `{"fileId":"` + upper + `","expectedVersionNo":0,"ops":[]}`,
			"invalid_request//expectedVersionNo 要是打开时的当前版本号"},
		{"imageedit_preview", `{"fileId":"` + upper + `","snapshotId":"nope","settings":{}}`, "invalid_request//快照 id 不对"},
		{"imageedit_preview", `{"fileId":"` + upper + `","snapshotId":"` + upper + `","settings":{}}`,
			"invalid_request/not_found/这张图不在客户端的来源记录里（图片信息要先经 batch 或 snapshots 接口取得）"},
		{"imageops_compare", `{"fileId":"` + upper + `","left":"x","right":"` + upper + `"}`, "invalid_request//left 不对（要是快照 id）"},
		{"imageedit_batch_status", `{"projectId":"nope"}`, "invalid_request//projectId 不是项目 id"},
		{"imageops_nope", `{}`, "unsupported//这个版本的客户端没有命令 imageops_nope，请升级客户端"},
	} {
		if _, err := s.invoke(c.cmd, c.args); kindCode(err) != c.want {
			t.Errorf("%s %s：%s，应为 %s", c.cmd, c.args, kindCode(err), c.want)
		}
	}
	for _, c := range []struct{ cmd, args, want string }{
		{"imageedit_batch_status", `{"projectId":"` + upper + `"}`, `null`},
		{"imageops_pick_output_dir", `{}`, `{"cancelled":true,"dir_token":null,"path":null}`},
		{"imageops_take_drop", `{}`, `{"cancelled":true,"items":[],"skipped":[],"truncated":null}`},
		{"imageops_local_clear", `{}`, `null`},
	} {
		res, err := s.invoke(c.cmd, c.args)
		if raw, _ := json.Marshal(res); err != nil || string(raw) != c.want {
			t.Errorf("%s：%s %v，应为 %s", c.cmd, raw, err, c.want)
		}
	}
}
