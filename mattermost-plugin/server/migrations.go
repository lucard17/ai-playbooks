package main

import (
	"database/sql"
	"fmt"
	"time"
)

// Migration is one step of the plugin's own schema. The plugin shares the server's database (PostgreSQL only), so every
// table carries the prefix aipb_ and a migration never touches a table without it; Migrate applies the steps.
type Migration struct {
	Version int
	SQL     string
}

// Migrations lists the steps in order; a step is never edited after release, a change is a new step.
var Migrations = []Migration{
	{Version: 1, SQL: `
CREATE TABLE IF NOT EXISTS aipb_version (
	playbook  TEXT    NOT NULL,
	n         INTEGER NOT NULL,
	text      TEXT    NOT NULL,
	text_sha  TEXT    NOT NULL,
	structure TEXT    NOT NULL DEFAULT '',
	shared_by TEXT    NOT NULL,
	shared_at BIGINT  NOT NULL,
	PRIMARY KEY (playbook, n)
);
CREATE TABLE IF NOT EXISTS aipb_blob (
	sha256 TEXT PRIMARY KEY,
	bytes  BYTEA NOT NULL
);
CREATE TABLE IF NOT EXISTS aipb_version_file (
	playbook TEXT    NOT NULL,
	n        INTEGER NOT NULL,
	key      TEXT    NOT NULL,
	path     TEXT    NOT NULL,
	sha256   TEXT    NOT NULL REFERENCES aipb_blob (sha256),
	exec     BOOLEAN NOT NULL,
	PRIMARY KEY (playbook, n, key)
);`},
	{Version: 2, SQL: `
CREATE TABLE IF NOT EXISTS aipb_playbook (
	name       TEXT   PRIMARY KEY,
	created_by TEXT   NOT NULL,
	created_at BIGINT NOT NULL
);`},
	{Version: 3, SQL: `
CREATE TABLE IF NOT EXISTS aipb_agreement (
	playbook       TEXT    NOT NULL,
	version        INTEGER NOT NULL,
	digest         TEXT    NOT NULL,
	entries_json   TEXT    NOT NULL,
	text_sha       TEXT    NOT NULL,
	agreed_by      TEXT    NOT NULL,
	agreed_by_name TEXT    NOT NULL,
	agreed_at      BIGINT  NOT NULL,
	via            TEXT    NOT NULL,
	record         TEXT    NOT NULL UNIQUE,
	card           TEXT    NOT NULL,
	requester      TEXT    NOT NULL,
	ended_at       BIGINT  NOT NULL DEFAULT 0,
	ended_why      TEXT    NOT NULL DEFAULT '',
	PRIMARY KEY (playbook, version)
);`},
	{Version: 4, SQL: `
CREATE TABLE IF NOT EXISTS aipb_run (
	id         TEXT    PRIMARY KEY,
	playbook   TEXT    NOT NULL,
	version    INTEGER NOT NULL,
	started_at BIGINT  NOT NULL,
	started_by TEXT    NOT NULL,
	last_at    BIGINT  NOT NULL
);
CREATE INDEX IF NOT EXISTS aipb_run_playbook ON aipb_run (playbook, started_at);
CREATE TABLE IF NOT EXISTS aipb_run_event (
	run       TEXT             NOT NULL REFERENCES aipb_run (id),
	seq       INTEGER          NOT NULL,
	ts        DOUBLE PRECISION NOT NULL,
	t         TEXT             NOT NULL,
	ev        TEXT             NOT NULL,
	step      TEXT             NOT NULL,
	actor     TEXT             NOT NULL,
	sid       TEXT             NOT NULL,
	sha       TEXT             NOT NULL,
	sfp       TEXT             NOT NULL,
	via       TEXT             NOT NULL,
	performer TEXT             NOT NULL,
	value     TEXT             NOT NULL,
	proof     TEXT             NOT NULL,
	why       TEXT             NOT NULL,
	what      TEXT             NOT NULL,
	how       TEXT             NOT NULL,
	PRIMARY KEY (run, seq)
);`},
	{Version: 5, SQL: `
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS sent_by TEXT NOT NULL DEFAULT '';`},
	// playbook-plugin-run, slice 1: who decides the marks of a run, the state a rule put it in, and where each line was written.
	// Every run that exists reads `mirror` and every line `aipb`: the tool's journal decided them.
	{Version: 6, SQL: `
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS authority TEXT NOT NULL DEFAULT 'mirror';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS state TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS origin TEXT NOT NULL DEFAULT 'aipb';
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS client_at DOUBLE PRECISION NOT NULL DEFAULT 0;
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS late BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS record TEXT NOT NULL DEFAULT '';`},
	// playbook-plugin-run, slice 2: what a request gives a run (its values, who asked and how, the version's digest it is pinned to,
	// the lock, the go card and its press, the place in the queue, the thread) and the standing agreements of concepts. A run that
	// exists reads the empty value of each: it was not requested.
	{Version: 7, SQL: `
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS values_json TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS req_trigger TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS requested_by TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS digest TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS lock_name TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS go_card TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS go_by TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS go_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS queued_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS thread TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS channel TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS aipb_run_lock ON aipb_run (lock_name) WHERE lock_name <> '';
CREATE INDEX IF NOT EXISTS aipb_run_go_card ON aipb_run (go_card) WHERE go_card <> '';
CREATE TABLE IF NOT EXISTS aipb_standing (
	playbook      TEXT   NOT NULL,
	digest        TEXT   NOT NULL,
	given_by      TEXT   NOT NULL,
	given_at      BIGINT NOT NULL,
	record        TEXT   NOT NULL UNIQUE,
	card          TEXT   NOT NULL,
	withdrawn_at  BIGINT NOT NULL DEFAULT 0,
	withdrawn_why TEXT   NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS aipb_standing_active ON aipb_standing (playbook, digest) WHERE withdrawn_at = 0;`},
	// playbook-plugin-run, slice 3: the clocks (a row per due thing, keyed so that a chain never makes a row twice), the time of the last
	// tick, and a run's stood times and stand card. A run that exists has never stood.
	{Version: 8, SQL: `
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS stood_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS stood_total BIGINT NOT NULL DEFAULT 0;
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS stand_card TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS aipb_run_stand_card ON aipb_run (stand_card) WHERE stand_card <> '';
CREATE TABLE IF NOT EXISTS aipb_clock (
	id        BIGSERIAL PRIMARY KEY,
	run       TEXT    NOT NULL REFERENCES aipb_run (id),
	kind      TEXT    NOT NULL,
	step      TEXT    NOT NULL DEFAULT '',
	performer TEXT    NOT NULL DEFAULT '',
	due_at    BIGINT  NOT NULL,
	n         INTEGER NOT NULL DEFAULT 0,
	fired_at  BIGINT  NOT NULL DEFAULT 0,
	posted_at BIGINT  NOT NULL DEFAULT 0,
	notice    TEXT    NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS aipb_clock_key ON aipb_clock (run, kind, step, performer, n);
CREATE INDEX IF NOT EXISTS aipb_clock_due ON aipb_clock (due_at) WHERE fired_at = 0;
CREATE INDEX IF NOT EXISTS aipb_clock_unposted ON aipb_clock (fired_at) WHERE fired_at > 0 AND posted_at = 0 AND notice <> '';
CREATE TABLE IF NOT EXISTS aipb_tick (
	id INTEGER PRIMARY KEY,
	at BIGINT NOT NULL
);`},
	// playbook-plugin-run, slice 5: playbooks from git (Decision 27). A version and a name from git say where they came from; a commit is
	// imported once (its sha is the key); the state of the one source is a row; the card of a version's agreement is kept on the version.
	{Version: 9, SQL: `
ALTER TABLE aipb_version ADD COLUMN IF NOT EXISTS source_sha TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_version ADD COLUMN IF NOT EXISTS source_path TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_version ADD COLUMN IF NOT EXISTS source_card TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS aipb_version_card ON aipb_version (source_card) WHERE source_card <> '';
ALTER TABLE aipb_playbook ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_playbook ADD COLUMN IF NOT EXISTS category TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_playbook ADD COLUMN IF NOT EXISTS source_path TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_playbook ADD COLUMN IF NOT EXISTS gone_at BIGINT NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS aipb_import (
	sha     TEXT    PRIMARY KEY,
	at      BIGINT  NOT NULL,
	created INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS aipb_source_state (
	id   INTEGER PRIMARY KEY,
	body TEXT    NOT NULL
);`},
	// The runs list: what the fold of a run said when the list last read it, so a filter or a sort by state does not read the events of every run.
	// A row is good while its key (the run's event count, phase and last line) is the run's own.
	{Version: 10, SQL: `
CREATE TABLE IF NOT EXISTS aipb_run_fold (
	run      TEXT    PRIMARY KEY REFERENCES aipb_run (id),
	fold_key TEXT    NOT NULL,
	state    TEXT    NOT NULL,
	waiting  BOOLEAN NOT NULL,
	awaits   TEXT    NOT NULL
);`},
	// lifecycle (Decision 42): a person may archive a playbook on a card (hidden from the list, no new run, history kept); the press that gave
	// the act is kept once, so that an old press cannot give it again. A playbook that exists reads "not archived".
	{Version: 11, SQL: `
ALTER TABLE aipb_playbook ADD COLUMN IF NOT EXISTS archived_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE aipb_playbook ADD COLUMN IF NOT EXISTS archived_by TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS aipb_act (
	record  TEXT   PRIMARY KEY,
	kind    TEXT   NOT NULL,
	subject TEXT   NOT NULL,
	at      BIGINT NOT NULL
);`},
	// lifecycle (Decision 42): a press is valid only for the state of the playbook it was made in. The card of an act is burnt with the press (a
	// card gives one act), the time of every change of the archive state is kept, a return too, and who took each act.
	{Version: 12, SQL: `
ALTER TABLE aipb_playbook ADD COLUMN IF NOT EXISTS archive_changed_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE aipb_act ADD COLUMN IF NOT EXISTS card TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_act ADD COLUMN IF NOT EXISTS actor TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS aipb_act_card ON aipb_act (kind, card) WHERE card <> '';`},
	// the page orders a card (Decision 46): a cancel of a run, an archive or a return of a playbook is asked for from the page, drawn by the plugin's bot,
	// and carried out only by the press on the card; the row says which card is for what, so that one target has one open card per kind.
	{Version: 13, SQL: `
CREATE TABLE IF NOT EXISTS aipb_order (
	card       TEXT   PRIMARY KEY,
	kind       TEXT   NOT NULL,
	target     TEXT   NOT NULL,
	why        TEXT   NOT NULL DEFAULT '',
	by         TEXT   NOT NULL,
	at         BIGINT NOT NULL,
	expires_at BIGINT NOT NULL,
	done_at    BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS aipb_order_target ON aipb_order (kind, target) WHERE done_at = 0;`},
	// start conditions (Decision 54): the number of the start: condition a run was asked on (0: no condition named).
	{Version: 14, SQL: `
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS on_cond INTEGER NOT NULL DEFAULT 0;`},
	// re-agreement of a run to a newer version (Decision 57): the digest the run was re-agreed to, and the open cards that ask for it.
	{Version: 15, SQL: `
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS reagreed TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS aipb_reagree (
  card TEXT PRIMARY KEY, run TEXT NOT NULL, version INTEGER NOT NULL, digest TEXT NOT NULL,
  requester TEXT NOT NULL, at BIGINT NOT NULL, expires_at BIGINT NOT NULL, done_at BIGINT NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS aipb_reagree_run ON aipb_reagree (run) WHERE done_at = 0;`},
	// standing permission (Decision 63): a standing agreement has an id, a term, a withdraw card in the playbook's thread; the cards the
	// plugin ordered for it; and a run remembers the standing agreement it was started under.
	{Version: 16, SQL: `
ALTER TABLE aipb_standing ADD COLUMN IF NOT EXISTS id BIGSERIAL;
CREATE UNIQUE INDEX IF NOT EXISTS aipb_standing_id ON aipb_standing (id);
ALTER TABLE aipb_standing ADD COLUMN IF NOT EXISTS term_secs BIGINT NOT NULL DEFAULT 0;
ALTER TABLE aipb_standing ADD COLUMN IF NOT EXISTS withdraw_card TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS aipb_standing_card (
	card     TEXT   PRIMARY KEY,
	playbook TEXT   NOT NULL,
	digest   TEXT   NOT NULL,
	state    TEXT   NOT NULL,
	thread   TEXT   NOT NULL,
	channel  TEXT   NOT NULL,
	at       BIGINT NOT NULL
);
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS standing_id BIGINT NOT NULL DEFAULT 0;`},
	// grants of a set of playbooks (Decision 64): a role's right to run the playbooks of a folder, a tag or a list for a term; the
	// snapshot of the set when it was given; the cards the plugin ordered for it; and a run remembers the grant it was begun under.
	{Version: 17, SQL: `
CREATE TABLE IF NOT EXISTS aipb_grant (
	id            BIGSERIAL PRIMARY KEY,
	role          TEXT   NOT NULL,
	kind          TEXT   NOT NULL,
	value         TEXT   NOT NULL,
	given_by      TEXT   NOT NULL,
	given_at      BIGINT NOT NULL,
	term_secs     BIGINT NOT NULL DEFAULT 0,
	record        TEXT   NOT NULL UNIQUE,
	card          TEXT   NOT NULL,
	withdraw_card TEXT   NOT NULL DEFAULT '',
	withdrawn_at  BIGINT NOT NULL DEFAULT 0,
	withdrawn_why TEXT   NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS aipb_grant_id ON aipb_grant (id);
CREATE TABLE IF NOT EXISTS aipb_grant_item (
	grant_id BIGINT NOT NULL,
	playbook TEXT   NOT NULL,
	digest   TEXT   NOT NULL,
	title    TEXT   NOT NULL DEFAULT '',
	PRIMARY KEY (grant_id, playbook)
);
CREATE TABLE IF NOT EXISTS aipb_grant_card (
	card       TEXT   PRIMARY KEY,
	grant_id   BIGINT NOT NULL DEFAULT 0,
	role       TEXT   NOT NULL,
	kind       TEXT   NOT NULL,
	value      TEXT   NOT NULL,
	state      TEXT   NOT NULL,
	thread     TEXT   NOT NULL,
	channel    TEXT   NOT NULL,
	at         BIGINT NOT NULL,
	set_digest TEXT   NOT NULL DEFAULT '',
	term_secs  BIGINT NOT NULL DEFAULT 0,
	term_label TEXT   NOT NULL DEFAULT ''
);
ALTER TABLE aipb_run ADD COLUMN IF NOT EXISTS grant_id BIGINT NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS aipb_run_grant ON aipb_run (grant_id) WHERE grant_id > 0;`},
	// playbook-modes, slice 3 (D99): the attempt and the round of a mark of a step with variants.
	{Version: 18, SQL: `
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS attempt INTEGER NOT NULL DEFAULT 0;
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS round INTEGER NOT NULL DEFAULT 0;`},
	// playbook-modes, slice 5 (D101): a draft step revision record's text, its revision number and fingerprint, and the
	// revision/fingerprint a mark was made under.
	{Version: 19, SQL: `
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS rev INTEGER NOT NULL DEFAULT 0;
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS fp TEXT NOT NULL DEFAULT '';
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS text_json TEXT NOT NULL DEFAULT '';`},
	// playbook-modes, slice 5b (D102): the Allow name of a one-time permit record of a draft run.
	{Version: 20, SQL: `
ALTER TABLE aipb_run_event ADD COLUMN IF NOT EXISTS op TEXT NOT NULL DEFAULT '';`},
}

// Migrate applies the steps not yet applied, all in one transaction (so a failed step leaves nothing half done), and records
// them in aipb_migration. Two plugin processes starting together are serialised by an advisory lock.
func Migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('aipb_migration'))"); err != nil {
		return err
	}
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS aipb_migration (version INTEGER PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		return err
	}
	for _, m := range Migrations {
		var one int
		switch err := tx.QueryRow("SELECT 1 FROM aipb_migration WHERE version = $1", m.Version).Scan(&one); err {
		case nil:
			continue
		case sql.ErrNoRows:
		default:
			return err
		}
		if _, err := tx.Exec(m.SQL); err != nil {
			return fmt.Errorf("migration %d: %w", m.Version, err)
		}
		if _, err := tx.Exec("INSERT INTO aipb_migration (version, applied_at) VALUES ($1, $2)", m.Version, time.Now().Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
