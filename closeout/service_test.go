package closeout

import (
	"errors"
	"testing"
	"time"
)

func newTestService() *Service {
	return NewServiceWithClock(&fakeClock{})
}

type fakeClock struct{ tick int64 }

func (c *fakeClock) Now() time.Time {
	c.tick++
	return time.Unix(1_700_000_000+c.tick, 0).UTC()
}

func allGateIDs(inc *Incident) []string {
	ids := make([]string, 0)
	v := inc.Versions[inc.CurrentVersion]
	for _, stage := range Stages() {
		for _, item := range v.Gates[stage] {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

func satisfyAll(t *testing.T, s *Service, id string, inc *Incident) {
	t.Helper()
	for _, gid := range allGateIDs(inc) {
		if _, err := s.SubmitEvidence(id, gid, "证据", "内容"); err != nil {
			t.Fatalf("补证失败 %s: %v", gid, err)
		}
	}
}

func TestFourStagesAndGateBlock(t *testing.T) {
	s := newTestService()
	inc, err := s.CreateIncident("", "t")
	if err != nil {
		t.Fatal(err)
	}
	if got := len(Stages()); got != 4 {
		t.Fatalf("阶段数 = %d，期望 4", got)
	}

	// 一项未满足即阻断关闭，并精确报告未满足项。
	ids := allGateIDs(inc)
	for _, gid := range ids[:len(ids)-2] {
		if _, err := s.SubmitEvidence(inc.ID, gid, "e", "c"); err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.Close(inc.ID, "u", "")
	var blocked *GateBlockedError
	if !errors.As(err, &blocked) || len(blocked.Unmet) != 2 {
		t.Fatalf("期望 2 项未满足阻断，got %v", err)
	}

	// 补齐后关闭成功。
	for _, gid := range ids[len(ids)-2:] {
		if _, err := s.SubmitEvidence(inc.ID, gid, "e", "c"); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := s.Close(inc.ID, "u", "ok")
	if err != nil {
		t.Fatalf("关闭失败: %v", err)
	}
	if len(snap.Gates) != 4 {
		t.Fatalf("快照阶段数 = %d", len(snap.Gates))
	}
	closed, _ := s.GetIncident(inc.ID)
	if closed.Status != StatusClosed {
		t.Fatalf("状态 = %s", closed.Status)
	}
}

func TestReopenCreatesNewVersionKeepsHistory(t *testing.T) {
	s := newTestService()
	inc, _ := s.CreateIncident("", "t")
	satisfyAll(t, s, inc.ID, inc)
	snap1, _ := s.Close(inc.ID, "u", "首次关闭")

	nv, err := s.Reopen(inc.ID, "回归")
	if err != nil {
		t.Fatal(err)
	}
	if nv.Version != 2 || nv.Sealed {
		t.Fatalf("新版本异常: %+v", nv)
	}
	after, _ := s.GetIncident(inc.ID)
	if after.Status != StatusPendingReview || after.CurrentVersion != 2 {
		t.Fatalf("重开后状态异常: %+v", after)
	}
	old, err := s.ViewVersion(inc.ID, 1)
	if err != nil || !old.Sealed || old.Snapshot == nil {
		t.Fatalf("旧版本回看失败: %v", err)
	}
	if len(old.Snapshot.Evidences) != len(snap1.Evidences) {
		t.Fatal("旧快照证据数量被改变")
	}
	record, err := s.GetCloseRecord(inc.ID, 1)
	if err != nil || record.Reason != "首次关闭" {
		t.Fatalf("关闭记录回看失败: %v", err)
	}

	// 新版本再次关闭，旧快照不被覆盖。
	inc2, _ := s.GetIncident(inc.ID)
	satisfyAll(t, s, inc.ID, inc2)
	if _, err := s.Close(inc.ID, "u", "二次关闭"); err != nil {
		t.Fatal(err)
	}
	old2, _ := s.ViewVersion(inc.ID, 1)
	if old2.Snapshot.CloseReason != "首次关闭" {
		t.Fatal("新版本覆盖了旧版本快照")
	}
}
