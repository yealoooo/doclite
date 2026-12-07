-- M20-1a：处理流程（requirements 5.14"处理流程"，用户 2026-12-08）。新表 image_flows、预置的"清理背景"、菜单"管理处理流程"。

CREATE TABLE image_flows (                              -- 处理流程：把图像处理里的一串操作组合起来、起个名字（全局一份，不分项目）
  id          uuid PRIMARY KEY,
  flow_name   text NOT NULL,                            -- 1～30 个字符（去首尾空白），未删除的不重名
  steps       jsonb NOT NULL CHECK (jsonb_typeof(steps) = 'array'),  -- 操作列表（5.12 的操作 / BRIDGE.md 的 Op），1～20 步，同一种只一步；
                                                        -- 校正几步按这里的先后合成。存的是校验过的原样（server 不改写）
  show_button boolean NOT NULL DEFAULT true,            -- 显示为操作栏上的按钮
  is_preset   boolean NOT NULL DEFAULT false,           -- 预置的（"清理背景"）：能改、能不显示，不能删
  created_by  uuid REFERENCES users(id),                -- NULL 表示系统（迁移写入的预置流程）
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),                -- 最后改的人；没改过为 NULL
  updated_at  timestamptz NOT NULL DEFAULT now(),       -- 版本：PATCH 的 expected_updated_at 原样传回它
  deleted_at  timestamptz                               -- 软删除
);
CREATE UNIQUE INDEX ux_image_flows_name ON image_flows (flow_name) WHERE deleted_at IS NULL;

-- 预置的"清理背景"，步骤同 5.12 的清理背景。
INSERT INTO image_flows (id, flow_name, steps, show_button, is_preset) VALUES
  ('019afc00-0000-7000-8000-000000000001', '清理背景',
   '[{"type":"orient"},{"type":"deskew"},{"type":"crop_auto","mode":"cut"},{"type":"holes"},{"type":"spine"},{"type":"despeckle","level":"medium"},{"type":"whiten","level":"medium"}]',
   true, true);

-- 菜单"管理处理流程"：挂在"图像处理"下、没有路由（不进导航，只在角色的菜单勾选里出现），排在 image（35）之后。
-- 默认只给 admin（admin 的菜单是全部菜单，迁移新增菜单要同时给它）。
INSERT INTO menus (menu_code, parent_code, menu_name, menu_type, route_path, sort_no) VALUES
  ('image.flows', 'image', '管理处理流程', 'menu', NULL, 36);

INSERT INTO role_menus (role_id, menu_code)
SELECT id, 'image.flows' FROM roles WHERE is_builtin AND role_code = 'admin';
