package shell

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"doclite/client/internal/editenv"
	"doclite/client/internal/editsvc"
	"doclite/client/internal/layoutdetect"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
)

// editRuntime 是修图的进程级默认（internal/editenv）：问服务端能力（能不能找印章、修图模型能不能用）的 layout，装着内存预算的
// 引擎环境（不装模型：M31 起图像处理都在服务端）。
type editRuntime struct {
	layout *layoutdetect.Remote
	env    *imageedit.Env
}

// newEditRuntime 建修图的进程级默认：sess 是和页面共用的会话，memory 是进程共用的内存预算。壳和 devshell 共用。
func newEditRuntime(sess *proxy.Proxy, memory *membudget.Budget, log *slog.Logger) editRuntime {
	return editRuntime{layout: layoutdetect.New(sess, log), env: editenv.NewEnv(memory)}
}

// observeSession 把会话代理看到的登录、退出交给修图服务：登录、退出之后重新问服务端能不能找印章、照片；退出登录、换了用户
// （登录成功而用户和上次的不一样）时清掉本机图片、输出文件夹，丢掉不存盘的批（换服务器地址在 applyServer 里）。
func observeSession(svc *editsvc.Service, req *proxy.Request, status int, body []byte) {
	if req.Method != http.MethodPost || (req.Path != serverapi.LogoutPath && req.Path != serverapi.LoginPath) {
		return
	}
	svc.SessionChanged()
	switch {
	case req.Path == serverapi.LogoutPath:
		svc.LoggedOut()
	case status >= 200 && status < 300:
		var me struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(body, &me)
		svc.LoggedIn(me.ID)
	}
}
