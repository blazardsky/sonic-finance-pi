package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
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

	mu         sync.Mutex
	pending    []pendingEntry
	snapshots  []snapshotJSON
	deletes    [][]string
	requests   int
	unauthed   int
	failDelete bool
	down       bool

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
		w.WriteHeader(http.StatusNoContent)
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
		f.pending = slices.DeleteFunc(f.pending, func(e pendingEntry) bool { return slices.Contains(body.UUIDs, e.UUID) })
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

	if got := a.syncNow(t); got.Error != "" || got.Imported != 1 {
		t.Errorf("sync = %+v, want only the valid entry imported", got)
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
	got := a.syncNow(t)
	if got.Error == "" || got.ConsecutiveFailures != 2 || got.LastSyncAt == "" {
		t.Errorf("after two failures = %+v, want an error and 2 consecutive failures", got)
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

// The Worker refuses a whole snapshot over one over-long name. The sync still
// imports, and the refusal shows in the result.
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
