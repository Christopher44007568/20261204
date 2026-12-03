package closeout

import (
	"errors"
	"fmt"
)

var (
	ErrIncidentNotFound = errors.New("事件不存在")
	ErrSourceDeleted    = errors.New("源对象已删除：历史仅作查看")
	ErrVersionSealed    = errors.New("处理版本已封存，不能改写旧快照")
	ErrAlreadyClosed    = errors.New("事件已关闭，需先重新打开生成新版本")
	ErrNotClosed        = errors.New("事件尚未关闭，无需重新打开")
	ErrEvidenceNotFound = errors.New("证据不存在或已删除")
	ErrGateItemNotFound = errors.New("门槛项不存在")
)

// UnmetItem 描述一个尚未满足的门槛项。
type UnmetItem struct {
	Stage Stage
	Item  GateItem
}

// GateBlockedError 表示关闭时仍有门槛未逐项满足。
type GateBlockedError struct {
	Unmet []UnmetItem
}

func (e *GateBlockedError) Error() string {
	if len(e.Unmet) == 0 {
		return "关闭门槛未全部满足"
	}
	first := e.Unmet[0]
	return fmt.Sprintf("关闭被阻断：%d 项门槛未满足，首个未满足项=[%s] %s",
		len(e.Unmet), first.Stage, first.Item.Name)
}

func gateBlocked(unmet []UnmetItem) error {
	return &GateBlockedError{Unmet: unmet}
}
