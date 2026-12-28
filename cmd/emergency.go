package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// The Emergency inbox (spec: .scratch/emergency-inbox/spec.md) is a Cloudflare
// Worker that takes new Expenses and Incomes while the Pi is unreachable. The
// Worker never calls the Pi: the Pi pulls, over ordinary outbound HTTPS, with
// an Access service token on every request.

// The three environment variables that turn the feature on, read like
// TLS_CERT_FILE. All unset is the household without an inbox (story 18).
const (
	envEmergencyURL          = "EMERGENCY_INBOX_URL"
	envEmergencyClientID     = "EMERGENCY_INBOX_CLIENT_ID"
	envEmergencyClientSecret = "EMERGENCY_INBOX_CLIENT_SECRET"
)

type emergencyConfig struct {
	URL, ClientID, ClientSecret string
}

// emergencyConfigFromEnv returns nil with no error when none of the three is
// set, and nil with an error when only some are: a half-configured inbox stays
// off rather than syncing with credentials that cannot work.
func emergencyConfigFromEnv() (*emergencyConfig, error) {
	c := emergencyConfig{
		URL:          os.Getenv(envEmergencyURL),
		ClientID:     os.Getenv(envEmergencyClientID),
		ClientSecret: os.Getenv(envEmergencyClientSecret),
	}
	switch {
	case c.URL == "" && c.ClientID == "" && c.ClientSecret == "":
		return nil, nil
	case c.URL == "" || c.ClientID == "" || c.ClientSecret == "":
		return nil, fmt.Errorf("emergency inbox off: set all of %s, %s and %s, or none of them",
			envEmergencyURL, envEmergencyClientID, envEmergencyClientSecret)
	}
	c.URL = strings.TrimRight(c.URL, "/")
	return &c, nil
}

