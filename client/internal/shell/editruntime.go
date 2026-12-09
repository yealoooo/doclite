package shell

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"doclite/client/internal/appdata"
	"doclite/client/internal/editenv"
	"doclite/client/internal/editsvc"
	"doclite/client/internal/layoutdetect"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
	"doclite/imaging/docmodel"
	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
)

// editRuntime 是修图的进程级默认（internal/editenv）：修图用的模型（推理库解到数据目录的 runtime/，这时还不加载）、版面检测器
// （找印章、照片，带会话调服务端的检测接口，每次调用时取会话当前的服务器和 Cookie），装着它们和内存预算的引擎环境。
type editRuntime struct {
	models *docmodel.Models
	layout *layoutdetect.Remote
	env    *imageedit.Env
}

// newEditRuntime 建修图的进程级默认：sess 是和页面共用的会话，memory 是进程共用的内存预算。壳和 devshell 共用。
func newEditRuntime(dataDir string, sess *proxy.Proxy, memory *membudget.Budget, log *slog.Logger) editRuntime {
	models := docmodel.New(appdata.RuntimeDir(dataDir), log)
	layout := layoutdetect.New(sess, log)
	return editRuntime{models: models, layout: layout, env: editenv.NewEnvWithLayout(memory, models, log, layout)}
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
