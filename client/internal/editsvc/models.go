package editsvc

// 服务端的图像能力（GET /api/imaging/capabilities）：修图模型能不能用（imageops_models）、能不能找印章（imageops_seals）。
// M31 起图像处理都在服务端，客户端只问、给界面看原因。每次都现问（不记），不能时给人看的原因不带路径、令牌。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"doclite/client/internal/serverapi"
)

// capsTimeout：问一次最多等多久（服务端后台还在加载时最多等 30 秒才回答）。
const capsTimeout = 35 * time.Second

// Availability 是 imageops_models、imageops_seals 的结果：能不能用，不能用时的原因（给人看，不带路径）。
type Availability struct {
	Available bool    `json:"available"`
	Reason    *string `json:"reason"`
}

func unavailable(reason string) Availability { return Availability{Reason: &reason} }

// Models 是 imageops_models：服务端的修图模型（方向、文字检测）能不能用。
func (s *Service) Models(ctx context.Context) Availability {
	return s.queryCaps(ctx, "不能用服务器的修图模型").models
}

// Seals 是 imageops_seals：现在能不能找印章（BRIDGE.md"找印章"）。
func (s *Service) Seals(ctx context.Context) Availability {
	return s.queryCaps(ctx, "不能找印章").seals
}

// capabilities 是一次能力查询的回答。
type capabilities struct{ models, seals Availability }

// queryCaps 带会话问一次能力查询。问不到时两样都不能，原因是"<为什么>，<cannot>"。
func (s *Service) queryCaps(ctx context.Context, cannot string) capabilities {
	ctx, cancel := context.WithTimeout(ctx, capsTimeout)
	defer cancel()
	neither := func(why string) capabilities {
		return capabilities{unavailable(why + "，" + cannot), unavailable(why + "，" + cannot)}
	}
	server := s.api.Server()
	switch {
	case server == "":
		return neither("还没有配置服务器")
	case !s.api.HasSession():
		return neither("没有登录（或登录已过期）")
	}
	status, body, err := s.api.Send(ctx, serverapi.Request{Method: http.MethodGet, Path: "/api/imaging/capabilities", Expect: server})
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return neither("问服务器超时")
	case errors.Is(err, serverapi.ErrServerChanged), errors.Is(err, serverapi.ErrNoServer):
		return neither("服务器地址换了")
	case errors.Is(err, context.Canceled):
		return neither("连不上服务器")
	case err != nil:
		return neither("连不上服务器（" + serverapi.DescribeNetError(err) + "）")
	case status == http.StatusNotFound:
		return neither("服务器的版本太旧")
	case status == http.StatusUnauthorized:
		return neither("没有登录（或登录已过期）")
	case status == http.StatusForbidden:
		return neither("这个账号没有权限")
	case status == http.StatusServiceUnavailable:
		return neither("服务器正忙（稍后再试）")
	case status != http.StatusOK:
		return neither(fmt.Sprintf("服务器没能回答（HTTP %d）", status))
	}
	var caps struct {
		EditModels *struct {
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"edit_models"`
		Detectors []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"detectors"`
	}
	if json.Unmarshal(body, &caps) != nil {
		return neither("服务器的回答格式不对")
	}
	c := capabilities{models: unavailable("服务器没有修图模型"), seals: unavailable("服务器没有找印章的功能")}
	if m := caps.EditModels; m != nil {
		c.models = serverSide(m.Available, "服务器的修图模型用不了", m.Reason)
	}
	for _, d := range caps.Detectors {
		if d.Name == "seals" {
			c.seals = serverSide(d.Available, "服务器上找印章用不了", d.Reason)
		}
	}
	return c
}

// serverSide 是服务端说的能不能：不能时原因是 what 加上服务端的原因。
func serverSide(ok bool, what, reason string) Availability {
	if ok {
		return Availability{Available: true}
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		what += "：" + reason
	}
	return unavailable(what)
}
