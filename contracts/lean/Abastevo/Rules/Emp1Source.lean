import Abastevo.Rules.Emp1Meter
import Abastevo.Rules.MoneyFleetLife

/-! Where a fact comes from and what must follow it: the phone or the session of a reading, the series that judges
nothing, the facts that activate an asset, and the work that a final answer leaves behind
(`docs/enterprise/contract.md`, B-BR-EMP-136, 147, 152 and 157). -/

namespace Abastevo.Emp1Source

open Lean Emp1Meter

/-! ### The phone or the session that made a reading (B-BR-EMP-152) -/

def phone : String := "ENROLLED_DEVICE"
def session : String := "WEB_SESSION"

/-- `Reading.CaptureSource`: an enrolled phone may be given by its number alone, and is stored with its kind. -/
def captured : Source → Option (String × Ref)
  | .device r => some (phone, r)
  | .capture kind r => some (kind, r)
  | .both _ _ | .none_ => none

/-- An accepted reading always has one stored source, of one of the two kinds and of the same organization. It is the
one that was given: a session is never stored as a phone. -/
@[rule "B-BR-EMP-152"]
theorem a_reading_keeps_the_source_that_was_given (org : Nat) (d : Draft) (h : accept org d = none) :
    ∃ kind r, captured d.source = some (kind, r) ∧ (kind = phone ∨ kind = session) ∧ r.org = org ∧ r.known = true ∧
      (d.source = .capture kind r ∨ (d.source = .device r ∧ kind = phone)) := by
  simp only [accept, Option.or_eq_none_iff] at h
  obtain ⟨_, _, _, s, _, _⟩ := h
  cases e : d.source with
  | device r => rw [e] at s; exact ⟨phone, r, rfl, .inl rfl, (ref_ok s).1, (ref_ok s).2, .inr ⟨rfl, rfl⟩⟩
  | capture kind r =>
    rw [e] at s
    simp only [checkSource] at s
    split at s
    · rename_i one; exact ⟨kind, r, rfl, one, (ref_ok s).1, (ref_ok s).2, .inl rfl⟩
    · simp at s
  | both => rw [e] at s; simp [checkSource] at s
  | none_ => rw [e] at s; simp [checkSource] at s

/-- Two sources, or none, make no reading, and neither does one without its author or its operation. -/
@[rule "B-BR-EMP-152"]
theorem a_reading_without_one_clear_source_is_refused (org : Nat) (d : Draft)
    (h : captured d.source = none ∨ d.author.known = false ∨ d.operation.known = false) : accept org d ≠ none := by
  intro ok
  obtain ⟨kind, r, one, _⟩ := a_reading_keeps_the_source_that_was_given org d ok
  simp only [accept, Option.or_eq_none_iff] at ok
  obtain ⟨_, a, o, _⟩ := ok
  rcases h with x | x | x
  · rw [one] at x; cases x
  · rw [(ref_ok a).2] at x; cases x
  · rw [(ref_ok o).2] at x; cases x

/-! ### The series of one open segment (B-BR-EMP-136) -/

