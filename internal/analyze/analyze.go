// Package analyze empirically detects normalization violations in a table
// given a sample of its data: a non-key column that repeats across rows
// while some other non-key column stays constant every time it repeats is
// a functional dependency that doesn't belong to the table's own key —
// exactly the redundancy normalization exists to remove. This is
// deliberately not a full relational-theory FD-closure algorithm; it is
// the same "does this actually happen in the data" check a human does when
// eyeballing a spreadsheet for duplicated columns, made mechanical.
package analyze

import (
	"fmt"
	"strings"

	"schemalab/internal/schema"
)

// Violation reports one non-key column (Determinant) whose value, whenever
// it repeats across rows of Table, is always paired with the same value(s)
// of Dependents — evidence that Dependents belong in their own table keyed
// by Determinant rather than being copied into every row of Table.
type Violation struct {
	Table          string   `json:"table"`
	Determinant    string   `json:"determinant"`
	Dependents     []string `json:"dependents"`
	Explanation    string   `json:"explanation"`
	SuggestedTable string   `json:"suggested_table"`
	MigrationSQL   string   `json:"migration_sql"`
}

// DetectViolations analyzes t's non-key columns against rows (a sample of
// t's actual data, one map per row keyed by column name) and returns every
// redundant functional dependency found. Each column is reported as a
// Dependent of at most one Violation, even if the sample happens to show a
// symmetric dependency in both directions (e.g. a 1:1 natural key pair) —
// see dedup in the main loop.
func DetectViolations(t schema.Table, rows []map[string]any) []Violation {
	nonKey := t.NonKeyColumns()
	if len(rows) < 2 || len(nonKey) < 2 {
		return nil
	}

	colType := map[string]string{}
	for _, c := range t.Columns {
		colType[c.Name] = c.Type
	}

	var violations []Violation
	reported := map[string]bool{}
	for _, determinant := range nonKey {
		if reported[determinant] {
			continue
		}
		// A floating-point column is never a good determinant: equality on
		// it is comparing measurements, not identity, so an apparent match
		// in a small sample is as likely to be coincidence as a real
		// relationship, and it would make a poor natural key in the
		// suggested migration regardless. Real functional dependencies on
		// this data run the other way (e.g. fuel_type → emission_factor,
		// not emission_factor → fuel_type), so floats are only excluded as
		// determinants — they're still reportable as dependents.
		if isFloatType(colType[determinant]) {
			continue
		}
		dependents := dependentsOf(determinant, nonKey, rows, reported)
		if len(dependents) == 0 {
			continue
		}
		for _, d := range dependents {
			reported[d] = true
		}

		tableName, migrationSQL := suggestDecomposition(t, determinant, dependents)
		violations = append(violations, Violation{
			Table:          t.Name,
			Determinant:    determinant,
			Dependents:     dependents,
			Explanation:    explain(t.Name, determinant, dependents),
			SuggestedTable: tableName,
			MigrationSQL:   migrationSQL,
		})
	}
	return violations
}

