package session

import (
	"os"

	"emailsafe/internal/scanner"
)

// Preview builds the sanitized working copy from the current selection using
// the exact same pipeline as Confirm. It writes a local-only preview file
// (no external requests) and returns the remaining-issue report. Repeated
// previews replace the previous preview and never retain its temp file.
func (s *Session) Preview() (previewFile string, remaining int, report *scanner.Report, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || s.active.Destroyed {
		return "", 0, nil, ErrNoActiveRound
	}
	rd := s.active

	if rd.previewFile != "" {
		_ = os.Remove(rd.previewFile)
		rd.previewFile = ""
	}

	candidate := scanner.ApplyFixes(rd.Working, rd.Report, func(is scanner.Issue) bool {
		return rd.Selected[is.ID]
	})
	rescan := scanner.Scan(candidate, s.rules)

	f, err := os.CreateTemp("", "email-safe-preview-*.html")
	if err != nil {
		return "", 0, nil, err
	}
	if _, err := f.Write(candidate); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", 0, nil, err
	}
	_ = f.Close()

	rd.Preview = candidate
	rd.PreviewReport = rescan
	rd.previewFile = f.Name()
	return f.Name(), rescan.Total, rescan, nil
}

// Toggle changes whether an issue will be fixed in this round.
func (s *Session) Toggle(issueID int, include bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || s.active.Destroyed {
		return ErrNoActiveRound
	}
	if _, ok := issueLookup(s.active.Report, issueID); !ok {
		return ErrIssueNotInRound
	}
	if include {
		s.active.Selected[issueID] = true
	} else {
		delete(s.active.Selected, issueID)
	}
	// Invalidate any stale preview; the next Preview call rebuilds it.
	if s.active.previewFile != "" {
		_ = os.Remove(s.active.previewFile)
		s.active.previewFile = ""
	}
	s.active.Preview = nil
	s.active.PreviewReport = nil
	return nil
}

func issueLookup(r *scanner.Report, id int) (scanner.Issue, bool) {
	for _, is := range r.Issues {
		if is.ID == id {
			return is, true
		}
	}
	return scanner.Issue{}, false
}

// Cancel discards the round and restores the original template of that
// round. Durable content never changes on cancel.
func (s *Session) CancelRound() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || s.active.Destroyed {
		return "", ErrNoActiveRound
	}
	original := append([]byte(nil), s.active.StartHTML...)
	outcome := s.destroyLocked("cancelled")
	// Defensive: durable content must equal the round's starting content.
	s.current = original
	return outcome, nil
}

// Confirm applies the selected fixes using the same neutralization pipeline
// as Preview, rescans, verifies that the remaining count matches the last
// preview, and then destroys the round's exclusive state.
func (s *Session) ConfirmRound() (fixed, remaining int, report *scanner.Report, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || s.active.Destroyed {
		return 0, 0, nil, ErrNoActiveRound
	}
	rd := s.active

	finalHTML := scanner.ApplyFixes(rd.Working, rd.Report, func(is scanner.Issue) bool {
		return rd.Selected[is.ID]
	})
	finalReport := scanner.Scan(finalHTML, s.rules)

	if rd.PreviewReport != nil && finalReport.Total != rd.PreviewReport.Total {
		// Pipeline identity guarantees this; fail closed if it ever differs.
		return 0, 0, nil, ErrPreviewMismatch
	}

	fixed = rd.Report.Total - finalReport.Total
	s.current = finalHTML
	s.destroyLocked("confirmed")
	return fixed, finalReport.Total, finalReport, nil
}

// History returns a copy of round lifecycle logs (no ephemeral content).
func (s *Session) History() []RoundLog {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RoundLog, len(s.log))
	copy(out, s.log)
	return out
}

// destroyLocked removes all exclusive state of the active round: working
// copy, preview bytes, temp preview file and selection.
func (s *Session) destroyLocked(outcome string) string {
	rd := s.active
	if rd == nil {
		return outcome
	}
	if rd.previewFile != "" {
		_ = os.Remove(rd.previewFile)
	}
	remaining := 0
	if rd.PreviewReport != nil {
		remaining = rd.PreviewReport.Total
	} else if rd.Report != nil {
		remaining = rd.Report.Total
	}
	rd.Destroyed = true
	rd.Working = nil
	rd.Preview = nil
	rd.PreviewReport = nil
	rd.Selected = nil
	rd.previewFile = ""
	s.log = append(s.log, RoundLog{
		RoundID: rd.ID, Outcome: outcome, Remaining: remaining,
		At: timeNow(),
	})
	s.active = nil
	return outcome
}
