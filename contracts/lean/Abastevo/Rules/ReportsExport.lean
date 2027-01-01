import Abastevo.Rules.Emp2Export
import Abastevo.Rules.AccessExpiry

/-! What leaves the company in a file (`docs/enterprise/modules/intelligence.md` §4, BR-RPT-002 to 006, and
BR-TRUTH-003). The life of a job, its delivery and the link are the models of `Emp2Export` and `AccessExpiry`; the
table itself and the time that a file is kept are modelled here. -/

namespace Abastevo.ReportsExport

open Lean (Json toJson)

/-! ### Who gets a file (BR-RPT-002, 004, 005) -/

/-- Whoever lost the right before or while the rows were read gets a failed job with that name, no new file, and the
job never becomes ready afterwards. -/
@[rule "BR-RPT-002"]
theorem who_lost_the_right_never_gets_the_file (a : Emp2Export.Attempt) (known : a.registered = true)
    (held : a.lease = true) (first : a.previous = .none_)
    (lost : a.rights = .lost ∨ (a.rights = .held ∧ a.made = .rightsLost)) :
    (Emp2Export.build a).failure = .rightsLost ∧ (Emp2Export.build a).new = false ∧
      ∀ later, Emp2Export.Later (Emp2Export.build a).state later → later = .failed := by
  obtain ⟨state, why, new⟩ := Emp2Export.lost_rights_end_the_job_without_a_file a known held lost
  refine ⟨why, by rw [new, Emp2Export.Attempt.hadNew, first]; rfl, fun later h => ?_⟩
  rw [state] at h
  exact Emp2Export.an_expired_or_failed_file_never_comes_back .failed (.inr rfl) later h

/-- A file exists only when the right was there at the start of the work and to its end, and it is given out only
while the same person still has it: before the line in the trail and after it. -/
@[rule "BR-RPT-002"]
theorem the_right_is_asked_again_at_every_step (a : Emp2Export.Attempt) (d : Emp2Export.Delivery)
    (ready : (Emp2Export.build a).state = .ready) (served : (Emp2Export.deliver d).1 = .served) :
    a.rights = .held ∧ a.made ≠ .rightsLost ∧ d.first = .same ∧ d.again = .same := by
  have made := Emp2Export.a_job_is_ready_only_when_everything_went_well a ready
  have left := Emp2Export.nothing_leaves_without_a_line_and_two_checks d served
  exact ⟨made.2.1, by rw [made.2.2.1]; decide, left.2.2.1, left.2.2.2.1⟩

/-- `ValidRetention`, in milliseconds: from one to thirty days, in whole seconds. -/
def retention (milliseconds : Int) : Bool :=
  decide (86400000 ≤ milliseconds) && decide (milliseconds ≤ 2592000000) && decide (milliseconds % 1000 = 0)

/-- A link of a file opens for five minutes at most, only for the member and the file that asked for it, and never
later than five minutes after the last day of the file, which is thirty days after the first. -/
@[rule "BR-RPT-004"]
theorem no_link_outlives_its_file (kept : Int) (ready issuedAt now : Nat) (of ask : AccessExpiry.Ask)
    (fits : retention kept = true) (there : (issuedAt : Int) * 1000 < ready * 1000 + kept)
    (h : AccessExpiry.opens (AccessExpiry.issue of issuedAt) ask now = true) :
    of.member = ask.member ∧ of.company = ask.company ∧ of.document = ask.document ∧ now < issuedAt + 300 ∧
      now < ready + 30 * 86400 + 300 := by
  have who := AccessExpiry.a_link_opens_only_for_its_member_and_document of ask issuedAt now h
  have short := AccessExpiry.no_link_lives_longer_than_five_minutes _ ask now h
  simp only [AccessExpiry.issue] at short
  simp only [retention, Bool.and_eq_true, decide_eq_true_eq] at fits
  exact ⟨who.1, who.2.1, who.2.2.1, short.2, by omega⟩

/-- An expired file is never given out, and the answer says that it expired and not that it is missing. -/
@[rule "BR-RPT-004"]
theorem an_expired_file_is_never_given_out (d : Emp2Export.Delivery) :
    (d.first = .expired → Emp2Export.deliver d = (.expired, 0)) ∧
      (d.again = .expired → (Emp2Export.deliver d).1 ≠ .served) := by
  obtain ⟨opens, first, link, linkAfter, stored, recorded, again⟩ := d
  constructor
  · rintro rfl; rfl
  · rintro rfl
    cases first <;> cases opens <;> cases link <;> cases stored <;> cases recorded <;>
      simp [Emp2Export.deliver, Emp2Export.Check.refusal]