/-- The series begins with a reading that somebody made, stays in its segment, and holds each other reading exactly as
the caller gave it: it does not decide by itself that a reading is valid or suspect. -/
@[rule "B-BR-EMP-136"]
theorem a_series_judges_nothing_by_itself (opening : Reading) (steps : List Step) :
    let s := run steps (start opening)
    opening ∈ s.readings ∧ ∀ r ∈ s.readings, r = opening ∨
      (r.here = true ∧ (Step.append r ∈ steps ∨ ∃ f reason, Step.supersede f reason r ∈ steps)) := by
  intro s
  have grows := (a_correction_rewrites_nothing opening [] steps).1
  refine ⟨grows.subset (by simp [run, start]), ?_⟩
  have all : ∀ (rest : List Step) (t : Series), (∀ x ∈ rest, x ∈ steps) →
      (∀ r ∈ t.readings, r = opening ∨
        (r.here = true ∧ (Step.append r ∈ steps ∨ ∃ f reason, Step.supersede f reason r ∈ steps))) →
      ∀ r ∈ (run rest t).readings, r = opening ∨
        (r.here = true ∧ (Step.append r ∈ steps ∨ ∃ f reason, Step.supersede f reason r ∈ steps)) := by
    intro rest
    induction rest with
    | nil => exact fun t _ k => k
    | cons x rest ih =>
      intro t inside k
      have mem := inside x (by simp)
      refine ih _ (fun y m => inside y (List.mem_cons_of_mem _ m)) ?_
      cases ok : step t x with
      | error e => simpa only [ok] using k
      | ok t' =>
        intro r m
        simp only [ok] at m
        cases x with
        | append a =>
          simp only [step] at ok
          split at ok
          · simp at ok
          · rename_i free
            cases ok
            rcases List.mem_append.mp m with old | new
            · exact k r old
            · obtain rfl := List.mem_singleton.mp new
              exact .inr ⟨(reading_ok free).1, .inl mem⟩
        | void f reason =>
          simp only [step] at ok
          split at ok
          · simp at ok
          · cases ok; exact k r m
        | supersede f reason a =>
          simp only [step] at ok
          split at ok
          · simp at ok
          · split at ok
            · simp at ok
            · rename_i free
              split at ok
              · simp at ok
              · cases ok
                rcases List.mem_append.mp m with old | new
                · exact k r old
                · obtain rfl := List.mem_singleton.mp new
                  exact .inr ⟨(reading_ok free).1, .inr ⟨f, reason, mem⟩⟩
  exact all steps (start opening) (fun _ m => m) (fun r m => .inl (by simpa [start] using m))

/-! ### The facts that activate an asset (B-BR-EMP-147) -/

open MoneyFleetLife in
/-- An implement enters service with its unit and nothing else. A vehicle or a machine never does while no meter of its
own is in service, and nothing enters service without a unit. -/
@[rule "B-BR-EMP-147"]
theorem a_powered_asset_waits_for_a_real_meter (tanks : Nat) (meters : List Meter) :
    ((∀ m ∈ meters, m.own = true) → activation .implement (some true) tanks meters = .ready) ∧
    (∀ kind unit, kind ≠ .implement → (∀ m ∈ meters, m.inService = false) →
      activation kind unit tanks meters ≠ .ready) ∧
    ∀ kind, activation kind none tanks meters ≠ .ready := by
  refine ⟨fun own => ?_, fun kind unit powered out h => ?_, fun kind h => ?_⟩
  · have none_ : meters.any (fun m => !m.own) = false := List.any_eq_false.mpr fun m x => by simp [own m x]
    simp [activation, none_]
  · have none_ : meters.any (·.inService) = false := List.any_eq_false.mpr fun m x => by simp [out m x]
    simp only [activation, none_, powered, ne_eq, not_false_eq_true, decide_true, Bool.true_and, Bool.not_false,
      Bool.or_true, ite_true] at h
    split at h <;> simp at h
  · simp only [activation, Option.isNone_none, Bool.true_or, ite_true] at h
    split at h <;> simp at h

/-! ### What a final answer leaves to do (B-BR-EMP-157, 162) -/

inductive Result | accepted | review | rejected | retry | unknown
  deriving DecidableEq, Repr

def Result.code : Result → String
  | accepted => "ACCEPTED" | review => "ACCEPTED_FOR_REVIEW" | rejected => "REJECTED" | retry => "RETRY"
  | unknown => "UNKNOWN"
def Result.final : Result → Bool | accepted | review | rejected => true | _ => false

/-- What an owner says about one of its final answers: everything was already done in one step, or the fact waits for
its review. `typo` stands for any other text. -/
inductive Mode | done | held | typo
  deriving DecidableEq, Repr

def Mode.code : Mode → String | done => "NO_ASYNC_FOLLOWUP" | held => "ATOMIC_REVIEW" | typo => "NO_FOLLOWUP_TYPO"
def Mode.fits : Mode → Result → Bool
  | done, .accepted | done, .rejected | held, .review => true | _, _ => false

structure Owner where
  /-- The final answers that the owner can give; an empty list is an owner that said nothing. -/
  results : List Result := []
  modes : List (Result × Mode) := []
  /-- Who has to hear about this answer. -/
  consumers : List String := []
  writer : Bool := true

/-- The consumers that the program knows. -/
def known : List String := ["validation.mail", "validation.sync"]

def Owner.sound (o : Owner) : Bool :=
  o.modes.all (fun m => m.2.fits m.1) &&
    (o.results.isEmpty || (o.results.all Result.final && decide o.results.Nodup && o.results.contains .rejected))
