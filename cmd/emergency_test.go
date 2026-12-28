package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// The seam for the Emergency inbox is the Worker API (spec's "Worker API"):
// a fake Worker stands where Cloudflare would, and the app is driven through
// its own HTTP surface exactly like every other test in this package.

const (
	fakeAccessID     = "test-client-id"
	fakeAccessSecret = "test-client-secret"
)

// pendingEntry is one entry as GET /api/pending hands it out.
type pendingEntry struct {
	UUID        string `json:"uuid"`
	Kind        string `json:"kind"`
	AmountCents int64  `json:"amount_cents"`
	CategoryID  int64  `json:"category_id"`
	Date        string `json:"date"`
	Store       string `json:"store"`
	Payer       string `json:"payer"`
	Note        string `json:"note"`
	CreatedAt   string `json:"created_at"`
}

type snapshotJSON struct {
	Categories []struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		AppliesTo string `json:"applies_to"`
	} `json:"categories"`
	Payers []string `json:"payers"`
}

// fakeWorker is the Worker API in memory. It refuses any request without the
// Access service-token headers, as Cloudflare Access would.
type fakeWorker struct {
	*httptest.Server

	mu           sync.Mutex
	pending      []pendingEntry
	snapshots    []snapshotJSON
	deletes      [][]string
	requests     int
	unauthed     int
	failDelete   bool
	keepOnDelete bool // answers 204 to a delete but keeps the entries
	down         bool

	refuseSnapshot bool
}

