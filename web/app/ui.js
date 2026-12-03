import {
	missingSelectionIds,
	reconcileBatchView,
	setFocus,
	toggleSelection,
	updateDraft,
} from "./reconcile.js";

const DOC_ID = "demo-doc";

const state = {
	doc: null,
	batch: { records: [], selectedIds: [], focusRecordId: null, refreshedAt: null },
	lastBatchPayload: [],
};

async function api(path, options = {}) {
	const response = await fetch(path, {
		headers: { "Content-Type": "application/json" },
		...options,
		body: options.body ? JSON.stringify(options.body) : undefined,
	});
	const envelope = await response.json();
	if (!envelope.ok) {
		throw new Error(envelope.error ? envelope.error.message : "request failed");
	}
	return envelope.data;
}

async function ensureDemoDocument() {
	try {
		state.doc = await api(`/api/documents/${DOC_ID}`);
	} catch {
		state.doc = await api("/api/documents", {
			method: "POST",
			body: {
				id: DOC_ID,
				title: "示例发布文档",
				blocks: [
					{
						id: "block-intro",
						kind: "body",
						label: "开篇段落",
						content:
							"Licensed under MIT License. 联系邮箱 alice@example.com，文档主页 https://example.com。",
					},
					{
						id: "block-legal",
						kind: "body",
						label: "版权段落",
						content: "© 2026 Example Corp. All rights reserved.",
					},
				],
				releaseNote: {
					version: "1.0.0",
					date: "2026-12-04",
					summary: "首个对外发布版本，包含完整流程说明。",
				},
			},
		});
	}
}

function el(tag, className, text) {
	const node = document.createElement(tag);
	if (className) node.className = className;
	if (text !== undefined) node.textContent = text;
	return node;
}

function statusBadge(status) {
	return el("span", `status ${status}`, status);
}

function renderDocument() {
	const doc = state.doc;
	const meta = document.querySelector("#docMeta");
	meta.replaceChildren();
	meta.append(
		el("div", "", `文档 ID：${doc.id}`),
		el("div", "mono", `版本指纹：${doc.fingerprint}`),
		el("div", "mono", `版本说明摘要：${doc.releaseNote.digest}`),
	);

	const blocksNode = document.querySelector("#blocks");
	blocksNode.replaceChildren();
	for (const block of doc.blocks) {
		const card = el("div", "block");
		card.append(el("strong", "", `${block.label}（${block.id}）`));
		const textarea = el("textarea");
		textarea.value = block.content;
		const save = el("button", "", "保存该位置内容");
		save.addEventListener("click", async () => {
			state.doc = await api(`/api/documents/${doc.id}/blocks/${block.id}`, {
				method: "POST",
				body: { content: textarea.value },
			});
			renderAll();
		});
		card.append(textarea, save);
		blocksNode.append(card);
	}

	const form = document.querySelector("#releaseNoteForm");
	form.version.value = doc.releaseNote.version;
	form.date.value = doc.releaseNote.date;
	form.summary.value = doc.releaseNote.summary;
}

function renderChecks() {
	const root = document.querySelector("#checks");
	root.replaceChildren();
	if (state.doc.checks.length === 0) {
		root.append(el("p", "", "尚无检查记录，先运行上方检查。"));
		return;
	}
	for (const check of state.doc.checks) {
		const card = el("div", "check-card");
		const head = el("div", "");
		head.append(
			el("strong", "", check.type),
			el("span", "mono", ` ${check.id}`),
			statusBadge(check.status),
		);
		const loc = el(
			"div",
			"finding",
			`关联位置：${check.location.blockKind}/${check.location.blockId}（${check.location.label}）`,
		);
		card.append(head, loc);
		for (const finding of check.findings) {
			card.append(
				el(
					"div",
					"finding",
					`${finding.code} [${finding.severity}] @${finding.location.offset}: ${finding.message}${
						finding.evidence ? ` · 依据：${finding.evidence}` : ""
					}`,
				),
			);
		}
		if (check.retainedEvidence) {
			card.append(
				el(
					"div",
					"finding",
					`已保留确认依据：${check.retainedEvidence.reason}（${check.retainedEvidence.findings.length} 条）`,
				),
			);
		}
		if (check.status === "failed" && ["copyright", "sensitive"].includes(check.type)) {
			const confirmBtn = el("button", "ghost", "确认依据并保留");
			confirmBtn.addEventListener("click", async () => {
				await api(`/api/documents/${state.doc.id}/checks/${check.id}/confirm`, {
					method: "POST",
				});
				await refreshDocument();
			});
			card.append(confirmBtn);
		}
		root.append(card);
	}
}

function renderPackages() {
	const root = document.querySelector("#packages");
	root.replaceChildren();
	if (state.doc.packages.length === 0) {
		root.append(el("p", "", "尚未构建发布包。"));
		return;
	}
	for (const pkg of state.doc.packages) {
		const card = el("div", "package-card");
		card.append(
			el("div", "", `包 ID：${pkg.id}`),
			el("div", "mono", `版本指纹：${pkg.versionFingerprint}`),
			el("div", "finding", `检查时间：${pkg.checkedAt || "-"}`),
			el("div", "finding", `导出摘要：${pkg.releaseDigest || "-"}`),
			statusBadge(pkg.status),
		);
		if (pkg.failureReason) {
			card.append(el("div", "finding", `失败原因：${pkg.failureReason}`));
		}
		root.append(card);
	}
}

