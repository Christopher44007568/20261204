package store

import (
	"path/filepath"
	"testing"
)

func sampleExcerpt() Excerpt {
	return Excerpt{
		Text:        "每个模块只负责单一职责",
		TitlePath:   "产品手册 > 第一章 概览",
		SourceID:    "handbook/alpha",
		SourcePath:  "/sources/handbook/alpha/index.html",
		SourceTitle: "产品手册",
		Locator: Locator{
			StartXPath: "/html/body/section[1]/p[1]/text()[1]",
			Prefix:     "概览\n",
			Suffix:     "清晰的边界",
		},
	}
}

func TestCreateListDeleteAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "excerpts.json")
	st, err := New(path)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	created, err := st.Create(sampleExcerpt())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" || created.Status != "active" || created.CreatedAt.IsZero() {
		t.Fatalf("创建结果字段不完整: %+v", created)
	}

	other := sampleExcerpt()
	other.SourceID = "handbook/beta"
	if _, err := st.Create(other); err != nil {
		t.Fatalf("Create beta: %v", err)
	}

	alphaItems := st.ListBySource("handbook/alpha")
	if len(alphaItems) != 1 || alphaItems[0].ID != created.ID {
		t.Fatalf("来源身份隔离失败，得到 %+v", alphaItems)
	}
	if len(st.List()) != 2 {
		t.Fatalf("全量列表数量错误")
	}

	if err := st.Delete(created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(st.ListBySource("handbook/alpha")) != 0 {
		t.Fatalf("删除后仍存在摘录")
	}

	reloaded, err := New(path)
	if err != nil {
		t.Fatalf("重新加载: %v", err)
	}
	if len(reloaded.List()) != 1 || reloaded.List()[0].SourceID != "handbook/beta" {
		t.Fatalf("持久化内容与预期不符: %+v", reloaded.List())
	}
}

func TestSetStatusKeepsExcerpt(t *testing.T) {
	st, _ := New(filepath.Join(t.TempDir(), "x.json"))
	created, _ := st.Create(sampleExcerpt())

	updated, err := st.SetStatus(created.ID, "stale")
	if err != nil {
		t.Fatalf("SetStatus: %v", err)
	}
	if updated.Status != "stale" || updated.Text != created.Text {
		t.Fatalf("失效标记应保留完整摘录: %+v", updated)
	}
	if got, _ := st.Get(created.ID); got.Status != "stale" {
		t.Fatalf("失效状态未持久化")
	}
	if _, err := st.SetStatus(created.ID, "bogus"); err == nil {
		t.Fatalf("非法状态应当被拒绝")
	}
}

func TestCreateValidation(t *testing.T) {
	st, _ := New(filepath.Join(t.TempDir(), "x.json"))
	bad := sampleExcerpt()
	bad.Text = ""
	if _, err := st.Create(bad); err == nil {
		t.Fatal("空引文应当被拒绝")
	}
	bad = sampleExcerpt()
	bad.SourceID = ""
	if _, err := st.Create(bad); err == nil {
		t.Fatal("缺少来源身份应当被拒绝")
	}
}
