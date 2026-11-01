-- M12-1：菜单"图像处理"（修图，requirements 5.12，用户 2026-10-30、11-01）。只加数据，不改表。
--
-- 排在扫描上传（30）之后。5 个内置角色都给（谁能修不限制）；admin 的菜单是全部菜单，迁移新增菜单要同时给它。
INSERT INTO menus (menu_code, parent_code, menu_name, menu_type, route_path, sort_no) VALUES
  ('image', NULL, '图像处理', 'menu', '/image', 35);

INSERT INTO role_menus (role_id, menu_code)
SELECT id, 'image' FROM roles WHERE is_builtin AND role_code IN ('admin', 'manager', 'scanner', 'reviewer', 'cataloger');
