// store.js — 验证器的前端状态与用例流程（不依赖 DOM）。
// 覆盖：规则启停的增量重算、已确认选择保护、两视图同步与旧响应归档、
// 批量处理取消后的状态依据保留、规则导入冲突逐项确认。
"use strict";

import {
  evaluateAll,
  evaluateSample,
  findAffectedSamples,
  seedRules,
  seedSamples,
  VERDICT_META,
} from "./policy.js";

let idSeq = 1;
const nextId = (prefix) => `${prefix}-${Date.now().toString(36)}-${idSeq++}`;
const nowISO = () => new Date().toISOString();
const clone = (v) => JSON.parse(JSON.stringify(v));

export class PolicyStore {
  constructor() {
    this.rules = seedRules();
    this.samples = seedSamples();
    this.strategy = "order";
    this.defaultAction = "allow";
    this.results = evaluateAll(this.samples, this.rules, this.strategy, this.defaultAction);
    this.choices = {};
    this.history = [];
    // 视图 B 初始持有一份基线响应；首次同步时这份旧响应会被归档进历史区。
    this.viewB = { items: this._buildBItems(), syncedAt: nowISO(), syncCount: 0 };
    this.batch = this._idleBatch();
    this.cancelBasis = null;
    this.recompute = null;
    this.importPlan = null;
  }

  _idleBatch() {
    return {
      running: false, cancelled: false, status: "idle",
      total: this.samples.length, done: 0, currentId: null,
      states: {}, startedAt: null, finishedAt: null,
    };
  }

  recomputeAll() {
    this.results = evaluateAll(this.samples, this.rules, this.strategy, this.defaultAction);
  }

  recomputeOne(sampleId) {
    const sample = this.samples.find((s) => s.id === sampleId);
    if (sample) this.results[sampleId] = evaluateSample(sample, this.rules, this.strategy, this.defaultAction);
  }

  ruleById(id) {
    return this.rules.find((r) => r.id === id) || null;
  }

  // 某样例当前对用户可见的最终决定：已确认选择优先且锁定。
  effectiveDecision(sampleId) {
    const choice = this.choices[sampleId];
    if (choice) {
      return {
        verdict: choice.verdict, ruleId: choice.ruleId, ruleName: choice.ruleName,
        locked: true, at: choice.at, source: choice.source || "confirmed",
      };
    }
    const result = this.results[sampleId];
    return result
      ? { verdict: result.final.verdict, ruleId: result.final.ruleId, ruleName: result.final.ruleName, locked: false, source: "auto" }
      : null;
  }

  choiceBasisStale(sampleId) {
    const choice = this.choices[sampleId];
    if (!choice || !choice.ruleId) return false;
    const rule = this.ruleById(choice.ruleId);
    return !rule || rule.enabled === false;
  }

  // ---------- 规则启停：只重算受影响样例 ----------
  toggleRule(id, enabled) {
    const rule = this.ruleById(id);
    if (!rule) return null;
    const wasEnabled = rule.enabled !== false;
    const beforeVerdict = {};
    for (const sample of this.samples) {
      beforeVerdict[sample.id] = this.results[sample.id]?.final.verdict || null;
    }

    rule.enabled = enabled;
    const enabling = enabled && !wasEnabled;
    const affected = findAffectedSamples(this.samples, rule, this.results, enabling);
    const affectedIds = affected.map((s) => s.id);

    // 仅对受影响样例重新求值，其余样例结果保持不动。
    for (const sample of affected) this.recomputeOne(sample.id);

    const changes = affected.map((s) => ({
      sampleId: s.id,
      label: s.label,
      before: beforeVerdict[s.id],
      after: this.results[s.id]?.final.verdict || null,
      changed: beforeVerdict[s.id] !== (this.results[s.id]?.final.verdict || null),
    }));

    this.recompute = {
      ruleId: id, ruleName: rule.name, enabled, at: nowISO(),
      totalSamples: this.samples.length,
      affectedIds, changes,
    };
    return this.recompute;
  }

