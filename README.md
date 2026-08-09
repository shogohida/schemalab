# schemalab

An interactive schema-design sandbox: paste (or generate) `CREATE TABLE`
DDL plus a sample of real rows, and schemalab empirically detects
normalization violations — a non-key column that keeps repeating the same
paired value across rows, the mechanical version of eyeballing a
spreadsheet for duplicated columns — and suggests the table decomposition
that fixes each one.

A bundled scenario replays a concrete before/after: a denormalized
emissions-tracking table next to its normalized redesign, then a simulated
new requirement (a Scope 3 category breakdown) landing on both. The same
requirement is a one-line, additive migration on the normalized schema and
a redundancy-reintroducing one on the denormalized table.

An AI panel explains any detected violation in plain English, running
**entirely inside your browser** via [WebLLM](https://github.com/mlc-ai/web-llm)/WebGPU
— no server-side model, no API key, no data leaves your machine.

```
schemalab/
├── internal/schema/      DDL → structured schema, via SQLite's own PRAGMA
│                          introspection rather than a hand-rolled parser
├── internal/analyze/      the empirical functional-dependency detector and
│                          decomposition-suggestion generator
├── internal/scenarios/    the emissions-dashboard before/after story
├── internal/api/          HTTP handlers
├── web/                   embedded frontend (no build step)
└── cmd/server/            entrypoint: serves everything on one port
```

## Why this project

Designing the schema for an emissions-visualization dashboard surfaced a
lesson the hard way: columns that turned out to be needed had to be added
after the fact, and the table ended up getting renormalized once the
redundancy from those additions became a real problem. That's a true
story, but it's still just a sentence on a résumé. This project makes the
underlying mechanism something a visitor can trigger themselves: load the
naive version of that schema, watch the analyzer point at exactly the
redundant columns and explain why, then inject the same kind of new
requirement that caused the real rework and watch a normalized schema
absorb it cleanly while the naive one doesn't.

The AI panel exists for the same reason sqllab's does: generative-AI
experience is a second thing worth demonstrating, and a public demo can't
safely make server-side calls to a metered LLM API (see "Design decisions"
below) — so it has to run somewhere that costs nothing no matter how many
strangers click it.

## Live demo

Deployed for free on [Render](https://render.com) via `render.yaml` — no
Docker, no credit card required for the free plan. Free-tier services
sleep after 15 minutes of inactivity; the first request after a sleep
takes a few seconds to wake up.

```bash
go run ./cmd/server
# open http://localhost:8080
```

## Design decisions & trade-offs

**DDL is parsed by actually running it, not by hand-rolling a SQL
grammar.** `internal/schema.Introspect` executes whatever DDL it's given
against a throwaway in-memory SQLite database and reads the result back
via `PRAGMA table_info` / `PRAGMA foreign_key_list`. SQLite's own parser is
the ground truth for validity, composite primary keys and all, and a
visitor pasting broken DDL gets SQLite's own error message instead of a
homegrown parser's guess.

**Normalization violations are found empirically, not by full
relational-theory FD-closure.** `internal/analyze` groups a table's sample
rows by each non-key column's value and checks whether any other non-key
column stays constant (ignoring NULLs, and requiring the determinant value
to actually repeat — a singleton group proves nothing) within every group.
This deliberately mirrors what a human does when eyeballing a spreadsheet
for duplicated columns, made mechanical, rather than implementing Armstrong's
axioms over declared functional dependencies nobody hands the tool up
front. The trade-off: it can only find what the sample data demonstrates,
so a redundancy that happens not to repeat in a small sample goes
undetected. The bundled scenario's sample data is deliberately shaped
(distinct measured values everywhere they should vary, repeated
descriptive values everywhere they shouldn't) to demonstrate this
honestly rather than accidentally manufacturing or hiding a violation.

**Why the AI feature is entirely client-side.** A public demo that calls a
metered LLM API on every visitor's request either exposes a real API key
to unbounded abuse or requires spending-cap plumbing that's still a live
cost risk. Running a small model via WebGPU in the visitor's own browser
(the model list is resolved dynamically from WebLLM's registry, same as
sqllab) sidesteps the problem entirely — the server never sees the
question, never calls a paid API. The trade-off is honest: WebGPU isn't
available on every browser (Safari, most mobile browsers); the panel
feature-detects `navigator.gpu` and disables itself with an explanation
rather than failing silently, and the deterministic analysis works fully
without it either way.

**The AI never invents findings — it only explains ones already found
deterministically.** The prompt sent to the model is built entirely from
the analyzer's own `Violation` struct (table, determinant, dependents,
explanation, suggested migration) with an explicit instruction not to
claim to have found the issue itself. An LLM asked to freelance-audit an
arbitrary schema for normalization problems is a plausible-sounding
hallucination risk; asked to narrate a specific, already-verified finding,
it isn't.

**No per-visitor session or mutable database.** Unlike sqllab, every
request here is stateless: DDL and sample data go in, structure and
violations come out, nothing persists. There's no session store to evict
and no shared mutable state to isolate between visitors.

## Running the tests

```bash
go test ./... -v
```

`internal/schema` covers DDL introspection (columns, composite primary
keys, foreign keys, invalid DDL). `internal/analyze` covers the detector
itself: that it finds a real redundant dependency, that a table with no
repeated determinant values produces no false positive, that a NULL run
doesn't manufacture a spurious dependency, and that a symmetric 1:1
dependency is reported once, not twice. `internal/scenarios` asserts the
bundled emissions data actually has the violations the demo's narrative
claims it has, and that the normalized variant stays clean before and
after the simulated requirement — so a typo in the sample data fails CI
instead of silently breaking the demo. `internal/api` exercises the full
HTTP flow with `httptest`.

## Known limitations / roadmap

- **Single-column determinants only.** The detector doesn't currently try
  composite determinants (A+B together determining C) — a real 3NF/BCNF
  checker would need that; this tool optimizes for explainability over
  completeness.
- **No table-name/type inference heuristics for 1NF (repeating groups in a
  single column, e.g. comma-packed values).** Only the 2NF/3NF-style
  "redundant non-key dependency" case is detected.
- **The AI panel needs WebGPU**, same constraint as sqllab.

## What each package proves

| Package | Demonstrates |
|---|---|
| `internal/schema` | Reading a database's own ground truth (SQLite's PRAGMA introspection) instead of reimplementing a SQL parser |
| `internal/analyze` | Turning a real, if informal, database-design skill — spotting redundant columns from data — into a mechanical, testable algorithm |
| `internal/scenarios` | The specific Zeroboard schema-design lesson (missing columns added later, a renormalization) made into a reproducible before/after |
| `web/app.js` | Client-side LLM integration (WebLLM/WebGPU) constrained to explaining, not generating, findings — generative-AI experience without a server-side cost, security, or hallucination surface |
| `internal/api` | A public HTTP surface with request-size limits on untrusted input |
