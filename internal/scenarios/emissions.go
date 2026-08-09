// Package scenarios holds the canned "before/after" schema story schemalab
// walks a visitor through: a naive, denormalized emissions-tracking table
// modeled on the schema Shogo designed for an emissions dashboard, the
// normalized redesign of it, and a simulated new requirement (Scope 3
// category breakdown) injected into both — showing that the same kind of
// change that is a clean, additive migration on the normalized schema
// reintroduces redundancy on the naive one. This is the reproducible
// version of a real lesson: columns that turned out to be missing had to
// be added later, and the table had to be renormalized once the
// redundancy they caused became a problem.
package scenarios

import "fmt"

// SchemaVariant is one named point-in-time schema: its DDL plus a sample of
// data for each table worth analyzing (tables not present in Data, such as
// small lookup tables with no redundancy to demonstrate, are simply not
// analyzed).
type SchemaVariant struct {
	Name string                      `json:"name"`
	DDL  string                      `json:"ddl"`
	Data map[string][]map[string]any `json:"data"`
}

// EmissionsScenario is the baseline (pre-Scope-3) pair of schema variants.
type EmissionsScenario struct {
	Naive      SchemaVariant `json:"naive"`
	Normalized SchemaVariant `json:"normalized"`
}

type facility struct {
	id      int
	name    string
	address string
}

type fuel struct {
	fuelType     string
	activityType string
	factor       float64
}

var facilities = []facility{
	{1, "Tokyo Plant", "1-1 Chiyoda, Tokyo"},
	{2, "Osaka Plant", "2-2 Naniwa, Osaka"},
	{3, "Nagoya Plant", "3-3 Naka, Nagoya"},
}

var fuels = []fuel{
	{"diesel", "combustion", 2.68},
	{"natural_gas", "combustion", 1.89},
	{"electricity", "purchased_electricity", 0.45},
}

var activityDates = []string{"2025-01-15", "2025-02-15"}

const naiveDDL = `
CREATE TABLE emissions_naive (
  id                INTEGER PRIMARY KEY,
  facility_id       INTEGER NOT NULL,
  facility_name     TEXT NOT NULL,
  facility_address  TEXT NOT NULL,
  activity_type     TEXT NOT NULL,
  fuel_type         TEXT NOT NULL,
  emission_factor   REAL NOT NULL,
  activity_date     TEXT NOT NULL,
  amount            REAL NOT NULL,
  co2e              REAL NOT NULL
);
`

const normalizedDDL = `
CREATE TABLE facilities (
  id       INTEGER PRIMARY KEY,
  name     TEXT NOT NULL,
  address  TEXT NOT NULL
);

CREATE TABLE fuel_types (
  fuel_type       TEXT PRIMARY KEY,
  activity_type   TEXT NOT NULL,
  emission_factor REAL NOT NULL
);

CREATE TABLE emissions (
  id             INTEGER PRIMARY KEY,
  facility_id    INTEGER NOT NULL REFERENCES facilities(id),
  fuel_type      TEXT REFERENCES fuel_types(fuel_type),
  activity_date  TEXT NOT NULL,
  amount         REAL NOT NULL,
  co2e           REAL NOT NULL
);
`

// naiveBaseRows generates the emissions_naive sample: every
// facility x fuel x date combination, each with a distinct amount/co2e so
// those two measured columns never accidentally look like they're
// determined by anything else.
func naiveBaseRows() []map[string]any {
	var rows []map[string]any
	id := 1
	for _, f := range facilities {
		for _, fu := range fuels {
			for di, date := range activityDates {
				amount := 100.0 + float64(f.id)*17.3 + float64(di)*4.1 + fuelIndex(fu.fuelType)*2.2
				rows = append(rows, map[string]any{
					"id":               id,
					"facility_id":      f.id,
					"facility_name":    f.name,
					"facility_address": f.address,
					"activity_type":    fu.activityType,
					"fuel_type":        fu.fuelType,
					"emission_factor":  fu.factor,
					"activity_date":    date,
					"amount":           amount,
					"co2e":             amount * fu.factor,
				})
				id++
			}
		}
	}
	return rows
}

func fuelIndex(fuelType string) float64 {
	for i, fu := range fuels {
		if fu.fuelType == fuelType {
			return float64(i)
		}
	}
	return 0
}

func normalizedBaseData() map[string][]map[string]any {
	facRows := make([]map[string]any, len(facilities))
	for i, f := range facilities {
		facRows[i] = map[string]any{"id": f.id, "name": f.name, "address": f.address}
	}
	fuelRows := make([]map[string]any, len(fuels))
	for i, fu := range fuels {
		fuelRows[i] = map[string]any{"fuel_type": fu.fuelType, "activity_type": fu.activityType, "emission_factor": fu.factor}
	}

	var emRows []map[string]any
	id := 1
	for _, f := range facilities {
		for _, fu := range fuels {
			for di, date := range activityDates {
				amount := 100.0 + float64(f.id)*17.3 + float64(di)*4.1 + fuelIndex(fu.fuelType)*2.2
				emRows = append(emRows, map[string]any{
					"id":            id,
					"facility_id":   f.id,
					"fuel_type":     fu.fuelType,
					"activity_date": date,
					"amount":        amount,
					"co2e":          amount * fu.factor,
				})
				id++
			}
		}
	}

	return map[string][]map[string]any{
		"facilities": facRows,
		"fuel_types": fuelRows,
		"emissions":  emRows,
	}
}

