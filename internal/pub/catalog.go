package pub

// Catalog is the static rule configuration for the publication intake
// workflow. Each article type declares the attachment slots and declarations
// it requires. Declaration dependencies point at attachment slot ids, which
// drives the "reopen only declarations that depend on missing attachments"
// rule after a supplement round.

// SlotDef describes a kind of attachment that may be uploaded.
type SlotDef struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Accept string `json:"accept"`
	Hint   string `json:"hint,omitempty"`
	MaxMB  int    `json:"max_mb"`
}

// SlotReq binds a slot to an article type with a required flag.
type SlotReq struct {
	SlotID   string `json:"slot_id"`
	Required bool   `json:"required"`
}

// DeclDef describes a declaration/statement the applicant must confirm.
// DependsOn lists attachment slots whose presence the declaration relies on.
type DeclDef struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Text      string   `json:"text"`
	DependsOn []string `json:"depends_on,omitempty"`
}

// ArticleTypeDef is one selectable article type.
type ArticleTypeDef struct {
	ID           string    `json:"id"`
	Label        string    `json:"label"`
	Description  string    `json:"description"`
	Slots        []SlotReq `json:"slots"`
	Declarations []DeclDef `json:"declarations"`
}

// Catalog is the immutable configuration served to the page and used by the
// rule engine.
type Catalog struct {
	Slots []SlotDef        `json:"slots"`
	Types []ArticleTypeDef `json:"types"`
}

