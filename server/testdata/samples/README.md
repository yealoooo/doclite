# 测试样本

常见扫描格式的真实图片文件（都能正常解码），server 的 API 测试（上传、多页 TIFF 拒绝）和导出测试（`internal/export/bundle`：原样嵌入、转换）用。下表是 `imagehdr.Parse` 应有的结果：读文件头的代码在共用模块 `imaging/imagehdr`（M19-2 起 server 也用它，server 原来的 `internal/platform/imagehdr` 删掉了），它的单元测试读 `imaging/testdata/samples`（这个目录的副本，表格一样）逐个核对。

三个模块代码上互不依赖（M7-5），各带各的样本：`imaging/testdata/samples`、`client/testdata/samples` 是这个目录的完整副本（不含 `scans/`；imagehdr、封面、解码测试用，表格一样），`web/scripts/samples` 是截图脚本要的几个（`web/scripts/lib/upload-samples.mjs` 读）。

内容是合成的 A4 页面（页码、标题、模拟文字行、纸张噪点，左上角有一块深色"方向块"），彩色页另有蓝色页眉、黄色高亮和红色印章。

## 清单

宽×高是**转正后**的（方向 5–8 时和文件里存的交换）；DPI 四舍五入；颜色是 `file_snapshots.color_mode` 的取值；"结果"是 `imagehdr.Parse` 应有的结果。

| 文件 | 格式 | 宽×高 | DPI | 颜色 | 方向 | 结果 | 说明 |
|---|---|---|---|---|---|---|---|
| `jpeg-rgb.jpg` | JPEG | 2480×3508 | 300 | color | 1 | 通过 | 基线 JPEG，彩色（YCbCr），JFIF 写 DPI；A4 300 DPI 的正常扫描件 |
| `jpeg-gray.jpg` | JPEG | 1654×2339 | 200 | gray | 1 | 通过 | 基线 JPEG，灰度（1 个分量）；200 DPI 正好不算低 |
| `jpeg-exif6.jpg` | JPEG | 1240×1754 | 150 | color | 6 | 通过 | 像素存成横的 1754×1240，EXIF 方向 6（顺时针转 90° 显示），转正后是竖的 A4 |
| `jpeg-progressive.jpg` | JPEG | 595×842 | 72 | color | 1 | 通过 | 渐进式 JPEG（SOF2） |
| `jpeg-cmyk.jpg` | JPEG | 595×842 | 72 | color | 1 | 通过 | CMYK（4 个分量，Adobe 反相） |
| `png-alpha.png` | PNG | 413×585 | 50 | color | 1 | 通过 | RGBA 带透明，pHYs 写 DPI |
| `png-1bit.png` | PNG | 2480×3508 | 300 | bw | 1 | 通过 | 1 位灰度 |
| `tiff-none-gray8.tif` | TIFF | 595×842 | 72 | gray | 1 | 通过 | 无压缩，8 位灰度（BlackIsZero）；IFD 在文件末尾 |
| `tiff-lzw-rgb.tif` | TIFF | 595×842 | 72 | color | 1 | 通过 | LZW，8 位 RGB；IFD 在文件末尾 |
| `tiff-g4-1bit.tif` | TIFF | 2480×3508 | 300 | bw | 1 | 通过 | CCITT G4，1 位（WhiteIsZero），最常见的黑白扫描件 |
| `tiff-jpeg-ycbcr.tif` | TIFF | 595×842 | 72 | color | 1 | 通过 | JPEG 压缩（Compression=7），YCbCr |
| `tiff-multipage-2p.tif` | TIFF | 827×1169 | 100 | gray | 1 | 多页 | 两页，LZW，8 位灰度（WhiteIsZero）；上传应 400 并提示拆页 |
| `bmp-rgb24.bmp` | BMP | 40×56 | 200 | color | 1 | 通过 | 24 位，BITMAPINFOHEADER，像素/米 7874（M11-7） |
| `bmp-1bit.bmp` | BMP | 40×56 | 300 | bw | 1 | 通过 | 1 位，调色板是黑白两色 |
| `bmp-gray4.bmp` | BMP | 40×56 | 150 | gray | 1 | 通过 | 4 位调色板，16 级灰 |
| `gif-single.gif` | GIF | 40×56 | 0 | color | 1 | 通过 | 单帧，16 色调色板；GIF 没有 DPI |
| `gif-multipage-2f.gif` | GIF | 40×56 | 0 | color | 1 | 多页 | 两帧的动画；上传应 400 并提示保存成单张 |
| `webp-lossy.webp` | WebP | 40×56 | 0 | color | 1 | 通过 | 有损（VP8）；WebP 没有 DPI |
| `webp-lossy-alpha.webp` | WebP | 40×56 | 0 | color | 1 | 通过 | 有损带透明（VP8X + ALPH + VP8） |
| `webp-lossless-alpha.webp` | WebP | 40×56 | 0 | color | 1 | 通过 | 无损带透明（VP8L） |
| `webp-multipage-anim.webp` | WebP | 40×56 | 0 | color | 1 | 多页 | 两帧的动画（VP8X + ANIM + ANMF）；上传应 400 并提示保存成单张 |

