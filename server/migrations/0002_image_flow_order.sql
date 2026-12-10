-- 处理流程的先后（M26-2，用户 2026-12-10）：操作栏上流程按钮的先后，在"管理流程…"里拖动排；列表按它排。
--
-- 现有的行按原来列表的先后（预置的在前，其余按建的先后）给 1、2、3……；新建的排最后（max + 1，见 internal/imageflow）。
-- 排序（PUT image-flows/order）把未删除的按给的先后改成 1..n；已删除的保留原来的值（不参与排序）。

ALTER TABLE image_flows ADD COLUMN sort_no int;         -- 先后：小的在前；相同时按建的先后
UPDATE image_flows f SET sort_no = o.n
FROM (SELECT id, row_number() OVER (ORDER BY is_preset DESC, created_at, id) AS n FROM image_flows) o
WHERE f.id = o.id;
ALTER TABLE image_flows ALTER COLUMN sort_no SET NOT NULL;
