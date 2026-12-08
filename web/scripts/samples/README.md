# seed 的样本

`npm run seed`（`scripts/seed.mjs`，M9-3）原样传进 DEMO-A 的「格式样本」文件夹的真实图片；冒烟脚本 `scripts/shots/viewer.mjs` 在那里看 G4 的原图。M7-5 起 web 自成一体，不再读 server 目录里的文件。

都是从 `server/testdata/samples` 复制的（那里的 README 有格式、尺寸、DPI、方向的清单和生成方法），只留要用的几个：

| 文件 | 说明 |
|---|---|
| `jpeg-rgb.jpg` | 基线 JPEG，彩色，A4 300 DPI |
| `jpeg-gray.jpg` | 基线 JPEG，灰度，200 DPI |
| `jpeg-exif6.jpg` | EXIF 方向 6 |
| `png-alpha.png` | RGBA 带透明，50 DPI |
| `png-1bit.png` | 1 位灰度，300 DPI |
| `tiff-none-gray8.tif` | 无压缩，8 位灰度 |
| `tiff-lzw-rgb.tif` | LZW，8 位 RGB |
| `tiff-g4-1bit.tif` | CCITT G4，1 位（冒烟脚本 viewer 看它的分块） |

`encoding/` 是上传时被拒的罕见编码（从 server 的 `testdata/encoding` 复制，原来在 `internal/platform/imagehdr/testdata/encoding`）：`reject-jpeg-arith.jpg`（算术编码的 JPEG）、`reject-tiff-jpeg2000.tif`（JPEG 2000 压缩的 TIFF），验收清单准备样本时复制到 `reject/`，FILE-21 用来看上传面板里服务器给的拒收提示。

要新的样本时从 server 那边复制过来，补进上表。
