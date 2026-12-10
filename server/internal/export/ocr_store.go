package export

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"doclite/imaging/ocr"
	"doclite/server/internal/export/bundle"
	"doclite/server/internal/platform/db"
)

// ocr_results 的读写（双层 PDF 的识别结果，按内容 sha256 和识别版本存；表的说明见 migrations/0003_ocr_results.sql）。
// 只有导出用这张表。

// ocrLine 是 ocr_results.lines 里的一行（docs/design-models-ocr.md 6.5）。
type ocrLine struct {
	Q        [8]float64 `json:"q"`           // 四个角：x0,y0,…,x3,y3（沿阅读方向的左上、右上、右下、左下）
	T        string     `json:"t"`           // 文字
	S        int        `json:"s"`           // 把握 × 100
	C        []int      `json:"c"`           // 每个字的边界（千分位，字数 + 1 个）
	Vertical bool       `json:"v,omitempty"` // 竖排
}

// ocrRecord 是要存的一页结果。
type ocrRecord struct {
	SHA256   [32]byte
	Engine   string
	Status   bundle.TextStatus
	Result   *ocr.Result // 有字、没字时
	Error    string      // 识别失败时
	Duration time.Duration
}

// round1 保留一位小数（像素）。
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// linesOf 是识别结果写进 lines 的样子。
func linesOf(res *ocr.Result) []ocrLine {
	out := make([]ocrLine, 0, len(res.Lines))
	for _, l := range res.Lines {
		var q [8]float64
		for i, p := range l.Quad {
			q[2*i], q[2*i+1] = round1(p[0]), round1(p[1])
		}
		out = append(out, ocrLine{Q: q, T: l.Text, S: int(math.Round(l.Score * 100)), C: l.Bounds, Vertical: l.Vertical})
	}
	return out
}

// saveOCR 存一页的结果：没有就插入；已经有的只在原来是识别失败时覆盖（有字、没字的不动：同一版本认出来的一样）。
func saveOCR(ctx context.Context, q db.Querier, r *ocrRecord) error {
	var (
		width, height, rotation *int
		lines                   []byte
		mean                    *float64
		lineCount, charCount    int
		errMsg                  *string
	)
	if r.Result != nil {
		res := r.Result
		width, height, rotation = &res.Width, &res.Height, &res.Rotation
		var err error
		if lines, err = json.Marshal(linesOf(res)); err != nil {
			return err
		}
		lineCount, charCount = len(res.Lines), res.Chars()
		if charCount > 0 {
			m := res.MeanScore()
			mean = &m
		}
	} else {
		errMsg = &r.Error
	}
	_, err := q.Exec(ctx, `INSERT INTO ocr_results (content_sha256, ocr_engine, status, width_px, height_px, rotation, line_count,
  char_count, mean_score, lines, error_message, duration_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (content_sha256, ocr_engine) DO UPDATE SET status = EXCLUDED.status, width_px = EXCLUDED.width_px,
  height_px = EXCLUDED.height_px, rotation = EXCLUDED.rotation, line_count = EXCLUDED.line_count,
  char_count = EXCLUDED.char_count, mean_score = EXCLUDED.mean_score, lines = EXCLUDED.lines,
  error_message = EXCLUDED.error_message, duration_ms = EXCLUDED.duration_ms, created_at = now()
WHERE ocr_results.status = 'failed'`,
		r.SHA256[:], r.Engine, string(r.Status), width, height, rotation, lineCount, charCount, mean, nullJSON(lines), errMsg,
		r.Duration.Milliseconds())
	return err
}

func nullJSON(b []byte) any {
	if b == nil {
		return nil
	}
	return string(b)
}

// ocrKnown 是这些内容里在这个识别版本下已经有结果的：有字、没字，或者 since（导出任务建的时间）之后存的识别失败（这次导出
// 不重认，下一次导出再认）。
func ocrKnown(ctx context.Context, q db.Querier, engine string, shas [][]byte, since time.Time) (map[[32]byte]bool, error) {
	rows, err := q.Query(ctx, `SELECT content_sha256 FROM ocr_results
WHERE ocr_engine = $1 AND content_sha256 = ANY($2) AND (status <> 'failed' OR created_at >= $3)`, engine, shas, since)
	if err != nil {
		return nil, err
	}
	shaRows, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		return nil, err
	}
	known := map[[32]byte]bool{}
	for _, b := range shaRows {
		known[[32]byte(b)] = true
	}
	return known, nil
}

// ocrPageText 是一页存着的结果换成文字层（没有时 ok 为 false）。
func ocrPageText(ctx context.Context, q db.Querier, sha [32]byte, engine string) (pt bundle.PageText, ok bool, err error) {
	var status string
	var width, height *int
	var raw []byte
	err = q.QueryRow(ctx, `SELECT status, width_px, height_px, lines FROM ocr_results WHERE content_sha256 = $1 AND ocr_engine = $2`,
		sha[:], engine).Scan(&status, &width, &height, &raw)
	if db.IsNoRows(err) {
		return pt, false, nil
	}
	if err != nil {
		return pt, false, err
	}
	pt.Status = bundle.TextStatus(status)
	if pt.Status == bundle.TextFailed {
		return pt, true, nil
	}
	var lines []ocrLine
	if err := json.Unmarshal(raw, &lines); err != nil {
		return pt, false, err
	}
	pt.Width, pt.Height = *width, *height
	for _, l := range lines {
		var quad [4][2]float64
		for i := range quad {
			quad[i] = [2]float64{l.Q[2*i], l.Q[2*i+1]}
		}
		pt.Lines = append(pt.Lines, bundle.TextLine{Quad: quad, Text: l.T, Bounds: l.C})
	}
	return pt, true, nil
}

// statusOf 是识别结果的状态：有字（至少一个不是空白的字）或没字。
func statusOf(res *ocr.Result) bundle.TextStatus {
	for _, l := range res.Lines {
		if strings.TrimSpace(l.Text) != "" {
			return bundle.TextOK
		}
	}
	return bundle.TextEmpty
}
