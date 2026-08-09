// Package api exposes schemalab's DDL analysis and canned scenario data
// over HTTP for the embedded frontend. Every request body is size-capped
// (maxBodyBytes) before it ever reaches the DDL parser or the analyzer —
// the same "don't trust a public endpoint's input size" posture sqllab's
// statement guard takes for query text, applied here to schema text.
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"schemalab/internal/analyze"
	"schemalab/internal/scenarios"
	"schemalab/internal/schema"
)

const maxBodyBytes = 512 * 1024

// AnalyzedVariant is one schema variant's DDL, its introspected structure,
// and every normalization violation found in the sample data provided for
// its tables.
type AnalyzedVariant struct {
	Name       string                      `json:"name"`
	DDL        string                      `json:"ddl"`
	Data       map[string][]map[string]any `json:"data"`
	Tables     []schema.Table              `json:"tables"`
	Violations []analyze.Violation         `json:"violations"`
}

type Handlers struct{}

func New() *Handlers { return &Handlers{} }

func (h *Handlers) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/analyze", h.handleAnalyze)
	mux.HandleFunc("GET /api/scenario/emissions", h.handleEmissionsScenario)
	mux.HandleFunc("POST /api/scenario/emissions/requirement", h.handleEmissionsRequirement)
	return mux
}

func (h *Handlers) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

	var req struct {
		DDL  string                      `json:"ddl"`
		Data map[string][]map[string]any `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid request body: %w", err))
		return
	}
	if strings.TrimSpace(req.DDL) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("ddl is required"))
		return
	}

	result, err := analyzeVariant(scenarios.SchemaVariant{Name: "custom", DDL: req.DDL, Data: req.Data})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, result)
}

func (h *Handlers) handleEmissionsScenario(w http.ResponseWriter, r *http.Request) {
	s := scenarios.Emissions()
	naive, err := analyzeVariant(s.Naive)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	normalized, err := analyzeVariant(s.Normalized)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"naive": naive, "normalized": normalized})
}

func (h *Handlers) handleEmissionsRequirement(w http.ResponseWriter, r *http.Request) {
	res := scenarios.EmissionsWithScope3()
	naive, err := analyzeVariant(res.Naive)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	normalized, err := analyzeVariant(res.Normalized)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{
		"description": res.Description,
		"naive":       naive,
		"normalized":  normalized,
	})
}

// analyzeVariant introspects v's DDL and runs the normalization analyzer
// against every table v provides sample data for. A table with no sample
// data (typically a small lookup table with nothing redundant to
// demonstrate) is simply skipped, not treated as an error.
func analyzeVariant(v scenarios.SchemaVariant) (AnalyzedVariant, error) {
	tables, err := schema.Introspect(v.DDL)
	if err != nil {
		return AnalyzedVariant{}, err
	}

	result := AnalyzedVariant{Name: v.Name, DDL: v.DDL, Data: v.Data, Tables: tables}
	for _, t := range tables {
		rows, ok := v.Data[t.Name]
		if !ok {
			continue
		}
		result.Violations = append(result.Violations, analyze.DetectViolations(t, rows)...)
	}
	return result, nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
