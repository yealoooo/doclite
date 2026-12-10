-- 双层 PDF 的识别结果（M27-2，用户 2026-12-10；requirements 5.11"双层 PDF"、5.14，docs/design-models-ocr.md 6.5）。
--
-- 0001 预留的 ocr_results 从没写过数据，不够用（没有状态、尺寸，行框放 S3），删掉重建：行框和文字放数据库。
-- 只在导出双层 PDF 时写（internal/export）：逐页按（内容 sha256，识别版本）查，没有才识别、存下；同样内容的页以后再导出不重认。
-- 识别失败的也存一行（原因给排查用），下一次导出时重认、成功了覆盖它；有字、没字的不覆盖。删文件不动这里（别的文件可能是同样的内容）。

DROP TABLE ocr_results;

CREATE TABLE ocr_results (                              -- 文字识别结果：按内容和识别版本存，同样内容只识别一次
  content_sha256 bytea NOT NULL,                        -- 页的内容（file_snapshots.content_sha256）
  ocr_engine     text NOT NULL,                         -- 识别版本（imaging/ocr 的 Engine.Version，如 'pp-ocrv6-medium/1'）：换模型、改算法就变，别的版本的结果不用
  status         text NOT NULL CHECK (status IN ('text','empty','failed')),  -- 有字 / 没字 / 识别失败
  width_px       int,                                   -- 坐标系：存着的图按 EXIF 转正后的全尺寸（同参数里的 seals）；失败时为空
  height_px      int,
  rotation       smallint CHECK (rotation IN (0,90,180,270)),  -- 内容要顺时针转多少度才正（识别前临时转正，存着的图不动）
  line_count     int NOT NULL DEFAULT 0,
  char_count     int NOT NULL DEFAULT 0,
  mean_score     real,                                  -- 行把握按字数加权的平均（0～1；没字时为空）
  lines          jsonb,                                 -- 按阅读顺序：[{"q":[x0,y0,x1,y1,x2,y2,x3,y3],"t":"文字","s":98,"c":[0,83,…,1000],"v":true}]
                                                        -- q 是行的四个角（沿阅读方向的左上、右上、右下、左下，像素，一位小数）；s 是把握 × 100；
                                                        -- c 是每个字沿 q0→q1 方向的边界（千分位，字数 + 1 个）；v 是竖排（只在 true 时写）
  error_message  text,                                  -- 识别失败的原因（status = failed）
  duration_ms    int,                                   -- 识别这一页用了多久（含排队等内存）
  created_at     timestamptz NOT NULL DEFAULT now(),    -- 识别的时间（失败后重认成功的是重认的时间）
  PRIMARY KEY (content_sha256, ocr_engine),
  CHECK (status = 'failed' OR (width_px > 0 AND height_px > 0 AND rotation IS NOT NULL AND lines IS NOT NULL))
);