/-- Whatever was asked, in whatever order: the trail has at least one line for each time that something left. -/
@[rule "BR-RPT-005"]
theorem no_file_leaves_without_a_line (all : List Emp2Export.Delivery) :
    (all.filter fun d => (Emp2Export.deliver d).1 = .served).length ≤ (all.map fun d => (Emp2Export.deliver d).2).sum
    := by
  induction all with
  | nil => simp
  | cons d rest ih =>
    simp only [List.map_cons, List.sum_cons, List.filter_cons]
    split
    · rename_i served
      have := (Emp2Export.nothing_leaves_without_a_line_and_two_checks d (by simpa using served)).1
      simp only [List.length_cons]; omega
    · omega

/-! ### One line of the table (BR-RPT-006, BR-TRUTH-003) -/

/-- What `encoding/csv` takes for a space at the start of a field. -/
def spaces : List Nat :=
  [9, 10, 11, 12, 13, 32, 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000] ++
    (List.range 11).map (0x2000 + ·)

def special : List Char := ['"', ',', '\n', '\r']

def quotes (field : List Char) : Bool :=
  field == ['\\', '.'] || field.any (special.contains ·) || field.head?.any fun c => spaces.contains c.toNat

/-- Every quote inside is doubled. -/
def double : List Char → List Char
  | [] => []
  | c :: rest => if c = '"' then '"' :: '"' :: double rest else c :: double rest

def field (text : List Char) : List Char := if quotes text then '"' :: (double text ++ ['"']) else text

def line : List (List Char) → List Char
  | [] => []
  | [last] => field last
  | f :: rest => field f ++ ',' :: line rest

/-! How a program reads such a line (RFC 4180). -/

def insideQuotes : List Char → List Char × List Char
  | [] => ([], [])
  | ['"'] => ([], [])
  | '"' :: '"' :: rest => ('"' :: (insideQuotes rest).1, (insideQuotes rest).2)
  | '"' :: rest => ([], rest)
  | c :: rest => (c :: (insideQuotes rest).1, (insideQuotes rest).2)

def bare : List Char → List Char × List Char
  | [] => ([], [])
  | c :: rest => if c = ',' then ([], c :: rest) else (c :: (bare rest).1, (bare rest).2)

def readField : List Char → List Char × List Char
  | '"' :: rest => insideQuotes rest
  | other => bare other

/-- The first `n` fields of a line, and what is left after them. -/
def read : Nat → List Char → List (List Char) × List Char
  | 0, rest => ([], rest)
  | n + 1, text => ((readField text).1 :: (read n ((readField text).2.drop 1)).1,
      (read n ((readField text).2.drop 1)).2)

theorem inside_reads_what_was_doubled (text rest : List Char) (ends : rest.head? ≠ some '"') :
    insideQuotes (double text ++ '"' :: rest) = (text, rest) := by
  induction text with
  | nil =>
    cases rest with
    | nil => rfl
    | cons c more =>
      have : c ≠ '"' := by simpa using ends
      simp [double, insideQuotes, this]
  | cons c more ih =>
    by_cases h : c = '"'
    · subst h; simp [double, insideQuotes, ih]
    · simp only [double, h, ite_false, List.cons_append]
      rw [insideQuotes]
      · rw [ih]
      · intro e; exact absurd e h
      · intro _ e; exact absurd e h
      · intro e; exact absurd e h

theorem bare_reads_what_has_no_comma (text rest : List Char) (plain : ',' ∉ text)
    (ends : rest = [] ∨ rest.head? = some ',') : bare (text ++ rest) = (text, rest) := by
  induction text with
  | nil =>
    rcases ends with rfl | first
    · rfl
    · cases rest with
      | nil => simp at first
      | cons c more => simp only [List.head?_cons, Option.some.injEq] at first; subst first; simp [bare]
  | cons c more ih =>
    simp only [List.mem_cons, not_or] at plain
    have : c ≠ ',' := fun e => plain.1 e.symm
    simp [bare, this, ih plain.2]

