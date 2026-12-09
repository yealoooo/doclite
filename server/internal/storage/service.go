// Package storage 是存储配置（requirements 5.4）：S3 兼容存储的连接信息、加密的密钥、状态规则、测试连接、
// 首次启动登记默认存储；另外给其他模块用：按存储配置连 S3（[Service.Client]、[Service.DefaultTarget]）、
// 写快照前的检查（[Service.LockForSnapshot]）、给快照生成图片地址（[Service.ImageURLs]）。
//
// 规则：
//   - secret_key 用 MASTER_KEY 加密（secret.go），绑定行 id；接口、审计、日志里永远没有明文和密文；
//     PATCH 不传或传空串表示不改；解不开时 secret_readable=false，用到时 500 `secret_unreadable`，界面提示重填；
//   - 状态 active ⇄ readonly → disabled（可再启用）：只有 active 能设默认、只能有一个默认；默认的不能改只读、停用、
//     删除（409 `storage_is_default`）；有文件（快照、OCR 结果）的不能停用（409 `storage_in_use`，可以改只读）；
//     只有非默认、没被任何数据引用的能删；设默认的不是 active 409 `storage_not_active`；
//   - 写操作在进程内排队（mu，requirements 3.6 的可简化：存储配置表锁用进程内互斥），再锁要改的行；
//   - 新建、修改、删除、设默认都写审计（target_type storage_profile）；没有实际变化不写库、不审计；
//   - 存储迁移（migrate.go）：迁移进行中源存储不能设为默认、不能删除，目标存储不能改为只读或停用、不能删除
//     （409 invalid_state）；设默认时旧的默认存储行用 FOR UPDATE，等正在写快照的上传、重扫提交。
package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"doclite/server/internal/audit"
	"doclite/server/internal/config"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/names"
	"doclite/server/internal/platform/s3"
)

// 存储状态。
const (
	statusActive   = "active"
	statusReadonly = "readonly"
	statusDisabled = "disabled"
)

// ErrStorageChanged：存对象期间默认存储换了或改了状态（接口上是 409 storage_changed），重试即可。不经 HTTP 的调用方
// （后台任务）用 errors.Is 认。
var ErrStorageChanged = errors.New("默认存储变了")

// ErrSecretUnreadable：存储配置的 secret_key 用当前主密钥解不开（接口上是 500 secret_unreadable）。是服务端的配置问题，
// 修好主密钥后重试能成；后台任务用 errors.Is 认。
var ErrSecretUnreadable = errors.New("存储的密钥解不开")

// 错误码。
const (
	codeStorageNotActive = "storage_not_active"
	codeStorageIsDefault = "storage_is_default"
	codeStorageInUse     = "storage_in_use"
	// CodeStorageUnavailable：存储已停用、不存在（别的模块按它认）。
	CodeStorageUnavailable = "storage_unavailable"
	codeStorageChanged     = "storage_changed"
	codeSecretUnreadable   = "secret_unreadable"
	codePresignFailed      = "presign_failed"
)

var errNotFound = httpx.NotFound("存储配置")

// Service 是存储配置的业务规则。
type Service struct {
	pool *pgxpool.Pool
	mk   config.MasterKey
	// mu：存储配置的写操作（新建、修改、删除、设默认、首次登记）在进程内排队。
	mu sync.Mutex
	// now 是当前时间（预签名按天取整用）。
	now func() time.Time
	// cache 是存储配置行的进程内缓存（见 cachedRows）。
	cache profileCache
}

// NewService 建 Service。
func NewService(pool *pgxpool.Pool, mk config.MasterKey) *Service {
	return &Service{pool: pool, mk: mk, now: time.Now}
}

