package apitest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 执行器的兜底（M5-2 审查第 1 轮）：改状态写库失败后重启时收尾、真的走分片上传。

// failSettles 让 background_jobs 从 running 改成别的状态都失败（模拟执行器改状态时写库出错），挡下的次数记在序列里
// （序列不随事务回滚，见 settleFailures）；返回删掉触发器的函数。
func failSettles(e *Env) func() {
	e.t.Helper()
	e.Exec(`CREATE SEQUENCE IF NOT EXISTS test_settle_failures`)
	e.Exec(`CREATE OR REPLACE FUNCTION test_fail_settle() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'running' AND NEW.status <> 'running' THEN
    PERFORM nextval('test_settle_failures');
    RAISE EXCEPTION 'test: settle fails';
  END IF;
  RETURN NEW;
END $$`)
	e.Exec(`CREATE TRIGGER test_fail_settle BEFORE UPDATE ON background_jobs FOR EACH ROW EXECUTE FUNCTION test_fail_settle()`)
	return func() { e.Exec(`DROP TRIGGER IF EXISTS test_fail_settle ON background_jobs`) }
}

// settleFailures 是 failSettles 挡下了几次改状态。
func settleFailures(e *Env) int64 {
	e.t.Helper()
	return QueryValue[int64](e, `SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM test_settle_failures`)
}

// TestExportSettleFailure：执行器改状态写库失败时 job 留在 running（单服务器版不做周期回收）；重启时收尾——取消的变成
// canceled（cleaning_up 变成 false，到期清理接着清），没取消的放回队列（算一次尝试）再执行完。
func TestExportSettleFailure(t *testing.T) {
	t.Parallel()
	e := newExportEnv(t, "EXO", withProxy)
	body := e.exportReady("一", 6)
	e.start()

	// 1. 取消后收尾写库失败：一直 cleaning_up。
	e.proxy.delay.Store(int64(300 * time.Millisecond))
	t1 := e.createTask(body)
	e.waitTask(t1.ID, 10*time.Second, "开始执行", func(t exportTask) bool { return t.Status == "running" })
	restore := failSettles(e.Env)
	c := Decode[exportTask](e.mgr.Post("/api/export-tasks/"+t1.ID.String()+"/cancel", nil).Expect(http.StatusOK))
	if !c.CleaningUp {
		t.Fatalf("取消执行中的：%+v", c)
	}

	// 2. 完成时写库失败：放回队列也失败，job、任务都停在 running。
	e.proxy.delay.Store(0)
	t2 := e.createTask(body)
	e.waitTask(t2.ID, 10*time.Second, "开始执行", func(t exportTask) bool { return t.Status == "running" })
	// 挡下的改状态共 3 次：t1 取消后收尾一次；t2 完成时记 done 一次、放回队列一次。
	if !eventually(t, 10*time.Second, func() bool { return settleFailures(e.Env) >= 3 }) {
		t.Fatalf("10 秒内改状态只被挡下 %d 次", settleFailures(e.Env))
	}
	e.stop()
	if tk := e.task(t1.ID); !tk.CleaningUp {
		t.Fatalf("改状态失败时应一直是 cleaning_up：%+v", tk)
	}
	if tk := e.task(t2.ID); tk.Status != "running" || tk.Attempts != 1 {
		t.Fatalf("写库失败时应停在 running：%+v", tk)
	}
	for _, id := range []uuid.UUID{t1.ID, t2.ID} {
		if st, _, _ := e.jobOf(id); st != "running" {
			t.Fatalf("job：%s", st)
		}
	}

	// 3. 写库恢复后重启：取消的收尾，没取消的再执行一次。
	restore()
	e.start()
	e.waitTask(t1.ID, 5*time.Second, "清理完", func(t exportTask) bool { return !t.CleaningUp })
	if st, _, _ := e.jobOf(t1.ID); st != "canceled" {
		t.Fatalf("重启后 job：%s", st)
	}
	if n, err := e.App.Exports.Cleanup(context.Background()); err != nil || n > 1 {
		t.Errorf("收尾后到期清理：%d %v", n, err)
	}
	if n := QueryValue[int](e.Env, `SELECT count(*) FROM export_tasks WHERE id = $1 AND output_key IS NOT NULL`, t1.ID); n != 0 {
		t.Errorf("收尾后到期清理应清空导出物")
	}
	t2 = e.waitDone(t2.ID)
	if t2.Attempts != 2 {
		t.Errorf("重启后再执行一次：%+v", t2)
	}
	if n := QueryValue[int](e.Env, `SELECT count(*) FROM file_logs WHERE action = 'export'`); n != 6 {
		t.Errorf("export 日志 %d 条（第 1 次的事务回滚了，只有第 2 次的 6 条）", n)
	}
}

