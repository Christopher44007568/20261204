// Pure reconciliation logic shared by the browser UI and Node tests.
// Background refreshes replace server data but local selection drafts,
// the focused record id and in-progress editor state must survive.

export function reconcileBatchView(previous, next) {
	const selectedIds = new Set(previous.selectedIds || []);
	const previousById = new Map(
		(previous.records || []).map((record) => [
			record.recordId,
			{
				selected: selectedIds.has(record.recordId),
				draftOp: null,
				editorText: "",
				...record,
			},
		]),
	);
	const records = (next.records || []).map((incoming) => {
		const local = previousById.get(incoming.recordId);
		if (!local) {
			return { ...incoming, selected: false, draftOp: null };
		}
		return {
			...incoming,
			selected: local.selected === true,
			draftOp: local.draftOp ?? null,
			editorText: local.editorText ?? "",
		};
	});
	const knownIds = new Set(records.map((record) => record.recordId));
	const focusRecordId = knownIds.has(previous.focusRecordId)
		? previous.focusRecordId
		: null;
	return {
		records,
		selectedIds: records.filter((record) => record.selected).map((record) => record.recordId),
		focusRecordId,
		refreshedAt: next.refreshedAt ?? previous.refreshedAt ?? null,
	};
}

export function toggleSelection(view, recordId) {
	const records = view.records.map((record) =>
		record.recordId === recordId ? { ...record, selected: !record.selected } : record,
	);
	return {
		...view,
		records,
		selectedIds: records.filter((record) => record.selected).map((record) => record.recordId),
	};
}

export function setFocus(view, recordId) {
	return { ...view, focusRecordId: recordId };
}

export function updateDraft(view, recordId, patch) {
	const records = view.records.map((record) =>
		record.recordId === recordId ? { ...record, ...patch } : record,
	);
	return { ...view, records };
}

export function missingSelectionIds(previous, next) {
	const incoming = new Set((next.records || []).map((record) => record.recordId));
	return (previous.selectedIds || []).filter((recordId) => !incoming.has(recordId));
}
