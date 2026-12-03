// 出版物投稿受理工作流的前端规则配置，与 Go 端 internal/pub/catalog.go 保持同构。
// 页面运行时以 /api/catalog 返回为准；本文件供纯 JS 状态机与 Node 测试使用。

export const CATALOG = {
  slots: [
    { id: "manuscript", label: "稿件正文（全文）", accept: ".pdf,.doc,.docx", max_mb: 50, hint: "含图表与参考文献的完整稿件" },
    { id: "cover_letter", label: "投稿信", accept: ".pdf,.doc,.docx", max_mb: 20 },
    { id: "ethics_approval", label: "伦理审查批件", accept: ".pdf,.jpg,.jpeg,.png", max_mb: 20, hint: "涉及人体/动物实验时必须提供" },
    { id: "conflict_interest", label: "利益冲突声明表", accept: ".pdf,.doc,.docx", max_mb: 10 },
    { id: "author_contribution", label: "作者贡献声明表", accept: ".pdf,.doc,.docx", max_mb: 10 },
    { id: "data_file", label: "研究数据/数据集附件", accept: ".zip,.csv,.xlsx,.pdf", max_mb: 200, hint: "数据可用性声明对应的原始数据" },
    { id: "patient_consent", label: "患者知情同意书", accept: ".pdf,.jpg,.jpeg,.png", max_mb: 20 },
    { id: "contact_info", label: "通讯作者联系方式与授权", accept: ".pdf,.doc,.docx", max_mb: 10 },
    { id: "editor_letter", label: "约稿/授权函", accept: ".pdf,.doc,.docx", max_mb: 20 },
  ],
  types: [
    {
      id: "research", label: "研究论文",
      description: "原创研究成果，需完整稿件、伦理与利益冲突材料及数据附件。",
      slots: [
        { slot_id: "manuscript", required: true },
        { slot_id: "cover_letter", required: true },
        { slot_id: "ethics_approval", required: true },
        { slot_id: "conflict_interest", required: true },
        { slot_id: "author_contribution", required: true },
        { slot_id: "data_file", required: true },
      ],
      declarations: [
        { id: "decl_originality", label: "原创性声明", text: "本稿件为作者原创，未一稿多投，不存在重复发表。", depends_on: [] },
        { id: "decl_ethics", label: "伦理合规声明", text: "研究已通过伦理审查，知情同意程序符合规范。", depends_on: ["ethics_approval"] },
        { id: "decl_conflict", label: "利益冲突声明", text: "全体作者披露了可能影响研究的利益冲突。", depends_on: ["conflict_interest"] },
        { id: "decl_author", label: "作者贡献声明", text: "全体作者符合署名条件并同意投稿顺序。", depends_on: ["author_contribution"] },
        { id: "decl_data", label: "数据可用性声明", text: "支撑结论的数据可按期刊政策获取或已随稿提交。", depends_on: ["data_file"] },
      ],
    },
    {
      id: "review", label: "综述",
      description: "对某一领域研究的系统综述，无需伦理批件与原始数据附件。",
      slots: [
        { slot_id: "manuscript", required: true },
        { slot_id: "cover_letter", required: true },
        { slot_id: "conflict_interest", required: true },
      ],
      declarations: [
        { id: "decl_originality", label: "原创性声明", text: "本综述为作者原创撰写，引用规范。", depends_on: [] },
        { id: "decl_conflict", label: "利益冲突声明", text: "全体作者披露了与综述主题相关的利益冲突。", depends_on: ["conflict_interest"] },
      ],
    },
    {
      id: "case_report", label: "病例报告",
      description: "罕见或典型病例报告，必须提供患者知情同意与伦理材料。",
      slots: [
        { slot_id: "manuscript", required: true },
        { slot_id: "cover_letter", required: true },
        { slot_id: "ethics_approval", required: true },
        { slot_id: "patient_consent", required: true },
        { slot_id: "conflict_interest", required: false },
      ],
      declarations: [
        { id: "decl_originality", label: "原创性声明", text: "本病例报告为原创，病例信息已匿名化。", depends_on: [] },
        { id: "decl_ethics", label: "伦理合规声明", text: "病例报告已经伦理委员会审核或豁免。", depends_on: ["ethics_approval"] },
        { id: "decl_consent", label: "患者知情同意声明", text: "已获得患者或法定代理人的书面知情同意。", depends_on: ["patient_consent"] },
        { id: "decl_conflict", label: "利益冲突声明", text: "作者披露了相关利益冲突。", depends_on: ["conflict_interest"] },
      ],
    },
    {
      id: "letter", label: "读者来信",
      description: "针对已发表文章的简短评论，需通讯作者授权材料。",
      slots: [
        { slot_id: "manuscript", required: true },
        { slot_id: "contact_info", required: true },
        { slot_id: "cover_letter", required: false },
      ],
      declarations: [
        { id: "decl_originality", label: "原创性声明", text: "来信内容为作者本人观点，未侵犯他人权益。", depends_on: [] },
        { id: "decl_correspondence", label: "通讯作者授权声明", text: "通讯作者确认全部作者同意来信内容与署名。", depends_on: ["contact_info"] },
      ],
    },
    {
      id: "editorial", label: "社论",
      description: "期刊约稿社论，需提供约稿/授权函。",
      slots: [
        { slot_id: "manuscript", required: true },
        { slot_id: "editor_letter", required: true },
        { slot_id: "cover_letter", required: false },
      ],
      declarations: [
        { id: "decl_originality", label: "原创性声明", text: "社论为作者原创观点。", depends_on: [] },
        { id: "decl_editorial", label: "约稿与作者声明", text: "本社论基于编辑部约稿邀请撰写，作者同意发表。", depends_on: ["editor_letter"] },
      ],
    },
  ],
};

export function slotDef(catalog, id) {
  return catalog.slots.find((s) => s.id === id) || null;
}

export function typeDef(catalog, id) {
  return catalog.types.find((t) => t.id === id) || null;
}
