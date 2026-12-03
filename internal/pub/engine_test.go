package pub

import (
	"testing"
)

func testCase() (*Case, *Catalog) {
	db := SeedDB()
	return db.Cases[SeedCaseID], DefaultCatalog()
}

func uploadJSON(t *testing.T, c *Case, cat *Catalog, slot, name string) *AttachmentVersion {
	t.Helper()
	v, err := ApplyAddAttachment(c, cat, nil, slot, name, "application/pdf", []byte("demo-bytes-"+slot), "", "测试申请人", "req-test")
	if err != nil {
		t.Fatalf("upload %s: %v", slot, err)
	}
	return v
}

func TestSeedChecklistMatchesPromptScenario(t *testing.T) {
	c, cat := testCase()
	cl := Evaluate(c, cat)

	if cl.Submittable {
		t.Fatal("seed case must not be submittable")
	}
	wantMissing := []string{"ethics_approval", "conflict_interest", "author_contribution", "data_file"}
	if got := joinStrings(cl.MissingAttachmentSlots); got != joinStrings(wantMissing) {
		t.Fatalf("missing slots = %v, want %v", cl.MissingAttachmentSlots, wantMissing)
	}
	if got := joinStrings(cl.OpenDeclarations); got != "decl_author,decl_data" {
		t.Fatalf("open declarations = %v", cl.OpenDeclarations)
	}
	// Early-confirmed dependent declarations are still confirmed state; the
	// missing attachments are the gap.
	if c.Declarations["decl_ethics"].State != "confirmed" || c.Declarations["decl_conflict"].State != "confirmed" {
		t.Fatal("seed expects early-confirmed dependent declarations")
	}
	rep := Consistency(c, cat)
	if !rep.OK {
		t.Fatalf("consistency problems: %v", rep.Problems)
	}
}

func TestSupplementReopensOnlyDependentDeclarations(t *testing.T) {
	c, cat := testCase()

	eth := uploadJSON(t, c, cat, "ethics_approval", "ethics.pdf")
	coi := uploadJSON(t, c, cat, "conflict_interest", "coi.pdf")
	if eth.Version != 1 || coi.Version != 1 {
		t.Fatal("first uploads should be version 1")
	}

	// One supplemented item already refreshes the checklist counters.
	cl := Evaluate(c, cat)
	if len(cl.MissingAttachmentSlots) != 2 {
		t.Fatalf("after 2 uploads missing slots = %v", cl.MissingAttachmentSlots)
	}
	if !contains(cl.StaleDeclarations, "decl_ethics") || !contains(cl.StaleDeclarations, "decl_conflict") {
		t.Fatalf("expected stale dependent declarations, got %v", cl.StaleDeclarations)
	}

	round, err := ApplySubmitSupplements(c, cat, "req-round-1", "第一轮补充")
	if err != nil {
		t.Fatal(err)
	}
	if joinStrings(round.Reopened) != "decl_ethics,decl_conflict" {
		t.Fatalf("reopened = %v", round.Reopened)
	}
	if joinStrings(round.Kept) != "decl_originality" {
		t.Fatalf("kept confirmed = %v, want only decl_originality", round.Kept)
	}
	if c.Declarations["decl_ethics"].State != "reopened" || c.Declarations["decl_conflict"].State != "reopened" {
		t.Fatal("dependent declarations must be reopened")
	}
	if c.Declarations["decl_originality"].State != "confirmed" {
		t.Fatal("independent declaration must stay confirmed")
	}
	if c.Declarations["decl_ethics"].ReopenCount != 1 || len(c.Declarations["decl_ethics"].History) != 2 {
		t.Fatal("reopen history/count not recorded")
	}
	// Uploaded content and versions are retained.
	if len(c.Attachments["ethics_approval"].Versions) != 1 {
		t.Fatal("ethics version lost")
	}

	// Re-confirm the reopened declarations; ordering now makes them fresh.
	if err := ApplyConfirmDeclaration(c, cat, "decl_ethics", "林晓", "req-c1"); err != nil {
		t.Fatal(err)
	}
	if err := ApplyConfirmDeclaration(c, cat, "decl_conflict", "陈舟", "req-c2"); err != nil {
		t.Fatal(err)
	}
	cl = Evaluate(c, cat)
	if len(cl.StaleDeclarations) != 0 {
		t.Fatalf("re-confirmed declarations must not be stale: %v", cl.StaleDeclarations)
	}
}

