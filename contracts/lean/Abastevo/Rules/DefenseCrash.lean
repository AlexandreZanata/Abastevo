import Abastevo.Kernel.Contract

/-! Crash reports of the Android app: what a report may hold and when the server writes one
(`docs/product/crash-reports.md`, B-BR-CRASH-02). -/

namespace Abastevo.DefenseCrash

open Lean

/-! ### What a report holds: `domain.Crash.Valid` -/

def digit (c : Char) : Bool := '0' ≤ c && c ≤ '9'
def letter (c : Char) : Bool := ('a' ≤ c && c ≤ 'z') || ('A' ≤ c && c ≤ 'Z')
def first (c : Char) : Bool := letter c || c = '_' || c = '$'
/-- Letters of a class name with its package, and of a method. -/
def inClass (c : Char) : Bool := first c || digit c || c = '.'
def inMethod (c : Char) : Bool := first c || digit c || c = '-'
def inModel (c : Char) : Bool := letter c || digit c || [' ', '_', '.', '(', ')', '+', '-'].contains c

/-- One accepted first character and then at most `most` more. -/
def word (start more : Char → Bool) (most : Nat) : List Char → Bool
  | [] => false
  | c :: rest => start c && rest.all more && decide (rest.length ≤ most)

/-- What is before and after the last `mark`; none without it. -/
def lastSplit (mark : Char) (s : List Char) : Option (List Char × List Char) :=
  if mark ∈ s then
    let after := s.reverse.takeWhile (· ≠ mark)
    some ((s.reverse.drop (after.length + 1)).reverse, after.reverse)
  else none

def isMethod (s : List Char) : Bool :=
  word first inMethod 79 s || s = "<init>".toList || s = "<clinit>".toList

/-- `com.anpfuel.Map.open:11`: a class, a method and a line. -/
def frame (s : List Char) : Bool :=
  match lastSplit ':' s with
  | none => false
  | some (symbol, line) =>
    decide (1 ≤ line.length) && decide (line.length ≤ 6) && line.all digit &&
      match lastSplit '.' symbol with
      | none => false
      | some (cls, method) => word first inClass 127 cls && isMethod method

/-- The numbers of a version: `3.1.96` gives three. -/
def pieces : List Char → List (List Char)
  | [] => [[]]
  | c :: rest =>
    if c = '.' then [] :: pieces rest
    else match pieces rest with
      | [] => [[c]]
      | p :: more => (c :: p) :: more

def version (s : List Char) : Bool :=
  let numbers := pieces s
  decide (s.length ≤ 24) && decide (2 ≤ numbers.length) && decide (numbers.length ≤ 4) &&
    numbers.all fun n => !n.isEmpty && n.all digit

structure Report where
  version : String
  android : Int
  model : String
  screen : String
  /-- None is a report without the list. -/
  frames : Option (List String)
  deriving DecidableEq, Repr

def screens : List String := ["startup", "home", "map", "stations", "other"]

def valid (r : Report) : Bool :=
  screens.contains r.screen && version r.version.toList && decide (26 ≤ r.android) && decide (r.android ≤ 100) &&
    word (fun c => letter c || digit c) inModel 47 r.model.toList &&
    match r.frames with
    | none => false
    | some frames => decide (frames.length ≤ 24) && frames.all fun f => frame f.toList

/-- The characters of a symbol and its line. A space, a slash, a comma, a quote and an `@` are not among them. -/
def symbolic (c : Char) : Bool := first c || digit c || ['.', '-', '<', '>', ':'].contains c

theorem mem_split (mark : Char) (s a b : List Char) (h : lastSplit mark s = some (a, b)) :
    ∀ c ∈ s, c = mark ∨ c ∈ a ∨ c ∈ b := by
  unfold lastSplit at h
  split at h
  · rename_i present
    simp only [Option.some.injEq, Prod.mk.injEq] at h
    obtain ⟨ha, hb⟩ := h
    intro c m
    have whole : s.reverse.takeWhile (· ≠ mark) ++ s.reverse.dropWhile (· ≠ mark) = s.reverse :=
      List.takeWhile_append_dropWhile
    have cut : s.reverse.drop (s.reverse.takeWhile (· ≠ mark)).length = s.reverse.dropWhile (· ≠ mark) := by
      conv => lhs; rw [← whole]
      rw [List.takeWhile_append_dropWhile]
      conv => lhs; arg 2; rw [← whole]
      exact List.drop_left
    have r : c ∈ s.reverse.takeWhile (· ≠ mark) ++ s.reverse.dropWhile (· ≠ mark) := by
      rw [whole]; exact List.mem_reverse.mpr m
    rcases List.mem_append.mp r with k | k
    · right; right
      rw [← hb]
      exact List.mem_reverse.mpr k
    · cases d : s.reverse.dropWhile (· ≠ mark) with
      | nil => rw [d] at k; cases k
      | cons x rest =>
        have x_is : x = mark := by
          have := List.head?_dropWhile_not (p := fun c => decide (c ≠ mark)) (l := s.reverse)
          rw [d] at this
          simpa using this
        rw [d] at k
        rcases List.mem_cons.mp k with e | e
        · left; rw [e, x_is]
        · right; left
          rw [← ha, ← List.drop_drop, cut, d]
          exact List.mem_reverse.mpr (by simpa using e)
  · cases h

