CREATE TABLE entry (
	uuid         TEXT PRIMARY KEY,
	kind         TEXT NOT NULL CHECK (kind IN ('expense', 'income')),
	amount_cents INTEGER NOT NULL CHECK (amount_cents > 0),
	category_id  INTEGER NOT NULL,
	date         TEXT NOT NULL,
	store        TEXT NOT NULL,
	payer        TEXT NOT NULL,
	note         TEXT NOT NULL,
	created_at   TEXT NOT NULL
) STRICT;

-- One row holding the Categories and Payers the Pi last sent, as JSON.
CREATE TABLE snapshot (
	id         INTEGER PRIMARY KEY CHECK (id = 1),
	categories TEXT NOT NULL,
	payers     TEXT NOT NULL
) STRICT;
