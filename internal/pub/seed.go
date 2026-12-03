package pub

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

const (
	SeedCaseID   = "PUB-2026-0035"
	SeedSourceID = "SRC-2026-0035"
)

// SeedBlobContent returns deterministic synthetic file bytes for seeded
// attachments so blob download/verification works without real PDFs.
func SeedBlobContent(slotID string, version int, fileName string) []byte {
	body := fmt.Sprintf("%%PDF-1.4\n%% pubintake demo seed\nslot=%s version=%d file=%s\n", slotID, version, fileName)
	body += "1 0 obj << /Type /Catalog >> endobj\n"
	body += fmt.Sprintf("%% seeded content for %s v%d — 出版物投稿受理本地测试\n", slotID, version)
	return []byte(body)
}

func seedVersion(caseID, slotID, fileName, mime, at, by, note string, version, seq int64) AttachmentVersion {
	content := SeedBlobContent(slotID, int(version), fileName)
	sum := sha256.Sum256(content)
	rel := filepath.ToSlash(filepath.Join("blobs", caseID, slotID, fmt.Sprintf("v%d-%s", version, sanitizeFileName(fileName))))
	return AttachmentVersion{
		Version: int(version), Seq: seq, FileName: fileName, Size: int64(len(content)),
		MIME: mime, SHA256: hex.EncodeToString(sum[:]), BlobPath: rel,
		UploadedAt: at, UploadedBy: by, Note: note,
	}
}

