package pub

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// GetSource returns a copy of a source object.
func (s *Store) GetSource(id string) (*SourceObject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok := s.db.Sources[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *src
	return &cp, nil
}

// ResolveBlob turns a stored relative blob path into an absolute path.
func (s *Store) ResolveBlob(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(filepath.Dir(s.dataFile), filepath.FromSlash(rel))
}

// mutate runs an optimistic-revision-guarded case mutation. Stale revisions
// are discarded and recorded in the case stale log.
func (s *Server) mutate(w http.ResponseWriter, r *http.Request, id string, baseRev int64, fn func(c *Case) error) (*View, bool) {
	rid := requestID(r)
	view, err := s.store.MutateCase(id, func(c *Case) error {
		if baseRev > 0 && c.Revision != baseRev {
			return ErrStaleRevision
		}
		return fn(c)
	})
	if err != nil {
		if errors.Is(err, ErrStaleRevision) {
			_ = s.store.RecordStale(id, rid, "stale_revision",
				fmt.Sprintf("base_rev=%d 与服务端当前版本不一致，过期变更回调已丢弃", baseRev))
			cur, _ := s.store.GetCase(id)
			w.Header().Set("X-Stale-Callback", "discarded-logged")
			writeJSON(w, http.StatusConflict, map[string]any{"error": ErrStaleRevision, "case": cur})
			return nil, false
		}
		writeAPIError(w, err)
		return nil, false
	}
	return view, true
}

func (s *Server) handleCreateCase(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RequestID   string `json:"request_id"`
		SourceID    string `json:"source_id"`
		Title       string `json:"title"`
		ArticleType string `json:"article_type"`
		ID          string `json:"id"`
		By          string `json:"by"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeAPIError(w, err)
		return
	}
	if body.ArticleType != "" {
		if _, ok := s.catalog.Type(body.ArticleType); !ok {
			writeAPIError(w, apiError(400, "UNKNOWN_ARTICLE_TYPE", "未知文章类型: %s", body.ArticleType))
			return
		}
	}
	now := Stamp()
	c := &Case{
		ID: body.ID, SourceID: body.SourceID, Title: strings.TrimSpace(body.Title),
		ArticleType: body.ArticleType, Status: "draft",
		Attachments: map[string]*SlotAttachments{}, Pending: []*PendingItem{},
		Declarations: map[string]*DeclarationState{}, Rounds: []SupplementRound{},
		RequestLists: []RequestList{}, Events: []Event{}, StaleLog: []StaleEntry{},
		CreatedAt: now, UpdatedAt: now,
	}
	if c.ID == "" {
		c.ID = newCaseID()
	}
	if body.SourceID != "" {
		src, err := s.store.GetSource(body.SourceID)
		if err != nil {
			writeAPIError(w, apiError(400, "SOURCE_NOT_FOUND", "源对象不存在: %s", body.SourceID))
			return
		}
		srcCopy := *src
		c.Source = &srcCopy
		if c.Title == "" {
			c.Title = src.Title
		}
	}
	addEvent(c, "case.created", fmt.Sprintf("建立出版物投稿受理单（源对象 %s）", body.SourceID), firstNonEmpty(body.RequestID, requestID(r)))
	c.Revision = 1
	view, err := s.store.CreateCase(c)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *Server) handleSetType(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		baseRequest
		ArticleType string `json:"article_type"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeAPIError(w, err)
		return
	}
	view, ok := s.mutate(w, r, id, body.BaseRev, func(c *Case) error {
		return ApplySetArticleType(c, s.catalog, body.ArticleType, firstNonEmpty(body.RequestID, requestID(r)))
	})
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleConfirmDecl(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	declID := r.PathValue("decl")
	var body baseRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeAPIError(w, err)
		return
	}
	view, ok := s.mutate(w, r, id, body.BaseRev, func(c *Case) error {
		return ApplyConfirmDeclaration(c, s.catalog, declID, body.By, firstNonEmpty(body.RequestID, requestID(r)))
	})
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSupplement(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		baseRequest
		Note string `json:"note"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeAPIError(w, err)
		return
	}
	var round *SupplementRound
	view, ok := s.mutate(w, r, id, body.BaseRev, func(c *Case) error {
		rn, err := ApplySubmitSupplements(c, s.catalog, firstNonEmpty(body.RequestID, requestID(r)), body.Note)
		if err != nil {
			return err
		}
		round = rn
		return nil
	})
	if !ok {
		return
	}
	requestLog(r).logf("supplement round %d reopened %v", round.Round, round.Reopened)
	writeJSON(w, http.StatusOK, map[string]any{"case": view, "round": round})
}

func (s *Server) handleGenerateRequestList(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body baseRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeAPIError(w, err)
		return
	}
	var list *RequestList
	view, ok := s.mutate(w, r, id, body.BaseRev, func(c *Case) error {
		rl, err := ApplyGenerateRequestList(c, s.catalog, firstNonEmpty(body.RequestID, requestID(r)))
		if err != nil {
			return err
		}
		list = rl
		return nil
	})
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"case": view, "request_list": list})
}

func (s *Server) handleRequestListLatest(w http.ResponseWriter, r *http.Request) {
	view, err := s.store.GetCase(r.PathValue("id"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"request_lists": view.RequestLists})
}

func (s *Server) handleCleanupPending(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pid := r.PathValue("pid")
	var body struct {
		baseRequest
		Confirm bool `json:"confirm"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeAPIError(w, err)
		return
	}
	var blobPaths []string
	var cleaned *PendingItem
	view, ok := s.mutate(w, r, id, body.BaseRev, func(c *Case) error {
		if !body.Confirm {
			_, err := ApplyRequestPendingCleanup(c, pid)
			return err
		}
		p, paths, err := ApplyConfirmPendingCleanup(c, pid, firstNonEmpty(body.RequestID, requestID(r)))
		if err != nil {
			return err
		}
		cleaned = p
		blobPaths = paths
		return nil
	})
	if !ok {
		return
	}
	if body.Confirm && len(blobPaths) > 0 {
		if err := s.store.Blobs().Delete(blobPaths); err != nil {
			requestLog(r).logf("blob cleanup warning: %v", err)
		}
	}
	resp := map[string]any{"case": view}
	if body.Confirm {
		resp["cleaned"] = cleaned
	} else {
		resp["awaiting_confirmation"] = true
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRestorePending(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pid := r.PathValue("pid")
	var body baseRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeAPIError(w, err)
		return
	}
	view, ok := s.mutate(w, r, id, body.BaseRev, func(c *Case) error {
		_, err := ApplyRestorePending(c, s.catalog, pid, firstNonEmpty(body.RequestID, requestID(r)))
		return err
	})
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"case": view})
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body baseRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeAPIError(w, err)
		return
	}
	var sub *Submission
	view, err := s.store.MutateCase(id, func(c *Case) error {
		if body.BaseRev > 0 && c.Revision != body.BaseRev {
			return ErrStaleRevision
		}
		s, _, err := ApplySubmit(c, s.catalog, body.By, firstNonEmpty(body.RequestID, requestID(r)))
		if err != nil {
			return err
		}
		sub = s
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrStaleRevision) {
			_ = s.store.RecordStale(id, requestID(r), "stale_revision", "提交请求基于过期版本，已丢弃并留痕")
			cur, _ := s.store.GetCase(id)
			w.Header().Set("X-Stale-Callback", "discarded-logged")
			writeJSON(w, http.StatusConflict, map[string]any{"error": ErrStaleRevision, "case": cur})
			return
		}
		var ae *APIError
		if errors.As(err, &ae) && (ae.Code == "CHECKLIST_INCOMPLETE" || ae.Code == "MATERIAL_SET_INCONSISTENT") {
			cur, _ := s.store.GetCase(id)
			writeJSON(w, ae.Status, map[string]any{"error": ae, "checklist": cur.Checklist, "consistency": cur.Consistency})
			return
		}
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"case": view, "submission": sub})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var slotID, by, note, mime, fileName string
	var content []byte
	var baseRev int64
	var reqID string
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(256 << 20); err != nil {
			writeAPIError(w, apiError(400, "BAD_UPLOAD", "解析上传表单失败: %v", err))
			return
		}
		slotID = r.FormValue("slot_id")
		by = r.FormValue("by")
		note = r.FormValue("note")
		reqID = r.FormValue("request_id")
		baseRev, _ = strconv.ParseInt(r.FormValue("base_rev"), 10, 64)
		file, header, err := r.FormFile("file")
		if err != nil {
			writeAPIError(w, apiError(400, "NO_FILE", "未收到上传文件: %v", err))
			return
		}
		defer file.Close()
		content, err = io.ReadAll(io.LimitReader(file, 256<<20+1))
		if err != nil {
			writeAPIError(w, apiError(400, "READ_FAILED", "读取上传文件失败: %v", err))
			return
		}
		fileName = header.Filename
		mime = header.Header.Get("Content-Type")
		if mime == "" {
			mime = http.DetectContentType(content)
		}
	} else {
		var body struct {
			RequestID     string `json:"request_id"`
			BaseRev       int64  `json:"base_rev"`
			By            string `json:"by"`
			SlotID        string `json:"slot_id"`
			FileName      string `json:"file_name"`
			MIME          string `json:"mime"`
			ContentBase64 string `json:"content_base64"`
			Note          string `json:"note"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			writeAPIError(w, err)
			return
		}
		slotID, by, note, mime, fileName = body.SlotID, body.By, body.Note, body.MIME, body.FileName
		baseRev, reqID = body.BaseRev, body.RequestID
		raw, err := base64.StdEncoding.DecodeString(body.ContentBase64)
		if err != nil {
			writeAPIError(w, apiError(400, "BAD_BASE64", "content_base64 解码失败: %v", err))
			return
		}
		content = raw
		if mime == "" {
			mime = http.DetectContentType(content)
		}
	}
	if reqID == "" {
		reqID = requestID(r)
	}
	var ver *AttachmentVersion
	view, ok := s.mutate(w, r, id, baseRev, func(c *Case) error {
		v, err := ApplyAddAttachment(c, s.catalog, s.store.Blobs(), slotID, fileName, mime, content, note, by, reqID)
		if err != nil {
			return err
		}
		ver = v
		return nil
	})
	if !ok {
		return
	}
	requestLog(r).logf("uploaded slot=%s version=%d bytes=%d req=%s", slotID, ver.Version, ver.Size, reqID)
	writeJSON(w, http.StatusOK, map[string]any{"case": view, "version": ver})
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	slot := r.PathValue("slot")
	view, err := s.store.GetCase(id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	sa := view.Attachments[slot]
	if sa == nil || len(sa.Versions) == 0 {
		writeAPIError(w, apiError(404, "NO_ATTACHMENT", "槽位 %s 暂无附件", slot))
		return
	}
	version := sa.Versions[len(sa.Versions)-1]
	if vq := r.URL.Query().Get("v"); vq != "" {
		n, err := strconv.Atoi(vq)
		if err == nil && n >= 1 && n <= len(sa.Versions) {
			version = sa.Versions[n-1]
		}
	}
	full := s.store.ResolveBlob(version.BlobPath)
	if _, err := os.Stat(full); err != nil {
		writeAPIError(w, apiError(404, "BLOB_MISSING", "附件内容文件缺失"))
		return
	}
	name := filepath.Base(version.FileName)
	w.Header().Set("Content-Type", version.MIME)
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=\"%s\"; filename*=UTF-8''%s", sanitizeFileName(name), url.PathEscape(name)))
	http.ServeFile(w, r, full)
}
