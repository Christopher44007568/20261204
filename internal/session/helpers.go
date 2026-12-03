package session

import (
	"errors"
	"time"
)

// ErrPreviewMismatch means the confirmed result no longer matches the last
// safe preview; the round must not be confirmed in that case.
var ErrPreviewMismatch = errors.New("确认修复后的剩余问题数与安全预览不一致，已拒绝确认")

func timeNow() time.Time { return time.Now().UTC() }
