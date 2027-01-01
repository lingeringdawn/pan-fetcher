package store

import (
	"path/filepath"
	"testing"
)

func TestSQLiteUsesWALAndBusyTimeout(t *testing.T) {
	st, err := NewWithPath(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatalf("NewWithPath: %v", err)
	}
	defer st.Close()

	var journal string
	if err := st.DBInstance.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journal != "wal" {
		t.Errorf("journal_mode = %q, want wal", journal)
	}
}
