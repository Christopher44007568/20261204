import test from "node:test";
import assert from "node:assert/strict";

import {
	missingSelectionIds,
	reconcileBatchView,
	setFocus,
	toggleSelection,
	updateDraft,
} from "./reconcile.js";

function records(ids) {
	return ids.map((recordId, index) => ({
		recordId,
		index,
		op: "runCheck",
		docId: "doc-1",
		status: index % 2 ? "failed" : "succeeded",
	}));
}

test("background refresh keeps selected drafts and focus", () => {
	let view = { records: records(["r1", "r2", "r3"]), selectedIds: [], focusRecordId: null };
	view = toggleSelection(view, "r2");
	view = setFocus(view, "r3");
	view = updateDraft(view, "r2", { draftOp: "confirmFinding", editorText: "drafting" });

	const refreshed = reconcileBatchView(
		view,
		{ records: records(["r1", "r2", "r3"]), refreshedAt: "2026-12-04T05:00:00Z" },
	);

	assert.deepEqual(refreshed.selectedIds, ["r2"]);
	assert.equal(refreshed.focusRecordId, "r3");
	const r2 = refreshed.records.find((record) => record.recordId === "r2");
	assert.equal(r2.draftOp, "confirmFinding");
	assert.equal(r2.editorText, "drafting");
	assert.equal(refreshed.refreshedAt, "2026-12-04T05:00:00Z");
});

test("refresh drops focus only when its record disappeared", () => {
	const view = {
		records: records(["r1", "r2"]),
		selectedIds: ["r1"],
		focusRecordId: "r2",
	};
	const refreshed = reconcileBatchView(view, { records: records(["r1"]) });
	assert.equal(refreshed.focusRecordId, null);
	assert.deepEqual(refreshed.selectedIds, ["r1"]);
});

test("newly arriving records start unselected without a draft", () => {
	const view = { records: records(["r1"]), selectedIds: [], focusRecordId: null };
	const refreshed = reconcileBatchView(view, { records: records(["r1", "r4"]) });
	const added = refreshed.records.find((record) => record.recordId === "r4");
	assert.equal(added.selected, false);
	assert.equal(added.draftOp, null);
});

test("missingSelectionIds reports selections no longer present", () => {
	const previous = { selectedIds: ["r1", "r2"] };
	const next = { records: records(["r2", "r3"]) };
	assert.deepEqual(missingSelectionIds(previous, next), ["r1"]);
});
