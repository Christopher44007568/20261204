package main

import "net/http"

// boundaryCases are controlled edge records served to the page so the UI can
// compare its own validation/messages against fixed, bounded expectations.
func (h *Handler) boundaryData(w http.ResponseWriter, r *http.Request) {
	cases := []map[string]any{
		{
			"id":     "bc-valid-minimal",
			"kind":   "valid",
			"expect": 200,
			"input": map[string]any{
				"editionId":   "ed-1",
				"paragraphId": "p-1",
				"channelIds":  []string{"ch-web"},
				"errorType":   "typo",
				"correctText": "系统在峰值时每秒处理十万个请求。",
				"plan":        "随官网例行更新发布。",
			},
			"note": "最小合法请求：单渠道、单段落",
		},
		{
			"id":     "bc-missing-channel",
			"kind":   "invalid",
			"expect": 400,
			"input": map[string]any{
				"editionId":   "ed-1",
				"paragraphId": "p-2",
				"channelIds":  []string{},
				"errorType":   "factual",
				"correctText": "更正内容",
				"plan":        "传播计划",
			},
			"note": "渠道为空必须拒绝",
		},
		{
			"id":     "bc-paragraph-mismatch",
			"kind":   "invalid",
			"expect": 400,
			"input": map[string]any{
				"editionId":   "ed-2",
				"paragraphId": "p-1",
				"channelIds":  []string{"ch-web"},
				"errorType":   "factual",
				"correctText": "跨版本选择段落必须拒绝",
				"plan":        "传播计划",
			},
			"note": "段落不属于所选版本",
		},
		{
			"id":     "bc-bad-error-type",
			"kind":   "invalid",
			"expect": 400,
			"input": map[string]any{
				"editionId":   "ed-1",
				"paragraphId": "p-1",
				"channelIds":  []string{"ch-pdf"},
				"errorType":   "unknown-type",
				"correctText": "更正内容",
				"plan":        "传播计划",
			},
			"note": "错误类型不在枚举内",
		},
		{
			"id":     "bc-duplicate-channel",
			"kind":   "invalid",
			"expect": 400,
			"input": map[string]any{
				"editionId":   "ed-1",
				"paragraphId": "p-1",
				"channelIds":  []string{"ch-web", "ch-web"},
				"errorType":   "typo",
				"correctText": "更正内容",
				"plan":        "传播计划",
			},
			"note": "渠道重复必须拒绝",
		},
		{
			"id":     "bc-empty-text",
			"kind":   "invalid",
			"expect": 400,
			"input": map[string]any{
				"editionId":   "ed-1",
				"paragraphId": "p-1",
				"channelIds":  []string{"ch-web"},
				"errorType":   "omission",
				"correctText": "   ",
				"plan":        "传播计划",
			},
			"note": "空白更正文本必须拒绝",
		},
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"data": map[string]any{"limit": map[string]int{"correctText": 2000, "plan": 1000, "label": 100}, "cases": cases},
	})
}
