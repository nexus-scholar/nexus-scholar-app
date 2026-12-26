package workspace

import (
	"context"
	"database/sql"
	"testing"

	"github.com/nexus-scholar/scholar-discovery/discovery"
)

func TestStructuredDiscoveryFormatMigration(t *testing.T) {
	// Exercise the v12 constraint with populated, referenced sources in a disposable database.
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
 PRAGMA foreign_keys=ON;
 CREATE TABLE workspace_metadata(name TEXT);
 CREATE TABLE corpus_sources(id TEXT PRIMARY KEY,format TEXT NOT NULL CHECK(format IN ('ris','nbib')),original_bytes BLOB NOT NULL);
 CREATE TABLE corpus_records(source_id TEXT REFERENCES corpus_sources(id));
 INSERT INTO corpus_sources VALUES ('a','ris',X'00FF'),('b','nbib',X'0102');
 INSERT INTO corpus_records VALUES ('a'),('b');
 PRAGMA user_version=12;`)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateDrafts(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var retained int
	if err := db.QueryRow(`SELECT count(*) FROM corpus_sources s JOIN corpus_records r ON s.id=r.source_id
 WHERE (s.id='a' AND format='ris' AND original_bytes=X'00FF') OR (s.id='b' AND format='nbib' AND original_bytes=X'0102')`).Scan(&retained); err != nil || retained != 2 {
		t.Fatalf("retained=%d err=%v", retained, err)
	}
	if _, err := db.Exec(`INSERT INTO corpus_sources(id,format,original_bytes) VALUES ('c','discovery',X'5B5D')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO corpus_sources(id,format,original_bytes) VALUES ('d','unknown',X'00')`); err == nil {
		t.Fatal("unrecognized format permitted")
	}
}

func TestDiscoveryFingerprintsAreNotCitationSeeds(t *testing.T) {
	if _, err := normalizeChaseSeeds([]discovery.Identifier{{ProviderID: "synthetic:sha256:abc"}}); err == nil {
		t.Fatal("content fingerprint accepted as citation seed")
	}
}
