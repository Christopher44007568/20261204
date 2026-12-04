package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"time"

	"l10nsignoff/internal/api"
	"l10nsignoff/internal/l10n"
)

func main() {
	store := l10n.NewStore()
	srv := api.NewServer(store)
	// Make the sign-off endpoint fail twice to demonstrate retry.
	srv.FailNext("POST /api/signoffs", 2)
	ts := httptest.NewServer(srv)
	defer ts.Close()

	client := api.NewClient(ts.URL)
	client.Retry = l10n.RetryConfig{
		MaxAttempts: 5,
		BaseDelay:   20 * time.Millisecond,
		MaxDelay:    200 * time.Millisecond,
		Sleep:       time.Sleep,
	}

	section("1. Source text and independent per-language review steps")
	if _, err := client.UpsertSource("greeting", "Hello welcome"); err != nil {
		panic(err)
	}
	if _, err := client.UpsertSource("farewell", "Good bye"); err != nil {
		panic(err)
	}
	for _, lang := range []string{"de-DE", "ja-JP"} {
		post(client, "/api/languages/"+lang+"/steps",
			apiSteps(lang))
		post(client, "/api/translations/"+lang, map[string]string{"key": "greeting", "text": "Hallo"})
		post(client, "/api/translations/"+lang, map[string]string{"key": "farewell", "text": "Tschuess"})
	}

	section("2. Per-language glossary and term check locates differences")
	put(client, "/api/glossaries/de-DE", map[string]any{
		"rules": []map[string]string{{"sourceTerm": "welcome", "requiredTerm": "Willkommen"}},
	})
	var violations []l10n.TermViolation
	must(client.Do("GET", "/api/glossaries/de-DE/violations", nil, &violations))
	fmt.Printf("de-DE term violations: %s\n", jsonLine(violations))

	// Fix the violation, then approve each independent step and sign off.
	post(client, "/api/translations/de-DE", map[string]string{"key": "greeting", "text": "Hallo Willkommen"})
	for _, lang := range []string{"de-DE", "ja-JP"} {
		for _, step := range []string{"translator", "reviewer"} {
			post(client, "/api/reviews/"+lang+"/"+step, map[string]string{"by": "owner"})
		}
	}

	section("3. Sign-off with automatic retry (2 transient 503s)")
	de, err := client.SignOff("de-DE", "lead")
	must(err)
	ja, err := client.SignOff("ja-JP", "lead")
	must(err)
	fmt.Printf("de-DE signed off at %s; ja-JP signed off at %s\n", de.At, ja.At)

	demoSourceChange(client)
	demoRollback(client)
	demoRestore(client, store)
}

func demoSourceChange(client *api.Client) {
	section("4. Source change lists exact keys and invalidates only referencing languages")
	rep, err := client.UpsertSource("greeting", "Hello warm welcome")
	must(err)
	fmt.Printf("changed keys=%v affected=%s\n", rep.ChangedKeys, jsonLine(rep.AffectedLanguages))

	section("5. Pre-publish readiness lists languages not re-signed off")
	var readiness l10n.PublishReport
	must(client.Do("GET", "/api/publish/readiness", nil, &readiness))
	fmt.Printf("not re-signed off: %v | ready: %v\n",
		readiness.NotReSignedOff, readiness.ReadyLanguages)
}

func demoRollback(client *api.Client) {
	section("6. Rollback one language while preserving the other")
	post(client, "/api/signoffs/ja-JP/rollback", nil)
	var ja l10n.LanguageStatus
	must(client.Do("GET", "/api/languages/ja-JP/status", nil, &ja))
	var de l10n.LanguageStatus
	must(client.Do("GET", "/api/languages/de-DE/status", nil, &de))
	fmt.Printf("ja-JP valid=%v reasons=%v | de-DE valid=%v\n",
		ja.SignOff.Valid(), ja.SignOff.InvalidationReasons, de.SignOff.Valid())
}

func demoRestore(client *api.Client, store *l10n.Store) {
	section("7. Restore upserts existing objects instead of duplicating")
	snap := store.Snapshot()
	var rep l10n.RestoreReport
	must(client.Do("POST", "/api/restore",
		map[string]any{"snapshot": snap, "filter": l10n.RestoreFilter{}}, &rep))
	fmt.Printf("restore report: %s (source keys now: %d)\n",
		jsonLine(rep), len(store.SourceKeys()))
}

func apiSteps(string) any {
	return map[string]any{"steps": []string{"translator", "reviewer"}}
}

func post(c *api.Client, path string, body any) { must(c.Do("POST", path, body, nil)) }
func put(c *api.Client, path string, body any)  { must(c.Do("PUT", path, body, nil)) }

func section(title string) { fmt.Printf("\n== %s ==\n", title) }

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func jsonLine(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