theorem one_field_is_read_back (text rest : List Char) (ends : rest = [] ∨ rest.head? = some ',') :
    readField (field text ++ rest) = (text, rest) := by
  unfold field
  split
  · have close : rest.head? ≠ some '"' := by
      rcases ends with rfl | first
      · simp
      · rw [first]; decide
    simp only [List.cons_append, List.append_assoc, List.nil_append, readField]
    exact inside_reads_what_was_doubled text rest close
  · rename_i free
    simp only [quotes, Bool.or_eq_true, not_or, List.any_eq_true, not_exists, not_and, List.contains_iff_mem] at free
    have no : ∀ c ∈ special, c ∉ text := fun c s m => free.1.2 c m s
    have comma := no ',' (by decide)
    have quote := no '"' (by decide)
    have : readField (text ++ rest) = bare (text ++ rest) := by
      cases text with
      | nil =>
        rcases ends with rfl | first
        · rfl
        · cases rest with
          | nil => rfl
          | cons c more =>
            simp only [List.head?_cons, Option.some.injEq] at first; subst first; rfl
      | cons c more =>
        have : c ≠ '"' := by intro e; subst e; exact quote (by simp)
        rw [List.cons_append, readField]
        intro _ e; exact this (List.cons.inj e).1
    rw [this]
    exact bare_reads_what_has_no_comma text rest comma ends

/-- No text can leave its own cell: whatever commas, quotes and line breaks are inside, a program that opens the file
finds the same cells with the same texts and nothing after them. -/
@[rule "BR-RPT-006"]
theorem no_text_leaves_its_cell (fields : List (List Char)) (some_ : fields ≠ []) :
    read fields.length (line fields) = (fields, []) := by
  induction fields with
  | nil => exact absurd rfl some_
  | cons f rest ih =>
    cases rest with
    | nil =>
      have := one_field_is_read_back f [] (.inl rfl)
      simp only [List.append_nil] at this
      simp [read, line, this]
    | cons g more =>
      have one := one_field_is_read_back f (',' :: line (g :: more)) (.inr rfl)
      have others : read (g :: more).length (line (g :: more)) = (g :: more, []) := ih (by simp)
      have step : ∀ n text, read (n + 1) text = ((readField text).1 :: (read n ((readField text).2.drop 1)).1,
          (read n ((readField text).2.drop 1)).2) := fun _ _ => rfl
      have split_ : line (f :: g :: more) = field f ++ ',' :: line (g :: more) := rfl
      rw [split_, List.length_cons, step, one]
      simp only [List.drop_succ_cons, List.drop_zero]
      rw [others]

/-- The text of the company comes back from a written line exactly as it was stored, and no cell of it starts a
formula. -/
@[rule "BR-RPT-006"]
theorem a_text_comes_back_and_starts_no_formula (texts : List (List Char)) (some_ : texts ≠ []) :
    ((read texts.length (line (texts.map Emp2Export.inert))).1.map Emp2Export.recover = texts) ∧
      ∀ cell ∈ (read texts.length (line (texts.map Emp2Export.inert))).1, ∀ c ∈ cell.head?,
        c ∉ ['=', '+', '-', '@', '\t', '\r', '\n'] := by
  have back := no_text_leaves_its_cell (texts.map Emp2Export.inert) (by simpa using some_)
  rw [List.length_map] at back
  rw [back]
  refine ⟨?_, fun cell m => ?_⟩
  · rw [List.map_map]
    exact (List.map_congr_left fun t _ => Emp2Export.the_stored_text_comes_back t).trans (List.map_id _)
  · obtain ⟨t, _, rfl⟩ := List.mem_map.mp m
    exact Emp2Export.a_text_cell_never_starts_a_formula t

/-! ### Typed cells and the columns that are left out (BR-RPT-003, BR-TRUTH-003) -/

inductive Kind | text | integer | instant
  deriving DecidableEq, Repr

inductive Cell
  | absent
  | text (value : List Char)
  | integer (value : Int)
  /-- In its canonical form; an instant out of the calendar is no instant. -/
  | instant (value : List Char)
  | broken
  deriving DecidableEq, Repr

/-- `Cell.write`. -/
def write : Cell → Kind → Option (List Char)
  | .absent, _ => some []
  | .text v, .text => some (Emp2Export.inert v)
  | .integer n, .integer => some (toString n).toList
  | .instant v, .instant => some v
  | _, _ => none

/-- One cell for each column, each of the type of its column, or nothing. -/
def row : List Kind → List Cell → Option (List (List Char))
  | [], [] => some []
  | k :: kinds, c :: cells => match write c k, row kinds cells with
    | some f, some rest => some (f :: rest)
    | _, _ => none
  | _, _ => none

structure Column where
  name : String
  kind : Kind
  unit : String := ""
  deriving Repr