// dependentsOf finds every column in nonKey (other than determinant, and
// not already claimed by an earlier violation via already) that is
// constant — among its non-NULL values — within every group of rows
// sharing the same determinant value, where the determinant value repeats
// at least once (there's redundancy to exploit) and the dependent column
// has more than one distinct non-NULL value across the whole sample (so a
// column that's simply constant table-wide, or NULL throughout a group,
// isn't reported as "determined by" an arbitrary column — a NULL run just
// means the column doesn't apply there, not that it's redundant).
func dependentsOf(determinant string, nonKey []string, rows []map[string]any, already map[string]bool) []string {
	groups := map[string][]map[string]any{}
	for _, row := range rows {
		av, ok := row[determinant]
		if !ok || av == nil {
			continue
		}
		key := fmt.Sprint(av)
		groups[key] = append(groups[key], row)
	}

	// A functional dependency is only convincing if the determinant value
	// repeats and stays consistent more than once — a single repeated
	// value proves nothing about the general relationship, it could just
	// as easily be coincidence. Requiring at least two repeating groups is
	// the same bar a human eyeballing a spreadsheet would apply before
	// concluding "every time X repeats, Y matches" rather than "that one
	// time X repeated, Y happened to match".
	repeatedGroups := 0
	for _, grp := range groups {
		if len(grp) > 1 {
			repeatedGroups++
		}
	}
	if repeatedGroups < 2 {
		return nil
	}

	consistent := map[string]bool{}
	hasEvidence := map[string]bool{}
	distinctNonNil := map[string]map[string]bool{}
	for _, b := range nonKey {
		if b == determinant {
			continue
		}
		consistent[b] = true
		distinctNonNil[b] = map[string]bool{}
	}

	for _, grp := range groups {
		// A singleton group is trivially "consistent with itself" — it
		// proves nothing about a functional dependency, since there's no
		// repetition of the determinant value to check. Only groups where
		// the determinant value actually repeats count as evidence.
		if len(grp) <= 1 {
			continue
		}
		for _, b := range nonKey {
			if b == determinant {
				continue
			}
			seen := map[string]bool{}
			for _, row := range grp {
				if v := row[b]; v != nil {
					seen[fmt.Sprint(v)] = true
				}
			}
			switch len(seen) {
			case 0:
				// No non-NULL evidence in this group either way.
			case 1:
				hasEvidence[b] = true
			default:
				consistent[b] = false
			}
		}
	}

	for _, row := range rows {
		determinantIsNil := row[determinant] == nil
		for _, b := range nonKey {
			if b == determinant {
				continue
			}
			if v := row[b]; v != nil {
				distinctNonNil[b][fmt.Sprint(v)] = true
				// A column that still holds a real value on rows where the
				// determinant is absent isn't a satellite attribute of the
				// determinant — it's doing independent work there, so
				// migrating it out to a table keyed by the determinant (and
				// dropping it here) would destroy that unrelated data. This
				// is what caught fuel_type looking like a dependent of
				// scope3_category_id: fuel_type is a real column on every
				// non-scope3 row, it only reads as constant ("n/a") within
				// the scope3 rows because that's a placeholder, not because
				// it's genuinely tied to the category.
				if determinantIsNil {
					consistent[b] = false
				}
			}
		}
	}

	var dependents []string
	for _, b := range nonKey {
		if b == determinant || already[b] {
			continue
		}
		if consistent[b] && hasEvidence[b] && len(distinctNonNil[b]) > 1 {
			dependents = append(dependents, b)
		}
	}
	return dependents
}

func explain(table, determinant string, dependents []string) string {
	return fmt.Sprintf(
		"In %s, %s repeats across multiple rows, and every time it does, %s always has the same value. "+
			"That's a functional dependency (%s → %s) that doesn't belong to %s's own key: the data for "+
			"each %s is copied into every row instead of stored once, so fixing a mistake means finding and "+
			"correcting every copy instead of one row.",
		table, determinant, strings.Join(dependents, " and "),
		determinant, strings.Join(dependents, ", "), table, determinant,
	)
}

// suggestDecomposition proposes extracting determinant and its dependents
// into a new table keyed by determinant (a natural key — the same column
// that already exists on t), plus the DDL to drop the now-redundant
// columns from t. t.Name.determinant becomes, in effect, a foreign key
// into the new table.
func suggestDecomposition(t schema.Table, determinant string, dependents []string) (tableName, migrationSQL string) {
	colType := func(name string) string {
		for _, c := range t.Columns {
			if c.Name == name {
				return c.Type
			}
		}
		return "TEXT"
	}

	tableName = suggestTableName(determinant)

	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", tableName)
	fmt.Fprintf(&b, "  %s %s PRIMARY KEY,\n", determinant, colType(determinant))
	for i, d := range dependents {
		sep := ","
		if i == len(dependents)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "  %s %s NOT NULL%s\n", d, colType(d), sep)
	}
	b.WriteString(");\n\n")
	for _, d := range dependents {
		fmt.Fprintf(&b, "ALTER TABLE %s DROP COLUMN %s;\n", t.Name, d)
	}
	fmt.Fprintf(&b, "-- %s.%s now serves as a foreign key into %s(%s)\n", t.Name, determinant, tableName, determinant)
	return tableName, b.String()
}

func suggestTableName(determinant string) string {
	base := strings.TrimSuffix(determinant, "_id")
	return pluralize(base)
}

func pluralize(word string) string {
	if word == "" {
		return word
	}
	if strings.HasSuffix(word, "s") {
		return word
	}
	if strings.HasSuffix(word, "y") && len(word) > 1 && !isVowelByte(word[len(word)-2]) {
		return word[:len(word)-1] + "ies"
	}
	return word + "s"
}

// isFloatType reports whether declaredType (a raw SQL type string, e.g.
// "REAL" or "DOUBLE PRECISION") has floating-point affinity, per SQLite's
// own type-affinity rules (a column is affinity REAL if its declared type
// contains "REAL", "FLOA", or "DOUB").
func isFloatType(declaredType string) bool {
	t := strings.ToUpper(declaredType)
	return strings.Contains(t, "REAL") || strings.Contains(t, "FLOA") || strings.Contains(t, "DOUB")
}

func isVowelByte(b byte) bool {
	switch b {
	case 'a', 'e', 'i', 'o', 'u', 'A', 'E', 'I', 'O', 'U':
		return true
	}
	return false
}