func TestVersionHistoryRetainedAcrossRepeatedUploads(t *testing.T) {
	c, cat := testCase()
	uploadJSON(t, c, cat, "manuscript", "paper-v1.pdf")
	uploadJSON(t, c, cat, "manuscript", "paper-v2.pdf")
	uploadJSON(t, c, cat, "manuscript", "paper-v3.pdf")
	sa := c.Attachments["manuscript"]
	// Seed already holds manuscript v1; three more uploads → v2..v4.
	if len(sa.Versions) != 4 || sa.CurrentVersion != 4 {
		t.Fatalf("versions = %d current = %d", len(sa.Versions), sa.CurrentVersion)
	}
	if sa.Versions[1].FileName != "paper-v1.pdf" || sa.Versions[3].SHA256 == "" {
		t.Fatal("version history content incomplete")
	}
}

func TestTypeSwitchQuarantinesUnavailableAttachments(t *testing.T) {
	c, cat := testCase()
	uploadJSON(t, c, cat, "ethics_approval", "ethics.pdf")

	if err := ApplySetArticleType(c, cat, "review", "req-switch"); err != nil {
		t.Fatal(err)
	}
	if c.ArticleType != "review" {
		t.Fatal("type not switched")
	}
	if _, ok := c.Attachments["ethics_approval"]; ok {
		t.Fatal("ethics slot must leave active attachment map")
	}
	if len(c.Pending) != 1 {
		t.Fatalf("pending = %d items", len(c.Pending))
	}
	p := c.Pending[0]
	if p.SlotID != "ethics_approval" || p.Reason != "type_changed" || len(p.Versions) != 1 {
		t.Fatalf("unexpected pending item: %+v", p)
	}
	if p.Versions[0].FileName != "ethics.pdf" {
		t.Fatal("pending versions must preserve uploaded content")
	}
	// Shared slots survive the switch.
	if _, ok := c.Attachments["manuscript"]; !ok {
		t.Fatal("manuscript should remain active")
	}
	cl := Evaluate(c, cat)
	if cl.TypeLabel != "综述" || !contains(cl.MissingAttachmentSlots, "conflict_interest") {
		t.Fatalf("review checklist wrong: %+v", cl)
	}
	rep := Consistency(c, cat)
	if !rep.OK {
		t.Fatalf("consistency after switch broken: %v", rep.Problems)
	}
	if contains(rep.MaterialSlotIDs, "ethics_approval") {
		t.Fatal("quarantined slot must not be in material set")
	}
}

func TestPendingCleanupRequiresConfirmation(t *testing.T) {
	c, cat := testCase()
	uploadJSON(t, c, cat, "ethics_approval", "ethics.pdf")
	if err := ApplySetArticleType(c, cat, "review", "r"); err != nil {
		t.Fatal(err)
	}
	pid := c.Pending[0].ID

	// Direct confirm without the confirmation step is rejected.
	if _, _, err := ApplyConfirmPendingCleanup(c, pid, "r"); err == nil {
		t.Fatal("cleanup without user confirmation must fail")
	} else if ae, ok := err.(*APIError); !ok || ae.Code != "CONFIRMATION_REQUIRED" {
		t.Fatalf("expected CONFIRMATION_REQUIRED, got %v", err)
	}
	if len(c.Pending) != 1 {
		t.Fatal("rejected cleanup must keep the pending item")
	}

	if _, err := ApplyRequestPendingCleanup(c, pid); err != nil {
		t.Fatal(err)
	}
	paths, err := func() ([]string, error) {
		_, paths, err := ApplyConfirmPendingCleanup(c, pid, "r")
		return paths, err
	}()
	if err != nil {
		t.Fatal(err)
	}
	_ = paths
	if len(c.Pending) != 0 {
		t.Fatal("confirmed cleanup must remove the pending item")
	}
	found := false
	for _, ev := range c.Events {
		if ev.Kind == "pending.cleaned" {
			found = true
		}
	}
	if !found {
		t.Fatal("cleanup must leave an audit trace event")
	}
}

