package upload

import "time"

// maxRetryDelay 是自动重试间隔的上限（requirements 第 6 节：1 秒起翻倍，封顶 5 分钟）。
const maxRetryDelay = 5 * time.Minute

// retryDelay 是第 attempts 次临时失败之后等多久再试：1 秒 × 2^(attempts−1)，封顶 5 分钟，不加随机。
func retryDelay(attempts int) time.Duration {
	if attempts <= 1 {
		return time.Second
	}
	if attempts > 20 {
		return maxRetryDelay
	}
	return min(time.Second<<(attempts-1), maxRetryDelay)
}