// SeedDB builds the deterministic demo database: a research case with two
// uploaded attachments and three early-confirmed declarations, two of which
// depend on still-missing attachments (the supplement-reopen scenario).
func SeedDB() *DB {
	at := func(minute int) string {
		return fmt.Sprintf("2026-12-03T09:%02d:00+08:00", minute)
	}
	source35 := &SourceObject{
		ID:        SeedSourceID,
		Title:     "面向城市交通的时空图神经网络预测研究",
		Authors:   []string{"林晓", "陈舟", "王澜"},
		Venue:     "信息科学学报（投稿源稿库）",
		Abstract:  "本文提出一种融合时空注意力的图神经网络模型，在三个城市路网数据集上验证了短时交通流预测的有效性。",
		CreatedAt: "2026-12-03T08:30:00+08:00",
	}
	source36 := &SourceObject{
		ID:        "SRC-2026-0036",
		Title:     "关于基层医疗数字化的读者来信",
		Authors:   []string{"赵启明"},
		Venue:     "信息科学学报（投稿源稿库）",
		Abstract:  "针对本刊前期发表的基层医疗信息化综述，提出三点补充观察。",
		CreatedAt: "2026-12-03T08:45:00+08:00",
	}

	manuscript := seedVersion(SeedCaseID, "manuscript", "manuscript-linxiao-v1.pdf", "application/pdf",
		at(10), "林晓（通讯作者）", "正文初版，含图表", 1, 1)
	cover := seedVersion(SeedCaseID, "cover_letter", "cover-letter-linxiao.pdf", "application/pdf",
		at(12), "林晓（通讯作者）", "", 1, 2)

	c35 := &Case{
		ID: SeedCaseID, SourceID: SeedSourceID, Source: source35, SourceDeleted: false,
		Title:       source35.Title,
		ArticleType: "research",
		Revision:    5, Seq: 5, PendingSeq: 0, Status: "draft",
		Attachments: map[string]*SlotAttachments{
			"manuscript":   {SlotID: "manuscript", CurrentVersion: 1, Versions: []AttachmentVersion{manuscript}},
			"cover_letter": {SlotID: "cover_letter", CurrentVersion: 1, Versions: []AttachmentVersion{cover}},
		},
		Pending: []*PendingItem{},
		Declarations: map[string]*DeclarationState{
			"decl_originality": {
				DeclID: "decl_originality", State: "confirmed", ConfirmedSeq: 3,
				ConfirmedAt: at(14), ConfirmedBy: "林晓",
				History: []DeclHistoryEntry{{Seq: 3, At: at(14), Kind: "confirm", By: "林晓"}},
			},
			"decl_ethics": {
				DeclID: "decl_ethics", State: "confirmed", ConfirmedSeq: 4,
				ConfirmedAt: at(15), ConfirmedBy: "林晓",
				History: []DeclHistoryEntry{{Seq: 4, At: at(15), Kind: "confirm", By: "林晓"}},
			},
			"decl_conflict": {
				DeclID: "decl_conflict", State: "confirmed", ConfirmedSeq: 5,
				ConfirmedAt: at(16), ConfirmedBy: "陈舟",
				History: []DeclHistoryEntry{{Seq: 5, At: at(16), Kind: "confirm", By: "陈舟"}},
			},
			"decl_author": {DeclID: "decl_author", State: "open", History: []DeclHistoryEntry{}},
			"decl_data":   {DeclID: "decl_data", State: "open", History: []DeclHistoryEntry{}},
		},
		Rounds:       []SupplementRound{},
		RequestLists: []RequestList{},
		Events: []Event{
			{Seq: 1, At: at(10), Kind: "attachment.uploaded", Message: "上传 稿件正文（全文） v1（manuscript-linxiao-v1.pdf）"},
			{Seq: 2, At: at(12), Kind: "attachment.uploaded", Message: "上传 投稿信 v1（cover-letter-linxiao.pdf）"},
			{Seq: 3, At: at(14), Kind: "declaration.confirmed", Message: "确认声明 decl_originality"},
			{Seq: 4, At: at(15), Kind: "declaration.confirmed", Message: "确认声明 decl_ethics（伦理批件尚未上传）"},
			{Seq: 5, At: at(16), Kind: "declaration.confirmed", Message: "确认声明 decl_conflict（利益冲突表尚未上传）"},
		},
		StaleLog:  []StaleEntry{},
		CreatedAt: "2026-12-03T09:05:00+08:00",
		UpdatedAt: at(16),
	}

	c36 := &Case{
		ID: "PUB-2026-0036", SourceID: "SRC-2026-0036", Source: source36,
		Title:       source36.Title,
		ArticleType: "letter",
		Revision:    1, Seq: 1, Status: "draft",
		Attachments: map[string]*SlotAttachments{},
		Pending:     []*PendingItem{},
		Declarations: map[string]*DeclarationState{
			"decl_originality":    {DeclID: "decl_originality", State: "open", History: []DeclHistoryEntry{}},
			"decl_correspondence": {DeclID: "decl_correspondence", State: "open", History: []DeclHistoryEntry{}},
		},
		Rounds:       []SupplementRound{},
		RequestLists: []RequestList{},
		Events: []Event{
			{Seq: 1, At: "2026-12-03T08:50:00+08:00", Kind: "case.created", Message: "从源稿 SRC-2026-0036 建立来信受理单"},
		},
		StaleLog:  []StaleEntry{},
		CreatedAt: "2026-12-03T08:50:00+08:00",
		UpdatedAt: "2026-12-03T08:50:00+08:00",
	}

	return &DB{
		Cases: map[string]*Case{c35.ID: c35, c36.ID: c36},
		Sources: map[string]*SourceObject{
			source35.ID: source35,
			source36.ID: source36,
		},
	}
}

// WriteSeedBlobs materializes deterministic bytes for seeded versions.
func WriteSeedBlobs(dataDir string, db *DB) error {
	for _, c := range db.Cases {
		for _, sa := range c.Attachments {
			for _, v := range sa.Versions {
				if v.BlobPath == "" {
					continue
				}
				full := filepath.Join(dataDir, filepath.FromSlash(v.BlobPath))
				if _, err := os.Stat(full); err == nil {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					return err
				}
				content := SeedBlobContent(sa.SlotID, v.Version, v.FileName)
				if err := os.WriteFile(full, content, 0o644); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