// TestExportMultipart：导出物真的走分片上传（测试把每片调到 S3 允许的最小 5 MiB，导出约 11 MB）：正常完成时下载的
// zip 完整；取消：排队中的任务和 job 一起取消；执行中的任务立即取消、cleaning_up 直到执行器中止分片上传，之后 job
// 也是 canceled，既没有对象，也没有没完成的分片上传；已取消的再取消 409；到期清理清空取消留下的 output_key。
func TestExportMultipart(t *testing.T) {
	t.Parallel()
	e := newExportEnv(t, "EXP2", withProxy, func(o *exportOpts) { o.partSize = 5 << 20 })
	var ids []uuid.UUID
	sha := map[uuid.UUID]string{}
	samples := []string{"jpeg-rgb.jpg", "jpeg-gray.jpg", "tiff-lzw-rgb.tif", "tiff-none-gray8.tif"}
	for i := range 16 {
		name := samples[i%len(samples)]
		data := unique(sampleBytes(t, name), "EXP2-"+strconv.Itoa(i))
		name = strconv.Itoa(i) + "-" + name
		f := Decode[ingestResponse](e.scan.Upload(e.box.ID, name, data, nil).Expect(http.StatusCreated))
		sum := sha256.Sum256(data)
		sha[f.FileID] = hex.EncodeToString(sum[:])
		ids = append(ids, f.FileID)
	}
	e.assign(e.rv1ID, ids...)
	for _, id := range ids {
		approve(e.rv1, id).Expect(http.StatusOK)
	}
	it := e.lockedItem(e.org.ID, "大件", ids...)
	body := map[string]any{"scope_type": "item", "scope_ids": []uuid.UUID{it.ID}, "export_format": "images"}

	// 0. 排队中取消（执行器还没启动）：任务和 job 一起 canceled，再取消 409。
	q := e.createTask(body)
	c := Decode[exportTask](e.mgr.Post("/api/export-tasks/"+q.ID.String()+"/cancel", nil).Expect(http.StatusOK))
	if c.Status != "canceled" || c.CleaningUp || c.FinishedAt == nil {
		t.Fatalf("取消排队中的：%+v", c)
	}
	if st, _, _ := e.jobOf(q.ID); st != "canceled" {
		t.Fatalf("job：%s", st)
	}
	e.mgr.Post("/api/export-tasks/"+q.ID.String()+"/cancel", nil).ExpectError(http.StatusConflict, "invalid_state")
	e.start()

	// 1. 正常完成：分了几片，下载的 zip 里每页的 sha256 都对。
	t1 := e.waitDone(e.createTask(body).ID)
	if n := e.proxy.parts.Load(); n < 3 || *t1.OutputSize < 10<<20 {
		t.Fatalf("应分片上传（每片 5 MiB），实际 %d 片、%d 字节", n, *t1.OutputSize)
	}
	dl := Decode[downloadInfo](e.mgr.Get("/api/export-tasks/" + t1.ID.String() + "/download").Expect(http.StatusOK))
	st, _, data := fetch(t, dl.URL)
	if st != http.StatusOK || int64(len(data)) != dl.Size || dl.Size != *t1.OutputSize {
		t.Fatalf("下载：%d，%d 字节，记的是 %d", st, len(data), dl.Size)
	}
	entries, _ := zipEntries(t, data)
	for _, r := range e.files(t1.ID, 500) {
		ext := map[string]string{"image/jpeg": "jpg", "image/tiff": "tif"}[r.MimeType]
		sum := sha256.Sum256(entries[fmt.Sprintf("%s/%04d.%s", str(r.ArchiveNo), r.PageNo, ext)])
		if hex.EncodeToString(sum[:]) != sha[r.FileID] {
			t.Errorf("第 %d 页的 sha256 不对", r.PageNo)
		}
	}

	// 2. 执行中取消：分片上传已经开始（S3 里能看到没完成的分片上传）→ 取消 → 中止，不留对象、不留分片上传。
	pending := func() []string {
		t.Helper()
		keys, err := S3Client(t).PendingUploads(context.Background(), e.prefix+"exports/")
		if err != nil {
			t.Fatal(err)
		}
		return keys
	}
	e.proxy.delay.Store(int64(200 * time.Millisecond))
	t2 := e.createTask(body)
	if !eventually(t, 15*time.Second, func() bool { return len(pending()) > 0 }) {
		t.Fatal("15 秒内没看到进行中的分片上传")
	}
	if keys := pending(); len(keys) != 1 || !strings.Contains(keys[0], t2.ID.String()) {
		t.Fatalf("进行中的分片上传：%v", keys)
	}
	c = Decode[exportTask](e.mgr.Post("/api/export-tasks/"+t2.ID.String()+"/cancel", nil).Expect(http.StatusOK))
	if c.Status != "canceled" || !c.CleaningUp {
		t.Fatalf("取消执行中的：%+v", c)
	}
	e.mgr.Post("/api/export-tasks/"+t2.ID.String()+"/cancel", nil).ExpectError(http.StatusConflict, "invalid_state")
	done := e.waitTask(t2.ID, 10*time.Second, "清理完", func(t exportTask) bool { return !t.CleaningUp })
	if st, _, _ := e.jobOf(t2.ID); st != "canceled" || done.Status != "canceled" || done.OutputSize != nil {
		t.Fatalf("清理完：job %s，任务 %+v", st, done)
	}
	if keys := pending(); len(keys) != 0 {
		t.Errorf("取消后不应留下没完成的分片上传：%v", keys)
	}
	for _, k := range e.exportObjects() {
		if strings.Contains(k, t2.ID.String()) {
			t.Errorf("取消后不应留下导出物：%s", k)
		}
	}
	if n := QueryValue[int](e.Env, `SELECT count(*) FROM file_logs WHERE action = 'export' AND detail->>'export_task_id' = $1`,
		t2.ID.String()); n != 0 {
		t.Errorf("取消的导出不该写 export 日志：%d", n)
	}
	if n := len(e.audits("export_task", "cancel")); n != 2 {
		t.Errorf("取消审计 %d 条", n)
	}
	// 排队中取消的不会被执行。
	if tk := e.task(q.ID); tk.Status != "canceled" || tk.Attempts != 0 {
		t.Errorf("排队中取消的任务：%+v", tk)
	}
	// 到期清理：canceled 留下的 output_key（取消前已经记下的话；对象已经没了）清空。
	if n, err := e.App.Exports.Cleanup(context.Background()); err != nil || n > 1 {
		t.Errorf("清理取消的任务：%d %v", n, err)
	}
	if n := QueryValue[int](e.Env, `SELECT count(*) FROM export_tasks WHERE status = 'canceled'
  AND (output_key IS NOT NULL OR storage_profile_id IS NOT NULL)`); n != 0 {
		t.Errorf("取消的任务应清空导出物：%d", n)
	}
}
