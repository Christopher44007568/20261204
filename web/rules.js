// 数据集发布检查：规则引擎（全部规则在浏览器内，Node 可导入用于测试）。
// 五个检查项分别独立跟踪：来源、许可、敏感级别、版本、引用依赖。

export const FIELDS = ["source", "license", "sensitivity", "version", "citations"];

export const FIELD_LABELS = {
  source: "来源",
  license: "许可",
  sensitivity: "敏感级别",
  version: "版本",
  citations: "引用依赖",
};

export const ALLOWED_LICENSES = ["CC-BY-4.0", "CC0-1.0", "ODbL-1.0", "MIT"];
export const SENSITIVITY_LEVELS = ["public", "internal", "restricted"];

// 每个检查声明它依赖的字段；字段变化只让相关检查失效。
export const CHECKS = [
  {
    id: "source-check",
    title: "来源核验",
    dependsOn: ["source"],
    run(draft) {
      const problems = [];
      if (!draft.source || !draft.source.trim()) problems.push("来源不能为空");
      if (draft.source && draft.source.length < 4) problems.push("来源描述过短（至少 4 个字符）");
      return { ok: problems.length === 0, problems };
    },
  },
  {
    id: "license-check",
    title: "许可合规",
    dependsOn: ["license"],
    run(draft) {
      const problems = [];
      if (!ALLOWED_LICENSES.includes(draft.license))
        problems.push(`许可必须是 ${ALLOWED_LICENSES.join(" / ")} 之一`);
      return { ok: problems.length === 0, problems };
    },
  },
  {
    id: "sensitivity-check",
    title: "敏感级别评估",
    dependsOn: ["sensitivity"],
    run(draft) {
      const problems = [];
      if (!SENSITIVITY_LEVELS.includes(draft.sensitivity))
        problems.push(`敏感级别必须是 ${SENSITIVITY_LEVELS.join(" / ")} 之一`);
      return { ok: problems.length === 0, problems };
    },
  },
  {
    id: "version-check",
    title: "版本一致性",
    dependsOn: ["version"],
    run(draft, context) {
      const problems = [];
      const v = Number(draft.version);
      if (!Number.isInteger(v) || v <= 0) problems.push("版本号必须是正整数");
      const maxPublished = context?.maxPublishedVersion ?? 0;
      if (v <= maxPublished) problems.push(`版本号必须大于已发布最大版本 v${maxPublished}`);
      if (context?.remoteVersion && context.remoteVersion.ok === false)
        problems.push(`数据模拟器未找到 v${v}：${context.remoteVersion.error || "未知错误"}`);
      return { ok: problems.length === 0, problems };
    },
  },
  {
    id: "citation-check",
    title: "引用依赖完整",
    dependsOn: ["citations"],
    run(draft) {
      const problems = [];
      const list = Array.isArray(draft.citations) ? draft.citations : [];
      if (list.length === 0) problems.push("至少登记一条引用依赖");
      list.forEach((c, i) => {
        if (!/^doi:10\.\S+/.test(c)) problems.push(`第 ${i + 1} 条引用不是合法 DOI：${c}`);
      });
      if (new Set(list).size !== list.length) problems.push("引用依赖存在重复条目");
      return { ok: problems.length === 0, problems };
    },
  },
];

// 新建一轮确认的初始状态：所有检查均为待确认。
export function initialConfirmations() {
  const state = {};
  for (const check of CHECKS) state[check.id] = { status: "pending" };
  return state;
}

// 字段变化后的失效传播：仅让依赖这些字段的已确认检查失效，其余确认保留。
export function applyFieldChanges(confirmations, changedFields) {
  const changed = new Set(changedFields);
  const invalidated = [];
  const kept = [];
  const next = {};
  for (const check of CHECKS) {
    const prev = confirmations[check.id] || { status: "pending" };
    const affected = check.dependsOn.some((f) => changed.has(f));
    if (affected && prev.status === "confirmed") {
      next[check.id] = { status: "invalidated", wasConfirmedAt: prev.confirmedAt };
      invalidated.push(check.id);
    } else if (affected && (prev.status === "passed" || prev.status === "failed")) {
      next[check.id] = { status: "pending" };
    } else {
      next[check.id] = prev;
      if (prev.status === "confirmed") kept.push(check.id);
    }
  }
  return { confirmations: next, invalidated, kept };
}

// 计算草稿相对基线发生了哪些字段变化。
export function diffFields(base, draft) {
  const changed = [];
  for (const f of FIELDS) {
    if (JSON.stringify(base[f]) !== JSON.stringify(draft[f])) changed.push(f);
  }
  return changed;
}

// 三方字段级冲突检测：base=共同基线, mine=本标签页提交, theirs=共享存储当前值。
// 返回 { merged, conflicts }；conflicts 中每项都是可解释的字段级冲突。
export function mergeDrafts(base, mine, theirs) {
  const merged = { ...theirs };
  const conflicts = [];
  for (const f of FIELDS) {
    const baseV = JSON.stringify(base[f]);
    const mineV = JSON.stringify(mine[f]);
    const theirsV = JSON.stringify(theirs[f]);
    const mineChanged = mineV !== baseV;
    const theirsChanged = theirsV !== baseV;
    if (mineChanged && theirsChanged && mineV !== theirsV) {
      conflicts.push({
        field: f,
        label: FIELD_LABELS[f],
        base: base[f],
        mine: mine[f],
        theirs: theirs[f],
        explanation:
          `两个标签页同时修改了「${FIELD_LABELS[f]}」：` +
          `基线为 ${fmt(base[f])}，本标签页改为 ${fmt(mine[f])}，` +
          `另一标签页改为 ${fmt(theirs[f])}。发布前必须选定一个值。`,
      });
    } else if (mineChanged) {
      merged[f] = mine[f];
    }
  }
  return { merged, conflicts };
}

// 用户逐字段选定后应用解决方案。
export function applyResolutions(merged, conflicts, resolutions) {
  const out = { ...merged };
  for (const c of conflicts) {
    const pick = resolutions[c.field];
    if (pick === "mine") out[c.field] = c.mine;
    else if (pick === "theirs") out[c.field] = c.theirs;
    else throw new Error(`字段「${c.label}」尚未选定解决方案`);
  }
  return out;
}

// 发布门禁：所有检查均已确认、无未解决冲突、未撤回。
export function canPublish(confirmations, conflicts, status) {
  if (status === "withdrawn") return { ok: false, reason: "数据集已撤回发布，不能再次发布" };
  if (conflicts && conflicts.length > 0)
    return { ok: false, reason: `存在 ${conflicts.length} 个未解决的字段级冲突` };
  const notConfirmed = CHECKS.filter((c) => confirmations[c.id]?.status !== "confirmed");
  if (notConfirmed.length > 0)
    return { ok: false, reason: `以下检查未确认：${notConfirmed.map((c) => c.title).join("、")}` };
  return { ok: true };
}

// 撤回发布：只改状态，历史包与引用记录必须保留。
export function withdrawDataset(dataset) {
  if (!dataset.history?.length) throw new Error("没有已发布的历史包，无需撤回");
  return { ...dataset, status: "withdrawn", history: dataset.history, citations: dataset.citations };
}

function fmt(v) {
  return Array.isArray(v) ? `[${v.join(", ")}]` : JSON.stringify(v);
}