theorem word_all (start more p : Char → Bool) (most : Nat) (s : List Char) (h : word start more most s = true)
    (a : ∀ c, start c = true → p c = true) (b : ∀ c, more c = true → p c = true) : ∀ c ∈ s, p c = true := by
  cases s with
  | nil => simp [word] at h
  | cons x rest =>
    simp only [word, Bool.and_eq_true, List.all_eq_true] at h
    intro c m
    rcases List.mem_cons.mp m with e | e
    · subst e; exact a _ h.1.1
    · exact b _ (h.1.2 c e)

/-- An accepted report is a version, a model, one of five screens and at most 24 lines made of the letters of a symbol.
A text that a person wrote, an address, a file with its folder and a pair of coordinates have a character that no line
accepts. -/
@[rule "B-BR-CRASH-02"]
theorem a_report_holds_symbols_only (r : Report) (h : valid r = true) :
    r.screen ∈ screens ∧ ∃ frames, r.frames = some frames ∧ frames.length ≤ 24 ∧
      ∀ f ∈ frames, ∀ c ∈ f.toList, symbolic c = true := by
  unfold valid at h
  cases k : r.frames with
  | none => simp [k] at h
  | some frames =>
    simp only [k, Bool.and_eq_true, List.contains_iff_mem, decide_eq_true_eq, List.all_eq_true] at h
    refine ⟨h.1.1.1.1.1, frames, rfl, h.2.1, fun f m => ?_⟩
    have g := h.2.2 f m
    unfold frame at g
    cases a : lastSplit ':' f.toList with
    | none => simp [a] at g
    | some parts =>
      obtain ⟨symbol, line⟩ := parts
      simp only [a, Bool.and_eq_true, List.all_eq_true] at g
      cases b : lastSplit '.' symbol with
      | none => simp [b] at g
      | some halves =>
        obtain ⟨cls, method⟩ := halves
        simp only [b, Bool.and_eq_true] at g
        intro c mem
        rcases mem_split _ _ _ _ a c mem with e | e | e
        · subst e; decide
        · rcases mem_split _ _ _ _ b c e with e | e | e
          · subst e; decide
          · refine word_all first inClass symbolic 127 cls g.2.1 ?_ ?_ c e
            · intro c hc; simp [symbolic, hc]
            · intro c hc
              simp only [inClass, Bool.or_eq_true, decide_eq_true_eq] at hc
              rcases hc with (hc | hc) | hc <;> simp [symbolic, hc]
          · have meth := g.2.2
            simp only [isMethod, Bool.or_eq_true, decide_eq_true_eq] at meth
            rcases meth with (meth | meth) | meth
            · refine word_all first inMethod symbolic 79 method meth ?_ ?_ c e
              · intro c hc; simp [symbolic, hc]
              · intro c hc
                simp only [inMethod, Bool.or_eq_true, decide_eq_true_eq] at hc
                rcases hc with (hc | hc) | hc <;> simp [symbolic, hc]
            · subst meth; exact (by decide : ∀ c ∈ "<init>".toList, symbolic c = true) c e
            · subst meth; exact (by decide : ∀ c ∈ "<clinit>".toList, symbolic c = true) c e
        · have := g.1.2 c e
          simp [symbolic, this]

/-! ### Writing one: `http.CrashHandler.Submit` -/

inductive Budget | free | spent | broken
  deriving DecidableEq, Repr

structure Sent where
  enabled : Bool
  json : Bool
  query : Bool
  size : Nat
  /-- The body is one report without any other field, and `valid` accepts it. -/
  good : Bool
  budget : Budget
  stored : Bool
  deriving DecidableEq, Repr

structure Done where
  status : Nat
  /-- The client's budget was asked. -/
  asked : Bool
  /-- The store was asked to count. -/
  counted : Bool
  deriving DecidableEq, Repr

def submit (s : Sent) : Done :=
  if s.enabled = false then ⟨404, false, false⟩
  else if s.json = false ∨ s.query = true then ⟨400, false, false⟩
  else if 8192 < s.size then ⟨413, false, false⟩
  else if s.good = false then ⟨400, false, false⟩
  else match s.budget with
    | .broken => ⟨503, true, false⟩
    | .spent => ⟨429, true, false⟩
    | .free => if s.stored = true then ⟨204, true, true⟩ else ⟨503, true, true⟩

/-- Nothing is counted without the switch, a good report of at most 8 KiB and a free place in the client's budget. -/
@[rule "B-BR-CRASH-02"]
theorem a_report_is_counted_only_within_the_budget (s : Sent) :
    (submit s).counted = true ↔
      s.enabled = true ∧ s.json = true ∧ s.query = false ∧ s.size ≤ 8192 ∧ s.good = true ∧ s.budget = .free := by
  unfold submit
  by_cases size : 8192 < s.size
  · have : ¬ s.size ≤ 8192 := by omega
    cases s.enabled <;> cases s.json <;> cases s.query <;> simp [size, this]
  · have : s.size ≤ 8192 := by omega
    cases s.enabled <;> cases s.json <;> cases s.query <;> cases s.good <;> cases s.budget <;> cases s.stored <;>
      simp [size, this]

