package closeout

import (
	"errors"
	"testing"
)

func keyGateAndEvidence(t *testing.T, s *Service, id string, inc *Incident) (string, string) {
	t.Helper()
	satisfyAll(t, s, id, inc)
	snap, err := s.Close(id, "u", "关闭")
	if err != nil {
		t.Fatal(err)
	}
	v := inc.Versions[inc.CurrentVersion]
	var keyGate string
	for _, item := range v.Gates[StageVerification] {
		if item.Key {
			keyGate = item.ID
		}
	}
	return keyGate, snap.Gates[StageVerification][1].Item.EvidenceID
}

func TestDeleteKeyEvidenceInvalidatesClose(t *testing.T) {
	s := newTestService()
	inc, _ := s.CreateIncident("", "t")
	keyGate, keyEv := keyGateAndEvidence(t, s, inc.ID, inc)

	if err := s.DeleteEvidence(inc.ID, keyEv); err != nil {
		t.Fatalf("删除关键证据失败: %v", err)
	}
	after, _ := s.GetIncident(inc.ID)
	if after.Status != StatusPendingReview {
		t.Fatalf("状态 = %s，期望待复核", after.Status)
	}
	if after.CurrentVersion != 2 {
		t.Fatalf("当前版本 = %d，期望 2", after.CurrentVersion)
	}

	v2 := after.Versions[2]
	for _, stage := range Stages() {
		for _, item := range v2.Gates[stage] {
			if item.ID == keyGate && item.Proven {
				t.Fatal("目标关键门槛项应回到未满足")
			}
			if item.ID != keyGate && !item.Proven {
				t.Fatalf("无关门槛 %s 被意外重置", item.ID)
			}
		}
	}

	// 旧版本关闭快照仍包含被删除证据，且保持封存。
	old, _ := s.ViewVersion(inc.ID, 1)
	if !old.Sealed {
		t.Fatal("旧版本应保持封存")
	}
	found := false
	for _, ev := range old.Snapshot.Evidences {
		if ev.ID == keyEv {
			found = true
		}
	}
	if !found {
		t.Fatal("旧快照中应仍可回看被删除证据")
	}
}

func TestDeleteNonKeyEvidenceOnClosedRejected(t *testing.T) {
	s := newTestService()
	inc, _ := s.CreateIncident("", "t")
	satisfyAll(t, s, inc.ID, inc)
	snap, _ := s.Close(inc.ID, "u", "关闭")

	nonKey := snap.Gates[StageCause][0].Item.EvidenceID
	err := s.DeleteEvidence(inc.ID, nonKey)
	if !errors.Is(err, ErrVersionSealed) {
		t.Fatalf("期望 ErrVersionSealed，got %v", err)
	}
	after, _ := s.GetIncident(inc.ID)
	if after.Status != StatusClosed || after.CurrentVersion != 1 {
		t.Fatal("非关键证据删除不应改变关闭状态")
	}
}

func TestDeleteEvidenceOnOpenOnlyResetsTargetGate(t *testing.T) {
	s := newTestService()
	inc, _ := s.CreateIncident("", "t")
	ids := allGateIDs(inc)
	ev1, _ := s.SubmitEvidence(inc.ID, ids[0], "e1", "c")
	ev2, _ := s.SubmitEvidence(inc.ID, ids[1], "e2", "c")

	if err := s.DeleteEvidence(inc.ID, ev1.ID); err != nil {
		t.Fatal(err)
	}
	view, _ := s.ViewVersion(inc.ID, 1)
	item1, item2 := view.Gates[StageCause][0], view.Gates[StageCause][1]
	if item1.Proven || item1.EvidenceID != "" {
		t.Fatal("目标门槛项应重置")
	}
	if !item2.Proven || item2.EvidenceID != ev2.ID {
		t.Fatal("无关门槛项不应受影响")
	}
}

func TestSealedVersionRejectsWrites(t *testing.T) {
	s := newTestService()
	inc, _ := s.CreateIncident("", "t")
	satisfyAll(t, s, inc.ID, inc)
	_, _ = s.Close(inc.ID, "u", "关闭")

	ids := allGateIDs(inc)
	if _, err := s.SubmitEvidence(inc.ID, ids[0], "x", "y"); !errors.Is(err, ErrVersionSealed) {
		t.Fatalf("封存版本补证应拒绝，got %v", err)
	}
}

func TestSourceDeletedHistoryReadonlyCurrentContinues(t *testing.T) {
	s := newTestService()
	inc, _ := s.CreateIncident("", "t")
	satisfyAll(t, s, inc.ID, inc)
	_, _ = s.Close(inc.ID, "u", "关闭前")
	_, _ = s.Reopen(inc.ID, "重开")

	if err := s.DeleteSource(inc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ViewVersion(inc.ID, 1); err != nil {
		t.Fatalf("历史版本应可查看: %v", err)
	}
	if _, err := s.GetCloseRecord(inc.ID, 1); err != nil {
		t.Fatalf("关闭记录应可查看: %v", err)
	}
	if _, err := s.Reopen(inc.ID, "x"); !errors.Is(err, ErrSourceDeleted) {
		t.Fatalf("生命周期变更应拒绝，got %v", err)
	}

	// 当前版本核查仍可继续直至关闭。
	cur, _ := s.GetIncident(inc.ID)
	satisfyAll(t, s, inc.ID, cur)
	if _, err := s.Close(inc.ID, "u", "删除后关闭"); err != nil {
		t.Fatalf("当前版本关闭应允许: %v", err)
	}
	after, _ := s.GetIncident(inc.ID)
	if !after.SourceDeleted || after.Status != StatusClosed {
		t.Fatalf("源删除标记与关闭状态异常: %+v", after)
	}
}

func TestExternalSnapshotTamperIsolated(t *testing.T) {
	s := newTestService()
	inc, _ := s.CreateIncident("", "t")
	satisfyAll(t, s, inc.ID, inc)
	snap, _ := s.Close(inc.ID, "u", "原始")
	snap.CloseReason = "篡改"
	view, _ := s.ViewVersion(inc.ID, 1)
	if view.Snapshot.CloseReason != "原始" {
		t.Fatal("外部篡改影响了内部快照")
	}
}
