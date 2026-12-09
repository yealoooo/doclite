// Package tifftag 是 TIFF（经典）的标签号、值的类型和几种取值（TIFF 6.0、EXIF 2.3），读文件头（imagehdr）、解码（imgdecode）、
// 编码（imgencode）共用。只给 imaging 自己用。
package tifftag

// 标签。
const (
	NewSubfileType    = 254
	SubfileType       = 255
	ImageWidth        = 256
	ImageLength       = 257
	BitsPerSample     = 258
	Compression       = 259
	Photometric       = 262
	FillOrder         = 266
	ImageDescription  = 270
	Make              = 271
	Model             = 272
	StripOffsets      = 273
	Orientation       = 274
	SamplesPerPixel   = 277
	RowsPerStrip      = 278
	StripByteCounts   = 279
	XResolution       = 282
	YResolution       = 283
	PlanarConfig      = 284
	T4Options         = 292
	T6Options         = 293
	ResolutionUnit    = 296
	DateTime          = 306
	Artist            = 315
	Predictor         = 317
	TileWidth         = 322
	TileLength        = 323
	TileOffsets       = 324
	TileByteCounts    = 325
	InkSet            = 332
	ExtraSamples      = 338
	SampleFormat      = 339
	JPEGTables        = 347
	JPEGIF            = 513 // 旧式 JPEG：JPEGInterchangeFormat
	JPEGIFLength      = 514
	Copyright         = 33432
	ExifIFD           = 34665
	ICC               = 34675
	ExifVersion       = 36864
	DateTimeOriginal  = 36867
	DateTimeDigitized = 36868
)

// 条目的类型。
const (
	TypeByte      = 1
	TypeASCII     = 2
	TypeShort     = 3
	TypeLong      = 4
	TypeRational  = 5
	TypeUndefined = 7
	TypeIFD       = 13
)

// Compression 的取值。
const (
	CompressionNone       = 1
	CompressionMH         = 2 // CCITT 修改的 Huffman（RLE）
	CompressionG3         = 3 // CCITT T.4
	CompressionG4         = 4 // CCITT T.6
	CompressionLZW        = 5
	CompressionOJPEG      = 6 // 旧式 JPEG
	CompressionJPEG       = 7
	CompressionDeflate    = 8 // Deflate（Adobe）
	CompressionPackBits   = 32773
	CompressionDeflateOld = 32946 // 旧的 Deflate 编号（PKZIP）
)

// 原图里读、结果里写的 EXIF 文字（按标签号排好）：IFD0 的几项和 Exif 子 IFD 的两个时间。
var (
	ExifIFD0Tags = []uint16{ImageDescription, Make, Model, DateTime, Artist, Copyright}
	ExifSubTags  = []uint16{DateTimeOriginal, DateTimeDigitized}
)