function renderBatch() {
	const body = document.querySelector("#batchBody");
	body.replaceChildren();
	for (const record of state.batch.records) {
		const row = el("tr");
		if (record.recordId === state.batch.focusRecordId) row.classList.add("focused");
		const selectCell = el("td");
		const checkbox = document.createElement("input");
		checkbox.type = "checkbox";
		checkbox.checked = record.selected === true;
		checkbox.setAttribute("aria-label", `选择 ${record.recordId}`);
		checkbox.addEventListener("change", () => {
			state.batch = toggleSelection(state.batch, record.recordId);
			renderBatch();
		});
		selectCell.append(checkbox);

		const opCell = el("td");
		const input = document.createElement("input");
		input.value = record.draftOp ?? record.op;
		input.addEventListener("focus", () => {
			state.batch = setFocus(state.batch, record.recordId);
			renderBatch();
		});
		input.addEventListener("input", () => {
			state.batch = updateDraft(state.batch, record.recordId, {
				draftOp: input.value,
				editorText: input.value,
			});
		});
		opCell.append(input);

		row.append(
			selectCell,
			el("td", "mono", record.recordId),
			opCell,
			el("td", "", record.status),
			el("td", "mono", record.resourceId || "-"),
			el("td", "", record.error || "-"),
		);
		body.append(row);
	}
}

async function refreshDocument() {
	state.doc = await api(`/api/documents/${DOC_ID}`);
	renderDocument();
	renderChecks();
	renderPackages();
}

async function backgroundRefresh() {
	if (!document.querySelector("#autoRefresh").checked) {
		return;
	}
	const previous = state.batch;
	await refreshDocument();
	if (state.lastBatchPayload.length > 0) {
		const data = await api("/api/batch", {
			method: "POST",
			body: state.lastBatchPayload,
		});
		state.batch = reconcileBatchView(previous, {
			records: data.records,
			refreshedAt: new Date().toISOString(),
		});
		const missing = missingSelectionIds(previous, { records: data.records });
		const badge = document.querySelector("#refreshBadge");
		badge.textContent = missing.length
			? `刷新完成，${missing.length} 条已选记录消失`
			: `刷新完成 · 草稿与焦点已保留 · ${state.batch.refreshedAt}`;
	} else {
		document.querySelector("#refreshBadge").textContent =
			`刷新完成 · ${new Date().toISOString()}`;
	}
	renderBatch();
}

function wireEvents() {
	document.querySelector("#releaseNoteForm").addEventListener("submit", async (event) => {
		event.preventDefault();
		const form = event.currentTarget;
		state.doc = await api(`/api/documents/${DOC_ID}/release-note`, {
			method: "PUT",
			body: {
				version: form.version.value,
				date: form.date.value,
				summary: form.summary.value,
			},
		});
		renderAll();
	});

	document.querySelectorAll("[data-check]").forEach((button) => {
		button.addEventListener("click", async () => {
			await api(`/api/documents/${DOC_ID}/checks/${button.dataset.check}`, {
				method: "POST",
			});
			await refreshDocument();
		});
	});

	document.querySelector("#buildPackageBtn").addEventListener("click", async () => {
		try {
			await api(`/api/documents/${DOC_ID}/packages`, { method: "POST" });
		} catch (error) {
			alert(error.message);
		}
		await refreshDocument();
	});

	document.querySelector("#exportPackageBtn").addEventListener("click", () => exportPackage(false));
	document.querySelector("#simulateFailBtn").addEventListener("click", () => exportPackage(true));

	document.querySelector("#addBatchBtn").addEventListener("click", () => {
		const seq = state.batch.records.length + 1;
		const placeholder = {
			recordId: `local-${Date.now()}-${seq}`,
			index: seq - 1,
			op: "runCheck",
			docId: DOC_ID,
			status: "draft",
			selected: false,
			draftOp: "runCheck",
			editorText: "runCheck",
		};
		state.batch = {
			...state.batch,
			records: [...state.batch.records, placeholder],
		};
		renderBatch();
	});

	document.querySelector("#submitBatchBtn").addEventListener("click", async () => {
		const items = state.batch.records.map((record) => ({
			op: record.draftOp || record.op,
			docId: record.docId || DOC_ID,
			checkType: "copyright",
		}));
		state.lastBatchPayload = items;
		const data = await api("/api/batch", { method: "POST", body: items });
		state.batch = reconcileBatchView(state.batch, {
			records: data.records,
			refreshedAt: new Date().toISOString(),
		});
		renderBatch();
	});

	setInterval(backgroundRefresh, 4000);
}

async function exportPackage(forceFail) {
	const staged = state.doc.packages.find((pkg) => pkg.status === "staged");
	if (!staged) {
		alert("没有可导出的 staged 发布包，请先构建。");
		return;
	}
	try {
		await api(`/api/documents/${DOC_ID}/packages/${staged.id}/export`, {
			method: "POST",
			body: { forceFail },
		});
	} catch (error) {
		alert(error.message);
	}
	await refreshDocument();
}

function renderAll() {
	renderDocument();
	renderChecks();
	renderPackages();
	renderBatch();
}

async function init() {
	await ensureDemoDocument();
	wireEvents();
	renderAll();
}

init().catch((error) => {
	document.querySelector("#refreshBadge").textContent = error.message;
});