// DefaultCatalog returns the built-in publication intake catalog.
func DefaultCatalog() *Catalog {
	return &Catalog{
		Slots: []SlotDef{
			{ID: "manuscript", Label: "稿件正文（全文）", Accept: ".pdf,.doc,.docx", MaxMB: 50, Hint: "含图表与参考文献的完整稿件"},
			{ID: "cover_letter", Label: "投稿信", Accept: ".pdf,.doc,.docx", MaxMB: 20},
			{ID: "ethics_approval", Label: "伦理审查批件", Accept: ".pdf,.jpg,.jpeg,.png", MaxMB: 20, Hint: "涉及人体/动物实验时必须提供"},
			{ID: "conflict_interest", Label: "利益冲突声明表", Accept: ".pdf,.doc,.docx", MaxMB: 10},
			{ID: "author_contribution", Label: "作者贡献声明表", Accept: ".pdf,.doc,.docx", MaxMB: 10},
			{ID: "data_file", Label: "研究数据/数据集附件", Accept: ".zip,.csv,.xlsx,.pdf", MaxMB: 200, Hint: "数据可用性声明对应的原始数据"},
			{ID: "patient_consent", Label: "患者知情同意书", Accept: ".pdf,.jpg,.jpeg,.png", MaxMB: 20},
			{ID: "contact_info", Label: "通讯作者联系方式与授权", Accept: ".pdf,.doc,.docx", MaxMB: 10},
			{ID: "editor_letter", Label: "约稿/授权函", Accept: ".pdf,.doc,.docx", MaxMB: 20},
		},
		Types: []ArticleTypeDef{
			{
				ID: "research", Label: "研究论文",
				Description: "原创研究成果，需完整稿件、伦理与利益冲突材料及数据附件。",
				Slots: []SlotReq{
					{SlotID: "manuscript", Required: true},
					{SlotID: "cover_letter", Required: true},
					{SlotID: "ethics_approval", Required: true},
					{SlotID: "conflict_interest", Required: true},
					{SlotID: "author_contribution", Required: true},
					{SlotID: "data_file", Required: true},
				},
				Declarations: []DeclDef{
					{ID: "decl_originality", Label: "原创性声明", Text: "本稿件为作者原创，未一稿多投，不存在重复发表。"},
					{ID: "decl_ethics", Label: "伦理合规声明", Text: "研究已通过伦理审查，知情同意程序符合规范。", DependsOn: []string{"ethics_approval"}},
					{ID: "decl_conflict", Label: "利益冲突声明", Text: "全体作者披露了可能影响研究的利益冲突。", DependsOn: []string{"conflict_interest"}},
					{ID: "decl_author", Label: "作者贡献声明", Text: "全体作者符合署名条件并同意投稿顺序。", DependsOn: []string{"author_contribution"}},
					{ID: "decl_data", Label: "数据可用性声明", Text: "支撑结论的数据可按期刊政策获取或已随稿提交。", DependsOn: []string{"data_file"}},
				},
			},
			{
				ID: "review", Label: "综述",
				Description: "对某一领域研究的系统综述，无需伦理批件与原始数据附件。",
				Slots: []SlotReq{
					{SlotID: "manuscript", Required: true},
					{SlotID: "cover_letter", Required: true},
					{SlotID: "conflict_interest", Required: true},
				},
				Declarations: []DeclDef{
					{ID: "decl_originality", Label: "原创性声明", Text: "本综述为作者原创撰写，引用规范。"},
					{ID: "decl_conflict", Label: "利益冲突声明", Text: "全体作者披露了与综述主题相关的利益冲突。", DependsOn: []string{"conflict_interest"}},
				},
			},
			{
				ID: "case_report", Label: "病例报告",
				Description: "罕见或典型病例报告，必须提供患者知情同意与伦理材料。",
				Slots: []SlotReq{
					{SlotID: "manuscript", Required: true},
					{SlotID: "cover_letter", Required: true},
					{SlotID: "ethics_approval", Required: true},
					{SlotID: "patient_consent", Required: true},
					{SlotID: "conflict_interest", Required: false},
				},
				Declarations: []DeclDef{
					{ID: "decl_originality", Label: "原创性声明", Text: "本病例报告为原创，病例信息已匿名化。"},
					{ID: "decl_ethics", Label: "伦理合规声明", Text: "病例报告已经伦理委员会审核或豁免。", DependsOn: []string{"ethics_approval"}},
					{ID: "decl_consent", Label: "患者知情同意声明", Text: "已获得患者或法定代理人的书面知情同意。", DependsOn: []string{"patient_consent"}},
					{ID: "decl_conflict", Label: "利益冲突声明", Text: "作者披露了相关利益冲突。", DependsOn: []string{"conflict_interest"}},
				},
			},
			{
				ID: "letter", Label: "读者来信",
				Description: "针对已发表文章的简短评论，需通讯作者授权材料。",
				Slots: []SlotReq{
					{SlotID: "manuscript", Required: true},
					{SlotID: "contact_info", Required: true},
					{SlotID: "cover_letter", Required: false},
				},
				Declarations: []DeclDef{
					{ID: "decl_originality", Label: "原创性声明", Text: "来信内容为作者本人观点，未侵犯他人权益。"},
					{ID: "decl_correspondence", Label: "通讯作者授权声明", Text: "通讯作者确认全部作者同意来信内容与署名。", DependsOn: []string{"contact_info"}},
				},
			},
			{
				ID: "editorial", Label: "社论",
				Description: "期刊约稿社论，需提供约稿/授权函。",
				Slots: []SlotReq{
					{SlotID: "manuscript", Required: true},
					{SlotID: "editor_letter", Required: true},
					{SlotID: "cover_letter", Required: false},
				},
				Declarations: []DeclDef{
					{ID: "decl_originality", Label: "原创性声明", Text: "社论为作者原创观点。"},
					{ID: "decl_editorial", Label: "约稿与作者声明", Text: "本社论基于编辑部约稿邀请撰写，作者同意发表。", DependsOn: []string{"editor_letter"}},
				},
			},
		},
	}
}

// Slot returns the slot definition for id.
func (c *Catalog) Slot(id string) (SlotDef, bool) {
	for _, s := range c.Slots {
		if s.ID == id {
			return s, true
		}
	}
	return SlotDef{}, false
}

// Type returns the article type definition for id. Empty id yields false.
func (c *Catalog) Type(id string) (ArticleTypeDef, bool) {
	if id == "" {
		return ArticleTypeDef{}, false
	}
	for _, t := range c.Types {
		if t.ID == id {
			return t, true
		}
	}
	return ArticleTypeDef{}, false
}

// SlotReq returns the requirement of a slot within a type.
func (t ArticleTypeDef) SlotReq(slotID string) (SlotReq, bool) {
	for _, sr := range t.Slots {
		if sr.SlotID == slotID {
			return sr, true
		}
	}
	return SlotReq{}, false
}

// Decl returns the declaration definition within a type.
func (t ArticleTypeDef) Decl(declID string) (DeclDef, bool) {
	for _, d := range t.Declarations {
		if d.ID == declID {
			return d, true
		}
	}
	return DeclDef{}, false
}
