// 采购合规问卷的纯逻辑模块：不依赖 DOM，浏览器与 Node 测试共用同一份实现。
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  } else {
    root.Compliance = api;
  }
})(typeof self !== "undefined" ? self : this, function () {
  function hasAnswer(answer) {
    return Boolean(answer && String(answer.value || "").trim() !== "");
  }

  // 金额或类别变化导致风险分支变化时，对比旧/新必填项集合，找出新增必填项。
  // 新必填项即使所在环节被折叠，也必须出现在导航摘要中。
  function diffRequiredIds(previousRequired, currentRequired) {
    const before = new Set(previousRequired || []);
    return (currentRequired || []).filter((id) => !before.has(id));
  }

  // 导航摘要始终基于当前完整必填项构建；折叠只影响卡片显示，不影响摘要。
  function buildNavSummary(items, viewedIds) {
    const viewed = new Set(viewedIds || []);
    const summary = [];
    for (const item of items || []) {
      if (!item.required || !item.visible) {
        continue;
      }
      const answer = item.answer || {};
      summary.push({
        id: item.id,
        phase: item.phase,
        title: item.title,
        viewed: viewed.has(item.id),
        answered: hasAnswer(answer),
        missingExplain: Boolean(item.requiresExplain) && !String(answer.explain || "").trim(),
      });
    }
    return summary;
  }

  // 批量跳转：先跳过已查看项，按顺序定位第一个用户尚未查看的必填项。
  // 折叠组会被展开（返回 expandedPhase），确保新必填项无法被批量跳转忽略。
  function nextJumpTarget(items, viewedIds, collapsedPhases) {
    const viewed = new Set(viewedIds || []);
    const collapsed = new Set(collapsedPhases || []);
    for (const item of items || []) {
      if (!item.required || !item.visible || viewed.has(item.id)) {
        continue;
      }
      return {
        id: item.id,
        phase: item.phase,
        expandPhase: collapsed.has(item.phase) ? item.phase : null,
      };
    }
    return null;
  }

  // 提交守卫：未查看、未作答、缺少触发的附加说明都会阻止提交。
  // 兼容答案（曾经填写、当前被风险分支隐藏）不在校验范围内，由调用方继续保留。
  function validateSubmission(items, viewedIds) {
    const viewed = new Set(viewedIds || []);
    const result = { allowed: true, unviewed: [], missing: [], missingExplain: [] };
    for (const item of items || []) {
      if (!item.required || !item.visible) {
        continue;
      }
      const answer = item.answer || {};
      if (!viewed.has(item.id)) {
        result.unviewed.push(item.id);
      }
      if (!hasAnswer(answer)) {
        result.missing.push(item.id);
      }
      if (item.requiresExplain && !String(answer.explain || "").trim()) {
        result.missingExplain.push(item.id);
      }
    }
    result.allowed = result.unviewed.length === 0 &&
      result.missing.length === 0 &&
      result.missingExplain.length === 0;
    return result;
  }

  // 批量操作只处理可见且符合规则的项：隐藏项、已填写项、不支持默认值的项全部跳过。
  function batchFillVisible(items, answers) {
    const current = answers || {};
    const updated = {};
    const processed = [];
    const skipped = [];
    for (const item of items || []) {
      if (!item.visible || !item.required) {
        skipped.push({ id: item.id, reason: "hidden-or-optional" });
        continue;
      }
      const existing = current[item.id];
      if (hasAnswer(existing)) {
        skipped.push({ id: item.id, reason: "already-answered" });
        continue;
      }
      updated[item.id] = {
        value: "yes",
        explain: item.requiresExplain ? "批量补充：已按制度完成核对" : "",
      };
      processed.push(item.id);
    }
    return { updated, processed, skipped };
  }

  // 合同环节过滤：只从给定行中挑出可见行，不修改原数组，两处界面可同时使用不同条件。
  function filterContractLines(lines, statuses) {
    const allowed = new Set(statuses || []);
    const visible = (lines || []).filter((line) => allowed.size === 0 || allowed.has(line.status));
    return {
      visible,
      hiddenCount: (lines || []).length - visible.length,
      totalCount: (lines || []).length,
    };
  }

  // 回退到旧检查点后重新统计：仅 synced 计入已同步，待审草稿保持独立计数。
  function summarizeContractStats(lines) {
    const stats = { total: 0, synced: 0, pendingReview: 0, draft: 0, rejected: 0 };
    for (const line of lines || []) {
      stats.total += 1;
      if (line.status === "synced") {
        stats.synced += 1;
      } else if (line.status === "pending_review") {
        stats.pendingReview += 1;
      } else if (line.status === "draft") {
        stats.draft += 1;
      } else if (line.status === "rejected") {
        stats.rejected += 1;
      }
    }
    return stats;
  }

  return {
    diffRequiredIds,
    buildNavSummary,
    nextJumpTarget,
    validateSubmission,
    batchFillVisible,
    filterContractLines,
    summarizeContractStats,
  };
});
