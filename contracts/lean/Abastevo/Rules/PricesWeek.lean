import Abastevo.Kernel.Contract

/-! Which file is the one of a survey week, and which rows are of that week (`docs/backend/anp-ingestion.md`,
B-BR-SOURCE-01 to 05 and 08, B-BR-HIST-01 and 09). -/

namespace Abastevo.PricesWeek

open Lean (Json toJson)

/-! ### The rows and the title of a sheet. Days count from the Sunday of the week that was asked for. -/

def inside (day : Option Int) : Bool :=
  match day with
  | some d => decide (0 ≤ d ∧ d ≤ 6)
  | none => false

/-- A collection day as the file says it, and the same text with the month first. -/
structure Row where
  day : Option Int
  monthFirst : Option Int := none
  deriving DecidableEq, Repr

inductive Title | fine | otherWeek | periodChanged | otherTitle
  deriving DecidableEq, Repr

def Title.code : Title → String
  | fine => "" | otherWeek => "other-week" | periodChanged => "period-changed" | otherTitle => "title-other-week"

/-- `anp.IsSurveyWeek`: a Sunday and the Saturday after it. -/
def surveyWeek (first last : Int) : Bool := decide (first % 7 = 0 ∧ last = first + 6)

def kept (rows : List Row) : List Row := rows.filter fun r => inside r.day

def monthFirst (rows : List Row) : List Row := rows.filter fun r => !inside r.day && inside r.monthFirst

def outside (rows : List Row) : List Row := rows.filter fun r => !inside r.day && !inside r.monthFirst

/-- What the title says, beside the rows (`weekSheet.keepWindow`). -/
def judge (rows : List Row) (title : Option (Int × Int)) : Title :=
  match title with
  | none => .fine
  | some (first, last) =>
    if first = 0 ∧ last = 6 then .fine
    else if (kept rows).length < (outside rows).length then .otherWeek
    else if surveyWeek first last then .otherTitle
    else .periodChanged

/-- Nothing collected on a day outside the week is ever kept. -/
@[rule "B-BR-HIST-09" "B-BR-SOURCE-08"]
theorem what_is_kept_was_collected_in_the_week (rows : List Row) (r : Row) (h : r ∈ kept rows) :
    ∃ d, r.day = some d ∧ 0 ≤ d ∧ d ≤ 6 := by
  have := (List.mem_filter.1 h).2
  cases e : r.day with
  | none => simp [inside, e] at this
  | some d => exact ⟨d, rfl, by simpa [inside, e] using this⟩

/-- And a row of the week is never lost: each row is kept, or set aside under one reason. -/
@[rule "B-BR-HIST-09"]
theorem every_row_has_one_place (rows : List Row) :
    (kept rows).length + (monthFirst rows).length + (outside rows).length = rows.length := by
  induction rows with
  | nil => rfl
  | cons r l ih =>
    simp only [kept, monthFirst, outside, List.filter_cons] at *
    cases inside r.day <;> cases inside r.monthFirst <;> simp <;> omega

/-- A title of another week holds the file always; the rows only say with which reason. -/
@[rule "B-BR-SOURCE-08"]
theorem another_title_always_holds_the_file (rows : List Row) (first last : Int) (h : ¬(first = 0 ∧ last = 6)) :
    judge rows (some (first, last)) ≠ .fine ∧
      (judge rows (some (first, last)) = .otherWeek ↔ (kept rows).length < (outside rows).length) := by
  simp only [judge, h, ite_false]
  by_cases o : (kept rows).length < (outside rows).length
  · simp [o]
  · by_cases s : surveyWeek first last = true <;> simp [o, s]

/-- When the rows are of the right week, a period that is not Sunday to Saturday has its own reason. -/
@[rule "B-BR-SOURCE-08"]
theorem a_strange_period_has_its_own_reason (rows : List Row) (first last : Int) (h : ¬(first = 0 ∧ last = 6))
    (o : (outside rows).length ≤ (kept rows).length) :
    judge rows (some (first, last)) = if first % 7 = 0 ∧ last = first + 6 then .otherTitle else .periodChanged := by
  have n : ¬ (kept rows).length < (outside rows).length := by omega
  simp only [judge, h, n, ite_false, surveyWeek, decide_eq_true_eq]

