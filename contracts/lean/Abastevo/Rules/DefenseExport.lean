import Abastevo.Kernel.Contract

/-! The document with the data of one account: how long a request lives, when its bytes may leave and what a limit
cuts (`docs/security/free-account-access.md`, B-BR-EXP-02, -04, -05 and -10). Times are seconds. -/

namespace Abastevo.DefenseExport

open Lean

/-! ### One request: `AccountExportStatus`, `OpenAccountExport` and `BuildAccountExport` -/

inductive Status | requested | ready | failed
  deriving DecidableEq, Repr

namespace Status
def all : List Status := [requested, ready, failed]
def text : Status → String | requested => "REQUESTED" | ready => "READY" | failed => "FAILED"
end Status

def hour : Int := 3600
def day : Int := 86400

structure Export where
  status : Status
  asked : Int
  /-- When the bytes stop to leave. Only a ready one has it. -/
  stop : Int
  /-- The stored parts; none is left after a newer export, an erasure or the retention run. -/
  parts : Nat
  deriving DecidableEq, Repr

inductive Answer | sent | notReady | gone
  deriving DecidableEq, Repr

def Answer.text : Answer → String | sent => "sent" | notReady => "not-ready" | gone => "gone"

/-- `domain.AccountExport.Downloadable`. -/
def download (e : Export) (now : Int) : Answer :=
  if e.status ≠ .ready then .notReady else if e.parts = 0 ∨ e.stop ≤ now then .gone else .sent

/-- `domain.AccountExport.Abandoned`. -/
def abandoned (e : Export) (now : Int) : Bool := decide (e.status = .requested) && decide (e.asked + hour ≤ now)

/-- What the owner reads as the status. -/
def shown (e : Export) (now : Int) : Status := if abandoned e now then .failed else e.status

/-- Whether a delivery of the job builds it, and what the row holds then. -/
def build (e : Export) (now : Int) (parts : Nat) : Export :=
  if e.status ≠ .requested ∨ abandoned e now = true then e else ⟨.ready, e.asked, now + day, parts⟩

/-- From one hour on, an open request reads as failed, and not one second before. -/
@[rule "EXP-02"]
theorem an_open_request_fails_after_one_hour (e : Export) (now : Int) (o : e.status = .requested) :
    (shown e now = .requested ↔ now < e.asked + hour) ∧ (shown e now = .failed ↔ e.asked + hour ≤ now) := by
  unfold shown abandoned
  by_cases h : e.asked + hour ≤ now
  · have : ¬ now < e.asked + hour := by omega
    simp [o, h, this]
  · have : now < e.asked + hour := by omega
    simp [o, h, this]

/-- What the owner was told stays true: a request that read as failed is never built later, however late its job
comes, and one that is still open is. -/
@[rule "EXP-02"]
theorem only_what_reads_as_open_is_built (e : Export) (now : Int) (parts : Nat) (changed : 0 < parts) :
    (shown e now = .requested → download (build e now parts) now = .sent) ∧
      (shown e now ≠ .requested → build e now parts = e) := by
  unfold shown build download
  cases a : abandoned e now with
  | true => simp
  | false =>
    by_cases o : e.status = .requested
    · have p : parts ≠ 0 := by omega
      have n : ¬ now + day ≤ now := by unfold day; omega
      simp [o, p, n]
    · simp [o]

/-- A document leaves for exactly 24 hours after it was built, and then never again. -/
@[rule "EXP-05"]
theorem a_document_leaves_for_24_hours (e : Export) (built now : Int) (parts : Nat) (some_ : 0 < parts)
    (o : shown e built = .requested) :
    download (build e built parts) now = (if now < built + day then .sent else .gone) := by
  have a : abandoned e built = false := by
    cases k : abandoned e built with
    | false => rfl
    | true => simp [shown, k] at o
  have s : e.status = .requested := by simpa [shown, a] using o
  have p : parts ≠ 0 := by omega
  unfold build download
  by_cases h : now < built + day
  · have : ¬ built + day ≤ now := by omega
    simp [s, a, p, h, this]
  · have : built + day ≤ now := by omega
    simp [s, a, h, this]

/-- Without its bytes it does not leave, whatever its status and its end say: a newer document, the retention run and
an erasure by the owner only have to remove the parts. -/
@[rule "EXP-05"]
theorem without_its_parts_nothing_leaves (e : Export) (now : Int) (h : e.parts = 0) : download e now ≠ .sent := by
  unfold download
  split
  · simp
  · simp [h]

/-! ### The parts: `partWriter`. A text is its length in bytes. -/

def part : Nat := 262144

structure Writer where
  waiting : Nat
  stored : List Nat
  deriving Repr

def write (w : Writer) (text : Nat) : Writer :=
  ⟨(w.waiting + text) % part, w.stored ++ List.replicate ((w.waiting + text) / part) part⟩

