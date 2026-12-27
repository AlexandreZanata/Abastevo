// Package anp parses ANP workbook streams with bounded resources (P02-T04,
// D06 SELECTED: standard archive/zip plus encoding/xml, zero new
// dependencies). It reads the forms in which Excel stores a value and never
// evaluates workbook formulas: cached values are read as text, cells without a
// cached value stay empty for the import flow to quarantine. Columns are found
// by the exact names of the shared contract, never by their position (A07,
// B-BR-SOURCE-07).
// Every limit, bomb guard and refusal below is deliberate: a parser that
// silently coerces, skips or evaluates is a corruption vector, not a reader.
package anp