def Owner.offers (o : Owner) (r : Result) : Bool :=
  if o.results.isEmpty then r.final else o.results.contains r

inductive Answer | nothing | send (names : List String) | unavailable
  deriving DecidableEq, Repr

/-- `Store.plan`. `proof` is whether somebody can show the held fact of a review. -/
def follow (o : Owner) (r : Result) (proof : Bool) : Answer :=
  if !o.sound || !o.offers r || (r == .review && !proof) then .unavailable
  else if (o.modes.lookup r).isSome then
    if o.results.isEmpty || !o.consumers.isEmpty then .unavailable else .nothing
  else if !o.writer || o.consumers.isEmpty || !decide o.consumers.Nodup || !o.consumers.all known.contains then
    .unavailable
  else .send (known.filter o.consumers.contains)

theorem lookup_mem {l : List (Result × Mode)} {r : Result} (h : (l.lookup r).isSome = true) : ∃ m, (r, m) ∈ l := by
  induction l with
  | nil => simp at h
  | cons x rest ih =>
    obtain ⟨a, m⟩ := x
    simp only [List.lookup] at h
    split at h
    · rename_i same; obtain rfl := eq_of_beq same; exact ⟨m, by simp⟩
    · obtain ⟨m, mem⟩ := ih h; exact ⟨m, List.mem_cons_of_mem _ mem⟩

/-- Nothing follows a final answer only when its owner said so for exactly this answer, among the answers that the
owner can give, and nobody was named to hear about it. -/
@[rule "B-BR-EMP-157"]
theorem nothing_follows_only_when_the_owner_said_so (o : Owner) (r : Result) (proof : Bool)
    (h : follow o r proof = .nothing) :
    (∃ m, (r, m) ∈ o.modes ∧ m.fits r = true) ∧ r ∈ o.results ∧ o.consumers = [] := by
  have sound : o.sound = true := by
    cases x : o.sound
    · simp [follow, x] at h
    · rfl
  have offers : o.offers r = true := by
    cases x : o.offers r
    · simp [follow, x] at h
    · rfl
  unfold follow at h
  split at h
  · simp at h
  · split at h
    · rename_i said
      split at h
      · simp at h
      · rename_i clean
        have some_ : o.results.isEmpty = false := by cases x : o.results.isEmpty <;> simp_all
        have quiet : o.consumers = [] := by simpa [some_] using clean
        obtain ⟨m, mem⟩ := lookup_mem said
        simp only [Owner.sound, Bool.and_eq_true, List.all_eq_true] at sound
        exact ⟨⟨m, mem, sound.1 _ mem⟩, by simpa [Owner.offers, some_] using offers, quiet⟩
    · split at h <;> simp at h

/-- An owner that said nothing is never taken for one that has nothing to do: its answer goes to somebody that the
program knows, or it is not given at all. -/
@[rule "B-BR-EMP-157"]
theorem a_missing_declaration_is_never_readiness (o : Owner) (r : Result) (proof : Bool)
    (silent : o.modes.lookup r = none) : follow o r proof = .unavailable ∨
      (o.writer = true ∧ o.consumers ≠ [] ∧ (∀ name ∈ o.consumers, name ∈ known) ∧
        follow o r proof = .send (known.filter o.consumers.contains)) := by
  unfold follow
  split
  · exact .inl rfl
  · simp only [silent, Option.isSome_none, Bool.false_eq_true, ite_false]
    split
    · exact .inl rfl
    · rename_i ok
      have writer : o.writer = true := by cases x : o.writer <;> simp_all
      have some_ : o.consumers ≠ [] := by intro x; simp [x] at ok
      have all : o.consumers.all known.contains = true := by cases x : o.consumers.all known.contains <;> simp_all
      exact .inr ⟨writer, some_, by simpa [List.all_eq_true] using all, rfl⟩

/-- An answer that says "for review" is not given while nobody can show the held fact, and an owner that calls a review
finished gives no answer at all. -/
@[rule "B-BR-EMP-157"]
theorem a_review_is_answered_only_with_its_held_fact (o : Owner) :
    follow o .review false = .unavailable ∧
      ((Result.review, Mode.done) ∈ o.modes → ∀ r proof, follow o r proof = .unavailable) := by
  constructor
  · simp [follow]
  · intro mem r proof
    have bad : o.sound = false := by
      have : o.modes.all (fun m => m.2.fits m.1) = false :=
        List.all_eq_false.mpr ⟨_, mem, by simp [Mode.fits]⟩
      simp [Owner.sound, this]
    simp [follow, bad]

