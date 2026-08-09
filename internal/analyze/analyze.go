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

	var violations []Violation
	reported := map[string]bool{}
	for _, determinant := range nonKey {
		if reported[determinant] {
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

	redundancy := false
	for _, grp := range groups {
		if len(grp) > 1 {
			redundancy = true
			break
		}
	}
	if !redundancy {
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
		for _, b := range nonKey {
			if b == determinant {
				continue
			}
			if v := row[b]; v != nil {
				distinctNonNil[b][fmt.Sprint(v)] = true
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

func isVowelByte(b byte) bool {
	switch b {
	case 'a', 'e', 'i', 'o', 'u', 'A', 'E', 'I', 'O', 'U':
		return true
	}
	return false
}
