package analyze

import (
	"testing"

	"schemalab/internal/schema"
)

func table(name string, pk []string, cols ...string) schema.Table {
	t := schema.Table{Name: name, PrimaryKey: pk}
	for _, c := range cols {
		t.Columns = append(t.Columns, schema.Column{Name: c, Type: "TEXT"})
	}
	return t
}

func TestDetectViolations_FindsRedundantDependency(t *testing.T) {
	tbl := table("emissions_naive", []string{"id"},
		"id", "facility_id", "facility_name", "amount")

	rows := []map[string]any{
		{"id": 1, "facility_id": 1, "facility_name": "Tokyo Plant", "amount": 10.0},
		{"id": 2, "facility_id": 1, "facility_name": "Tokyo Plant", "amount": 12.0},
		{"id": 3, "facility_id": 2, "facility_name": "Osaka Plant", "amount": 9.0},
		{"id": 4, "facility_id": 2, "facility_name": "Osaka Plant", "amount": 15.0},
	}

	violations := DetectViolations(tbl, rows)
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %d: %+v", len(violations), violations)
	}
	v := violations[0]
	if v.Determinant != "facility_id" {
		t.Fatalf("expected determinant facility_id, got %s", v.Determinant)
	}
	if len(v.Dependents) != 1 || v.Dependents[0] != "facility_name" {
		t.Fatalf("expected dependents [facility_name], got %v", v.Dependents)
	}
	if v.SuggestedTable != "facilities" {
		t.Fatalf("expected suggested table 'facilities', got %s", v.SuggestedTable)
	}
}

func TestDetectViolations_NoRedundancyNoViolation(t *testing.T) {
	// Every facility_id value is unique, so there's no repeated group to
	// find redundancy in — a 1:1 lookup by primary key is not a violation.
	tbl := table("facilities", []string{"id"}, "id", "name", "address")
	rows := []map[string]any{
		{"id": 1, "name": "Tokyo Plant", "address": "1-1 Chiyoda"},
		{"id": 2, "name": "Osaka Plant", "address": "2-2 Naniwa"},
		{"id": 3, "name": "Nagoya Plant", "address": "3-3 Naka"},
	}
	if v := DetectViolations(tbl, rows); len(v) != 0 {
		t.Fatalf("expected no violations, got %+v", v)
	}
}

func TestDetectViolations_NullDoesNotManufactureDependency(t *testing.T) {
	// scope3_category_id repeats, but fuel_type is NULL throughout — that
	// should not be reported as "category determines fuel_type=NULL".
	tbl := table("emissions", []string{"id"},
		"id", "facility_id", "fuel_type", "scope3_category_id")
	rows := []map[string]any{
		{"id": 1, "facility_id": 1, "fuel_type": nil, "scope3_category_id": "cat6"},
		{"id": 2, "facility_id": 2, "fuel_type": nil, "scope3_category_id": "cat6"},
		{"id": 3, "facility_id": 1, "fuel_type": "diesel", "scope3_category_id": nil},
		{"id": 4, "facility_id": 2, "fuel_type": "diesel", "scope3_category_id": nil},
	}
	for _, v := range DetectViolations(tbl, rows) {
		for _, d := range v.Dependents {
			if d == "fuel_type" {
				t.Fatalf("fuel_type should not be reported as a dependent when its shared value is NULL: %+v", v)
			}
		}
	}
}

func TestDetectViolations_EachColumnReportedAtMostOnce(t *testing.T) {
	// facility_id and facility_name are in 1:1 correspondence in this
	// sample (a symmetric dependency) — facility_name should only appear
	// as a Dependent once, not once per direction.
	tbl := table("emissions_naive", []string{"id"},
		"id", "facility_id", "facility_name", "amount")
	rows := []map[string]any{
		{"id": 1, "facility_id": 1, "facility_name": "Tokyo Plant", "amount": 10.0},
		{"id": 2, "facility_id": 1, "facility_name": "Tokyo Plant", "amount": 12.0},
		{"id": 3, "facility_id": 2, "facility_name": "Osaka Plant", "amount": 9.0},
		{"id": 4, "facility_id": 2, "facility_name": "Osaka Plant", "amount": 15.0},
	}
	seenAsDependent := map[string]int{}
	for _, v := range DetectViolations(tbl, rows) {
		for _, d := range v.Dependents {
			seenAsDependent[d]++
		}
	}
	for col, n := range seenAsDependent {
		if n > 1 {
			t.Fatalf("column %s reported as a dependent %d times, want at most 1", col, n)
		}
	}
}
