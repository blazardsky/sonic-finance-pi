package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// maxBackups is how many pre-migration snapshots stay on the SD card at
// once: enough to fall back past a single bad migration, not so many that
// backups themselves start crowding the card they exist to protect.
const maxBackups = 2

// schemaVersion is the user_version a fully migrated database carries. Every
// schema change bumps this by one and adds the matching case to migrate's
// switch, so deploying a new binary to the Pi is all it takes to update the
// schema on the only copy of the data. No migration library.
const schemaVersion = 27

// Set on every pooled connection, not just the first: synchronous and
// busy_timeout are per-connection settings, so a PRAGMA exec'd after Open would
// apply only to whichever connection happened to run it. journal_mode is
// persisted in the database file itself, but is set here for a fresh one.
// WAL plus synchronous=NORMAL is the SD-card longevity pairing from the README.
const dsnPragmas = "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)" +
	"&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)"

// openDB opens the database at path and brings its schema up to date.
func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?"+dsnPragmas)
	if err != nil {
		return nil, err
	}
	if err := backupBeforeMigrate(db, path); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// backupBeforeMigrate snapshots db into a "backups" directory next to path
// before migrate() changes its schema — the Pi's SD card is the only copy of
// this data, and a bad migration should be recoverable from the file sitting
// right next to it. A fresh database (user_version 0) has nothing worth
// protecting yet, and one already at schemaVersion has no migration coming.
func backupBeforeMigrate(db *sql.DB, path string) error {
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return fmt.Errorf("reading user_version: %w", err)
	}
	if v == 0 || v >= schemaVersion {
		return nil
	}

	dir := filepath.Join(filepath.Dir(path), "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating backup dir: %w", err)
	}
	dst := filepath.Join(dir, fmt.Sprintf("%s-v%d-%s.db",
		filepath.Base(path), v, time.Now().Format("20060102-150405")))
	if _, err := db.Exec("VACUUM INTO ?", dst); err != nil {
		return fmt.Errorf("backing up before migration: %w", err)
	}
	log.Printf("backed up schema v%d to %s before migrating to v%d", v, dst, schemaVersion)
	return pruneBackups(dir, filepath.Base(path))
}

// pruneBackups keeps only the maxBackups most recent snapshots for this
// database — old ones are for falling back past one bad migration, not an
// ever-growing archive on the one SD card they are meant to protect.
func pruneBackups(dir, base string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("reading backup dir: %w", err)
	}
	var backups []os.DirEntry
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), base+"-v") {
			backups = append(backups, e)
		}
	}
	// Newest first, by modification time rather than the filename's version
	// number — v9 would otherwise sort after v14 as plain strings.
	sort.Slice(backups, func(i, j int) bool {
		ti, err := backups[i].Info()
		if err != nil {
			return false
		}
		tj, err := backups[j].Info()
		if err != nil {
			return false
		}
		return ti.ModTime().After(tj.ModTime())
	})
	for _, old := range backups[min(len(backups), maxBackups):] {
		if err := os.Remove(filepath.Join(dir, old.Name())); err != nil {
			return fmt.Errorf("removing old backup %s: %w", old.Name(), err)
		}
	}
	return nil
}

// migrate brings db up to schemaVersion, applying each step in its own
// transaction. Running it against an already-current database is a no-op.
func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return fmt.Errorf("reading user_version: %w", err)
	}
	if v > schemaVersion {
		return fmt.Errorf("database is at schema version %d, newer than this binary's %d", v, schemaVersion)
	}

	for ; v < schemaVersion; v++ {
		if err := migrateStep(db, v); err != nil {
			return fmt.Errorf("migrating to schema version %d: %w", v+1, err)
		}
	}
	return nil
}

// migrateStep applies the one step that takes the schema from version v to v+1.
func migrateStep(db *sql.DB, v int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	switch v {
	case 0:
		_, err = tx.Exec(`CREATE TABLE setting (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		) STRICT`)
	case 1:
		err = migrateCategories(tx)
	case 2:
		err = migrateExpenses(tx)
	case 3:
		err = migrateLists(tx)
	case 4:
		err = migrateItems(tx)
	case 5:
		err = migrateClients(tx)
	case 6:
		err = migrateIncomes(tx)
	case 7:
		err = migrateRecurring(tx)
	case 8:
		err = migrateSkips(tx)
	case 9:
		err = migrateInvestments(tx)
	case 10:
		err = migrateGiftContractsReminders(tx)
	case 11:
		// The Payer prefill, the label-side twin of default_category_id. Text
		// rather than a reference, exactly like income.payer: the settings
		// list is a list of labels, and renaming one leaves this reading as
		// it was. "" is unset.
		_, err = tx.Exec(`ALTER TABLE client ADD COLUMN default_payer TEXT NOT NULL DEFAULT ''`)
	case 12:
		err = migrateItemPricing(tx)
	case 13:
		err = migrateItemStoreFTS(tx)
	case 14:
		err = migrateSubcategories(tx)
	case 15:
		err = migrateBolloFattura(tx)
	case 16:
		err = migrateCategoryColor(tx)
	case 17:
		err = migrateHoldingQuantityAndPrice(tx)
	case 18:
		err = migrateHoldingQuantityAdjustment(tx)
	case 19:
		err = migrateIncomeInvoiceAndExtra(tx)
	case 20:
		err = migrateHoldingCostAdjustment(tx)
	case 21:
		err = migrateSpendingIntent(tx)
	case 22:
		err = migratePlannedPurchase(tx)
	case 23:
		err = migrateExpenseRefunded(tx)
	case 24:
		err = migrateExpenseRefundReceived(tx)
	case 25:
		err = migrateItemSubcategory(tx)
	case 26:
		err = migrateEmergencyImport(tx)
	default:
		// schemaVersion was bumped without adding a case. Refusing is the whole
		// point: committing the version bump with no DDL would leave the only
		// copy of the data permanently marked as migrated when it is not.
		err = fmt.Errorf("no migration defined")
	}
	if err != nil {
		return err
	}

	// user_version is part of the transaction, but takes no bound parameter.
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
		return err
	}
	return tx.Commit()
}