/-! ### Cases -/

def captureCase (device : Option Ref) (kind : String) (capture : Option Ref) (author operation : Ref := {}) : Json :=
  let source : Source := match device, capture with
    | some a, some b => .both a b
    | some a, none => .device a
    | none, some b => .capture kind b
    | none, none => .none_
  let d : Draft := { source, author, operation }
  vector (Json.mkObj [("device", orNull Ref.json device), ("captureKind", kind),
      ("capture", orNull Ref.json capture), ("author", author.json), ("operation", operation.json)])
    (toJson (match accept 1 d, captured source with
      | none, some (stored, _) => stored
      | some e, _ => e.code
      | none, none => "NONE"))

def refs : List Ref := [{}, { org := 2 }, { known := false }]

def captureCases : Array Json :=
  (refs.map (fun r => captureCase (some r) "" none)
    ++ ([phone, session, "", "DEVICE", "web_session", "WEB_SESSION "].flatMap fun kind =>
      refs.map fun r => captureCase none kind (some r))
    ++ ([phone, session].flatMap fun kind => [captureCase (some {}) kind (some {}),
      captureCase (some { org := 2 }) kind (some {})])
    ++ [captureCase none "" none]
    ++ ([phone, session].flatMap fun kind => (refs.drop 1).flatMap fun r =>
      [captureCase none kind (some {}) r, captureCase none kind (some {}) {} r])).toArray

def Answer.json : Answer → Json
  | .nothing => "NOTHING" | .send names => ",".intercalate names | .unavailable => "UNAVAILABLE"

def followCase (o : Owner) (r : Result) (proof : Bool := true) : Json :=
  vector (Json.mkObj [("results", toJson (o.results.map Result.code)),
      ("modes", toJson (o.modes.map fun m => [m.1.code, m.2.code])), ("consumers", toJson o.consumers),
      ("writer", o.writer), ("result", r.code), ("proof", proof)])
    (follow o r proof).json

def followCases : Array Json :=
  let finals : List Result := [.accepted, .review, .rejected]
  let sets : List (List Result) := [[], [.accepted, .rejected], finals, [.review, .rejected], [.rejected], [.accepted],
    [.accepted, .accepted, .rejected], [.accepted, .retry, .rejected]]
  let plain : List (Result × Mode) := [(.accepted, .done), (.rejected, .done)]
  let good : List (List (Result × Mode)) := [[], plain, [(.review, .held)], plain ++ [(.review, .held)]]
  let bad : List (List (Result × Mode)) := [[(.review, .done)], [(.accepted, .held)], [(.accepted, .typo)],
    [(.unknown, .done)], [(.retry, .done)]]
  let lists : List (List String) := [[], ["validation.sync"], ["validation.sync", "validation.mail"],
    ["validation.sync", "validation.sync"], ["validation.other"]]
  ((sets.flatMap fun results => good.flatMap fun modes => finals.map fun r => followCase { results, modes } r)
    ++ (sets.take 4).flatMap (fun results => good.map fun modes => followCase { results, modes } .review false)
    ++ (bad.flatMap fun modes => finals.map fun r => followCase { results := finals, modes } r)
    -- One wrong word spoils also the answers that are declared well.
    ++ (bad.map fun modes => followCase { results := finals, modes := (.rejected, .done) :: modes } .rejected)
    ++ ([[], finals].flatMap fun results => [Result.retry, .unknown].map fun r =>
      followCase { results, modes := plain } r)
    ++ (finals.flatMap fun r => lists.flatMap fun consumers => [true, false].map fun writer =>
      followCase { results := finals, consumers, writer } r)
    ++ (finals.map fun r => followCase ⟨finals, plain ++ [(.review, .held)], ["validation.sync"], true⟩ r)
    ++ [followCase { consumers := ["validation.sync"] } .review false,
      followCase { consumers := ["validation.sync"] } .accepted false]).toArray

def vectors : List Vectors :=
  [ ⟨"emp1/meter-capture", ["B-BR-EMP-152"], captureCases⟩,
    ⟨"emp1/follow-up", ["B-BR-EMP-157"], followCases⟩ ]

end Abastevo.Emp1Source
