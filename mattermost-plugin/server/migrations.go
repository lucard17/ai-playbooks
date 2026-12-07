package main

// Migration is one step of the plugin's own schema. The plugin shares the server's database, so every table carries the
// prefix aipb_ and a migration never touches a table without it. The runner and the applied-versions table
// (aipb_migration) come with the SQL store (design.md, Decision 5).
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
	sha256   TEXT    NOT NULL,
	exec     BOOLEAN NOT NULL,
	PRIMARY KEY (playbook, n, key)
);`},
}