func TestRestorePendingAfterMatchingType(t *testing.T) {
	c, cat := testCase()
	uploadJSON(t, c, cat, "ethics_approval", "ethics.pdf")
	if err := ApplySetArticleType(c, cat, "case_report", "r"); err != nil {
		t.Fatal(err)
	}
	uploadJSON(t, c, cat, "patient_consent", "consent.pdf")
	if err := ApplySetArticleType(c, cat, "letter", "r"); err != nil {
		t.Fatal(err)
	}
	// ethics and patient_consent are unavailable for letter.
	pendingSlots := map[string]bool{}
	for _, p := range c.Pending {
		pendingSlots[p.SlotID] = true
	}
	if !pendingSlots["ethics_approval"] || !pendingSlots["patient_consent"] {
		t.Fatalf("expected both quarantined, got %v", pendingSlots)
	}
	// Restore blocked while current type does not use the slot.
	pid := ""
	for _, p := range c.Pending {
		if p.SlotID == "patient_consent" {
			pid = p.ID
		}
	}
	if _, err := ApplyRestorePending(c, cat, pid, "r"); err == nil {
		t.Fatal("restore into incompatible type must fail")
	}
	if err := ApplySetArticleType(c, cat, "case_report", "r"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyRestorePending(c, cat, pid, "r"); err != nil {
		t.Fatalf("restore after switching back: %v", err)
	}
	sa := c.Attachments["patient_consent"]
	if sa == nil || len(sa.Versions) != 1 || sa.Versions[0].FileName != "consent.pdf" {
		t.Fatal("restored versions must be intact")
	}
}

func TestFullResearchSubmitManifestMatchesChecklist(t *testing.T) {
	c, cat := testCase()
	// Complete every required attachment.
	names := map[string]string{
		"ethics_approval":     "ethics.pdf",
		"conflict_interest":   "coi.pdf",
		"author_contribution": "contrib.docx",
		"data_file":           "data.zip",
	}
	for _, slot := range []string{"ethics_approval", "conflict_interest", "author_contribution", "data_file"} {
		uploadJSON(t, c, cat, slot, names[slot])
	}
	// Early-confirmed dependent decls are now stale; run supplement round.
	if _, err := ApplySubmitSupplements(c, cat, "r", ""); err != nil {
		t.Fatal(err)
	}
	for _, decl := range []string{"decl_ethics", "decl_conflict", "decl_author", "decl_data"} {
		if err := ApplyConfirmDeclaration(c, cat, decl, "申请人", "r"); err != nil {
			t.Fatal(err)
		}
	}
	// decl_originality never reopened and remains confirmed.
	if c.Declarations["decl_originality"].State != "confirmed" {
		t.Fatal("originality should remain confirmed")
	}
	list, err := ApplyGenerateRequestList(c, cat, "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("request list should be empty when complete, got %d items", len(list.Items))
	}
	cl := Evaluate(c, cat)
	if !cl.Submittable {
		t.Fatalf("should be submittable: %+v", cl)
	}
	rep := Consistency(c, cat)
	if !rep.OK {
		t.Fatalf("consistency: %v", rep.Problems)
	}
	sub, _, err := ApplySubmit(c, cat, "林晓", "r")
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != "submitted" || c.Submission == nil || sub.ID == "" {
		t.Fatal("submission not recorded")
	}
	wantSlots := []string{"manuscript", "cover_letter", "ethics_approval", "conflict_interest", "author_contribution", "data_file"}
	gotSlots := make([]string, 0, len(sub.Manifest.Materials))
	for _, m := range sub.Manifest.Materials {
		gotSlots = append(gotSlots, m.SlotID)
	}
	if joinStrings(gotSlots) != joinStrings(wantSlots) {
		t.Fatalf("manifest slots = %v, want %v", gotSlots, wantSlots)
	}
	if len(sub.Manifest.Declarations) != 5 {
		t.Fatalf("manifest declarations = %v", sub.Manifest.Declarations)
	}
	if len(sub.Manifest.PendingExcluded) != 0 {
		t.Fatal("no pending items expected")
	}
	// Submitting twice is idempotent and returns the same result.
	sub2, _, err := ApplySubmit(c, cat, "林晓", "r")
	if err != nil || sub2.ID != sub.ID {
		t.Fatal("repeat submit should return existing submission")
	}
}

func TestSubmitBlockedWhenChecklistIncomplete(t *testing.T) {
	c, cat := testCase()
	if _, _, err := ApplySubmit(c, cat, "a", "r"); err == nil {
		t.Fatal("submit with gaps must fail")
	} else if ae, ok := err.(*APIError); !ok || ae.Code != "CHECKLIST_INCOMPLETE" {
		t.Fatalf("expected CHECKLIST_INCOMPLETE, got %v", err)
	}
}

func TestClearArticleTypeQuarantinesEverything(t *testing.T) {
	c, cat := testCase()
	if err := ApplySetArticleType(c, cat, "", "r"); err != nil {
		t.Fatal(err)
	}
	if c.ArticleType != "" {
		t.Fatal("type should be cleared")
	}
	if len(c.Attachments) != 0 {
		t.Fatal("all attachments should move to pending")
	}
	if len(c.Pending) != 2 {
		t.Fatalf("pending = %d, want manuscript+cover", len(c.Pending))
	}
	for _, p := range c.Pending {
		if p.Reason != "type_cleared" {
			t.Fatalf("reason = %s", p.Reason)
		}
	}
	cl := Evaluate(c, cat)
	if cl.HasType || cl.Submittable {
		t.Fatal("cleared type must yield no-type checklist and not submittable")
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func joinStrings(list []string) string {
	out := ""
	for i, v := range list {
		if i > 0 {
			out += ","
		}
		out += v
	}
	return out
}
