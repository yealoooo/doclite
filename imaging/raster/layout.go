package raster

// 版面检测器的约定（引擎 imageedit 的 LayoutDetector）：调用方给的检测器（服务端是 imaging/layout 的版面模型，客户端带会话调
// 服务端的检测接口）在给它的图上找印章、照片，框是那张图的像素。引擎再换回原图的坐标（imageedit 的 FindResult）。

// LayoutWant 是要找哪几样。
type LayoutWant struct {
	Seals  bool // 印章（印章增强、文字增强用）
	Photos bool // 照片（背景白化、去噪点用；二值化在框里用误差扩散的点）
}

// LayoutFound 是检测器的结果：问了的每样各一个，没问的是零值。
type LayoutFound struct {
	Seals, Photos FoundSet
}

// FoundSet 是一样东西的检测结果：测了时 OK 为 true（没有时没有框）；测不了（模型用不了、连不上服务端……）时 OK 为 false，
// Reason 是给人看的原因（中文、不带路径）。
type FoundSet struct {
	OK     bool
	Reason string
	Boxes  []FoundBox
}

// FoundBox 是检测器找到的一个框（印章或照片）：框（给它的图的像素，可以带小数）和分数（越大越像，只用来取前几个）。
type FoundBox struct {
	X, Y, W, H float64
	Score      float64
}
