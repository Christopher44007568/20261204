import { test } from "node:test";
import assert from "node:assert/strict";
import {
  classifyLink,
  reconcileResults,
  createScrollMemory,
  createNavGuard,
  createResultCoordinator,
  createEventLog,
  createExternalQueue,
  createPrefs,
} from "../host-core.mjs";

const pages = [
  { id: "home", logical: "pages/home.html" },
  { id: "quickstart", logical: "pages/quickstart.html" },
  { id: "missing", logical: "pages/missing.html" },
];
const ctx = { origin: "http://127.0.0.1:18106", pages };

test("classifyLink maps host page route to page id", () => {
  const r = classifyLink("http://127.0.0.1:18106/__pack/page/quickstart", ctx);
  assert.equal(r.kind, "page");
  assert.equal(r.pageId, "quickstart");
});

test("classifyLink maps raw mapped namespace logical path back to page", () => {
  const r = classifyLink("http://127.0.0.1:18106/__pack/m/pages/home.html", ctx);
  assert.equal(r.kind, "page");
  assert.equal(r.pageId, "home");
});

test("classifyLink flags cross-origin http links as external", () => {
  const r = classifyLink("https://example.com/handbook", ctx);
  assert.equal(r.kind, "external");
  assert.equal(r.host, "example.com");
});

test("classifyLink treats same-origin non-pack paths as boundary", () => {
  const r = classifyLink("http://127.0.0.1:18106/__api/health", ctx);
  assert.equal(r.kind, "boundary");
});

test("classifyLink reports unmapped mapped resource", () => {
  const r = classifyLink("http://127.0.0.1:18106/__pack/m/assets/nope.css", ctx);
  assert.equal(r.kind, "mapped-resource");
  assert.equal(r.logical, "assets/nope.css");
});

test("classifyLink rejects non-http protocols and garbage", () => {
  assert.equal(classifyLink("mailto:a@b.c", ctx).kind, "unsupported-protocol");
  assert.equal(classifyLink("not a url", ctx).kind, "invalid");
});

test("scroll memory stores y and ratio per page", () => {
  const mem = createScrollMemory();
  mem.set("home", 640, 1000);
  const pos = mem.get("home");
  assert.equal(pos.y, 640);
  assert.ok(Math.abs(pos.ratio - 0.64) < 1e-9);
  assert.equal(mem.get("missing").y, 0);
  mem.set("home", 0, 1000);
  assert.equal(mem.get("home").ratio, 0);
});

test("scroll memory hydrates from persisted host prefs", () => {
  const mem = createScrollMemory();
  mem.hydrate({ quickstart: { y: 1200, ratio: 0.75 } });
  assert.equal(mem.get("quickstart").y, 1200);
});

test("nav guard issues monotonic epochs and detects stale tokens", () => {
  const guard = createNavGuard();
  const t1 = guard.begin("home");
  const t2 = guard.begin("quickstart");
  assert.ok(t2 > t1);
  assert.equal(guard.isCurrent(t2), true);
  assert.equal(guard.isCurrent(t1), false);
  assert.equal(guard.currentPageId, "quickstart");
});

test("reconcile marks agreement when both results available", () => {
  const local = { status: "available", reason: "mapping hit" };
  const late = { status: "available", reason: "service ok" };
  const r = reconcileResults(local, late);
  assert.equal(r.state, "agreed");
  assert.equal(r.agreed, true);
  assert.match(r.summary, /一致/);
});

test("reconcile produces conflict with both reasons side by side", () => {
  const local = { status: "available", reason: "本地映射命中：pages/late.html -> content/05.html" };
  const late = { status: "unavailable", reason: "响应服务 503：复核失败" };
  const r = reconcileResults(local, late);
  assert.equal(r.state, "conflict");
  assert.equal(r.agreed, false);
  assert.ok(r.reasons.local.includes("映射命中"));
  assert.ok(r.reasons.late.includes("503"));
  assert.match(r.summary, /并列展示/);
});

test("coordinator shows side-by-side conflict for matching epoch", () => {
  const coord = createResultCoordinator();
  const token = coord.start("late");
  coord.setLocal(token, { status: "available", reason: "local reason" });
  const out = coord.receiveLate(token, { status: "unavailable", reason: "late reason" });
  assert.equal(out.accepted, true);
  assert.equal(out.comparison.state, "conflict");
  assert.equal(out.comparison.reasons.local, "local reason");
  assert.equal(out.comparison.reasons.late, "late reason");
  assert.equal(coord.state.comparison.state, "conflict");
});

test("coordinator drops late result for a stale epoch", () => {
  const coord = createResultCoordinator();
  const oldToken = coord.start("late");
  coord.setLocal(oldToken, { status: "available", reason: "old local" });
  const newToken = coord.start("home");
  coord.setLocal(newToken, { status: "available", reason: "new local" });
  const out = coord.receiveLate(oldToken, { status: "unavailable", reason: "stale late" });
  assert.equal(out.accepted, false);
  assert.equal(out.dropped, true);
  assert.equal(coord.state.pageId, "home");
  assert.equal(coord.state.late, null);
  assert.equal(coord.state.dropped.length, 1);
});

test("coordinator accepts a replacement late result for same epoch", () => {
  const coord = createResultCoordinator();
  const token = coord.start("late");
  coord.setLocal(token, { status: "available", reason: "local" });
  coord.receiveLate(token, { status: "available", reason: "first late" });
  const out = coord.receiveLate(token, { status: "unavailable", reason: "scripted late" });
  assert.equal(out.comparison.state, "conflict");
  assert.equal(out.late.reason, "scripted late");
});

test("event log keeps bounded ordered entries", () => {
  const log = createEventLog(3);
  log.add("info", "a", "one");
  log.add("warn", "b", "two");
  log.add("error", "c", "three");
  log.add("info", "d", "four");
  const list = log.list();
  assert.equal(list.length, 3);
  assert.equal(list[0].message, "two");
  assert.equal(list[2].seq, 4);
});

test("external queue is FIFO with decisions", () => {
  const q = createExternalQueue();
  assert.equal(q.enqueue({ url: "https://a.example" }), 1);
  assert.equal(q.enqueue({ url: "https://b.example" }), 2);
  assert.equal(q.peek().url, "https://a.example");
  const head = q.resolve("canceled");
  assert.equal(head.url, "https://a.example");
  assert.equal(q.peek().url, "https://b.example");
  assert.equal(q.resolve("confirmed").status, "confirmed");
  assert.equal(q.peek(), null);
});

test("prefs persist to a working storage and survive reload", () => {
  const mem = new Map();
  const storage = {
    getItem: (k) => (mem.has(k) ? mem.get(k) : null),
    setItem: (k, v) => mem.set(k, String(v)),
  };
  const prefs = createPrefs(storage);
  assert.equal(prefs.storageAvailable(), true);
  prefs.set("tocScroll", 420);
  const reloaded = createPrefs(storage);
  assert.equal(reloaded.get("tocScroll"), 420);
});

test("prefs degrade to memory when storage throws (crash isolation)", () => {
  const bad = {
    getItem() { throw new Error("SecurityError: opaque origin"); },
    setItem() { throw new Error("SecurityError"); },
  };
  const prefs = createPrefs(bad);
  assert.equal(prefs.storageAvailable(), false);
  assert.equal(prefs.set("x", 1), false);
  assert.equal(prefs.get("x"), 1); // in-memory cache still works
});
