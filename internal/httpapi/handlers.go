package httpapi

import (
	"errors"
	"net/http"

	"pubcheck/internal/domain"
	"pubcheck/internal/store"
)

type createDocumentRequest struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Blocks []struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Label   string `json:"label"`
		Content string `json:"content"`
	} `json:"blocks"`
	ReleaseNote struct {
		Version string `json:"version"`
		Date    string `json:"date"`
		Summary string `json:"summary"`
	} `json:"releaseNote"`
}

type updateBlockRequest struct {
	Content string `json:"content"`
}

type releaseNoteRequest struct {
	Version string `json:"version"`
	Date    string `json:"date"`
	Summary string `json:"summary"`
}

type exportRequest struct {
	ForceFail bool `json:"forceFail"`
}

func (api *API) handleCreateDocument(w http.ResponseWriter, r *http.Request) {
	var request createDocumentRequest
	if err := decode(r, &request); err != nil {
		api.fail(w, http.StatusBadRequest, "invalid-request", err.Error())
		return
	}
	doc := &domain.Document{ID: request.ID, Title: request.Title}
	for _, block := range request.Blocks {
		doc.Blocks = append(doc.Blocks, domain.Block{
			ID: block.ID, Kind: block.Kind, Label: block.Label, Content: block.Content,
		})
	}
	doc.ReleaseNote = domain.ReleaseNote{
		Version: request.ReleaseNote.Version,
		Date:    request.ReleaseNote.Date,
		Summary: request.ReleaseNote.Summary,
	}
	api.ok(w, api.store.CreateDocument(doc))
}

func (api *API) handleListDocuments(w http.ResponseWriter, _ *http.Request) {
	api.ok(w, api.store.ListDocuments())
}

func (api *API) handleGetDocument(w http.ResponseWriter, r *http.Request) {
	doc, err := api.store.GetDocument(r.PathValue("id"))
	if err != nil {
		api.fail(w, http.StatusNotFound, "not-found", err.Error())
		return
	}
	api.ok(w, doc)
}

func (api *API) handleUpdateBlock(w http.ResponseWriter, r *http.Request) {
	var request updateBlockRequest
	if err := decode(r, &request); err != nil {
		api.fail(w, http.StatusBadRequest, "invalid-request", err.Error())
		return
	}
	doc, err := api.store.UpdateBlock(r.PathValue("id"), r.PathValue("blockId"), request.Content)
	if err != nil {
		api.writeStoreError(w, err)
		return
	}
	api.ok(w, doc)
}

func (api *API) handleUpdateReleaseNote(w http.ResponseWriter, r *http.Request) {
	var request releaseNoteRequest
	if err := decode(r, &request); err != nil {
		api.fail(w, http.StatusBadRequest, "invalid-request", err.Error())
		return
	}
	doc, err := api.store.UpdateReleaseNote(
		r.PathValue("id"), request.Version, request.Date, request.Summary)
	if err != nil {
		api.writeStoreError(w, err)
		return
	}
	api.ok(w, doc)
}

func (api *API) handleRunCheck(w http.ResponseWriter, r *http.Request) {
	checks, err := api.store.RunChecks(r.PathValue("id"), r.PathValue("checkType"))
	if err != nil {
		api.writeStoreError(w, err)
		return
	}
	api.ok(w, map[string]any{"checkType": r.PathValue("checkType"), "checks": checks})
}

func (api *API) handleConfirm(w http.ResponseWriter, r *http.Request) {
	check, err := api.store.ConfirmFinding(r.PathValue("id"), r.PathValue("checkId"))
	if err != nil {
		api.writeStoreError(w, err)
		return
	}
	api.ok(w, check)
}

func (api *API) handleBuildPackage(w http.ResponseWriter, r *http.Request) {
	pkg, err := api.store.BuildPackage(r.PathValue("id"))
	if err != nil {
		api.writeStoreError(w, err)
		return
	}
	api.ok(w, pkg)
}

func (api *API) handleExport(w http.ResponseWriter, r *http.Request) {
	request := exportRequest{}
	if r.ContentLength > 0 {
		if err := decode(r, &request); err != nil {
			api.fail(w, http.StatusBadRequest, "invalid-request", err.Error())
			return
		}
	}
	pkg, err := api.store.ExportPackage(r.PathValue("id"), r.PathValue("packageId"), request.ForceFail)
	if err != nil {
		api.writeStoreError(w, err)
		return
	}
	api.ok(w, pkg)
}

func (api *API) handleBatch(w http.ResponseWriter, r *http.Request) {
	var items []store.BatchItem
	if err := decode(r, &items); err != nil {
		api.fail(w, http.StatusBadRequest, "invalid-request", err.Error())
		return
	}
	api.ok(w, map[string]any{
		"count":   len(items),
		"records": api.store.RunBatch(items),
	})
}

func (api *API) writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		api.fail(w, http.StatusNotFound, "not-found", err.Error())
	case errors.Is(err, store.ErrBuildBlocked):
		api.fail(w, http.StatusConflict, "build-blocked", err.Error())
	case errors.Is(err, store.ErrConfirmDenied):
		api.fail(w, http.StatusUnprocessableEntity, "confirm-denied", err.Error())
	case errors.Is(err, store.ErrExportFailed):
		api.fail(w, http.StatusBadGateway, "export-failed", err.Error())
	default:
		api.fail(w, http.StatusInternalServerError, "internal-error", err.Error())
	}
}