structure Spec where
  columns : List Column
  omitted : List (String × String) := []
  ordering : List String
  deriving Repr

def lower (c : Char) : Bool := decide ('a' ≤ c) && decide (c ≤ 'z')
def digit (c : Char) : Bool := decide ('0' ≤ c) && decide (c ≤ '9')
def upper (c : Char) : Bool := decide ('A' ≤ c) && decide (c ≤ 'Z')

def columnName (name : String) : Bool := match name.toList with
  | [] => false
  | c :: rest => lower c && rest.all fun d => lower d || digit d || d == '_'
def reasonCode (code : String) : Bool := match code.toList with
  | [] => false
  | c :: rest => upper c && rest.all fun d => upper d || digit d || d == '_'

def Spec.names (s : Spec) : List String := s.columns.map (·.name)

def distinct : List String → Bool
  | [] => true
  | n :: rest => !rest.contains n && distinct rest

/-- `ListSpec.Validate`, for a list with a right kind, file, permission and review basis. -/
def Spec.ok (s : Spec) : Bool :=
  !s.columns.isEmpty && !s.ordering.isEmpty && distinct s.names &&
    s.columns.all (fun c => columnName c.name && (c.kind == .integer) == (c.unit != "")) &&
    s.omitted.all (fun o => columnName o.1 && !s.names.contains o.1 && reasonCode o.2) &&
    s.ordering.all s.names.contains

structure File where
  header : List String
  /-- What the manifest says about the columns that are not there. -/
  omitted : List (String × String)
  rows : List (List (List Char))
  deriving DecidableEq, Repr

def rowsOf (kinds : List Kind) : List (List Cell) → Option (List (List (List Char)))
  | [] => some []
  | cells :: more => match row kinds cells, rowsOf kinds more with
    | some r, some rest => some (r :: rest)
    | _, _ => none

/-- `NewListWriter`, `Row` for each row and `Close`: the whole file, or none. -/
def file (s : Spec) (rows : List (List Cell)) : Option File :=
  if s.ok = false then none else (rowsOf (s.columns.map (·.kind)) rows).map fun r => ⟨s.names, s.omitted, r⟩

theorem a_row_has_its_columns (kinds : List Kind) (cells : List Cell) (r : List (List Char))
    (h : row kinds cells = some r) : r.length = kinds.length ∧ cells.length = kinds.length := by
  induction kinds generalizing cells r with
  | nil => cases cells <;> simp_all [row]
  | cons k kinds ih =>
    cases cells with
    | nil => simp [row] at h
    | cons c cells =>
      simp only [row] at h
      split at h
      · rename_i f rest _ next
        have := ih cells rest next
        simp only [Option.some.injEq] at h; subst h; simp [this]
      · simp at h

theorem rows_have_their_columns (kinds : List Kind) (rows : List (List Cell)) (out : List (List (List Char)))
    (h : rowsOf kinds rows = some out) : out.length = rows.length ∧ ∀ r ∈ out, r.length = kinds.length := by
  induction rows generalizing out with
  | nil => simp only [rowsOf, Option.some.injEq] at h; subst h; simp
  | cons cells more ih =>
    simp only [rowsOf] at h
    split at h
    · rename_i r rest one others
      have := ih rest others
      have wide := (a_row_has_its_columns kinds cells r one).1
      simp only [Option.some.injEq] at h; subst h
      simp only [List.length_cons, List.mem_cons, forall_eq_or_imp]
      exact ⟨by omega, wide, this.2⟩
    · simp at h