func newFakeWorker(t *testing.T) *fakeWorker {
	t.Helper()
	f := &fakeWorker{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeWorker) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	if r.Header.Get("CF-Access-Client-Id") != fakeAccessID || r.Header.Get("CF-Access-Client-Secret") != fakeAccessSecret {
		f.unauthed++
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/pending":
		json.NewEncoder(w).Encode(f.pending)
	case "PUT /api/snapshot":
		if f.refuseSnapshot {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var s snapshotJSON
		json.NewDecoder(r.Body).Decode(&s)
		f.snapshots = append(f.snapshots, s)
		// The Worker's rule: names over 100 characters are left out and listed back.
		dropped := map[string][]any{"categories": {}, "payers": {}}
		for _, c := range s.Categories {
			if utf8.RuneCountInString(c.Name) > 100 {
				dropped["categories"] = append(dropped["categories"], c.ID)
			}
		}
		for _, p := range s.Payers {
			if utf8.RuneCountInString(p) > 100 {
				dropped["payers"] = append(dropped["payers"], p)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"dropped": dropped})
	case "POST /api/delete":
		var body struct {
			UUIDs []string `json:"uuids"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		f.deletes = append(f.deletes, body.UUIDs)
		if f.failDelete {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !f.keepOnDelete {
			f.pending = slices.DeleteFunc(f.pending, func(e pendingEntry) bool { return slices.Contains(body.UUIDs, e.UUID) })
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeWorker) setPending(entries []pendingEntry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = entries
}

func (f *fakeWorker) pendingUUIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, e := range f.pending {
		out = append(out, e.UUID)
	}
	return out
}

func (f *fakeWorker) lastDelete() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.deletes) == 0 {
		return nil
	}
	return f.deletes[len(f.deletes)-1]
}

// newInboxApp is newTestApp with the Emergency inbox pointed at worker.
func newInboxApp(t *testing.T, worker *fakeWorker) *testApp {
	t.Helper()
	return newTestAppWith(t, &emergencyConfig{URL: worker.URL, ClientID: fakeAccessID, ClientSecret: fakeAccessSecret})
}

type syncStatusJSON struct {
	LastSyncAt          string `json:"last_sync_at"`
	Imported            int    `json:"imported"`
	Error               string `json:"error"`
	SnapshotError       string `json:"snapshot_error"`
	StillInInbox        int    `json:"still_in_inbox"`
	NotImported         int    `json:"not_imported"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
}

func (a *testApp) syncNow(t *testing.T) syncStatusJSON {
	t.Helper()
	var got syncStatusJSON
	if res := a.post(t, "/api/emergency/sync", nil, &got); res.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/emergency/sync = %d, want 200", res.StatusCode)
	}
	return got
}

func TestSyncImportsPendingEntriesAndDeletesThemFromTheInbox(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	spesa := a.createCategoryNamed(t, "Spesa")
	regali := a.createCategoryApplying(t, "Regali ricevuti", appliesIncome)
	worker.setPending([]pendingEntry{
		{UUID: "u-exp", Kind: "expense", AmountCents: 4250, CategoryID: spesa.ID, Date: "2026-03-10",
			Store: "Esselunga", Payer: "Nicco", Note: "pane", CreatedAt: "2026-03-10T09:00:00Z"},
		{UUID: "u-inc", Kind: "income", AmountCents: 5000, CategoryID: regali.ID, Date: "2026-03-11",
			Payer: "Zia", Note: "compleanno", CreatedAt: "2026-03-11T09:00:00Z"},
	})

	got := a.syncNow(t)

	if got.Error != "" || got.Imported != 2 || got.LastSyncAt == "" {
		t.Errorf("sync status = %+v, want 2 imported and no error", got)
	}
	exps := a.expenses(t)
	if len(exps) != 1 {
		t.Fatalf("expenses = %+v, want the one imported", exps)
	}
	e := exps[0]
	if e.OccurredOn != "2026-03-10" || e.AmountCents != 4250 || e.CategoryID != spesa.ID ||
		e.Store != "Esselunga" || e.Payer != "Nicco" || e.Note != "pane" {
		t.Errorf("imported expense = %+v", e)
	}
	incs := a.incomes(t)
	if len(incs) != 1 {
		t.Fatalf("incomes = %+v, want the one imported", incs)
	}
	in := incs[0]
	if in.PaymentDate != "2026-03-11" || in.AmountCents != 5000 || in.CategoryID != regali.ID ||
		in.Payer != "Zia" || in.Note != "compleanno" {
		t.Errorf("imported income = %+v", in)
	}

	// Indistinguishable from a typed Expense: the store joins the suggestions.
	var stores []string
	a.get(t, "/api/stores/suggest?q=esselunga", &stores)
	if len(stores) == 0 || stores[0] != "Esselunga" {
		t.Errorf("store suggestions = %v, want Esselunga", stores)
	}

	if del := worker.lastDelete(); !slices.Equal(slices.Sorted(slices.Values(del)), []string{"u-exp", "u-inc"}) {
		t.Errorf("deleted on the Worker = %v, want both UUIDs", del)
	}
	if left := worker.pendingUUIDs(); len(left) != 0 {
		t.Errorf("still pending = %v, want none", left)
	}
}

func TestSyncSendsTheSnapshotWithAccessHeadersOnEveryRequest(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	a.createCategoryApplying(t, "Regali ricevuti", appliesIncome)
	hidden := a.createCategoryNamed(t, "Vecchia")
	if res := a.patch(t, categoryPath(hidden.ID), map[string]any{"hidden": true}, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("hiding a Category = %d", res.StatusCode)
	}
	a.put(t, settingsPath, map[string]any{"payers": []string{"Nicco", "Sofi"}}, nil)

	a.syncNow(t)

	worker.mu.Lock()
	defer worker.mu.Unlock()
	if worker.requests != 2 || worker.unauthed != 0 {
		t.Errorf("requests = %d, without Access headers = %d; want snapshot, pending and none unauthenticated", worker.requests, worker.unauthed)
	}
	if len(worker.snapshots) != 1 {
		t.Fatalf("snapshots = %d, want 1", len(worker.snapshots))
	}
	s := worker.snapshots[0]
	if !slices.Equal(s.Payers, []string{"Nicco", "Sofi"}) {
		t.Errorf("snapshot payers = %v", s.Payers)
	}
	var sawGift bool
	for _, c := range s.Categories {
		if c.ID == hidden.ID {
			t.Errorf("hidden Category %q sent in the snapshot", c.Name)
		}
		if c.Name == "Regali ricevuti" {
			sawGift = c.AppliesTo == appliesIncome
		}
	}
	if !sawGift {
		t.Errorf("snapshot categories = %+v, want Regali ricevuti as income", s.Categories)
	}
}

func TestAFailedDeleteStillCountsAndIsRetriedWithoutReimporting(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	spesa := a.createCategoryNamed(t, "Spesa")
	worker.setPending([]pendingEntry{{UUID: "u-1", Kind: "expense", AmountCents: 1200, CategoryID: spesa.ID,
		Date: "2026-03-10", Payer: "Nicco"}})
	worker.mu.Lock()
	worker.failDelete = true
	worker.mu.Unlock()

	if got := a.syncNow(t); got.Error != "" || got.Imported != 1 {
		t.Errorf("sync with a failed delete = %+v, want 1 imported and no error", got)
	}
	worker.mu.Lock()
	worker.failDelete = false
	worker.mu.Unlock()

	if got := a.syncNow(t); got.Error != "" || got.Imported != 0 {
		t.Errorf("next sync = %+v, want nothing new imported", got)
	}
	if n := len(a.expenses(t)); n != 1 {
		t.Errorf("expenses = %d, want 1: the entry must never be imported twice", n)
	}
	if del := worker.lastDelete(); !slices.Equal(del, []string{"u-1"}) {
		t.Errorf("retried delete = %v, want [u-1]", del)
	}
	if left := worker.pendingUUIDs(); len(left) != 0 {
		t.Errorf("still pending = %v, want none", left)
	}
}

func (f *fakeWorker) setFailDelete(fail bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failDelete = fail
}

// Story 15: an imported entry the Worker will not delete is still in the
// inbox at its third sync (counts 0, 1, 2), and the household is told so.
func TestAnEntryStillInTheInboxAtItsThirdSyncIsAWarning(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	spesa := a.createCategoryNamed(t, "Spesa")
	worker.setPending([]pendingEntry{{UUID: "u-1", Kind: "expense", AmountCents: 1200, CategoryID: spesa.ID,
		Date: "2026-03-10", Payer: "Nicco"}})
	worker.setFailDelete(true)

	for i := 1; i <= 2; i++ {
		if got := a.syncNow(t); got.StillInInbox != 0 {
			t.Errorf("sync %d = %+v, want no warning yet", i, got)
		}
	}
	if got := a.syncNow(t); got.StillInInbox != 1 {
		t.Errorf("third sync = %+v, want 1 entry still in the inbox", got)
	}
	var status syncStatusJSON
	a.get(t, "/api/emergency/sync", &status)
	if status.StillInInbox != 1 {
		t.Errorf("GET status = %+v, want the warning", status)
	}

	// A failed sync knows nothing new: the warning stays.
	worker.mu.Lock()
	worker.down = true
	worker.mu.Unlock()
	if got := a.syncNow(t); got.StillInInbox != 1 {
		t.Errorf("failed sync = %+v, want the warning kept", got)
	}
	worker.mu.Lock()
	worker.down = false
	worker.mu.Unlock()

	// Removed by hand from the inbox: the warning clears.
	worker.setPending(nil)
	if got := a.syncNow(t); got.StillInInbox != 0 {
		t.Errorf("after removal by hand = %+v, want no warning", got)
	}
	if n := len(a.expenses(t)); n != 1 {
		t.Errorf("expenses = %d, want the one import", n)
	}
}

// The warning comes from the pending list, not from the delete's answer: a
// Worker that answers 204 yet keeps returning the entry raises it all the same.
func TestAnEntryTheWorkerKeepsDespiteA204IsAWarningAtItsThirdSync(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	spesa := a.createCategoryNamed(t, "Spesa")
	worker.setPending([]pendingEntry{{UUID: "u-1", Kind: "expense", AmountCents: 1200, CategoryID: spesa.ID,
		Date: "2026-03-10", Payer: "Nicco"}})
	worker.mu.Lock()
	worker.keepOnDelete = true
	worker.mu.Unlock()

	for i := 1; i <= 2; i++ {
		if got := a.syncNow(t); got.StillInInbox != 0 {
			t.Errorf("sync %d = %+v, want no warning yet", i, got)
		}
	}
	if got := a.syncNow(t); got.StillInInbox != 1 {
		t.Errorf("third sync = %+v, want 1 entry still in the inbox", got)
	}
	if got := a.syncNow(t); got.StillInInbox != 1 {
		t.Errorf("fourth sync = %+v, want the entry still reported, its record never pruned", got)
	}
	if n := len(a.expenses(t)); n != 1 {
		t.Errorf("expenses = %d, want the one import", n)
	}
}

// An emergency_import row guards its UUID against a second import through the
// three syncs it lives (counts 0, 1, 2); the Worker returning it again after
// that is a new entry as far as the Pi can tell. Observed from outside: a UUID
// that comes back is imported again only once its row was pruned.
func TestImportRecordsArePrunedAtTheThirdSyncOnceGoneFromTheInbox(t *testing.T) {
	entry := func(id int64) []pendingEntry {
		return []pendingEntry{{UUID: "u-1", Kind: "expense", AmountCents: 1200, CategoryID: id,
			Date: "2026-03-10", Payer: "Nicco"}}
	}
	for _, tc := range []struct {
		name         string
		emptySyncs   int
		wantExpenses int
	}{
		{"kept through the second sync", 1, 1},
		{"pruned at the third", 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := newFakeWorker(t)
			a := newInboxApp(t, worker)
			spesa := a.createCategoryNamed(t, "Spesa")
			worker.setPending(entry(spesa.ID))
			a.syncNow(t) // imported and deleted from the Worker
			for range tc.emptySyncs {
				a.syncNow(t)
			}
			worker.setPending(entry(spesa.ID))
			a.syncNow(t)
			if n := len(a.expenses(t)); n != tc.wantExpenses {
				t.Errorf("expenses = %d, want %d", n, tc.wantExpenses)
			}
		})
	}
}

func TestAnEntryWithAMissingCategoryStaysInTheInbox(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	spesa := a.createCategoryNamed(t, "Spesa")
	gone := a.createCategoryNamed(t, "Sparita")
	if res := a.delete(t, categoryPath(gone.ID)); res.StatusCode != http.StatusNoContent {
		t.Fatalf("deleting a Category = %d", res.StatusCode)
	}
	worker.setPending([]pendingEntry{
		{UUID: "u-gone", Kind: "expense", AmountCents: 900, CategoryID: gone.ID, Date: "2026-03-10", Payer: "Nicco"},
		{UUID: "u-nopayer", Kind: "income", AmountCents: 900, CategoryID: spesa.ID, Date: "2026-03-10"},
		{UUID: "u-ok", Kind: "expense", AmountCents: 700, CategoryID: spesa.ID, Date: "2026-03-10", Payer: "Nicco"},
	})

	if got := a.syncNow(t); got.Error != "" || got.Imported != 1 || got.NotImported != 2 {
		t.Errorf("sync = %+v, want only the valid entry imported and 2 reported as not imported", got)
	}
	exps := a.expenses(t)
	if len(exps) != 1 || exps[0].AmountCents != 700 {
		t.Errorf("expenses = %+v, want only the 7€ one", exps)
	}
	if n := len(a.incomes(t)); n != 0 {
		t.Errorf("incomes = %d, want the refused one left out", n)
	}
	if left := worker.pendingUUIDs(); !slices.Equal(left, []string{"u-gone", "u-nopayer"}) {
		t.Errorf("still pending = %v, want the two refused entries", left)
	}
}

func TestAFailedSyncIsRecordedAndCountedUntilOneSucceeds(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	worker.mu.Lock()
	worker.down = true
	worker.mu.Unlock()

	a.syncNow(t)
	a.syncNow(t)
	got := a.syncNow(t) // the third in a row: the Dashboard's story 16 warning
	if got.Error == "" || got.ConsecutiveFailures != 3 || got.LastSyncAt == "" {
		t.Errorf("after three failures = %+v, want an error and 3 consecutive failures", got)
	}
	var status syncStatusJSON
	a.get(t, "/api/emergency/sync", &status)
	if status != got {
		t.Errorf("GET status = %+v, want what the last sync answered %+v", status, got)
	}

	worker.mu.Lock()
	worker.down = false
	worker.mu.Unlock()
	if got := a.syncNow(t); got.Error != "" || got.ConsecutiveFailures != 0 {
		t.Errorf("after a success = %+v, want no error and the count reset", got)
	}
}

// Wrong credentials are refused by Access; the sync fails rather than
// pretending the inbox was empty.
func TestRejectedCredentialsFailTheSync(t *testing.T) {
	worker := newFakeWorker(t)
	a := newTestAppWith(t, &emergencyConfig{URL: worker.URL, ClientID: fakeAccessID, ClientSecret: "wrong"})
	if got := a.syncNow(t); got.Error == "" {
		t.Errorf("sync with a rejected token = %+v, want an error", got)
	}
}

// The Worker refuses a malformed snapshot whole. The sync still imports, and
// the refusal shows in the result.
func TestARefusedSnapshotIsReportedButDoesNotFailTheSync(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	spesa := a.createCategoryNamed(t, "Spesa")
	worker.setPending([]pendingEntry{{UUID: "u-1", Kind: "expense", AmountCents: 1200, CategoryID: spesa.ID,
		Date: "2026-03-10", Payer: "Nicco"}})
	worker.mu.Lock()
	worker.refuseSnapshot = true
	worker.mu.Unlock()

	got := a.syncNow(t)
	if got.Error != "" || got.Imported != 1 || got.SnapshotError == "" || got.ConsecutiveFailures != 0 {
		t.Errorf("sync with a refused snapshot = %+v, want 1 imported, no error, a snapshot error", got)
	}
}

// Names over 100 characters are left out by the Worker and the rest is kept:
// the sync says which ones, by name, shortened so the message stays readable.
func TestOverLongNamesLeftOutOfTheSnapshotAreReportedByName(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	a.createCategoryNamed(t, "Spesa")
	longCategory := "Categoria " + strings.Repeat("c", 100)
	long := a.createCategoryNamed(t, longCategory)
	longPayer := "Persona " + strings.Repeat("p", 100)
	a.put(t, settingsPath, map[string]any{"payers": []string{"Nicco", longPayer}}, nil)

	got := a.syncNow(t)

	if got.Error != "" || got.SnapshotError == "" {
		t.Fatalf("sync = %+v, want a snapshot error and no sync error", got)
	}
	for _, want := range []string{"Categoria ccc", "Persona ppp", "…"} {
		if !strings.Contains(got.SnapshotError, want) {
			t.Errorf("snapshot error %q does not mention %q", got.SnapshotError, want)
		}
	}
	for _, full := range []string{longCategory, longPayer, "Spesa", "Nicco"} {
		if strings.Contains(got.SnapshotError, full) {
			t.Errorf("snapshot error %q names %q in full, want only the dropped ones, shortened", got.SnapshotError, full)
		}
	}

	// Nothing dropped: no snapshot error.
	a.put(t, settingsPath, map[string]any{"payers": []string{"Nicco"}}, nil)
	a.patch(t, categoryPath(long.ID), map[string]any{"hidden": true}, nil)
	if got := a.syncNow(t); got.SnapshotError != "" {
		t.Errorf("sync with short names = %+v, want no snapshot error", got)
	}
}

func (f *fakeWorker) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// Story 9: the daily sync runs 24 h after the last attempt, whoever made it,
// and once at startup when the last one is older than that or never happened.
func TestTheDailySyncRuns24HoursAfterTheLastAttempt(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)

	if wait := a.inbox.syncIfDue(); wait != 24*time.Hour || worker.requestCount() == 0 {
		t.Fatalf("never synced: waited %v after %d requests, want a sync and 24h", wait, worker.requestCount())
	}
	synced := worker.requestCount()

	a.moveClock(testClock.Add(23 * time.Hour))
	if wait := a.inbox.syncIfDue(); wait != time.Hour || worker.requestCount() != synced {
		t.Errorf("23h later: wait %v, requests %d; want no sync and 1h to go", wait, worker.requestCount())
	}

	a.syncNow(t) // a manual sync is an attempt too
	synced = worker.requestCount()
	a.moveClock(testClock.Add(25 * time.Hour))
	if wait := a.inbox.syncIfDue(); wait != 22*time.Hour || worker.requestCount() != synced {
		t.Errorf("2h after a manual sync: wait %v, requests %d; want no sync and 22h to go", wait, worker.requestCount())
	}

	a.moveClock(testClock.Add(47 * time.Hour))
	if wait := a.inbox.syncIfDue(); wait != 24*time.Hour || worker.requestCount() == synced {
		t.Errorf("24h after the manual sync: wait %v, want a sync and 24h", wait)
	}
}

