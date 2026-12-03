/*
 * 分支表单状态机：与 UI 解耦，可在 Node 中直接测试。
 * 规则：
 *  - 共享字段切换类型后保留，并记录来源类型；
 *  - 分支私有字段离开本路径时进入可恢复区，切回时自动还原；
 *  - 类型切换可撤回，撤回后恢复原步骤状态；
 *  - 提交载荷仅由当前路径字段组成，恢复区字段永不参与。
 */

export function createState(config) {
  const initialType = config.types[0].type;
  const state = {
    config,
    changeType: initialType,
    active: {},
    steps: {},
    recovery: {},
    provenance: {},
    historyNotes: [],
    pendingSwitch: null,
    editContext: { objectKey: null, recordId: null, baseVersion: null },
  };
  initSteps(state, initialType);
  return state;
}

export function commonKeys(config) {
  return new Set(config.commonFields.map((field) => field.key));
}

export function branch(config, type) {
  return config.types.find((item) => item.type === type);
}

export function activeKeys(state, type = state.changeType) {
  const keys = commonKeys(state.config);
  for (const key of branch(state.config, type).fieldKeys()) keys.add(key);
  return keys;
}

// 兼容字段 = 当前类型允许出现的字段；其余为不兼容字段，进入恢复区。
export function switchType(state, nextType) {
  if (nextType === state.changeType) return state;
  const previousType = state.changeType;
  const snapshot = {
    type: previousType,
    active: { ...state.active },
    steps: { ...state.steps },
  };
  const allowed = activeKeys(state, nextType);
  const nextActive = {};
  for (const [key, value] of Object.entries(state.active)) {
    if (allowed.has(key)) {
      nextActive[key] = value;
    } else {
      pushRecovery(state, key, value, previousType);
    }
  }
  for (const entry of state.recovery[nextType] || []) {
    if (!(entry.key in nextActive)) nextActive[entry.key] = entry.value;
  }
  state.recovery[nextType] = [];
  state.active = nextActive;
  state.changeType = nextType;
  initSteps(state, nextType);
  state.pendingSwitch = { from: previousType, to: nextType, snapshot };
  return state;
}

// 撤回类型切换：完全恢复切换前的字段与确认步骤状态。
export function withdrawSwitch(state) {
  const pending = state.pendingSwitch;
  if (!pending) return false;
  const allowed = activeKeys(state, pending.to);
  for (const [key, value] of Object.entries(state.active)) {
    if (!allowed.has(key)) pushRecovery(state, key, value, pending.to);
  }
  state.changeType = pending.snapshot.type;
  state.active = { ...pending.snapshot.active };
  state.steps = { ...pending.snapshot.steps };
  state.pendingSwitch = null;
  return true;
}

export function confirmSwitch(state) {
  state.pendingSwitch = null;
}

export function setField(state, key, value, author = "申请人") {
  state.active[key] = value;
  state.provenance[key] = {
    key,
    value,
    sourceType: state.changeType,
    at: new Date().toISOString(),
    author,
  };
  confirmSwitch(state);
}

export function setStep(state, stepKey, status) {
  state.steps[stepKey] = status;
  confirmSwitch(state);
}

export function addHistoryNote(state, content, author = "申请人") {
  const note = { at: new Date().toISOString(), author, content };
  state.historyNotes.push(note);
  return note;
}

// 恢复区中的单条记录可手动还原；仅当字段兼容当前路径时允许。
export function restoreFromRecovery(state, type, entryKey) {
  const entries = state.recovery[type] || [];
  const index = entries.findIndex((entry) => entry.key === entryKey);
  if (index < 0) return false;
  const entry = entries[index];
  if (!activeKeys(state).has(entry.key)) return false;
  entries.splice(index, 1);
  state.active[entry.key] = entry.value;
  return true;
}

export function discardRecovery(state, type, entryKey) {
  const entries = state.recovery[type] || [];
  const index = entries.findIndex((entry) => entry.key === entryKey);
  if (index < 0) return false;
  entries.splice(index, 1);
  return true;
}

// 提交载荷只包含当前路径字段与当前路径步骤，恢复区内容被天然排除。
export function buildPayload(state) {
  const allowed = activeKeys(state);
  const fields = {};
  for (const [key, value] of Object.entries(state.active)) {
    if (allowed.has(key)) fields[key] = value;
  }
  const stepKeys = new Set(branch(state.config, state.changeType).steps.map((step) => step.key));
  const steps = {};
  for (const [key, value] of Object.entries(state.steps)) {
    if (stepKeys.has(key)) steps[key] = value;
  }
  return {
    changeType: state.changeType,
    objectKey: objectKey(state),
    fields,
    steps,
    historyNotes: state.historyNotes,
  };
}

export function objectKey(state) {
  return `${state.changeType}::${(state.active.changeObject || "").trim()}`;
}

export function isReadOnlyRecord(state, record) {
  return Boolean(record && record.objectKey && record.objectKey !== objectKey(state));
}

// 切换变更对象/条件后：旧记录只读，当前草稿与操作不中断。
export function hydrateRecord(state, record) {
  if (isReadOnlyRecord(state, record)) return false;
  state.editContext = {
    objectKey: record.objectKey,
    recordId: record.id,
    baseVersion: record.version,
  };
  state.changeType = record.changeType;
  state.active = { ...record.fields };
  state.steps = { ...record.steps };
  state.historyNotes = [...(record.historyNotes || [])];
  state.pendingSwitch = null;
  return true;
}

function pushRecovery(state, key, value, fromType) {
  if (!state.recovery[fromType]) state.recovery[fromType] = [];
  const entries = state.recovery[fromType];
  const existing = entries.find((entry) => entry.key === key);
  if (existing) {
    existing.value = value;
    existing.at = new Date().toISOString();
    return;
  }
  entries.push({ key, value, fromType, at: new Date().toISOString() });
}

function initSteps(state, type) {
  const next = {};
  for (const step of branch(state.config, type).steps) {
    next[step.key] = state.steps[step.key] || "pending";
  }
  state.steps = next;
}
