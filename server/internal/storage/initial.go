package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"doclite/server/internal/audit"
	"doclite/server/internal/config"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/httpx"
)

// EnsureInitial 首次启动时登记默认存储：库里一条存储配置都没有时，按 S3_* 登记一条 active 的默认存储
// （名称 InitialProfileName，审计的操作人为空）。已经有存储配置时什么都不做；都没有又没配置 S3_* 时打警告。
// 另外检查已保存的 secret_key 能不能用当前 MASTER_KEY 解开，解不开的打警告。
func (s *Service) EnsureInitial(ctx context.Context, init *config.InitialStorage, log *slog.Logger) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.forgetRows()
	n, err := countRows(ctx, s.pool)
	if err != nil {
		return err
	}
	if n > 0 {
		rows, err := listRows(ctx, s.pool)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if _, err := openSecret(s.mk, r.row.ID, r.row.SecretKeyEnc); err != nil {
				log.Warn("存储配置的 secret_key 解不开", "profile", r.row.ProfileName, "reason", err.Error())
			}
		}
		return nil
	}
	if init == nil {
		log.Warn("还没有存储配置，也没有设置 S3_*：上传会失败，请到系统管理的存储配置里新建一条并设为默认")
		return nil
	}
	in := CreateInput{
		ConnectionInput: ConnectionInput{Endpoint: init.Endpoint, Bucket: init.Bucket, AccessKey: init.AccessKey,
			SecretKey: init.SecretKey, ForcePathStyle: init.ForcePathStyle},
		ProfileName:    InitialProfileName,
		URLExpireHours: init.URLExpireHours,
	}
	if init.PublicEndpoint != "" {
		in.PublicEndpoint = &init.PublicEndpoint
	}
	if init.Region != "" {
		in.Region = &init.Region
	}
	if init.PathPrefix != "" {
		in.PathPrefix = &init.PathPrefix
	}
	r, err := s.newRow(in)
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return fmt.Errorf("S3_* 不对，没能登记默认存储：%s", he.Message)
		}
		return err
	}
	r.IsDefault = true
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if n, err := countRows(ctx, tx); err != nil || n > 0 {
			return err
		}
		if err := insertRow(ctx, tx, r); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{TargetType: audit.TargetStorageProfile, TargetID: r.ID, Action: "create",
			Detail: map[string]any{"source": "init_storage", "after": auditFields(r)}})
	})
	if err != nil {
		return err
	}
	log.Info("已按 S3_* 登记默认存储", "profile", r.ProfileName, "endpoint", r.Endpoint, "bucket", r.Bucket)
	return nil
}