  moveRule(id, direction) {
    const ordered = [...this.rules].sort((a, b) =>
      (Number(a.priority) || 100) - (Number(b.priority) || 100));
    const index = ordered.findIndex((r) => r.id === id);
    const target = index + direction;
    if (index < 0 || target < 0 || target >= ordered.length) return false;
    const a = ordered[index];
    const b = ordered[target];
    const tmp = a.priority;
    a.priority = b.priority;
    b.priority = tmp;
    this.recomputeAll();
    return true;
  }

  upsertRule(data) {
    const existing = data.id ? this.ruleById(data.id) : null;
    const match = {
      scheme: data.match?.scheme ?? "*",
      host: data.match?.host ?? "*",
      port: data.match?.port ?? "*",
      userinfoMode: data.match?.userinfoMode ?? "any",
      userinfo: data.match?.userinfo ?? "",
      path: data.match?.path ?? "*",
    };
    if (existing) {
      Object.assign(existing, {
        name: data.name, action: data.action, enabled: data.enabled !== false,
        priority: Number.isFinite(Number(data.priority)) ? Number(data.priority) : existing.priority,
        note: data.note || "", match,
      });
      this.recomputeAll();
      return existing;
    }
    const maxPriority = this.rules.reduce((m, r) => Math.max(m, Number(r.priority) || 100), 0);
    const rule = {
      id: data.id || nextId("r"),
      name: data.name || "未命名规则",
      enabled: data.enabled !== false,
      action: VERDICT_META[data.action] ? data.action : "allow",
      priority: Number.isFinite(Number(data.priority)) && data.priority !== ""
        ? Number(data.priority) : maxPriority + 10,
      createdAt: nowISO(),
      note: data.note || "",
      match,
    };
    this.rules.push(rule);
    this.recomputeAll();
    return rule;
  }

  deleteRule(id) {
    this.rules = this.rules.filter((r) => r.id !== id);
    this.recomputeAll();
  }

  setStrategy(strategy) {
    this.strategy = strategy === "strict" ? "strict" : "order";
    this.recomputeAll();
  }

  setDefaultAction(action) {
    this.defaultAction = VERDICT_META[action] ? action : "allow";
    this.recomputeAll();
  }

  // ---------- 已确认选择：确认后同步/重算都不能反向改写 ----------
  confirmChoice(sampleId, pick) {
    const result = this.results[sampleId];
    if (!result) return null;
    let choice;
    if (pick && pick.ruleId) {
      const hit = result.hits.find((h) => h.ruleId === pick.ruleId) || result.hits[0];
      if (!hit) return null;
      choice = { verdict: hit.action, ruleId: hit.ruleId, ruleName: hit.ruleName, source: "hit" };
    } else {
      choice = {
        verdict: result.final.verdict, ruleId: result.final.ruleId,
        ruleName: result.final.ruleName, source: "final",
      };
    }
    choice.at = nowISO();
    this.choices[sampleId] = choice;
    return choice;
  }

  unconfirm(sampleId) {
    delete this.choices[sampleId];
  }

  // ---------- 两个视图同步：旧响应归档历史区，已确认选择保持 ----------
  _buildBItems() {
    const items = {};
    for (const sample of this.samples) {
      const decision = this.effectiveDecision(sample.id);
      if (decision) items[sample.id] = { sampleId: sample.id, label: sample.label, ...decision, syncedAt: nowISO() };
    }
    return items;
  }

