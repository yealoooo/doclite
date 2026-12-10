-- 双层 PDF 的识别结果不再存库（用户 2026-12-10）：改成缓存在 server 本机磁盘（TMP_DIR/ocr-cache，上限 OCR_CACHE_MB，默认 500 MB，
-- 只留最近用到的；见 internal/export/ocr_cache.go、docs/design-models-ocr.md 6.5）。重复导出的不多，缓存丢了只是下次重认。
-- 0003 建的 ocr_results 删掉（里面只有识别结果，没有别处引用）。

DROP TABLE ocr_results;
