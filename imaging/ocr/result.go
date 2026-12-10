package ocr

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Result 是一页的识别结果（存表、写双层 PDF 用：docs/design-models-ocr.md 6.5、6.7）。
type Result struct {
	// Engine 是识别的版本号（[Engine.Version]）。
	Engine string
	// Width、Height 是坐标系：给的图（存着的图按 EXIF 转正后的全尺寸）的宽高。
	Width, Height int
	// Rotation 是内容要顺时针转多少度才正（0、90、180、270）。
	Rotation int
	// RotationBy 是方向怎么定的：[ByModel]（方向模型有把握）、[ByFallback]（模型没把握或没有，几个方向各认几行比出来的）、
	// [ByNone]（没有字，没测）。
	RotationBy string
	// Lines 按阅读顺序（转正后先上后左）。没有字时是空的。
	Lines []Line
	// Timing 是各阶段的耗时（日志、实测用）。
	Timing Timing
}

// [Result.RotationBy] 的值。
const (
	ByModel    = "model"
	ByFallback = "fallback"
	ByNone     = "none"
)

// Line 是一行字。
type Line struct {
	// Quad 是行的四个角，沿阅读方向排：左上、右上、右下、左下（转正后看；竖排的行是从上往下读，Quad[0]→Quad[1] 朝下）；
	// 坐标是给的图的像素（可以带小数，在图里）。
	Quad [4][2]float64
	// Text 是认出的字（每个 rune 一个字）。
	Text string
	// Score 是行的把握（0～1，各字的概率的平均）。
	Score float64
	// Bounds 是每个字沿行方向（Quad[0]→Quad[1]）的边界，千分位（0～1000，不减），字数 + 1 个：第 i 个字在 Bounds[i]～Bounds[i+1]。
	// 从 CTC 的时间步估出来的（同 PaddleX 的做法）。
	Bounds []int
	// Vertical：竖排的行（裁出来转 90° 认的）。
	Vertical bool
}

// Timing 是一页各阶段的耗时。
type Timing struct {
	Prepare   time.Duration // 缩小、方向、找章、去章
	Detect    time.Duration // 检测（含前后处理）
	Recognize time.Duration // 裁行、识别、解码（含方向兜底多认的几行）
	Total     time.Duration
}

// Text 是整页的字：按阅读顺序，行之间换行。
func (r *Result) Text() string {
	var b strings.Builder
	for i, l := range r.Lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l.Text)
	}
	return b.String()
}

// Chars 是字数。
func (r *Result) Chars() int {
	n := 0
	for _, l := range r.Lines {
		n += utf8.RuneCountInString(l.Text)
	}
	return n
}

// MeanScore 是行把握按字数加权的平均（没有字时是 0）。
func (r *Result) MeanScore() float64 {
	var sum float64
	n := 0
	for _, l := range r.Lines {
		k := utf8.RuneCountInString(l.Text)
		sum += l.Score * float64(k)
		n += k
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}