总共约 3.8 MB。

`scans/` 不在上面的表里，也不复制到客户端：是验收清单（`docs/acceptance-checklist.md` 0.7、修图 IMG）用的 13 张"像扫描件"的 A4 页，共约 2.5 MB。前 9 张从修图调参数用的合成公文、书页扫描件（M12-4、M12-5、M13-2a、M14-2a、M14-2c，内容是虚构的）缩到 150 dpi、JPEG 质量 70 重新编码。M12-6 的 4 张：`scan-skew.jpg`（1240×1754，发黄、歪，自动纠斜 −4.7°）、`scan-border.jpg`（1350×1864，纸歪着放在黑底板上，自动纠斜 −3.4°、纠斜后自动去黑边框住 1231×1745）、`scan-stamp.jpg`（1240×1754，发黄、红头、红章压字、噪点，是正的；自动转正测出不用转）、`scan-flip.jpg`（1240×1754，倒置：自动转正 180°，转 180° 后自动纠斜 1.8°）。M13-3 加的 3 张（自动转正、找装订孔、灰度用）：`scan-sideways.jpg`（1754×1240，横放的正文页，自动转正是左转 90°，即 rotate 270）、`scan-holes.jpg`（1330×1844，纸放在黑底板上，左边一排 3 个装订孔，找装订孔框出 3 个）、`scan-photo.jpg`（1240×1754，灰度扫描的照片页，自动转正测不出，没有装订孔）。M14-3 加的 2 张（弯曲矫正、书脊阴影、锐化、保留 ICC 和 EXIF 用）：`scan-book.jpg`（1240×1754，书页，书脊在左、弯得重、靠书脊的字被压窄，带书脊阴影：弯曲矫正测出 25×8 的网格，最大位移是图高的 2.51%（约 44 像素），转 180° 也测得出，横过来（转 90°、270°）测不出；书脊阴影找到左边一条，宽约 200 像素、最暗处比纸面暗 48%）、`scan-blur.jpg`（1240×1754，发黄、字小、偏糊的公文，带 Adobe RGB (1998) 的 ICC 和 EXIF（Make `Doclite Test`、Model `Flatbed 150`、DateTime 和 DateTimeOriginal、方向 1），是缩小后用 Pillow 写进去的；测不出弯曲，没有书脊阴影，锐化后的结果仍带这个 ICC 和 EXIF）。`scan-stamp.jpg` 测不出弯曲、开书脊阴影逐像素不变，二值化自动阈值 155、存成 TIFF G4 是 22478 字节。角度、方向、框、网格、阴影是客户端（M12-5、M13-2a、M14-2a）的算法在这几张上测出来的，改了算法要重测、同步改清单。M18-5 加的 4 张（修图模型的验收用，IMG-38–41；M18-2b 换了一张，见下；内容虚构，用 Pillow 直接按 150 dpi 画、JPEG 质量 70，字体是 macOS 自带的宋体、黑体）：`scan-faint.jpg`（1240×1754，像复印件变淡：正文浅灰带颗粒，落款上盖红章；文字增强加深正文，红章和挨着章的笔画不变）、`scan-shadow.jpg`（1240×1754，发黄，从左往右越来越暗、最右边约 2 厘米灰黑，上边也偏暗；背景白化后纸面右边缘从 83 提到 255）、`scan-table-flip.jpg`（1240×1754，倒置的表格页，有表头和 3 行字：方向模型测出转 180°，只用规则法测不出；转正后纠斜是 0）；M18-5 的第 4 张 `scan-table.jpg`（框线为主、只有 3 格有字的歪表格）M18-2b 收紧自动纠斜后不再比只用投影法好（都测出 −0.7°），换成 `scan-faint-board.jpg`（1240×1754，灰度，字很淡（灰度 182 左右，纸 238）的页放在黑底板上，整张顺时针歪 1.5°，有 1200 个灰点，同样用 Pillow 画：只用投影法测不出倾斜（黑底板把门槛拉低，淡字算不进去），文字检测模型找到 21 行、测出 −1.5°；方向模型测出是正的，只用规则法测不出；纠斜 −1.5° 之后自动去黑边框住 1126×1666）。