/-- The budget is asked before anything is written, and a refused report costs the client nothing. -/
@[rule "B-BR-CRASH-02"]
theorem the_budget_comes_first_and_only_for_a_good_report (s : Sent) :
    ((submit s).counted = true → (submit s).asked = true) ∧
      ((submit s).asked = true → s.enabled = true ∧ s.good = true ∧ s.size ≤ 8192) ∧
      ((submit s).status = 204 → (submit s).counted = true) := by
  unfold submit
  by_cases size : 8192 < s.size
  · cases s.enabled <;> cases s.json <;> cases s.query <;> simp [size]
  · have : s.size ≤ 8192 := by omega
    cases s.enabled <;> cases s.json <;> cases s.query <;> cases s.good <;> cases s.budget <;> cases s.stored <;>
      simp [size, this]

/-! ### Cases for the code -/

def many (n : Nat) (c : Char := 'a') : String := String.ofList (List.replicate n c)

def good : Report := ⟨"3.1.96", 35, "Test-1", "map", some ["com.anpfuel.Map.open:11"]⟩

def reportCase (r : Report) : Json :=
  vector (Json.mkObj [("version", r.version), ("android", toJson r.android), ("model", r.model), ("screen", r.screen),
    ("frames", toJson r.frames)]) (valid r)

def reportCases : Array Json :=
  let frames := ["com.anpfuel.Map.open:11", "a.b:1", "a.b:123456", "a.b:1234567", "a.b:", "a.b", "ab:1", ".b:1", "a.:1",
    "a..b:1", "$a._b:0", "1a.b:1", "a.1b:1", "a.b-c:1", "a-b.c:1", "a.b c:1", "a.b@c:1", "a.<init>:1", "a.<clinit>:1",
    "a.<other>:1", "<init>:1", "a.b:-1", "a.b:1 text", " a.b:1", "a.b:1\n", "a/b.c:1", "a.b:1:2", "", "a.b:1a",
    "user@example.invalid", "-23.55,-46.63", "File.kt:12", many 128 ++ ".b:1", many 129 ++ ".b:1",
    "a." ++ many 80 ++ ":1", "a." ++ many 81 ++ ":1", "a.\u00e9:1", "a.b:\u0661"] ++
    -- Each character of a written text, inside a class and inside a method.
    [" ", "@", "/", ",", "\\", "'", "\"", "#", "=", "%", "+", "(", ":", "<", "\t", "\u00e7"].flatMap
      (fun c => ["a" ++ c ++ "b.c:1", "a.b" ++ c ++ "c:1"])
  let versions := ["3.1", "3.1.96", "3.1.96.4", "3.1.96.4.5", "3", "", "3.", ".1", "3..1", "3.1-debug", "v3.1", "3.1 ",
    "3.a", "1." ++ many 22 '0', "1." ++ many 23 '0']
  let models := ["Test-1", "a", "", " a", "SM (5G)+_.-x", many 48, many 49, "a@b", "a/b", "-a", "9", "caf\u00e9"]
  (screens ++ ["", "Map", "map/123", "login"]).map (fun s => reportCase { good with screen := s }) ++
    ([25, 26, 35, 100, 101, 0, -1] : List Int).map (fun n => reportCase { good with android := n }) ++
    versions.map (fun v => reportCase { good with version := v }) ++
    models.map (fun m => reportCase { good with model := m }) ++
    frames.map (fun f => reportCase { good with frames := some [f] }) ++
    [none, some [], some (List.replicate 24 "a.b:1"), some (List.replicate 25 "a.b:1"), some ["a.b:1", "a.b c:1"]].map
      (fun f => reportCase { good with frames := f }) |>.toArray

def submitCases : Array Json :=
  let one (s : Sent) : Json :=
    let d := submit s
    vector (Json.mkObj [("enabled", s.enabled), ("json", s.json), ("query", s.query), ("size", toJson s.size),
        ("good", s.good), ("budget", match s.budget with | .free => "free" | .spent => "spent" | .broken => "broken"),
        ("stored", s.stored)])
      (Json.mkObj [("status", toJson d.status), ("asked", d.asked), ("counted", d.counted)])
  let both := [true, false]
  (both.flatMap fun (enabled : Bool) => both.flatMap fun (json : Bool) => both.flatMap fun (good : Bool) =>
    [200, 8192, 8193].flatMap fun size => [Budget.free, .spent, .broken].flatMap fun budget =>
      both.map fun (stored : Bool) => one ⟨enabled, json, false, size, good, budget, stored⟩).toArray ++
    #[one ⟨true, true, true, 200, true, .free, true⟩]

def vectors : List Vectors :=
  [ ⟨"defense/crash-report", ["B-BR-CRASH-02"], reportCases⟩, ⟨"defense/crash-submit", ["B-BR-CRASH-02"], submitCases⟩ ]

end Abastevo.DefenseCrash
