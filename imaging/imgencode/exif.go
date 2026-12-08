package imgencode

import (
	"bytes"

	"doclite/imaging/imgdecode"
	"doclite/imaging/internal/tifftag"
)

// metaFor 是结果 out 要写的：ICC 只在颜色和结果一样时写（黑白不写）；EXIF 都写。
func metaFor(m imgdecode.Meta, out Output) imgdecode.Meta {
	want := "RGB "
	if out.Gray {
		want = "GRAY"
	}
	if out.Bilevel || m.ICCSpace != want {
		m.ICC, m.ICCSpace = nil, ""
	}
	return m
}

// exifTIFF 是要写的 EXIF（一段小端的 TIFF 结构：IFD0 的几项，有拍摄时间时加 Exif 子 IFD），JPEG 的 APP1、PNG 的 eXIf 用。
// 没有可写的项时为 nil。
func exifTIFF(m imgdecode.Meta) []byte {
	ifd0, sub := exifEntries(m)
	if len(ifd0) == 0 && len(sub) == 0 {
		return nil
	}
	return append([]byte{'I', 'I', 42, 0, 8, 0, 0, 0}, encodeIFDs(ifd0, sub, 8)...)
}

// exifEntries 是 IFD0 的几项、Exif 子 IFD 的几项（有子 IFD 时加 ExifVersion 0230：子 IFD 必有的一项）。
func exifEntries(m imgdecode.Meta) (ifd0, sub []tiffEntry) {
	ascii := func(tag uint16) (tiffEntry, bool) {
		v, ok := m.Exif[tag]
		if !ok {
			return tiffEntry{}, false
		}
		data := append(bytes.Clone(v), 0)
		return tiffEntry{tag, tifftag.TypeASCII, uint32(len(data)), data}, true
	}
	for _, tag := range tifftag.ExifIFD0Tags {
		if e, ok := ascii(tag); ok {
			ifd0 = append(ifd0, e)
		}
	}
	for _, tag := range tifftag.ExifSubTags {
		if e, ok := ascii(tag); ok {
			sub = append(sub, e)
		}
	}
	if len(sub) > 0 {
		sub = append([]tiffEntry{{tifftag.ExifVersion, tifftag.TypeUndefined, 4, []byte("0230")}}, sub...)
	}
	return ifd0, sub
}