  syncViews() {
    const oldSnapshot = clone(this.viewB.items);
    const entry = {
      id: nextId("h-sync"),
      kind: "sync",
      title: "同步两个视图 · 旧响应归入跳转策略验证历史区",
      at: nowISO(),
      oldCount: Object.keys(oldSnapshot).length,
      snapshot: oldSnapshot,
      preserved: [],
      updated: [],
    };
    const items = {};
    for (const sample of this.samples) {
      const choice = this.choices[sample.id];
      const result = this.results[sample.id];
      if (choice) {
        // 已确认的选择不被同步反向改写：继续使用确认时的判定与规则依据。
        items[sample.id] = {
          sampleId: sample.id, label: sample.label,
          verdict: choice.verdict, ruleId: choice.ruleId, ruleName: choice.ruleName,
          locked: true, source: "confirmed", at: choice.at, syncedAt: nowISO(),
        };
        entry.preserved.push(sample.id);
      } else if (result) {
        items[sample.id] = {
          sampleId: sample.id, label: sample.label,
          verdict: result.final.verdict, ruleId: result.final.ruleId,
          ruleName: result.final.ruleName, locked: false, source: "auto", syncedAt: nowISO(),
        };
        entry.updated.push(sample.id);
      }
    }
    this.viewB = { items, syncedAt: nowISO(), syncCount: this.viewB.syncCount + 1 };
    this.history.unshift(entry);
    return entry;
  }

  addHistory(kind, title, payload = {}) {
    const entry = { id: nextId("h"), kind, title, at: nowISO(), ...payload };
    this.history.unshift(entry);
    return entry;
  }

  // ---------- 批量处理：可取消，取消后保留每个对象的状态依据 ----------
  beginBatch() {
    this.batch = {
      running: true, cancelled: false, status: "running",
      total: this.samples.length, done: 0, currentId: null,
      states: Object.fromEntries(this.samples.map((s) => [s.id, "waiting"])),
      startedAt: nowISO(), finishedAt: null,
    };
    return this.batch;
  }

  requestCancel() {
    if (this.batch.running) this.batch.cancelled = true;
    return this.batch.cancelled;
  }

  markProcessing(sampleId) {
    this.batch.currentId = sampleId;
    this.batch.states[sampleId] = "processing";
  }

  processOne(sampleId) {
    this.recomputeOne(sampleId);
    this.batch.states[sampleId] = "done";
    this.batch.done += 1;
    this.batch.currentId = null;
    return this.results[sampleId];
  }

  markCurrentCanceled(sampleId) {
    if (this.batch.states[sampleId] === "processing") this.batch.states[sampleId] = "canceled";
  }

  finishBatch() {
    const canceled = this.batch.cancelled;
    this.batch.running = false;
    this.batch.status = canceled ? "canceled" : "done";
    this.batch.finishedAt = nowISO();
    if (canceled) {
      const items = this.samples.map((sample) => {
        const result = this.results[sample.id];
        const state = this.batch.states[sample.id] || "waiting";
        return {
          sampleId: sample.id,
          label: sample.label,
          state,
          input: clone(sample.input),
          canonical: result?.normalized?.canonical || null,
          verdict: result?.final?.verdict || null,
          hitRuleIds: (result?.hits || []).map((h) => h.ruleId),
          basis:
            state === "done"
              ? "已完成本次处理：保留规范化结果与命中顺序依据"
              : state === "canceled"
                ? "处理被取消：保留该对象输入组件与规范化依据"
                : "尚未处理：保留对象原有状态与输入依据",
        };
      });
      this.cancelBasis = { at: nowISO(), items, processed: this.batch.done };
      this.addHistory("cancel", "取消处理 · 保留对象状态依据", { basis: clone(this.cancelBasis) });
    } else {
      this.cancelBasis = null;
    }
    return { canceled, batch: this.batch, basis: this.cancelBasis };
  }

