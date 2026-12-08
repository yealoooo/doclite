-- M20-2a：文件夹自动处理（requirements 5.14"文件夹自动处理"，用户 2026-12-08）。新表 folder_image_flows（文件夹的设置）、
-- image_flow_runs（每次按流程处理一页的记录）。后台任务 image_flow 用现有的 background_jobs（payload {run_id}），不改表，只加一个索引。

CREATE TABLE folder_image_flows (                       -- 文件夹自动处理的设置：上传、重扫进这个文件夹（含下级）的页按哪个流程处理
  folder_id      uuid PRIMARY KEY,
  project_id     uuid NOT NULL REFERENCES projects(id),
  image_flow_id  uuid REFERENCES image_flows(id),       -- NULL 表示明确不自动处理；没有行 = 跟上级，根文件夹没有行 = 不自动处理。
                                                        -- 生效的 = 自己或最近的有行的上级（按 path_code 的前缀）；在用的流程不能删
  updated_by     uuid NOT NULL REFERENCES users(id),    -- 最后改的人
  updated_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (folder_id, project_id) REFERENCES folders (id, project_id)   -- 文件夹必须在这个项目
);
CREATE INDEX ix_folder_image_flows_project ON folder_image_flows (project_id);
CREATE INDEX ix_folder_image_flows_flow    ON folder_image_flows (image_flow_id) WHERE image_flow_id IS NOT NULL;  -- 删流程时查在用的、folder_count

CREATE TABLE image_flow_runs (                          -- 按流程处理一页的记录：上传、重扫入库时记一行（queued），后台任务 image_flow 做完改状态
  id                 uuid PRIMARY KEY,
  project_id         uuid NOT NULL REFERENCES projects(id),
  folder_id          uuid NOT NULL,                      -- 入库时页所在的文件夹（之后移动了不改；看结果按页现在所在的文件夹）
  file_id            uuid NOT NULL REFERENCES files(id),
  image_flow_id      uuid NOT NULL REFERENCES image_flows(id),
  flow_name          text NOT NULL,                      -- 入库时流程的名字（之后改名、删除不影响）
  source_snapshot_id uuid NOT NULL REFERENCES file_snapshots(id),  -- 触发的那一版（上传的 v1、重扫的新版本）
  source_version_no  int  NOT NULL,
  result_snapshot_id uuid REFERENCES file_snapshots(id), -- 处理后存的新版本（edit 快照）；只有 done 有
  status             text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','done','unchanged','skipped','failed')),
                                                        -- 排队 / 存了新版本 / 不用处理（一步都没做成、参数也没变）/ 跳过（原因见 reason）/ 失败
  missing            jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(missing) = 'array'),
                                                        -- 没做的步骤：[{type, status, reason?}]，status 是 nothing / not_applicable / unavailable
  reason             text,                               -- 跳过、失败的原因（给人看）
  created_at         timestamptz NOT NULL DEFAULT now(),
  finished_at        timestamptz,                        -- 不再是 queued 的时刻
  FOREIGN KEY (folder_id, project_id) REFERENCES folders (id, project_id),
  CHECK ((status = 'done') = (result_snapshot_id IS NOT NULL)),
  CHECK ((status = 'queued') = (finished_at IS NULL))
);
CREATE INDEX ix_image_flow_runs_file ON image_flow_runs (file_id, id DESC);   -- 每页最近的一条（看结果按文件夹里的页逐个取）

-- image_flow 每页留一行任务（永久保留）：启动时找 running 的、按种类找没做完的不用扫全表。
CREATE INDEX ix_background_jobs_active ON background_jobs (job_type) WHERE status IN ('queued', 'running');