/-- `Sheet.Period`: the week of a past sheet is the one of its title, or there is none. -/
def period (title : Option (Int × Int)) : Option (Int × Int) :=
  match title with
  | some (first, last) => if surveyWeek first last then some (first, last) else none
  | none => none

/-- Only a title with a Sunday and the Saturday after it dates a past sheet. -/
@[rule "B-BR-HIST-01"]
theorem a_past_week_comes_from_a_title_of_sunday_to_saturday (title : Option (Int × Int)) (first last : Int) :
    period title = some (first, last) ↔ title = some (first, last) ∧ first % 7 = 0 ∧ last = first + 6 := by
  cases title with
  | none => simp [period]
  | some t =>
    obtain ⟨a, b⟩ := t
    simp only [period, surveyWeek, decide_eq_true_eq]
    constructor
    · intro h; split at h
      · next s => simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h; exact ⟨rfl, s⟩
      · cases h
    · rintro ⟨e, s⟩
      simp only [Option.some.injEq, Prod.mk.injEq] at e; obtain ⟨rfl, rfl⟩ := e; simp [s]

/-! ### The folders of a week -/

/-- `weekFolders`: the year of the last day first. -/
def folders (first last : Nat) : List Nat := if first = last then [last] else [last, first]

/-- `usualFiles`: a folder and one of the two usual names, the present one first. -/
def usualFiles (first last : Nat) : List (Nat × String) :=
  (folders first last).flatMap fun y => [(y, "present"), (y, "old")]

/-- The week that crosses the year is looked for in both folders, first in the one of its last day. -/
@[rule "B-BR-SOURCE-01"]
theorem the_week_that_crosses_the_year_has_two_folders (first last : Nat) (h : first ≠ last) :
    folders first last = [last, first] := by simp [folders, h]