// A Pi Zero booted without network time reads 1970: neither a sync nor a due
// time is computed from that clock, it is asked again shortly instead.
func TestTheDailySyncWaitsForASaneClock(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	a.moveClock(time.Date(1970, 1, 1, 0, 0, 10, 0, time.UTC))

	if wait := a.inbox.syncIfDue(); wait <= 0 || wait >= time.Hour || worker.requestCount() != 0 {
		t.Errorf("unset clock: wait %v, requests %d; want no sync and a short retry", wait, worker.requestCount())
	}
	a.moveClock(testClock)
	if a.inbox.syncIfDue(); worker.requestCount() == 0 {
		t.Errorf("clock set, never synced: want the catch-up sync")
	}
}

func TestSyncNeedsASession(t *testing.T) {
	worker := newFakeWorker(t)
	a := newInboxApp(t, worker)
	a.post(t, "/api/logout", nil, nil)

	if res := a.post(t, "/api/emergency/sync", nil, nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("POST /api/emergency/sync without a session = %d, want 401", res.StatusCode)
	}
	worker.mu.Lock()
	defer worker.mu.Unlock()
	if worker.requests != 0 {
		t.Errorf("Worker requests = %d, want none", worker.requests)
	}
}

func TestUnconfiguredInboxHasNoSyncEndpoint(t *testing.T) {
	a := newTestApp(t)
	if res := a.post(t, "/api/emergency/sync", nil, nil); res.StatusCode == http.StatusOK {
		t.Errorf("POST /api/emergency/sync unconfigured = %d, want no such endpoint", res.StatusCode)
	}
	if res := a.get(t, "/api/emergency/sync", nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("GET /api/emergency/sync unconfigured = %d, want 404", res.StatusCode)
	}
}

func TestInboxConfigNeedsAllThreeVariablesOrNone(t *testing.T) {
	for _, tc := range []struct {
		name              string
		url, id, secret   string
		wantOn, wantError bool
	}{
		{"none", "", "", "", false, false},
		{"all", "https://inbox.example", "id", "secret", true, false},
		{"url only", "https://inbox.example", "", "", false, true},
		{"no secret", "https://inbox.example", "id", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envEmergencyURL, tc.url)
			t.Setenv(envEmergencyClientID, tc.id)
			t.Setenv(envEmergencyClientSecret, tc.secret)
			cfg, err := emergencyConfigFromEnv()
			if (cfg != nil) != tc.wantOn || (err != nil) != tc.wantError {
				t.Errorf("config = %+v, err = %v; want on=%v error=%v", cfg, err, tc.wantOn, tc.wantError)
			}
		})
	}
}