// migrateEmergencyImport is schema step 26: the record of every inbox entry
// ever imported, keyed on the Worker's UUID, so an entry whose delete failed is
// never imported a second time (story 12). Exactly the spec's Schema section.
func migrateEmergencyImport(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE emergency_import (
		uuid         TEXT PRIMARY KEY,
		kind         TEXT NOT NULL CHECK (kind IN ('expense', 'income')),
		record_id    INTEGER NOT NULL,
		imported_at  TEXT NOT NULL,
		syncs_since  INTEGER NOT NULL DEFAULT 0
	) STRICT`)
	return err
}

// emergencySyncKey holds the last sync's outcome as one JSON setting row: when
// it was attempted, how many entries it imported or why it failed, and how
// many syncs in a row have failed (the daily timer and warnings build on it).
const emergencySyncKey = "emergency_sync"

type emergencySyncStatus struct {
	LastSyncAt          string `json:"last_sync_at"`
	Imported            int    `json:"imported"`
	Error               string `json:"error"`
	SnapshotError       string `json:"snapshot_error"` // a refused snapshot, or names it left out; neither fails a sync
	ConsecutiveFailures int    `json:"consecutive_failures"`
	// The Dashboard's warnings: imported entries the Worker still holds at their
	// third sync (story 15), and entries left in the inbox because their
	// Category is gone or the checks refused them (story 17).
	StillInInbox int `json:"still_in_inbox"`
	NotImported  int `json:"not_imported"`
}

func readEmergencySyncStatus(db *sql.DB) (emergencySyncStatus, error) {
	var s emergencySyncStatus
	raw, err := getSetting(db, emergencySyncKey)
	if err != nil || raw == "" {
		return s, err
	}
	return s, json.Unmarshal([]byte(raw), &s)
}

// emergencyEntry is one pending entry as the Worker's GET /api/pending hands
// it out. Date is occurred_on for an Expense and payment_date for an Income.
type emergencyEntry struct {
	UUID        string `json:"uuid"`
	Kind        string `json:"kind"`
	AmountCents int64  `json:"amount_cents"`
	CategoryID  int64  `json:"category_id"`
	Date        string `json:"date"`
	Store       string `json:"store"`
	Payer       string `json:"payer"`
	Note        string `json:"note"`
}

type emergencyInbox struct {
	db     *sql.DB
	now    func() time.Time
	cfg    emergencyConfig
	client *http.Client
	mu     sync.Mutex // one sync at a time, or syncs_since would count one sync twice
}

func newEmergencyInbox(db *sql.DB, now func() time.Time, cfg emergencyConfig) *emergencyInbox {
	return &emergencyInbox{db: db, now: now, cfg: cfg, client: &http.Client{
		Timeout: 30 * time.Second,
		// Access answers a refused token with a redirect to its login page; following
		// it would hand the secret header to another URL and decode HTML as JSON.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// call sends one request to the Worker with the Access headers, and decodes the
// JSON answer into dst when dst is non-nil.
func (x *emergencyInbox) call(method, path string, body, dst any) error {
	var r io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, x.cfg.URL+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("CF-Access-Client-Id", x.cfg.ClientID)
	req.Header.Set("CF-Access-Client-Secret", x.cfg.ClientSecret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := x.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("%s %s: %s", method, path, res.Status)
	}
	if dst == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(dst); err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	return nil
}

// sync runs one sync and records its outcome. The error is only ever the
// outcome failing to save; a sync that failed is a status with Error set.
func (x *emergencyInbox) sync() (emergencySyncStatus, error) {
	x.mu.Lock()
	defer x.mu.Unlock()

	prev, err := readEmergencySyncStatus(x.db)
	if err != nil {
		return prev, err
	}
	s := emergencySyncStatus{LastSyncAt: x.now().Format(time.RFC3339)}
	if err := x.pushSnapshot(); err != nil {
		log.Printf("emergency inbox: snapshot not (fully) sent, retried next sync: %v", err)
		s.SnapshotError = err.Error()
	}
	if err := x.run(&s); err != nil {
		log.Printf("emergency inbox: sync failed: %v", err)
		s.Error = err.Error()
		s.ConsecutiveFailures = prev.ConsecutiveFailures + 1
		// A failed sync learned nothing about the inbox: its warnings stand.
		s.StillInInbox, s.NotImported = prev.StillInInbox, prev.NotImported
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return s, err
	}
	return s, setSetting(x.db, emergencySyncKey, string(encoded))
}

// emergencySyncEvery is the daily sync's period, counted from the last attempt
// (manual ones included) rather than set to an hour of the day: the Pi Zero
// may boot with no idea what hour it is (spec's Pi decisions).
const emergencySyncEvery = 24 * time.Hour

// clockRetry is how soon the timer asks again while the clock is unset.
const clockRetry = 5 * time.Minute

// syncDaily is the in-process daily timer: its first pass is the startup
// catch-up. It sleeps on Go's monotonic clock and re-reads the wall clock on
// waking, so a clock set by NTP meanwhile is picked up at the next pass.
func (x *emergencyInbox) syncDaily() {
	for {
		time.Sleep(x.syncIfDue())
	}
}

// syncIfDue syncs when the last attempt is 24 h old or there was none, and says
// how long to wait before asking again. With the clock unset (clockSane) it
// neither syncs nor trusts a due time: imports would be stamped 1970 and the
// last attempt would read as decades old, so it waits for network time.
func (x *emergencyInbox) syncIfDue() time.Duration {
	if !clockSane(x.now) {
		return clockRetry
	}
	s, err := readEmergencySyncStatus(x.db)
	if err != nil {
		log.Printf("emergency inbox: last sync unreadable, syncing now: %v", err)
	}
	// An unparsable time is "never". One in the future means the clock went
	// back: waiting for it would have no bound, so that is a sync now too.
	if last, err := time.Parse(time.RFC3339, s.LastSyncAt); err == nil {
		if wait := emergencySyncEvery - x.now().Sub(last); wait > 0 && wait <= emergencySyncEvery {
			return wait
		}
	}
	if _, err := x.sync(); err != nil {
		log.Printf("emergency inbox: sync outcome not saved: %v", err)
	}
	return emergencySyncEvery
}

// run is the rest of a sync after the snapshot: fetch the pending list, import
// what was never imported, then delete from the Worker everything already on
// the Pi. It fails only when the pending list could not be fetched (spec's
// Settled rules): a failed delete is logged and retried next sync.
func (x *emergencyInbox) run(s *emergencySyncStatus) error {
	var pending []emergencyEntry
	if err := x.call(http.MethodGet, "/api/pending", nil, &pending); err != nil {
		return err
	}
	returned := []string{}
	for _, p := range pending {
		returned = append(returned, p.UUID)
	}
	uuids, err := json.Marshal(returned)
	if err != nil {
		return err
	}
	// The pending list is in, so this sync is a successful one: every entry
	// imported before it has now lived through one more. A row at its third
	// sync (counts 0, 1, 2) that the Worker no longer returns has done its job
	// (spec's Schema).
	if _, err := x.db.Exec(`UPDATE emergency_import SET syncs_since = syncs_since + 1`); err != nil {
		return err
	}
	if _, err := x.db.Exec(`DELETE FROM emergency_import WHERE syncs_since >= 2
		AND uuid NOT IN (SELECT value FROM json_each(?))`, string(uuids)); err != nil {
		return err
	}
	// Story 15 counts what the Worker returned, whatever this sync's delete answers.
	if err := x.db.QueryRow(`SELECT COUNT(*) FROM emergency_import WHERE syncs_since >= 2
		AND uuid IN (SELECT value FROM json_each(?))`, string(uuids)).Scan(&s.StillInInbox); err != nil {
		return err
	}

	onPi := []string{}
	for _, p := range pending {
		var seen int
		if err := x.db.QueryRow(`SELECT COUNT(*) FROM emergency_import WHERE uuid = ?`, p.UUID).Scan(&seen); err != nil {
			return err
		}
		if seen == 0 {
			if err := x.importEntry(p); err != nil {
				// A missing Category or a refused entry stays on the Worker (story 17).
				log.Printf("emergency inbox: entry %s not imported, left in the inbox: %v", p.UUID, err)
				s.NotImported++
				continue
			}
			s.Imported++
		}
		onPi = append(onPi, p.UUID)
	}
	if len(onPi) == 0 {
		return nil
	}
	if err := x.call(http.MethodPost, "/api/delete", map[string][]string{"uuids": onPi}, nil); err != nil {
		log.Printf("emergency inbox: delete failed, retried next sync: %v", err)
	}
	return nil
}

// pushSnapshot replaces the Worker's Category and Payer lists with the Pi's:
// non-hidden Categories, and the Payers as listed in Impostazioni (story 14).
func (x *emergencyInbox) pushSnapshot() error {
	type snapshotCategory struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		AppliesTo string `json:"applies_to"`
	}
	rows, err := x.db.Query(`SELECT id, name, applies_to FROM category WHERE hidden = 0 ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	defer rows.Close()
	categories := []snapshotCategory{}
	for rows.Next() {
		var c snapshotCategory
		if err := rows.Scan(&c.ID, &c.Name, &c.AppliesTo); err != nil {
			return err
		}
		categories = append(categories, c)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	payers, err := getList(x.db, payersKey)
	if err != nil {
		return err
	}
	var res struct {
		Dropped struct {
			Categories []int64  `json:"categories"`
			Payers     []string `json:"payers"`
		} `json:"dropped"`
	}
	err = x.call(http.MethodPut, "/api/snapshot", map[string]any{"categories": categories, "payers": payers}, &res)
	if errors.Is(err, io.EOF) {
		return nil // an empty answer (a Worker from before the dropped list) dropped nothing
	}
	if err != nil {
		return err
	}
	// The Worker leaves out names over 100 characters and keeps the rest.
	var names []string
	for _, c := range categories {
		if slices.Contains(res.Dropped.Categories, c.ID) {
			names = append(names, "categoria «"+shorten(c.Name)+"»")
		}
	}
	for _, p := range res.Dropped.Payers {
		names = append(names, "persona «"+shorten(p)+"»")
	}
	if len(names) > 0 {
		return fmt.Errorf("nomi oltre 100 caratteri, non inviati: %s", strings.Join(names, ", "))
	}
	return nil
}

// shorten keeps a dropped name recognisable without repeating all of it.
func shorten(name string) string {
	if r := []rune(name); len(r) > 30 {
		return string(r[:30]) + "…"
	}
	return name
}

// importEntry saves one entry through the same checks and insert as the create
// handlers (story 11), in one transaction with its emergency_import row.
func (x *emergencyInbox) importEntry(p emergencyEntry) error {
	var refused refusal
	var save func(tx *sql.Tx) (int64, error)
	switch p.Kind {
	case "expense":
		e := expense{OccurredOn: p.Date, AmountCents: p.AmountCents, CategoryID: p.CategoryID,
			Store: p.Store, Payer: p.Payer, Note: p.Note}
		// The Expense form pre-fills Spending intent from the Category's default;
		// a missing Category leaves it nil and checkExpense refuses the entry.
		x.db.QueryRow(`SELECT spending_intent FROM category WHERE id = ?`, p.CategoryID).Scan(&e.SpendingIntent)
		if !checkExpense(&refused, x.db, &e) {
			return refused.err()
		}
		save = func(tx *sql.Tx) (int64, error) { err := insertExpense(tx, &e, x.now); return e.ID, err }
	case "income":
		// Bollo on, like the create handler and the Income form.
		in := income{AmountCents: p.AmountCents, CategoryID: p.CategoryID, Payer: p.Payer,
			PaymentDate: p.Date, Note: p.Note, BolloFattura: true}
		if !checkIncome(&refused, x.db, &in) {
			return refused.err()
		}
		save = func(tx *sql.Tx) (int64, error) { err := insertIncome(tx, &in, x.now); return in.ID, err }
	default:
		return fmt.Errorf("unknown kind %q", p.Kind)
	}

	tx, err := x.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := save(tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO emergency_import (uuid, kind, record_id, imported_at) VALUES (?, ?, ?, ?)`,
		p.UUID, p.Kind, id, x.now().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// refusal is the ResponseWriter checkExpense and checkIncome answer into when
// the caller is the import rather than a request, so the rules stay in one place.
type refusal struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *refusal) Header() http.Header {
	if r.header == nil {
		r.header = http.Header{}
	}
	return r.header
}
func (r *refusal) WriteHeader(status int)      { r.status = status }
func (r *refusal) Write(b []byte) (int, error) { return r.body.Write(b) }
func (r *refusal) err() error {
	return fmt.Errorf("refused (%d): %s", r.status, bytes.TrimSpace(r.body.Bytes()))
}

func handleEmergencyStatus(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, err := readEmergencySyncStatus(db)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, s)
	}
}

// handleEmergencySync is "Sincronizza ora": it answers 200 with the outcome
// either way, because a sync that failed still ran and its error is the result.
func handleEmergencySync(x *emergencyInbox) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, err := x.sync()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, s)
	}
}