/-- `flush`: what is left becomes the last part. -/
def close (w : Writer) : List Nat := if w.waiting = 0 then w.stored else w.stored ++ [w.waiting]

def parts (texts : List Nat) : List Nat := close (texts.foldl write ⟨0, []⟩)

def Good (w : Writer) (total : Nat) : Prop :=
  w.waiting < part ∧ (∀ p ∈ w.stored, p = part) ∧ w.stored.sum + w.waiting = total

theorem write_good (w : Writer) (total text : Nat) (g : Good w total) : Good (write w text) (total + text) := by
  obtain ⟨_, full, sum⟩ := g
  refine ⟨Nat.mod_lt _ (by decide), ?_, ?_⟩
  · intro p h
    simp only [write, List.mem_append, List.mem_replicate] at h
    rcases h with h | h
    · exact full p h
    · exact h.2
  · simp only [write, List.sum_append, List.sum_replicate_nat]
    have := Nat.div_add_mod (w.waiting + text) part
    rw [Nat.mul_comm] at this
    omega

theorem all_good (texts : List Nat) (w : Writer) (total : Nat) (g : Good w total) :
    Good (texts.foldl write w) (total + texts.sum) := by
  induction texts generalizing w total with
  | nil => simpa using g
  | cons t rest ih =>
    simp only [List.foldl_cons, List.sum_cons]
    rw [← Nat.add_assoc]
    exact ih _ _ (write_good w total t g)

/-- Never more than one part waits in memory, however large the account is. -/
@[rule "EXP-04"]
theorem less_than_one_part_waits_in_memory (texts : List Nat) : (texts.foldl write ⟨0, []⟩).waiting < 262144 :=
  (all_good texts ⟨0, []⟩ 0 ⟨by decide, by simp, rfl⟩).1

/-- Every byte is in some part, once, and no part is empty or larger than 256 KiB. -/
@[rule "EXP-04"]
theorem the_parts_hold_the_whole_document (texts : List Nat) :
    (parts texts).sum = texts.sum ∧ ∀ p ∈ parts texts, 0 < p ∧ p ≤ 262144 := by
  obtain ⟨small, full, sum⟩ := all_good texts ⟨0, []⟩ 0 ⟨by decide, by simp, rfl⟩
  unfold part at small full
  unfold parts close
  split
  · rename_i h
    refine ⟨by omega, fun p m => ?_⟩
    have := full p m
    omega
  · refine ⟨by simp only [List.sum_append, List.sum_cons, List.sum_nil]; omega, fun p m => ?_⟩
    simp only [List.mem_append, List.mem_cons, List.not_mem_nil, or_false] at m
    rcases m with m | m
    · have := full p m
      omega
    · omega

/-! ### The limits of a list: `writeAccountList`. An entry is its length in bytes. -/

def maxRows : Nat := 20000
/-- 32 MiB without the 8 KiB that are kept for the closing lists. -/
def room : Nat := 33554432 - 8192

structure Cut where
  kept : Nat
  used : Nat
  cut : Bool
  deriving DecidableEq, Repr

/-- `used` counts the bytes of the document so far; every entry but the first follows a comma. -/
def fill (used kept : Nat) : List Nat → Cut
  | [] => ⟨kept, used, false⟩
  | row :: rest =>
    if kept = maxRows ∨ room < used + row then ⟨kept, used, true⟩
    else fill (used + (if kept = 0 then 0 else 1) + row) (kept + 1) rest

/-- A list never holds more than 20 000 entries. -/
@[rule "EXP-10", rule "B-BR-EXP-10"]
theorem a_list_holds_at_most_20000_entries (rows : List Nat) (used kept : Nat) (h : kept ≤ 20000) :
    (fill used kept rows).kept ≤ 20000 := by
  induction rows generalizing used kept with
  | nil => exact h
  | cons row rest ih =>
    unfold fill
    split
    · exact h
    · rename_i k
      have : kept ≠ 20000 := fun e => k (Or.inl e)
      exact ih _ _ (by omega)

/-- The entries leave the room of the closing lists free but for one comma, so the document stays under 32 MiB. -/
@[rule "EXP-10", rule "B-BR-EXP-10"]
theorem the_entries_stop_before_the_size_limit (rows : List Nat) (used kept : Nat) :
    (fill used kept rows).used ≤ max used (room + 1) := by
  induction rows generalizing used kept with
  | nil => exact Nat.le_max_left _ _
  | cons row rest ih =>
    unfold fill
    split
    · exact Nat.le_max_left _ _
    · rename_i k
      have : used + row ≤ room := by
        rcases Nat.lt_or_ge room (used + row) with j | j
        · exact absurd (Or.inr j) k
        · exact j
      have next := ih (used + (if kept = 0 then 0 else 1) + row) (kept + 1)
      have comma : (if kept = 0 then 0 else 1) ≤ 1 := by split <;> omega
      omega