// Profile 是 `/api/system/storage-profiles` 的一条存储配置。永远不含 secret_key。
type Profile struct {
	ID             uuid.UUID `json:"id"`
	ProfileName    string    `json:"profile_name"`
	StorageType    string    `json:"storage_type"`
	Endpoint       string    `json:"endpoint"`
	PublicEndpoint *string   `json:"public_endpoint"`
	Bucket         string    `json:"bucket"`
	Region         string    `json:"region"`
	PathPrefix     string    `json:"path_prefix"`
	AccessKey      string    `json:"access_key"`
	// HasSecret 总是 true：secret_key 已保存（不返回）。
	HasSecret bool `json:"has_secret"`
	// SecretReadable：当前 MASTER_KEY 能解开保存的 secret_key；false 时要重填。
	SecretReadable bool    `json:"secret_readable"`
	ForcePathStyle bool    `json:"force_path_style"`
	URLExpireHours int     `json:"url_expire_hours"`
	Status         string  `json:"status"`
	IsDefault      bool    `json:"is_default"`
	Remark         *string `json:"remark"`
	InUse          bool    `json:"in_use"`
	Deletable      bool    `json:"deletable"`
	// SnapshotCount、SnapshotBytes 是存在这里的快照的行数和 file_size 之和（"按快照统计"的用量：
	// 恢复、复制出来的快照指向已有对象，也照算；不算封面）。
	SnapshotCount int       `json:"snapshot_count"`
	SnapshotBytes int64     `json:"snapshot_bytes"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	// Migration 是这个存储最近一次迁出（摘要：不带 remaining、failures）；没有迁过为 null。
	Migration *Migration `json:"migration"`
	// IncomingMigration 是正在往这个存储迁入的迁移（排队中、执行中；摘要）；没有为 null。
	IncomingMigration *Migration `json:"incoming_migration"`
}

func (s *Service) profileOf(r *row, u usage) Profile {
	_, err := openSecret(s.mk, r.ID, r.SecretKeyEnc)
	return Profile{
		ID: r.ID, ProfileName: r.ProfileName, StorageType: r.StorageType, Endpoint: r.Endpoint, PublicEndpoint: r.PublicEndpoint,
		Bucket: r.Bucket, Region: r.Region, PathPrefix: r.PathPrefix, AccessKey: r.AccessKey,
		HasSecret: true, SecretReadable: err == nil, ForcePathStyle: r.ForcePathStyle, URLExpireHours: r.URLExpireHours,
		Status: r.Status, IsDefault: r.IsDefault, Remark: r.Remark,
		InUse: u.HasContents, Deletable: !r.IsDefault && !u.HasReferences,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// List 是全部存储配置：默认的在最前，其余按创建时间。
func (s *Service) List(ctx context.Context) ([]Profile, error) {
	rows, err := listRows(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	latest, incoming, err := migrationSummaries(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	totals, err := snapshotTotals(ctx, s.pool, nil)
	if err != nil {
		return nil, err
	}
	out := make([]Profile, 0, len(rows))
	for _, r := range rows {
		p := s.profileOf(r.row, r.usage)
		p.Migration, p.IncomingMigration = latest[p.ID], incoming[p.ID]
		p.SnapshotCount, p.SnapshotBytes = totals[p.ID].Count, totals[p.ID].Bytes
		out = append(out, p)
	}
	return out, nil
}

// Get 读一条；不存在 404。
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Profile, error) {
	r, u, err := getRowWithUsage(ctx, s.pool, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errNotFound
	}
	p := s.profileOf(r, u)
	latest, incoming, err := migrationSummaries(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	p.Migration, p.IncomingMigration = latest[id], incoming[id]
	totals, err := snapshotTotals(ctx, s.pool, &id)
	if err != nil {
		return nil, err
	}
	p.SnapshotCount, p.SnapshotBytes = totals[id].Count, totals[id].Bytes
	return &p, nil
}

// CreateInput 是新建的输入。
type CreateInput struct {
	ConnectionInput
	ProfileName    string  `json:"profile_name"`
	URLExpireHours *int    `json:"url_expire_hours"`
	Remark         *string `json:"remark"`
}

// newRow 校验新建的输入，生成要写入的一行（secret_key 已加密）。
func (s *Service) newRow(in CreateInput) (*row, error) {
	name, err := normalizeProfileName(in.ProfileName)
	if err != nil {
		return nil, err
	}
	c, err := validateConnection(in.ConnectionInput)
	if err != nil {
		return nil, err
	}
	hours := defaultURLExpireHours
	if in.URLExpireHours != nil {
		if hours, err = checkURLExpireHours(*in.URLExpireHours); err != nil {
			return nil, err
		}
	}
	var remark *string
	if in.Remark != nil {
		if remark, err = names.OptionalText(in.Remark, maxRemarkChars, "备注"); err != nil {
			return nil, httpx.Invalid("%s", err)
		}
	}
	r := c.row()
	r.ID, r.ProfileName, r.StorageType, r.URLExpireHours, r.Status, r.Remark = db.NewID(), name, "s3", hours, statusActive, remark
	if r.SecretKeyEnc, err = sealSecret(s.mk, r.ID, c.secretKey); err != nil {
		return nil, err
	}
	return r, nil
}

// Create 新建（active，不是默认）。不测试连接（界面可以先测）。
func (s *Service) Create(ctx context.Context, operatorID uuid.UUID, in CreateInput) (*Profile, error) {
	r, err := s.newRow(in)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.forgetRows()
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := insertRow(ctx, tx, r); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OperatorID: audit.Operator(operatorID), TargetType: audit.TargetStorageProfile,
			TargetID: r.ID, Action: "create", Detail: map[string]any{"after": auditFields(r)}})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, r.ID)
}

// auditFields 是审计里记录的字段（不含密钥和密文）。
func auditFields(r *row) map[string]any {
	return map[string]any{
		"profile_name": r.ProfileName, "endpoint": r.Endpoint, "public_endpoint": r.PublicEndpoint, "bucket": r.Bucket,
		"region": r.Region, "path_prefix": r.PathPrefix, "access_key": r.AccessKey, "force_path_style": r.ForcePathStyle,
		"url_expire_hours": r.URLExpireHours, "status": r.Status, "is_default": r.IsDefault, "remark": r.Remark,
	}
}

// diffFields 只留变了的字段。
func diffFields(before, after map[string]any) (map[string]any, map[string]any) {
	b, a := map[string]any{}, map[string]any{}
	for k, av := range after {
		bv := before[k]
		if fmt.Sprint(deref(bv)) != fmt.Sprint(deref(av)) {
			b[k], a[k] = bv, av
		}
	}
	return b, a
}

func deref(v any) any {
	if p, ok := v.(*string); ok {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	return v
}

// Update 修改存储配置（含状态）。已经有文件的存储也可以改地址、桶和密钥（例如存储换了 IP）；改 path_prefix
// 只影响以后新写入的 key（快照里存的是完整的 key）。
func (s *Service) Update(ctx context.Context, operatorID, id uuid.UUID, in UpdateInput) (*Profile, error) {
	c, err := validateUpdate(in)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.forgetRows()
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := lockRow(ctx, tx, id, c.status == statusDisabled)
		if err != nil {
			return err
		}
		if before == nil {
			return errNotFound
		}
		after := c.apply(before)
		secretChanged := false
		if c.secretKey != "" {
			// 和原来的一样不算修改；原来的解不开时一律重新加密保存（换了 MASTER_KEY 之后的恢复办法）。
			if old, err := openSecret(s.mk, id, before.SecretKeyEnc); err != nil || old != c.secretKey {
				if after.SecretKeyEnc, err = sealSecret(s.mk, id, c.secretKey); err != nil {
					return err
				}
				secretChanged = true
			}
		}
		if after.Status != before.Status {
			if err := s.checkStatusChange(ctx, tx, before, after.Status); err != nil {
				return err
			}
			if after.Status != statusActive {
				if _, asTarget, err := migrationGuard(ctx, tx, id); err != nil {
					return err
				} else if asTarget {
					return httpx.InvalidState("正在往这个存储迁移文件，不能改为只读或停用；等迁移结束或先取消")
				}
			}
		}
		b, a := diffFields(auditFields(before), auditFields(after))
		if len(a) == 0 && !secretChanged {
			return nil // 没有变化
		}
		if secretChanged {
			a["secret_key_changed"] = true
		}
		if err := updateRow(ctx, tx, after); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OperatorID: audit.Operator(operatorID), TargetType: audit.TargetStorageProfile,
			TargetID: id, Action: "update", Detail: map[string]any{"before": b, "after": a}})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// checkStatusChange：默认存储只能是 active；里面还有文件的不能停用。
func (s *Service) checkStatusChange(ctx context.Context, tx pgx.Tx, before *row, to string) error {
	if before.IsDefault && to != statusActive {
		return httpx.Conflict(codeStorageIsDefault, "默认存储不能改为只读或停用，请先把别的存储设为默认")
	}
	if to == statusDisabled {
		u, err := usageOf(ctx, tx, before.ID)
		if err != nil {
			return err
		}
		if u.HasContents {
			return httpx.Conflict(codeStorageInUse, "还有文件存在这个存储里，不能停用；可以改为只读：不再写入新文件，已有文件照常读取")
		}
	}
	return nil
}

// Delete 删除。默认存储、被引用的存储不能删（表上没有 deleted_at，删之前的配置留在审计里）。
func (s *Service) Delete(ctx context.Context, operatorID, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.forgetRows()
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		r, err := lockRow(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if r == nil {
			return errNotFound
		}
		if r.IsDefault {
			return httpx.Conflict(codeStorageIsDefault, "默认存储不能删除，请先把别的存储设为默认")
		}
		if asSource, asTarget, err := migrationGuard(ctx, tx, id); err != nil {
			return err
		} else if asSource || asTarget {
			return httpx.InvalidState("这个存储正在迁移中，不能删除；等迁移结束或先取消")
		}
		u, err := usageOf(ctx, tx, id)
		if err != nil {
			return err
		}
		if u.HasReferences {
			return httpx.Conflict(codeStorageInUse, "这个存储还被文件快照、导出任务或 OCR 结果引用，不能删除；不再使用可以改为只读或停用")
		}
		if err := deleteRow(ctx, tx, id); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OperatorID: audit.Operator(operatorID), TargetType: audit.TargetStorageProfile,
			TargetID: id, Action: "delete", Detail: map[string]any{"before": auditFields(r)}})
	})
}

// SetDefault 设为默认存储（之后新上传的文件写到这里）。只有 active 的可以；已经是默认时什么都不做。
func (s *Service) SetDefault(ctx context.Context, operatorID, id uuid.UUID) (*Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.forgetRows()
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		r, err := lockRow(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if r == nil {
			return errNotFound
		}
		if r.Status != statusActive {
			return httpx.Conflict(codeStorageNotActive, "只有启用状态的存储能设为默认")
		}
		if r.IsDefault {
			return nil
		}
		if asSource, _, err := migrationGuard(ctx, tx, id); err != nil {
			return err
		} else if asSource {
			return httpx.InvalidState("这个存储正在迁出，设为默认后新文件又会写回来；等迁移结束或先取消")
		}
		old, err := getDefaultRow(ctx, tx)
		if err != nil {
			return err
		}
		if old != nil {
			// FOR UPDATE（和写快照的 FOR KEY SHARE 冲突）：等正在往旧的默认存储写快照的上传、重扫提交；之后的写入在锁内
			// 看到它已经不是默认（409 storage_changed，客户端重试）。存储迁移靠这一点：源存储不是默认之后不会再有快照写进去。
			if _, err := lockRow(ctx, tx, old.ID, true); err != nil {
				return err
			}
			if err := setDefaultFlag(ctx, tx, old.ID, false); err != nil {
				return err
			}
			if err := audit.Write(ctx, tx, audit.Entry{OperatorID: audit.Operator(operatorID), TargetType: audit.TargetStorageProfile,
				TargetID: old.ID, Action: "unset_default",
				Detail: map[string]any{"before": map[string]any{"is_default": true}, "after": map[string]any{"is_default": false}}}); err != nil {
				return err
			}
		}
		if err := setDefaultFlag(ctx, tx, id, true); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OperatorID: audit.Operator(operatorID), TargetType: audit.TargetStorageProfile,
			TargetID: id, Action: "set_default",
			Detail: map[string]any{"before": map[string]any{"is_default": false}, "after": map[string]any{"is_default": true}}})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// TestNew 测试还没保存的配置。输入不合格 400；连接失败照样返回报告。
func (s *Service) TestNew(ctx context.Context, in ConnectionInput) (*s3.TestReport, error) {
	c, err := validateConnection(in)
	if err != nil {
		return nil, err
	}
	rep := s3.TestConnection(ctx, s3Config(c.row(), c.secretKey), c.pathPrefix)
	return &rep, nil
}

// TestSaved 测试已保存的配置；in 是编辑表单里还没保存的修改（只用连接相关的字段），不带 secret_key 时用保存的。
// 保存的解不开时结论是 secret_unreadable，不访问存储。
func (s *Service) TestSaved(ctx context.Context, id uuid.UUID, in UpdateInput) (*s3.TestReport, error) {
	c, err := validateUpdate(UpdateInput{Endpoint: in.Endpoint, PublicEndpoint: in.PublicEndpoint, Bucket: in.Bucket,
		Region: in.Region, PathPrefix: in.PathPrefix, AccessKey: in.AccessKey, SecretKey: in.SecretKey, ForcePathStyle: in.ForcePathStyle})
	if err != nil {
		return nil, err
	}
	cur, err := getRow(ctx, s.pool, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, errNotFound
	}
	p := c.apply(cur)
	secret := c.secretKey
	if secret == "" {
		if secret, err = openSecret(s.mk, id, cur.SecretKeyEnc); err != nil {
			return &s3.TestReport{Result: s3.ResultSecretUnreadable, Message: unreadableMessage(cur, err)}, nil
		}
	}
	cfg := s3Config(p, secret)
	rep := s3.TestConnection(ctx, cfg, p.PathPrefix)
	return &rep, nil
}

// s3Config 是一行存储配置的连接参数（secret 是解开的 secret_key）。
func s3Config(r *row, secret string) s3.Config {
	cfg := s3.Config{Endpoint: r.Endpoint, Bucket: r.Bucket, Region: r.Region, AccessKey: r.AccessKey,
		SecretKey: secret, ForcePathStyle: r.ForcePathStyle}
	if r.PublicEndpoint != nil {
		cfg.PublicEndpoint = *r.PublicEndpoint
	}
	return cfg
}

func unreadableMessage(r *row, err error) string {
	return fmt.Sprintf("存储“%s”保存的 secret_key 解不开：%v。请恢复原来的 MASTER_KEY，或在存储配置里重新填写 secret_key",
		r.ProfileName, err)
}

// errSecretUnreadable 是 500 `secret_unreadable`（同时是 ErrSecretUnreadable）。
func errSecretUnreadable(r *row, err error) error {
	return httpx.NewError(http.StatusInternalServerError, codeSecretUnreadable, unreadableMessage(r, err)).Tagged(ErrSecretUnreadable)
}
