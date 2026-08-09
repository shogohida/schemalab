package schema

import "testing"

func TestIntrospect_ColumnsPKAndFK(t *testing.T) {
	ddl := `
	CREATE TABLE facilities (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL
	);
	CREATE TABLE emissions (
		id INTEGER PRIMARY KEY,
		facility_id INTEGER NOT NULL REFERENCES facilities(id),
		amount REAL NOT NULL
	);
	`
	tables, err := Introspect(ddl)
	if err != nil {
		t.Fatalf("Introspect: %v", err)
	}
	if len(tables) != 2 {
		t.Fatalf("expected 2 tables, got %d", len(tables))
	}
	if tables[0].Name != "facilities" || tables[1].Name != "emissions" {
		t.Fatalf("unexpected table order: %v, %v", tables[0].Name, tables[1].Name)
	}

	em := tables[1]
	if len(em.PrimaryKey) != 1 || em.PrimaryKey[0] != "id" {
		t.Fatalf("expected emissions PK [id], got %v", em.PrimaryKey)
	}
	if len(em.ForeignKeys) != 1 {
		t.Fatalf("expected 1 FK, got %d", len(em.ForeignKeys))
	}
	fk := em.ForeignKeys[0]
	if fk.Column != "facility_id" || fk.RefTable != "facilities" || fk.RefColumn != "id" {
		t.Fatalf("unexpected FK: %+v", fk)
	}

	want := []string{"id", "facility_id", "amount"}
	got := em.ColumnNames()
	if len(got) != len(want) {
		t.Fatalf("expected columns %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expected columns %v, got %v", want, got)
		}
	}

	nonKey := em.NonKeyColumns()
	if len(nonKey) != 2 || nonKey[0] != "facility_id" || nonKey[1] != "amount" {
		t.Fatalf("expected non-key columns [facility_id amount], got %v", nonKey)
	}
}

func TestIntrospect_CompositePrimaryKey(t *testing.T) {
	ddl := `CREATE TABLE membership (
		team_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		role TEXT NOT NULL,
		PRIMARY KEY (team_id, user_id)
	);`
	tables, err := Introspect(ddl)
	if err != nil {
		t.Fatalf("Introspect: %v", err)
	}
	pk := tables[0].PrimaryKey
	if len(pk) != 2 || pk[0] != "team_id" || pk[1] != "user_id" {
		t.Fatalf("expected composite PK [team_id user_id], got %v", pk)
	}
	nonKey := tables[0].NonKeyColumns()
	if len(nonKey) != 1 || nonKey[0] != "role" {
		t.Fatalf("expected non-key columns [role], got %v", nonKey)
	}
}

func TestIntrospect_InvalidDDL(t *testing.T) {
	if _, err := Introspect("CREATE TBLE oops (id INT);"); err == nil {
		t.Fatal("expected an error for invalid DDL, got nil")
	}
}
