package imagecache

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"

	"doclite/client/internal/tiles"
)

// 比两版的差异（internal/editsvc 的 versions.go）时，整张解码超过内存预算的大图用切块里合适的一层：不用整张解码，只读那一层
// 的块拼成灰度。

// WithTileLevel 取一个快照切好的块（没切过的先切，同提前切块；切不了按切块的错误）里宽高都不小于 minW×minH 的最小一层（都小于时用
// 最高一级，原尺寸），拼成灰度（w×h，转正后）交给 use：use 在占着内存预算时调用（这一层的像素和读块的临时数据），之后 pix 归 use。
// 不在来源记录里（或没有原图地址）时 ok 为 false；ctx 先取消时返回它的错误。错误同 [Service.FetchOriginal]（*OriginalError）。
func (s *Service) WithTileLevel(ctx context.Context, fileID, snapshotID string, minW, minH int,
	use func(w, h int, pix []byte)) (ok bool, err error) {
	fid, ok1 := normUUID(fileID)
	sid, ok2 := normUUID(snapshotID)
	if !ok1 || !ok2 {
		return false, nil
	}
	src, found := s.lookup(fid, sid)
	if !found || src.OriginalURL == "" {
		return false, nil
	}
	meta, dir, _, herr := s.tiler.ensure(ctx, src)
	if herr != nil {
		return true, &OriginalError{Status: herr.status, Code: herr.code, Message: herr.message}
	}
	if meta == nil {
		return true, ctx.Err()
	}
	level := meta.MaxLevel
	for l := 0; l <= meta.MaxLevel; l++ {
		if w, h := tiles.LevelSize(meta.Width, meta.Height, meta.MaxLevel, l); w >= minW && h >= minH {
			level = l
			break
		}
	}
	w, h := tiles.LevelSize(meta.Width, meta.Height, meta.MaxLevel, level)
	// 这一层的灰度 + 读一块的临时数据（解出来的块、换成灰度），×2 是 Go 回收的余量。
	need := 2*int64(w)*int64(h) + 16<<20
	if limit := s.memory.Limit(); need > limit {
		return true, &OriginalError{Status: http.StatusUnprocessableEntity, Code: "too_large",
			Message: "原图太大，切块的一层约要 " + mb(need) + "，超过客户端的内存上限 " + mb(limit)}
	}
	if err := s.memory.Acquire(ctx, need); err != nil {
		return true, err
	}
	defer s.memory.Release(need)
	canvas := levelCanvas{pix: make([]byte, w*h), w: w, h: h}
	cols, rows := tiles.Grid(w, h)
	for ty := 0; ty < rows; ty++ {
		for tx := 0; tx < cols; tx++ {
			if ctx.Err() != nil {
				return true, ctx.Err()
			}
			if err := readTile(tileFile(dir, level, tx, ty, meta.Format), meta.Format, canvas, tx, ty); err != nil {
				return true, &OriginalError{Status: http.StatusInternalServerError, Code: "io", Message: "读不了切好的块：" + err.Error()}
			}
		}
	}
	use(w, h, canvas.pix)
	return true, nil
}

// levelCanvas 是拼一层用的灰度画布（w×h）。
type levelCanvas struct {
	pix  []byte
	w, h int
}

// readTile 读一块（format 是 jpg 或 png），按亮度写进画布里它的位置（第 tx 列第 ty 行；块和相邻的块各重叠 1 像素，重叠的照写）。
func readTile(path, format string, c levelCanvas, tx, ty int) error {
	pix, w, h := c.pix, c.w, c.h
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var img image.Image
	if format == "png" {
		img, err = png.Decode(f)
	} else {
		img, err = jpeg.Decode(f)
	}
	if err != nil {
		return err
	}
	x0, x1 := tiles.TileSpan(tx, w)
	y0, y1 := tiles.TileSpan(ty, h)
	b := img.Bounds()
	if b.Dx() != x1-x0 || b.Dy() != y1-y0 {
		return os.ErrInvalid
	}
	for y := 0; y < b.Dy(); y++ {
		row := pix[(y0+y)*w+x0 : (y0+y)*w+x1]
		switch m := img.(type) {
		case *image.YCbCr: // 彩色、灰度的 JPEG：Y 就是亮度
			copy(row, m.Y[y*m.YStride:y*m.YStride+len(row)])
		case *image.Gray:
			copy(row, m.Pix[y*m.Stride:y*m.Stride+len(row)])
		default:
			for x := range row {
				row[x] = color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray).Y
			}
		}
	}
	return nil
}
