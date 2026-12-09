// Package tz 是全系统用的固定时区。
package tz

import "time"

// UTC8 是 UTC+8（固定，不看容器的 TZ）：预签名按天取整、导出的日期、许可证到期时间的显示都用它。
var UTC8 = time.FixedZone("UTC+8", 8*3600)