## 怎么来的

JPEG、PNG、TIFF 的前 11 个由上一版的 `gen-samples` 生成（`../bak/doclite-v3/shell/src-tauri/examples/gen-samples.rs`，路径相对于仓库根目录；种子固定为 20261015，同样的参数输出同样的字节），按大小挑了不同的 DPI，让总量在几 MB 以内。bak 搬过目录，`cargo run` 可能因为编译缓存里的旧路径失败，这时直接运行已编译好的 `target/release/examples/gen-samples`（参数相同）：

```sh
cd ../bak/doclite-v3/shell/src-tauri
cargo run --release --example gen-samples -- --out /tmp/s300 --seed 20261015 --dpi 300   # jpeg-rgb、png-1bit、tiff-g4-1bit
cargo run --release --example gen-samples -- --out /tmp/s200 --seed 20261015 --dpi 200   # jpeg-gray
cargo run --release --example gen-samples -- --out /tmp/s150 --seed 20261015 --dpi 150   # jpeg-exif6
cargo run --release --example gen-samples -- --out /tmp/s72  --seed 20261015 --dpi 72    # jpeg-progressive、jpeg-cmyk、tiff-none-gray8、tiff-lzw-rgb、tiff-jpeg-ycbcr
cargo run --release --example gen-samples -- --out /tmp/s50  --seed 20261015 --dpi 50    # png-alpha
```

`tiff-multipage-2p.tif`：用 gen-samples 生成两页 100 DPI 的 G4（`--dpi 100 --pages 2`），再用 macOS 自带的 `tiffutil` 合成一个文件（`tiffutil -cat` 会解压成 8 位灰度，所以再 `tiffutil -lzw` 压一下）：

```sh
cargo run --release --example gen-samples -- --out /tmp/mp --seed 20261015 --dpi 100 --pages 2
tiffutil -cat /tmp/mp/tiff-g4-1bit-p1.tif /tmp/mp/tiff-g4-1bit-p2.tif -out /tmp/mp/cat.tif
tiffutil -lzw /tmp/mp/cat.tif -out tiff-multipage-2p.tif
```

BMP、GIF、WebP 的 9 个（M11-7，40×56 的小页面，共约 11 KB）用本机的 ImageMagick 7 和 libwebp（`cwebp`、`img2webp`）生成：

```sh
magick -size 40x56 xc:white -fill '#1f4e9c' -draw 'rectangle 0,0 39,7' -fill black -draw 'rectangle 2,10 9,17' \
  -fill gray30 -draw 'rectangle 12,12 36,13' -draw 'rectangle 4,22 36,23' -draw 'rectangle 4,28 34,29' \
  -draw 'rectangle 4,34 30,35' -fill '#cc2222' -draw 'circle 30,47 30,42' base.png
magick base.png -fill '#2a8a2a' -draw 'rectangle 4,40 16,52' base2.png
magick base.png -alpha set -channel A -fx 'j<8?0.4:(i>28&&j>40?0:1)' +channel alpha.png
magick base.png -type TrueColor -density 200 -units PixelsPerInch BMP3:bmp-rgb24.bmp
magick base.png -colorspace Gray -threshold 60% -type Bilevel -density 300 -units PixelsPerInch BMP3:bmp-1bit.bmp
magick base.png -colorspace Gray -colors 16 -type Palette -density 150 -units PixelsPerInch BMP3:bmp-gray4.bmp
magick base.png -colors 16 gif-single.gif
magick -delay 50 base.png base2.png -loop 0 gif-multipage-2f.gif
cwebp -quiet -q 80 base.png -o webp-lossy.webp
cwebp -quiet -q 80 alpha.png -o webp-lossy-alpha.webp
cwebp -quiet -lossless alpha.png -o webp-lossless-alpha.webp
img2webp -loop 0 -lossy base.png base2.png -o webp-multipage-anim.webp
```

方向 6 的 TIFF、BigTIFF、截断、IFD 成环、少见写法的 BMP 这类边界情况不放文件，在 imagehdr 的测试里用代码现场拼。

## 改动时

增删、替换文件后同步改上面的表格，共用模块 imaging、客户端、web 的副本要一起改（imaging、客户端的副本连表格一起换），再跑 `cd imaging && go test ./imagehdr/`：测试会核对 imaging 那份目录里的每个文件都在表里、解析结果和表里一致。