/-- Every other week has one folder, and no name is ever tried twice. -/
@[rule "B-BR-SOURCE-01"]
theorem no_name_is_tried_twice (first last : Nat) : (usualFiles first last).Nodup := by
  unfold usualFiles folders
  by_cases h : first = last
  · simp [h]
  · have h' : last ≠ first := fun e => h e.symm
    simp [h, h']

/-- The two usual names are tried, in the years of the week, and nothing else. -/
@[rule "B-BR-SOURCE-03"]
theorem only_the_two_usual_names_are_tried (first last : Nat) (y : Nat) (name : String)
    (h : (y, name) ∈ usualFiles first last) : (y = first ∨ y = last) ∧ (name = "present" ∨ name = "old") := by
  unfold usualFiles folders at h
  by_cases e : first = last <;> simp only [e, ite_true, ite_false, List.flatMap_cons, List.flatMap_nil,
    List.append_nil, List.mem_append, List.mem_cons, List.not_mem_nil, or_false, Prod.mk.injEq] at h <;> grind

/-! ### The file of a week -/

/-- One address, with what its name says: of another week, and which correction. -/
structure File where
  id : Nat
  dated : Option (Bool × Nat) := none
  deriving DecidableEq, Repr

def present : File := ⟨0, some (true, 0)⟩
def old : File := ⟨1, some (true, 0)⟩
def usual : List File := [present, old]

structure World where
  /-- What the page links under the header of the week. -/
  stations : List File := []
  /-- A linked file that cannot be used: outside the survey folder, or not a workbook. -/
  refused : Option Bool := none
  published : Option (File × Nat) := none
  /-- The page cannot be read, or the week is one of the newest two. -/
  guess : Bool := true
  /-- The bytes behind an address; none when it answers 404. -/
  content : List (Nat × Nat) := []
  /-- Addresses whose content already had its import. -/
  ended : List Nat := []
  deriving DecidableEq, Repr

inductive Hold | none | twoFiles | missing | notImported | unknownAddress | unreadable
  deriving DecidableEq, Repr

def Hold.code : Hold → String
  | none => "" | twoFiles => "two-station-files" | missing => "file-missing" | notImported => "listed-not-imported"
  | unknownAddress => "unknown-address" | unreadable => "unreadable-format"

namespace World

def bytes (w : World) (f : File) : Option Nat := (w.content.find? (·.1 = f.id)).map (·.2)

/-- A name that says another week is left out, unless nothing else is there. -/
def ofTheWeek (w : World) : List File :=
  let own := w.stations.eraseDups.filter fun f => !(f.dated.map (·.1) == some false)
  if own = [] then w.stations.eraseDups else own

/-- Two names of one series: the same week, both with a number. -/
def sameSeries (a b : File) : Bool :=
  match a.dated, b.dated with
  | some x, some y => x.1 == y.1
  | _, _ => false

def number (f : File) : Nat := (f.dated.map (·.2)).getD 0

/-- The last `-N` correction, when all are of one series and one number is above every other. -/
def lastCorrection (files : List File) : Option File :=
  files.find? fun f => files.all fun g => sameSeries f g && (decide (g = f) || decide (number g < number f))

/-- `choose`, for more than one file of a week. -/
def choose (w : World) (files : List File) : Option File :=
  match lastCorrection files with
  | some f => some f
  | none =>
    if 3 < files.length then none
    else match files.filter fun f => (w.bytes f).isSome with
      | [] => files.head?
      | f :: rest => if rest.all fun g => w.bytes g == w.bytes f then some f else none

/-- `listedFile`: the file that the page links, or why what it links cannot be used. -/
def listed (w : World) : Option File × Hold :=
  match w.ofTheWeek with
  | [] => (none, match w.refused with | some true => .unreadable | some false => .unknownAddress | none => .none)
  | [f] => (some f, .none)
  | files => match w.choose files with
    | some f => (some f, .none)
    | none => match w.published with
      | some (p, _) => if p ∈ files then (some p, .none) else (none, .twoFiles)
      | none => (none, .twoFiles)

structure Result where
  found : Bool
  held : Hold
  queued : Option (File × Nat)
  deriving DecidableEq, Repr

/-- The files are asked one after the other; the first one that exists decides. -/
def ask (w : World) : List File → Hold → Result
  | [], held => ⟨false, held, none⟩
  | f :: rest, held =>
    match w.bytes f with
    | none => w.ask rest held
    | some c =>
      match w.published with
      | some (p, b) =>
        if c = b ∧ f ≠ p then ⟨true, .none, none⟩ else ⟨true, .none, if f.id ∈ w.ended then none else some (f, c)⟩
      | none => if f.id ∈ w.ended then w.ask rest .notImported else ⟨true, .none, some (f, c)⟩

/-- The usual names; of a published week only its own address. -/
def guesses (w : World) : List File :=
  match w.published with
  | some (p, _) => usual.filter (· = p)
  | none => usual

/-- `findWeek`. -/
def find (w : World) : Result :=
  match w.listed with
  | (_, .twoFiles) => ⟨false, .twoFiles, none⟩
  | (some f, _) => w.ask (f :: w.guesses) .missing
  | (none, held) => if w.guess ∨ held ≠ .none then w.ask w.guesses held else ⟨false, held, none⟩

end World

open World

theorem ask_queues_only_what_it_asks (w : World) (files : List File) (held : Hold) (f : File) (c : Nat)
    (h : (w.ask files held).queued = some (f, c)) : f ∈ files := by
  induction files generalizing held with
  | nil => cases h
  | cons g rest ih =>
    unfold ask at h
    split at h
    · exact List.mem_cons_of_mem _ (ih held h)
    · split at h
      · split at h
        · cases h
        · split at h
          · cases h
          · simp only [Option.some.injEq, Prod.mk.injEq] at h; exact h.1 ▸ List.mem_cons_self
      · split at h
        · exact List.mem_cons_of_mem _ (ih _ h)
        · simp only [Option.some.injEq, Prod.mk.injEq] at h; exact h.1 ▸ List.mem_cons_self

theorem ask_never_queues_the_published_bytes (w : World) (files : List File) (held : Hold) (f p : File) (c b : Nat)
    (e : w.published = some (p, b)) (h : (w.ask files held).queued = some (f, c)) : f = p ∨ c ≠ b := by
  induction files generalizing held with
  | nil => cases h
  | cons g rest ih =>
    unfold ask at h
    split at h
    · exact ih held h
    · rw [e] at h; simp only at h
      split at h
      · cases h
      · next n =>
        split at h
        · cases h
        · simp only [Option.some.injEq, Prod.mk.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          by_cases q : g = p
          · exact .inl q
          · exact .inr fun s => n ⟨s, q⟩

theorem of_the_week_is_linked (w : World) (f : File) (h : f ∈ w.ofTheWeek) : f ∈ w.stations := by
  unfold ofTheWeek at h; dsimp only at h
  split at h
  · exact List.mem_eraseDups.1 h
  · exact List.mem_eraseDups.1 (List.mem_filter.1 h).1

theorem chosen_is_linked (w : World) (files : List File) (f : File) (h : w.choose files = some f) : f ∈ files := by
  unfold choose at h
  split at h
  · next e =>
    simp only [Option.some.injEq] at h; subst h; exact List.mem_of_find?_eq_some e
  · split at h
    · cases h
    · split at h
      · exact List.mem_of_mem_head? h
      · next e =>
        split at h
        · simp only [Option.some.injEq] at h; subst h
          exact (List.mem_filter.1 (e ▸ List.mem_cons_self)).1
        · cases h

theorem listed_is_linked (w : World) (f : File) (held : Hold) (h : w.listed = (some f, held)) : f ∈ w.stations := by
  apply of_the_week_is_linked
  unfold listed at h
  split at h
  · cases h
  · next e => simp only [Prod.mk.injEq, Option.some.injEq] at h; rw [e, h.1]; exact List.mem_cons_self
  · split at h
    · next e => simp only [Prod.mk.injEq, Option.some.injEq] at h; exact h.1 ▸ chosen_is_linked w _ _ e
    · split at h
      · split at h
        · next m => simp only [Prod.mk.injEq, Option.some.injEq] at h; exact h.1 ▸ m
        · cases h
      · cases h

/-- Whatever happens, only a file that the page links for the week, or one of the usual names, is queued. A refused
link is told and never asked for. -/
@[rule "B-BR-SOURCE-03" "B-BR-SOURCE-02"]
theorem only_a_linked_file_or_a_usual_name_is_queued (w : World) (f : File) (c : Nat)
    (h : w.find.queued = some (f, c)) : f ∈ w.stations ∨ f ∈ usual := by
  have g : ∀ x, x ∈ w.guesses → x ∈ usual := by
    intro x m; unfold guesses at m; split at m
    · exact (List.mem_filter.1 m).1
    · exact m
  unfold find at h
  split at h
  · cases h
  · next e =>
    rcases List.mem_cons.1 (ask_queues_only_what_it_asks _ _ _ _ _ h) with q | q
    · exact .inl (q ▸ listed_is_linked w _ _ e)
    · exact .inr (g f q)
  · split at h
    · exact .inr (g f (ask_queues_only_what_it_asks _ _ _ _ _ h))
    · cases h

/-- When the page links no usable file, a published week is followed only at its own address. -/
@[rule "B-BR-SOURCE-03"]
theorem without_a_link_a_published_week_is_followed_at_its_own_address (w : World) (p f : File) (b c : Nat)
    (e : w.published = some (p, b)) (n : w.stations = []) (h : w.find.queued = some (f, c)) : f = p := by
  have l : w.listed.1 = none := by simp [listed, ofTheWeek, n]
  unfold find at h
  split at h
  · cases h
  · next q => rw [q] at l; cases l
  · split at h
    · have m := ask_queues_only_what_it_asks _ _ _ _ _ h
      simp only [guesses, e, List.mem_filter, decide_eq_true_eq] at m; exact m.2
    · cases h

/-- The published bytes under another address are not a correction. -/
@[rule "B-BR-SOURCE-04"]
theorem the_same_bytes_elsewhere_are_not_a_correction (w : World) (p f : File) (b c : Nat)
    (e : w.published = some (p, b)) (h : w.find.queued = some (f, c)) : f = p ∨ c ≠ b := by
  unfold find at h
  split at h
  · cases h
  · exact ask_never_queues_the_published_bytes _ _ _ _ _ _ _ e h
  · split at h
    · exact ask_never_queues_the_published_bytes _ _ _ _ _ _ _ e h
    · cases h

/-- The chosen correction has a number above every other file of the week. -/
@[rule "B-BR-SOURCE-05"]
theorem the_last_correction_has_the_highest_number (files : List File) (f : File) (h : lastCorrection files = some f) :
    f ∈ files ∧ ∀ g ∈ files, g ≠ f → number g < number f := by
  refine ⟨List.mem_of_find?_eq_some h, fun g m n => ?_⟩
  have a := List.find?_some (p := fun f => files.all fun g =>
    sameSeries f g && (decide (g = f) || decide (number g < number f))) h
  have b : sameSeries f g = true ∧ number g < number f := by simpa [n] using List.all_eq_true.1 a g m
  exact b.2

/-- Two files of one week with different bytes, and no name that says which one is the last. -/
def Unclear (w : World) : Prop :=
  lastCorrection w.ofTheWeek = none ∧ ∃ a ∈ w.ofTheWeek, ∃ b ∈ w.ofTheWeek,
    (w.bytes a).isSome = true ∧ (w.bytes b).isSome = true ∧ w.bytes a ≠ w.bytes b

theorem unclear_is_not_chosen (w : World) (h : Unclear w) : w.choose w.ofTheWeek = none := by
  obtain ⟨n, a, ma, b, mb, sa, sb, d⟩ := h
  unfold choose; rw [n]; simp only
  split
  · rfl
  · split
    · next e => have := (List.mem_filter (p := fun f => (w.bytes f).isSome)).2 ⟨ma, sa⟩; rw [e] at this; cases this
    · next f rest e =>
      split
      · next s =>
        have all : ∀ g ∈ w.ofTheWeek, (w.bytes g).isSome = true → w.bytes g = w.bytes f := by
          intro g m i
          have q := (List.mem_filter (p := fun f => (w.bytes f).isSome)).2 ⟨m, i⟩
          rw [e] at q
          rcases List.mem_cons.1 q with r | r
          · rw [r]
          · simpa using List.all_eq_true.1 s g r
        exact absurd ((all a ma sa).trans (all b mb sb).symm) d
      · rfl

theorem unclear_has_two_files (w : World) (h : Unclear w) :
    w.listed = match w.published with
      | some (p, _) => if p ∈ w.ofTheWeek then (some p, .none) else (none, .twoFiles)
      | none => (none, .twoFiles) := by
  have c := unclear_is_not_chosen w h
  obtain ⟨_, a, ma, b, mb, _, _, d⟩ := h
  unfold listed
  split
  · next e => rw [e] at ma; cases ma
  · next f e =>
    rw [e] at ma mb
    simp only [List.mem_singleton] at ma mb; subst ma; subst mb; exact absurd rfl d
  · rw [c]

/-- Two different files hold a week that has no prices yet: nothing of it is queued. -/
@[rule "B-BR-SOURCE-05"]
theorem two_different_files_hold_a_new_week (w : World) (h : Unclear w) (n : w.published = none) :
    w.find = ⟨false, .twoFiles, none⟩ := by
  have := unclear_has_two_files w h
  rw [n] at this; simp only at this
  simp [find, this]

/-- A published week keeps its file while the page links a second one: nothing else is queued for it. -/
@[rule "B-BR-SOURCE-05"]
theorem a_published_week_keeps_its_file (w : World) (h : Unclear w) (p f : File) (b c : Nat)
    (e : w.published = some (p, b)) (q : w.find.queued = some (f, c)) : f = p := by
  have l := unclear_has_two_files w h
  rw [e] at l; simp only at l
  by_cases m : p ∈ w.ofTheWeek
  · simp only [m, ite_true] at l
    simp only [find, l] at q
    rcases List.mem_cons.1 (ask_queues_only_what_it_asks _ _ _ _ _ q) with r | r
    · exact r
    · simp only [guesses, e, List.mem_filter, decide_eq_true_eq] at r; exact r.2
  · simp only [m, ite_false] at l
    simp [find, l] at q

/-- A linked file whose import already ended leaves the week without prices, and it is told. -/
@[rule "B-BR-SOURCE-05"]
theorem a_file_that_was_read_before_is_told (w : World) (f : File) (c : Nat) (s : w.stations = [f])
    (n : w.published = none) (b : w.bytes f = some c) (e : f.id ∈ w.ended) (u₀ : w.bytes present = none)
    (u₁ : w.bytes old = none) : w.find = ⟨false, .notImported, none⟩ := by
  have one : [f].eraseDups = [f] := by simp [List.eraseDups_cons]
  have o : w.ofTheWeek = [f] := by
    simp only [ofTheWeek, s, one]; split
    · rfl
    · next q =>
      by_cases k : (!(f.dated.map (·.1) == some false)) = true
      · simp [k]
      · exact absurd (by simp [k]) q
  have l : w.listed = (some f, .none) := by simp [listed, o]
  simp [find, l, ask, b, n, e, guesses, usual, u₀, u₁]

/-! ### The weeks of one run -/

/-- `search.run`: the newest `n` weeks for corrections, and each of the last five that is not published. -/
def searched (n : Nat) (published : List Bool) : List Nat :=
  (List.range 5).filter fun i => decide (i < n) || !(published.getD i false)

/-- The newest two are always looked at; an older one only until it is published, and none past the fifth. -/
@[rule "B-BR-SOURCE-04"]
theorem the_two_newest_and_every_missing_week_are_looked_at (published : List Bool) (i : Nat) :
    i ∈ searched 2 published ↔ i < 5 ∧ (i < 2 ∨ published.getD i false = false) := by
  simp [searched, List.mem_filter]

/-! ### Cases for the code -/

def dayJson (d : Option Int) : Json := (d.map toJson).getD Json.null

def titleJson (t : Option (Int × Int)) : Json := (t.map fun p => toJson [p.1, p.2]).getD Json.null

def windowCase (rows : List Row) (title : Option (Int × Int)) : Json :=
  vector (Json.mkObj [("rows", Json.arr (rows.map fun r => Json.arr #[dayJson r.day, dayJson r.monthFirst]).toArray),
      ("title", titleJson title)])
    (Json.mkObj [("kept", (kept rows).length), ("date_order", (monthFirst rows).length),
      ("outside", (outside rows).length), ("title", (judge rows title).code)])

def titles : List (Option (Int × Int)) :=
  [none, some (0, 6), some (7, 13), some (-7, -1), some (1, 7), some (0, 5), some (0, 7), some (0, 30), some (6, 0),
   some (-1, 5)]

def windowCases : Array Json :=
  let days := [-7, -1, 0, 3, 6, 7, 30].map fun d => windowCase [⟨some d, none⟩] none
  let turned := [(some (-40), some 0), (some 40, some 6), (some 40, some 7), (some 40, some (-1)), (some 3, some 90),
    (none, some 2), (none, some 9), (none, none), (some 9, none)].map fun (d, m) => windowCase [⟨d, m⟩] none
  let in_ : Row := ⟨some 2, none⟩
  let out : Row := ⟨some 9, none⟩
  let swapped : Row := ⟨some 90, some 2⟩
  let mixed := [[], [in_], [out], [in_, out], [in_, out, out], [in_, in_, out], [swapped, in_], [swapped, swapped],
    [swapped, swapped, out, in_]].flatMap fun rows => titles.map (windowCase rows)
  (days ++ turned ++ mixed).toArray

def periodCases : Array Json :=
  ((titles ++ [some (14, 20), some (2, 8), some (-140, -134), some (0, 0), some (-3, 3), some (0, 13)]).map fun t =>
    vector (Json.mkObj [("title", titleJson t)]) (titleJson (period t))).toArray

/-- The first days of the years, counted from 2020-01-01, which was a Wednesday. -/
def years : List (Nat × Nat) :=
  [(2020, 0), (2021, 366), (2022, 731), (2023, 1096), (2024, 1461), (2025, 1827), (2026, 2192), (2027, 2557),
   (2028, 2922), (2029, 3288), (2030, 3653)]

def yearOf (day : Nat) : Nat := ((years.filter fun y => decide (y.2 ≤ day)).getLast?.map (·.1)).getD 0

def folderCases : Array Json :=
  let sundays := (List.range 520).map fun i => 4 + 7 * i
  let near := sundays.filter fun s => years.any fun y => decide (y.2 ≤ s + 13 ∧ s ≤ y.2 + 7 ∧ 0 < y.2)
  (near.map fun (s : Nat) => vector (Json.mkObj [("sunday", s)]) (Json.arr ((usualFiles (yearOf s) (yearOf (s + 6))).map
    fun f => Json.arr #[toJson (toString f.1), toJson f.2]).toArray)).toArray

def files : List File :=
  [present, old, ⟨2, some (true, 1)⟩, ⟨3, some (true, 2)⟩, ⟨4, none⟩, ⟨5, none⟩, ⟨6, some (false, 0)⟩, ⟨7, none⟩,
   ⟨8, none⟩]

def pick (l : List Nat) : List File := l.map fun i => files.getD i present

def weekCase (w : World) : Json :=
  let r := w.find
  let pair (p : Option (File × Nat)) : Json := (p.map fun q => toJson [q.1.id, q.2]).getD Json.null
  vector (Json.mkObj [("stations", toJson (w.stations.map File.id)),
      ("refused", match w.refused with | some true => "a pdf" | some false => "another folder" | none => ""),
      ("published", pair w.published), ("guess", w.guess),
      ("content", toJson (w.content.map fun c => [c.1, c.2])), ("ended", toJson w.ended)])
    (Json.mkObj [("found", r.found), ("held", r.held.code), ("queued", pair r.queued)])

def weekCases : Array Json :=
  let links := [[], [4], [0], [4, 5], [0, 1], [0, 2], [3, 0, 2], [2, 2], [4, 0], [6], [6, 4], [4, 5, 7], [4, 5, 7, 8],
    [2, 4]]
  let contents : List (List (Nat × Nat)) :=
    [(List.range 9).map fun i => (i, 10 + i), (List.range 9).map fun i => (i, 10), [(4, 14), (6, 16)],
     [(0, 10), (5, 15), (7, 15), (3, 13)], []]
  let published : List (Option (File × Nat)) := [none, some (present, 10), some (⟨4, none⟩, 14)]
  let whole := links.flatMap fun l => contents.flatMap fun c => published.map fun p =>
    weekCase { stations := pick l, content := c, published := p, guess := l.length % 2 == 0 }
  let ends := [[4], [0], [4, 0, 1]].flatMap fun e => [[], [4], [0], [4, 5]].flatMap fun l => published.flatMap fun p =>
    (contents.take 3).map fun c => weekCase { stations := pick l, content := c, published := p, ended := e }
  let refusals := [some true, some false].flatMap fun r => [[], [4]].flatMap fun l => [true, false].flatMap fun g =>
    [none, some (present, 3)].flatMap fun p => (contents.take 3).map fun c =>
      weekCase { stations := pick l, content := c, published := p, refused := r, guess := g }
  (whole ++ ends ++ refusals).toArray

def runCases : Array Json :=
  ([1, 2, 3, 5].flatMap fun (n : Nat) => (List.range 32).map fun (m : Nat) =>
    let published := (List.range 5).map fun i => (m / 2 ^ i) % 2 == 1
    vector (Json.mkObj [("weeks", n), ("published", toJson published)]) (toJson (searched n published))).toArray

def vectors : List Vectors :=
  [⟨"prices/week-window", ["B-BR-SOURCE-08", "B-BR-HIST-09"], windowCases⟩,
   ⟨"prices/week-period", ["B-BR-HIST-01"], periodCases⟩,
   ⟨"prices/week-folders", ["B-BR-SOURCE-01", "B-BR-SOURCE-03"], folderCases⟩,
   ⟨"prices/week-file", ["B-BR-SOURCE-02", "B-BR-SOURCE-03", "B-BR-SOURCE-04", "B-BR-SOURCE-05"], weekCases⟩,
   ⟨"prices/weeks-searched", ["B-BR-SOURCE-04"], runCases⟩]

end Abastevo.PricesWeek
