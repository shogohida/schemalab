package scenarios

import (
	"testing"

	"schemalab/internal/analyze"
	"schemalab/internal/schema"
)

func analyzeAll(t *testing.T, v SchemaVariant) map[string][]analyze.Violation {
	t.Helper()
	tables, err := schema.Introspect(v.DDL)
	if err != nil {
		t.Fatalf("Introspect(%s): %v", v.Name, err)
	}
	out := map[string][]analyze.Violation{}
	for _, tbl := range tables {
		rows, ok := v.Data[tbl.Name]
		if !ok {
			continue
		}
		out[tbl.Name] = analyze.DetectViolations(tbl, rows)
	}
	return out
}

func totalViolations(byTable map[string][]analyze.Violation) int {
	n := 0
	for _, vs := range byTable {
		n += len(vs)
	}
	return n
}

func TestEmissions_NaiveHasViolations_NormalizedDoesNot(t *testing.T) {
	s := Emissions()

	naiveViolations := analyzeAll(t, s.Naive)
	if n := totalViolations(naiveViolations); n == 0 {
		t.Fatal("expected the naive emissions schema to have at least one normalization violation")
	}
	// facility_id -> facility_name/facility_address and fuel_type ->
	// activity_type/emission_factor are the two redundant dependencies the
	// naive sample data is constructed to contain.
	det := map[string]bool{}
	for _, v := range naiveViolations["emissions_naive"] {
		det[v.Determinant] = true
	}
	if !det["facility_id"] {
		t.Errorf("expected a facility_id violation, got determinants: %v", det)
	}
	if !det["fuel_type"] {
		t.Errorf("expected a fuel_type violation, got determinants: %v", det)
	}

	normalizedViolations := analyzeAll(t, s.Normalized)
	if n := totalViolations(normalizedViolations); n != 0 {
		t.Fatalf("expected the normalized schema to have no violations, got %d: %+v", n, normalizedViolations)
	}
}

func TestEmissionsWithScope3_NaiveGainsAViolation_NormalizedStaysClean(t *testing.T) {
	baseline := analyzeAll(t, Emissions().Naive)
	baselineCount := totalViolations(baseline)

	res := EmissionsWithScope3()

	afterNaive := analyzeAll(t, res.Naive)
	afterCount := totalViolations(afterNaive)
	if afterCount <= baselineCount {
		t.Fatalf("expected adding the Scope 3 columns to the naive schema to introduce a new violation: before=%d after=%d", baselineCount, afterCount)
	}

	det := map[string]bool{}
	for _, v := range afterNaive["emissions_naive"] {
		det[v.Determinant] = true
	}
	if !det["scope3_category_id"] {
		t.Errorf("expected a scope3_category_id violation after the requirement, got determinants: %v", det)
	}

	afterNormalized := analyzeAll(t, res.Normalized)
	if n := totalViolations(afterNormalized); n != 0 {
		t.Fatalf("expected the normalized schema to stay violation-free after the requirement, got %d: %+v", n, afterNormalized)
	}
}
