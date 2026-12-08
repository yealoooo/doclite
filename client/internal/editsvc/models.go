package editsvc

import (
	"context"

	"doclite/client/internal/editenv"
	"doclite/client/internal/layoutdetect"
)

// Availability 是 imageops_models、imageops_seals 的结果：能不能用，不能用时的原因（给人看，不带路径）。
type Availability struct {
	Available bool    `json:"available"`
	Reason    *string `json:"reason"`
}

func availability(ok bool, reason string) Availability {
	if ok {
		return Availability{Available: true}
	}
	return Availability{Reason: &reason}
}

// Models 是 imageops_models：修图用的模型能不能用（第一次等它加载完）。
func (s *Service) Models() Availability {
	return availability(editenv.Available(s.models))
}

// Seals 是 imageops_seals：现在能不能找印章（现问服务端的能力查询；BRIDGE.md"找印章"）。
func (s *Service) Seals(ctx context.Context) Availability {
	if s.layout == nil {
		return availability(false, layoutdetect.ReasonNoDetector)
	}
	return availability(s.layout.Status(ctx))
}