/-- A column that is left out is in no file: it is not in the header, no row has a cell more than the header, and the
file names each one with its reason. -/
@[rule "BR-RPT-003"]
theorem a_column_that_is_left_out_is_named_and_never_written (s : Spec) (rows : List (List Cell)) (f : File)
    (h : file s rows = some f) (column reason : String) (out : (column, reason) ∈ s.omitted) :
    column ∉ f.header ∧ (column, reason) ∈ f.omitted ∧ reason ≠ "" ∧ ∀ r ∈ f.rows, r.length = f.header.length := by
  unfold file at h
  split at h
  · simp at h
  · rename_i ok
    simp only [Bool.not_eq_false] at ok
    cases made : rowsOf (s.columns.map (·.kind)) rows with
    | none => simp [made] at h
    | some r =>
      simp only [made, Option.map_some, Option.some.injEq] at h; subst h
      simp only [Spec.ok, Bool.and_eq_true] at ok
      have one := List.all_eq_true.mp ok.1.2 _ out
      simp only [Bool.and_eq_true, Bool.not_eq_true', List.contains_eq_mem, decide_eq_false_iff_not] at one
      refine ⟨one.1.2, out, fun e => ?_, fun cells m => ?_⟩
      · have bad := one.2; rw [e] at bad; exact absurd bad (by decide)
      · have := (rows_have_their_columns _ rows r made).2 cells m
        simpa [Spec.names] using this

/-- One wrong row and there is no file at all: a list never leaves with fewer rows than were read. -/
theorem a_list_never_leaves_with_a_row_missing (s : Spec) (rows : List (List Cell)) (f : File)
    (h : file s rows = some f) : f.rows.length = rows.length := by
  unfold file at h
  split at h
  · simp at h
  · cases made : rowsOf (s.columns.map (·.kind)) rows with
    | none => simp [made] at h
    | some r =>
      simp only [made, Option.map_some, Option.some.injEq] at h; subst h
      exact (rows_have_their_columns _ rows r made).1

theorem digits_of_a_number (n : Int) (h : (toString n).toList = [] ∨ (toString n).toList = ['0']) : n = 0 := by
  cases n with
  | ofNat n =>
    have same : (toString (Int.ofNat n)).toList = Nat.toDigits 10 n := Nat.toList_repr
    rw [same] at h
    rcases h with h | h
    · exact absurd h Nat.toDigits_ne_nil
    · have small : n < 10 := by
        have := (Nat.length_toDigits_le_iff (n := n) (k := 1) (b := 10) (by decide) (by decide)).mp (by simp [h])
        simpa using this
      match n, small, h with
      | 0, _, _ => rfl
      | 1, _, h | 2, _, h | 3, _, h | 4, _, h | 5, _, h | 6, _, h | 7, _, h | 8, _, h | 9, _, h =>
        exact absurd h (by decide)
  | negSucc n =>
    have same : (toString (Int.negSucc n)).toList = '-' :: Nat.toDigits 10 (n + 1) := by
      show ("-" ++ Nat.repr (n + 1)).toList = _
      rw [String.toList_append, Nat.toList_repr]; rfl
    rw [same] at h
    rcases h with h | h
    · cases h
    · exact absurd (List.cons.inj h).1 (by decide)

/-- In a column of numbers an empty cell is always a value that is not known, and a zero is always a value that is
zero: neither can be taken for the other. -/
theorem an_unknown_number_and_a_zero_never_look_alike (c : Cell) :
    (write c .integer = some [] ↔ c = .absent) ∧ (write c .integer = some ['0'] ↔ c = .integer 0) := by
  cases c with
  | absent => simp [write]
  | text v => simp [write]
  | instant v => simp [write]
  | broken => simp [write]
  | integer n =>
    simp only [write, Option.some.injEq, reduceCtorEq, iff_false, Cell.integer.injEq]
    refine ⟨fun h => ?_, fun h => digits_of_a_number n (.inr h), fun h => by subst h; decide⟩
    have := digits_of_a_number n (.inl h)
    subst this; exact absurd h (by decide)

/-! ### Cases -/

def Kind.code : Kind → String | .text => "TEXT" | .integer => "INTEGER" | .instant => "INSTANT"

def Cell.json (c : Cell) : Json :=
  let make (kind : String) (text : List Char) (number : Int) :=
    Json.mkObj [("kind", kind), ("text", String.ofList text), ("number", toJson number)]
  match c with
  | .absent => make "" [] 0
  | .text v => make "TEXT" v 0
  | .integer n => make "INTEGER" [] n
  | .instant v => make "INSTANT" v 0
  | .broken => make "INSTANT" "0001-01-01T00:00:00Z".toList 0

def Spec.json (s : Spec) : Json :=
  Json.mkObj [("columns", Json.arr (s.columns.map fun c =>
      Json.mkObj [("name", c.name), ("type", c.kind.code), ("unit", c.unit)]).toArray),
    ("omitted", Json.arr (s.omitted.map fun o => Json.mkObj [("column", o.1), ("reason", o.2)]).toArray),
    ("ordering", Json.arr (s.ordering.map toJson).toArray)]

/-- The text of the table, each line with its end. -/
def File.text (f : File) : String :=
  String.ofList ((f.header.map String.toList :: f.rows).flatMap fun r => line r ++ ['\n'])

def listCase (s : Spec) (rows : List (List Cell)) : Json :=
  let given := Json.arr (rows.map fun cells => Json.arr (cells.map Cell.json).toArray).toArray
  vector (Json.mkObj [("spec", s.json), ("rows", given)]) <| match file s rows with
    | none => Json.mkObj [("ok", false), ("table", ""), ("omitted", Json.arr #[]), ("count", (0 : Nat))]
    | some f => Json.mkObj [("ok", true), ("table", f.text), ("count", f.rows.length),
        ("omitted", Json.arr (f.omitted.map fun o => Json.mkObj [("column", o.1), ("reason", o.2)]).toArray)]

def plain : Spec :=
  { columns := [⟨"item_id", .text, ""⟩, ⟨"paid_centavos", .integer, "centavos"⟩, ⟨"at", .instant, ""⟩],
    omitted := [("latitude", "LOCATION_PERMISSION")], ordering := ["at", "item_id"] }

def noon : List Char := "2026-12-31T12:00:00Z".toList

def texts : List String :=
  ["", "a", "=1", "+1", "-1", "@a", "\ta", "\ra", "\na", "'a", "''", "a,b", "a\"b", "\"", "\"\"", "a\nb", "a\rb",
   " a", "a ", " =1", "\\.", "\\..", "\u000ba", "\u000ca", "\u00a0a", "\u2003a", "\u3000a", "ação", "a=b", "\",\"",
   "=\"a\",\"b\"", "0", ","]

def tableCases : Array Json := Id.run do
  let mut out := #[]
  for t in texts do
    out := out.push (listCase plain [[.text t.toList, .integer 1, .instant noon]])
  for n in [0, 1, -1, 9, 10, 100, -10, 98150, 9223372036854775807, -9223372036854775808] do
    out := out.push (listCase plain [[.text ['a'], .integer n, .instant noon]])
  -- Every type of cell in every type of column.
  let kinds : List Cell := [.absent, .text ['0'], .integer 0, .instant noon, .broken]
  for a in kinds do
    for b in kinds do
      for c in kinds do
        out := out.push (listCase plain [[a, b, c]])
  let good : List Cell := [.text ['a'], .integer 5, .absent]
  out := out.push (listCase plain [])
  out := out.push (listCase plain [good, good, [.text ['b'], .absent, .instant noon]])
  -- One wrong row in any place, a cell too few and a cell too many.
  for wrong in [[Cell.integer 1, .integer 5, .absent], [.text ['a'], .integer 5], good ++ [.absent], []] do
    for rows in [[wrong], [wrong, good], [good, wrong], [good, wrong, good]] do
      out := out.push (listCase plain rows)
  return out

def specCases : Array Json := Id.run do
  let mut out := #[]
  let one (s : Spec) := listCase s [s.columns.map fun _ => .absent]
  for name in ["", "a", "a1", "a_b", "_a", "1a", "A", "aB", "a-b", "a b", "ç", "at"] do
    out := out.push (one { plain with columns := ⟨name, .text, ""⟩ :: plain.columns })
    out := out.push (one { plain with omitted := [(name, "LOCATION")] })
    out := out.push (one { plain with ordering := ["at", name] })
  for reason in ["", "A", "A1", "A_B", "_A", "1A", "a", "Ab", "A-B"] do
    out := out.push (one { plain with omitted := [("latitude", "LOCATION"), ("phone", reason)] })
  for kind in [Kind.text, .integer, .instant] do
    for unit in ["", "m"] do
      out := out.push (one { plain with columns := ⟨"a", kind, unit⟩ :: plain.columns })
  out := out.push (one { plain with columns := [] })
  out := out.push (one { plain with columns := [], ordering := [] })
  out := out.push (one { plain with ordering := [] })
  out := out.push (one { plain with omitted := [] })
  out := out.push (one { plain with omitted := [("item_id", "LOCATION")] })
  out := out.push (one { plain with columns := plain.columns ++ [⟨"item_id", .text, ""⟩] })
  return out

def retentionCases : Array Json :=
  ([-1, 0, 1000, 86399000, 86399999, 86400000, 86400001, 86400500, 86401000, 604800000, 2591999000, 2591999999,
    2592000000, 2592000001, 2592001000, -86400000] : List Int).map (fun ms => vector (toJson ms) (retention ms))
    |>.toArray

def vectors : List Vectors :=
  [ ⟨"reports/list-table", ["BR-RPT-006", "BR-TRUTH-003"], tableCases⟩,
    ⟨"reports/list-spec", ["BR-RPT-003"], specCases⟩,
    ⟨"reports/retention", ["BR-RPT-004"], retentionCases⟩ ]

end Abastevo.ReportsExport
