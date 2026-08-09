package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleAnalyze_FindsViolation(t *testing.T) {
	body := map[string]any{
		"ddl": `CREATE TABLE emissions_naive (
			id INTEGER PRIMARY KEY,
			facility_id INTEGER NOT NULL,
			facility_name TEXT NOT NULL
		);`,
		"data": map[string]any{
			"emissions_naive": []map[string]any{
				{"id": 1, "facility_id": 1, "facility_name": "Tokyo Plant"},
				{"id": 2, "facility_id": 1, "facility_name": "Tokyo Plant"},
				{"id": 3, "facility_id": 2, "facility_name": "Osaka Plant"},
				{"id": 4, "facility_id": 2, "facility_name": "Osaka Plant"},
			},
		},
	}
	buf, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/analyze", bytes.NewReader(buf))
	rec := httptest.NewRecorder()

	New().Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var result AnalyzedVariant
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(result.Tables) != 1 {
		t.Fatalf("expected 1 table, got %d", len(result.Tables))
	}
	if len(result.Violations) != 1 {
		t.Fatalf("expected 1 violation, got %d: %+v", len(result.Violations), result.Violations)
	}
}

func TestHandleAnalyze_MissingDDL(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/analyze", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()
	New().Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleAnalyze_InvalidDDL(t *testing.T) {
	buf, _ := json.Marshal(map[string]any{"ddl": "NOT VALID SQL AT ALL"})
	req := httptest.NewRequest(http.MethodPost, "/api/analyze", bytes.NewReader(buf))
	rec := httptest.NewRecorder()
	New().Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleEmissionsScenario(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/scenario/emissions", nil)
	rec := httptest.NewRecorder()
	New().Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var result struct {
		Naive      AnalyzedVariant `json:"naive"`
		Normalized AnalyzedVariant `json:"normalized"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(result.Naive.Violations) == 0 {
		t.Error("expected the naive variant to have violations")
	}
	if len(result.Normalized.Violations) != 0 {
		t.Errorf("expected the normalized variant to have no violations, got %+v", result.Normalized.Violations)
	}
}

func TestHandleEmissionsRequirement(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/scenario/emissions/requirement", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()
	New().Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var result struct {
		Description string          `json:"description"`
		Naive       AnalyzedVariant `json:"naive"`
		Normalized  AnalyzedVariant `json:"normalized"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result.Description == "" {
		t.Error("expected a non-empty description")
	}
	if len(result.Normalized.Violations) != 0 {
		t.Errorf("expected the normalized variant to stay clean, got %+v", result.Normalized.Violations)
	}
}