theorem fill_bounds (rows : List Nat) (used kept : Nat) :
    ((fill used kept rows).cut = false → (fill used kept rows).kept = kept + rows.length) ∧
      ((fill used kept rows).cut = true → (fill used kept rows).kept < kept + rows.length) := by
  induction rows generalizing used kept with
  | nil => simp [fill]
  | cons row rest ih =>
    unfold fill
    split
    · simp
    · have := ih (used + (if kept = 0 then 0 else 1) + row) (kept + 1)
      simp only [List.length_cons]
      constructor
      · intro h; have := this.1 h; omega
      · intro h; have := this.2 h; omega

/-- The document says that a list was cut exactly when something is missing from it: no silent loss and no false
warning. -/
@[rule "EXP-10", rule "B-BR-EXP-10"]
theorem a_cut_list_is_named_and_a_whole_one_is_not (rows : List Nat) (used : Nat) :
    (fill used 0 rows).cut = true ↔ (fill used 0 rows).kept ≠ rows.length := by
  have := fill_bounds rows used 0
  cases h : (fill used 0 rows).cut with
  | false => have := this.1 h; simp only [Bool.false_eq_true, false_iff, Decidable.not_not]; omega
  | true => have := this.2 h; simp only [true_iff]; omega

/-! ### Cases for the code -/

/-- Each status around one hour and around the end, with and without its bytes. -/
def stateCases : Array Json :=
  let times : List Int := [0, 1, hour - 1, hour, hour + 1, day - 1, day, day + 1, 30 * day]
  (Status.all.flatMap fun status => ([0, 3] : List Nat).flatMap fun held => ([hour, day] : List Int).flatMap fun stop =>
    times.map fun now =>
      let e : Export := ⟨status, 0, stop, held⟩
      let after := build e now 1
      vector (Json.mkObj [("status", status.text), ("asked", toJson e.asked), ("stop", toJson stop),
          ("parts", toJson held), ("now", toJson now)])
        (Json.mkObj [("shown", (shown e now).text), ("expired", toJson (decide (download e now = .gone))),
          ("download", (download e now).text), ("built", toJson (decide (after ≠ e))),
          ("until", toJson after.stop)])).toArray

def partCases : Array Json :=
  let lists : List (List Nat) :=
    [[], [0], [1], [part - 1], [part], [part + 1], [2 * part], [2 * part + 5], [part - 1, 1], [part - 1, 2],
     [1, part], [100, 0, 200], [part, part], [3, 5 * part, 7], List.replicate 5 100000, List.replicate 40 10000]
  (lists.map fun l => vector (toJson l) (toJson (parts l))).toArray

/-- Runs of equal entries: how many and how long, after a document that is empty or almost full. -/
def fillCases : Array Json :=
  let runs : List (Nat × List (Nat × Nat)) :=
    [ (0, []), (0, [(1, 10)]), (0, [(199, 3)]), (0, [(200, 3)]), (0, [(201, 3)]), (0, [(400, 3)]),
      (0, [(maxRows - 1, 2)]), (0, [(maxRows, 2)]), (0, [(maxRows + 1, 2)]), (0, [(maxRows + 450, 2)]),
      (room, []), (room, [(1, 1)]), (room - 1, [(1, 1)]), (room - 2, [(1, 1)]), (room - 2, [(2, 1)]),
      (room - 3, [(2, 1)]), (room - 3, [(3, 1)]), (room - 10, [(1, 10)]), (room - 10, [(1, 11)]),
      (room - 10, [(1, 11), (1, 1)]), (room - 30, [(2, 10), (1, 9)]), (room - 30, [(2, 10), (1, 8)]),
      (room - 30, [(2, 10), (1, 10)]), (room - 3000, [(250, 10), (300, 9)]), (room + 5, [(1, 1)]),
      (room - 2205, [(200, 10), (1, 5)]), (room - 2200, [(200, 10), (5, 5)]) ]
  (runs.map fun (used, run) =>
    let r := fill used 0 (run.flatMap fun (count, size) => List.replicate count size)
    vector (Json.mkObj [("used", toJson used), ("runs", toJson (run.map fun (count, size) => [count, size]))])
      (Json.mkObj [("kept", toJson r.kept), ("used", toJson r.used), ("cut", toJson r.cut)])).toArray

def vectors : List Vectors :=
  [ ⟨"defense/export-state", ["EXP-02", "EXP-05"], stateCases⟩, ⟨"defense/export-parts", ["EXP-04"], partCases⟩,
    ⟨"defense/export-list", ["EXP-10", "B-BR-EXP-10"], fillCases⟩ ]

end Abastevo.DefenseExport