// Emissions returns the baseline (pre-Scope-3) naive/normalized pair.
func Emissions() EmissionsScenario {
	return EmissionsScenario{
		Naive: SchemaVariant{
			Name: "naive",
			DDL:  naiveDDL,
			Data: map[string][]map[string]any{"emissions_naive": naiveBaseRows()},
		},
		Normalized: SchemaVariant{
			Name: "normalized",
			DDL:  normalizedDDL,
			Data: normalizedBaseData(),
		},
	}
}

type scope3Category struct {
	id          string
	name        string
	description string
}

var scope3Categories = []scope3Category{
	{"cat6", "Business Travel", "Emissions from employee air, rail, and vehicle travel for business purposes"},
	{"cat7", "Employee Commuting", "Emissions from employees traveling between home and work"},
}

// RequirementResult is the naive/normalized pair after simulating a new
// requirement — a Scope 3 category breakdown — landing on both schemas.
type RequirementResult struct {
	Description string        `json:"description"`
	Naive       SchemaVariant `json:"naive"`
	Normalized  SchemaVariant `json:"normalized"`
}

const naiveScope3Migration = `
ALTER TABLE emissions_naive ADD COLUMN scope3_category_id TEXT;
ALTER TABLE emissions_naive ADD COLUMN scope3_category_name TEXT;
ALTER TABLE emissions_naive ADD COLUMN scope3_category_description TEXT;
`

const normalizedScope3Migration = `
CREATE TABLE scope3_categories (
  id           TEXT PRIMARY KEY,
  name         TEXT NOT NULL,
  description  TEXT NOT NULL
);

ALTER TABLE emissions ADD COLUMN scope3_category_id TEXT REFERENCES scope3_categories(id);
`

// scope3Rows generates one new row per facility per category, each on a
// distinct date with a distinct amount/emission_factor/co2e, mirroring
// naiveBaseRows' care not to let the small sample accidentally manufacture
// a spurious dependency (e.g. every row of a category sharing one
// hardcoded date, or one hardcoded placeholder measurement).
func scope3Rows(startID int) []map[string]any {
	var rows []map[string]any
	id := startID
	day := 1
	for _, cat := range scope3Categories {
		for _, f := range facilities {
			amount := 40.0 + float64(f.id)*3.3 + float64(day)*1.7
			factor := 0.01 * float64(day)
			rows = append(rows, map[string]any{
				"id":              id,
				"facility_id":     f.id,
				"scope3_cat":      cat,
				"activity_date":   fmt.Sprintf("2025-03-%02d", day),
				"amount":          amount,
				"emission_factor": factor,
				"co2e":            amount * factor,
			})
			id++
			day++
		}
	}
	return rows
}

// EmissionsWithScope3 simulates the Scope 3 category breakdown requirement
// landing on both schema variants: three ALTER TABLE ADD COLUMNs on the
// naive table (reintroducing the same kind of redundancy the baseline
// already had, one category name/description per category repeated across
// every facility that logs it) versus one lookup table plus one nullable
// FK column on the normalized schema (no new redundancy).
func EmissionsWithScope3() RequirementResult {
	naiveRows := naiveBaseRows()
	for _, r := range scope3Rows(len(naiveRows) + 1) {
		cat := r["scope3_cat"].(scope3Category)
		naiveRows = append(naiveRows, map[string]any{
			"id":                          r["id"],
			"facility_id":                 r["facility_id"],
			"facility_name":               facilityName(r["facility_id"].(int)),
			"facility_address":            facilityAddress(r["facility_id"].(int)),
			"activity_type":               "scope3",
			"fuel_type":                   "n/a",
			"emission_factor":             r["emission_factor"],
			"activity_date":               r["activity_date"],
			"amount":                      r["amount"],
			"co2e":                        r["co2e"],
			"scope3_category_id":          cat.id,
			"scope3_category_name":        cat.name,
			"scope3_category_description": cat.description,
		})
	}

	normalizedData := normalizedBaseData()
	emRows := normalizedData["emissions"]
	for _, r := range scope3Rows(len(emRows) + 1) {
		cat := r["scope3_cat"].(scope3Category)
		emRows = append(emRows, map[string]any{
			"id":                 r["id"],
			"facility_id":        r["facility_id"],
			"fuel_type":          nil,
			"activity_date":      r["activity_date"],
			"amount":             r["amount"],
			"co2e":               r["co2e"],
			"scope3_category_id": cat.id,
		})
	}
	normalizedData["emissions"] = emRows
	normalizedData["scope3_categories"] = scope3CategoryRows()

	return RequirementResult{
		Description: "New requirement: track which of the GHG Protocol's Scope 3 categories each emission entry belongs to, with the category's name and description.",
		Naive: SchemaVariant{
			Name: "naive-with-scope3",
			DDL:  naiveDDL + naiveScope3Migration,
			Data: map[string][]map[string]any{"emissions_naive": naiveRows},
		},
		Normalized: SchemaVariant{
			Name: "normalized-with-scope3",
			DDL:  normalizedDDL + normalizedScope3Migration,
			Data: normalizedData,
		},
	}
}

func scope3CategoryRows() []map[string]any {
	rows := make([]map[string]any, len(scope3Categories))
	for i, c := range scope3Categories {
		rows[i] = map[string]any{"id": c.id, "name": c.name, "description": c.description}
	}
	return rows
}

func facilityName(id int) string {
	for _, f := range facilities {
		if f.id == id {
			return f.name
		}
	}
	return ""
}

func facilityAddress(id int) string {
	for _, f := range facilities {
		if f.id == id {
			return f.address
		}
	}
	return ""
}
