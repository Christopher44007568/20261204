package store

import "pubcheck/internal/domain"

// BatchItem is one operation inside a bulk pre-publish request.
type BatchItem struct {
	Op        string `json:"op"`
	DocID     string `json:"docId"`
	CheckType string `json:"checkType,omitempty"`
	CheckID   string `json:"checkId,omitempty"`
	BlockID   string `json:"blockId,omitempty"`
	Content   string `json:"content,omitempty"`
	Version   string `json:"version,omitempty"`
	Date      string `json:"date,omitempty"`
	Summary   string `json:"summary,omitempty"`
	PackageID string `json:"packageId,omitempty"`
	ForceFail bool   `json:"forceFail,omitempty"`
	ClientKey string `json:"clientKey,omitempty"`
}

// BatchRecord is the repeatable result of one batch item. Record IDs are
// deterministic so background refreshes can reconcile UI state reliably.
type BatchRecord struct {
	RecordID   string `json:"recordId"`
	Index      int    `json:"index"`
	Op         string `json:"op"`
	DocID      string `json:"docId"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	ResourceID string `json:"resourceId,omitempty"`
}

// RunBatch applies items sequentially and returns one record per item.
func (s *Store) RunBatch(items []BatchItem) []BatchRecord {
	records := make([]BatchRecord, 0, len(items))
	for index, item := range items {
		record := BatchRecord{
			RecordID: domain.OperationID(item.Op, map[string]any{
				"index": index, "item": item,
			}),
			Index: index,
			Op:    item.Op,
			DocID: item.DocID,
		}
		resourceID, err := s.applyItem(item)
		if err != nil {
			record.Status = "failed"
			record.Error = err.Error()
		} else {
			record.Status = "succeeded"
			record.ResourceID = resourceID
		}
		records = append(records, record)
	}
	return records
}

func (s *Store) applyItem(item BatchItem) (string, error) {
	switch item.Op {
	case "runCheck":
		checks, err := s.RunChecks(item.DocID, item.CheckType)
		if err != nil {
			return "", err
		}
		return joinCheckIDs(checks), nil
	case "confirmFinding":
		check, err := s.ConfirmFinding(item.DocID, item.CheckID)
		if err != nil {
			return "", err
		}
		return check.ID, nil
	case "updateBlock":
		doc, err := s.UpdateBlock(item.DocID, item.BlockID, item.Content)
		if err != nil {
			return "", err
		}
		return doc.Fingerprint, nil
	case "updateReleaseNote":
		doc, err := s.UpdateReleaseNote(item.DocID, item.Version, item.Date, item.Summary)
		if err != nil {
			return "", err
		}
		return doc.ReleaseNote.Digest, nil
	case "buildPackage":
		pkg, err := s.BuildPackage(item.DocID)
		if err != nil {
			return "", err
		}
		return pkg.ID, nil
	case "exportPackage":
		pkg, err := s.ExportPackage(item.DocID, item.PackageID, item.ForceFail)
		if err != nil {
			return "", err
		}
		return pkg.ID, nil
	default:
		return "", ErrNotFound
	}
}

func joinCheckIDs(checks []domain.Check) string {
	out := ""
	for index, check := range checks {
		if index > 0 {
			out += ","
		}
		out += check.ID
	}
	return out
}