  // ---------- 规则导入：冲突逐项确认 ----------
  buildImportPlan(raw) {
    let pkg = raw;
    if (typeof raw === "string") {
      try {
        pkg = JSON.parse(raw);
      } catch (err) {
        return { error: "JSON 解析失败：" + err.message };
      }
    }
    const incomingList = Array.isArray(pkg)
      ? pkg
      : pkg && Array.isArray(pkg.rules) ? pkg.rules : null;
    if (!incomingList) return { error: "需要 { \"rules\": [...] } 或规则数组" };

    const normalized = [];
    const invalid = [];
    incomingList.forEach((rule, index) => {
      if (!rule || typeof rule !== "object" || !rule.name || !VERDICT_META[rule.action]) {
        invalid.push({ index, reason: "缺少 name，或 action 不是 allow/warn/block", raw: rule });
        return;
      }
      normalized.push({
        id: rule.id || nextId(`r-import-${index}`),
        name: String(rule.name),
        enabled: rule.enabled !== false,
        action: rule.action,
        priority: Number.isFinite(Number(rule.priority)) ? Number(rule.priority) : 100 + index * 10,
        createdAt: nowISO(),
        note: rule.note || "",
        match: {
          scheme: rule.match?.scheme ?? "*",
          host: rule.match?.host ?? "*",
          port: rule.match?.port ?? "*",
          userinfoMode: rule.match?.userinfoMode ?? "any",
          userinfo: rule.match?.userinfo ?? "",
          path: rule.match?.path ?? "*",
        },
      });
    });

    const conflicts = [];
    const fresh = [];
    for (const incoming of normalized) {
      const byId = this.rules.find((r) => r.id === incoming.id);
      const byName = this.rules.find(
        (r) => r.name.trim().toLowerCase() === incoming.name.trim().toLowerCase(),
      );
      const existing = byId || byName;
      if (existing) {
        const reasons = [];
        if (byId) reasons.push("规则 id 相同");
        if (byName) reasons.push("规则名称相同");
        conflicts.push({
          key: existing.id,
          incoming,
          existing: clone(existing),
          reasons,
          resolution: null,
          confirmed: false,
        });
      } else {
        fresh.push(incoming);
      }
    }
    this.importPlan = { incoming: normalized, conflicts, fresh, invalid, createdAt: nowISO() };
    return this.importPlan;
  }

  setConflictResolution(key, resolution) {
    const conflict = this.importPlan?.conflicts.find((c) => c.key === key);
    if (!conflict) return;
    conflict.resolution = resolution === "overwrite" ? "overwrite" : "skip";
    conflict.confirmed = false;
  }

  confirmConflict(key) {
    const conflict = this.importPlan?.conflicts.find((c) => c.key === key);
    if (!conflict) throw new Error("冲突项不存在");
    if (!conflict.resolution) throw new Error("请先选择处理方式：覆盖导入或保留现有");
    conflict.confirmed = true;
    return conflict;
  }

  importProgress() {
    if (!this.importPlan) return { total: 0, confirmed: 0 };
    const total = this.importPlan.conflicts.length;
    const confirmed = this.importPlan.conflicts.filter((c) => c.confirmed).length;
    return { total, confirmed };
  }

  commitImport() {
    const plan = this.importPlan;
    if (!plan) throw new Error("没有待导入的规则");
    if (plan.conflicts.some((c) => !c.confirmed)) {
      throw new Error("导入冲突需逐项确认后才能执行导入");
    }
    let overwritten = 0;
    let skipped = 0;
    for (const conflict of plan.conflicts) {
      if (conflict.resolution === "overwrite") {
        this.rules = this.rules.filter(
          (r) => r.id !== conflict.existing.id
            && r.name.trim().toLowerCase() !== conflict.incoming.name.trim().toLowerCase(),
        );
        this.rules.push(clone(conflict.incoming));
        overwritten += 1;
      } else {
        skipped += 1;
      }
    }
    for (const freshRule of plan.fresh) this.rules.push(clone(freshRule));
    const added = plan.fresh.length;
    this.importPlan = null;
    this.recomputeAll();
    this.addHistory("import", "规则导入完成", { added, overwritten, skipped });
    return { added, overwritten, skipped };
  }

  cancelImport() {
    this.importPlan = null;
  }

  addSampleFromInput(input, label) {
    const sample = {
      id: nextId("s"),
      label: label || `自定义样例 ${this.samples.length + 1}`,
      input: {
        scheme: input.scheme || "",
        host: input.host || "",
        port: input.port || "",
        userinfo: input.userinfo || "",
        path: input.path || "/",
      },
    };
    this.samples.push(sample);
    this.recomputeOne(sample.id);
    return sample;
  }
}
