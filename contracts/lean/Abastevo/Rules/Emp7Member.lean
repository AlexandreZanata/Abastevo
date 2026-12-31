import Abastevo.Kernel.Contract

/-! What a member reads and completes in the app (`docs/enterprise/contract.md`, B-BR-EMP-780 and 782). Amounts are
centavos, costs are numbers and an instant is a number of milliseconds after the finish of the trip. -/

namespace Abastevo.Emp7Member

open Lean

/-! ### What the company still owes me: `OwnReimbursement` -/

inductive State | «open» | partly | settled | overpaid
  deriving DecidableEq, Repr
def State.code : State → String
  | .open => "OPEN" | partly => "PARTIALLY_SETTLED" | settled => "SETTLED" | overpaid => "OVERPAID"

structure Cost where
  id : Nat := 1
  due : Nat
  paid : Nat
  deriving DecidableEq

def Cost.state (c : Cost) : State :=
  if c.due < c.paid then .overpaid else if c.paid = c.due then .settled else if c.paid = 0 then .open else .partly
def Cost.remaining (c : Cost) : Nat := c.due - c.paid
def Cost.toReturn (c : Cost) : Nat := c.paid - c.due

/-- The two amounts, what is missing and what has to come back always agree, to the centavo, and only one of the last
two is there. -/
@[rule "B-BR-EMP-780"]
theorem the_rest_and_the_two_amounts_agree (c : Cost) :
    c.due + c.toReturn = c.paid + c.remaining ∧ (c.remaining = 0 ∨ c.toReturn = 0) ∧ c.remaining ≤ c.due := by
  unfold Cost.remaining Cost.toReturn; omega

/-- The state follows from the two amounts alone. -/
@[rule "B-BR-EMP-780"]
theorem the_state_follows_from_the_two_amounts (c : Cost) :
    (c.state = .overpaid ↔ 0 < c.toReturn) ∧ (c.state = .settled ↔ c.paid = c.due)
      ∧ (c.state = .open ↔ c.paid = 0 ∧ 0 < c.remaining) ∧ (c.state = .partly ↔ 0 < c.paid ∧ 0 < c.remaining) := by
  unfold Cost.state Cost.remaining Cost.toReturn
  refine ⟨?_, ?_, ?_, ?_⟩ <;> repeat' split
  all_goals simp only [reduceCtorEq, false_iff, true_iff, not_and] <;> omega

/-- A page of the list. `total` is what the company owes over the whole list. -/
structure Page where
  costs : List Nat
  total : Nat
  next : Option Nat := none
  deriving DecidableEq

def Page.valid (p : Page) : Bool := decide p.costs.Nodup && (p.next.isNone || !p.costs.isEmpty)

/-- `followedBy`: nothing when the pages do not follow each other. -/
def Page.followedBy (p q : Page) : Option Page :=
  if p.next = none ∨ q.next = p.next then none
  else
    let all_ : Page := { costs := p.costs ++ q.costs, total := q.total, next := q.next }
    if all_.valid then some all_ else none

/-- However many pages the app reads, a cost is in the list once, and the total is the one of the last answer: it is
never a sum of pages. -/
@[rule "B-BR-EMP-780"]
theorem a_cost_is_in_the_list_once (p : Page) (pages : List Page) (ok : p.valid = true) (all_ : Page)
    (h : pages.foldlM Page.followedBy p = some all_) :
    all_.costs.Nodup ∧ all_.costs = p.costs ++ pages.flatMap (·.costs)
      ∧ all_.total = ((p :: pages).getLast (by simp)).total := by
  induction pages generalizing p with
  | nil =>
    simp only [List.foldlM_nil, Option.pure_def, Option.some.injEq] at h
    subst h
    simp only [Page.valid, Bool.and_eq_true, decide_eq_true_eq] at ok
    simp [ok.1]
  | cons q rest ih =>
    simp only [List.foldlM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨joined, step, more⟩ := h
    unfold Page.followedBy at step
    split at step
    · simp at step
    · dsimp only at step
      split at step
      · rename_i good
        simp only [Option.some.injEq] at step
        obtain ⟨once, costs, total⟩ := ih joined (by rw [← step]; exact good) more
        refine ⟨once, by rw [costs, ← step]; simp, ?_⟩
        rw [total, ← step]
        cases rest <;> simp
      · simp at step

/-! ### The note of a returned trip: `TripBook.withReturnedNote` -/

/-- Where the trip is on the phone. A trip is sent when it was finished and marked as ready. -/
inductive Stage | unknown | running | paused | cancelled | finished | sent | sentAgain | refusedStart
  deriving DecidableEq, Repr

namespace Stage
def all : List Stage := [unknown, running, paused, cancelled, finished, sent, sentAgain, refusedStart]
def code : Stage → String
  | unknown => "UNKNOWN" | running => "RUNNING" | paused => "PAUSED" | cancelled => "CANCELLED" | finished => "FINISHED"
  | sent => "SENT" | sentAgain => "SENT_AGAIN" | refusedStart => "REFUSED_START"
end Stage

inductive Answer | noted | unknownTrip | duplicate | notOpen | full
  deriving DecidableEq, Repr
def Answer.code : Answer → String
  | noted => "NOTED" | unknownTrip => "UNKNOWN_TRIP" | duplicate => "DUPLICATE" | notOpen => "TRIP_NOT_OPEN"
  | full => "FULL"

/-- `after` is the instant of the note, counted from the finish; `entries` are the ones that the logbook has. -/
def note (stage : Stage) (fresh : Bool) (after : Int) (entries : Nat) : Answer :=
  if stage = .unknown then .unknownTrip
  else if !fresh then .duplicate
  else if (stage ≠ .sent ∧ stage ≠ .sentAgain) ∨ after ≠ 0 then .notOpen
  else if 500 ≤ entries then .full
  else .noted

/-- A note enters only a trip that was sent, as a new entry, at the exact instant of the finish. -/
@[rule "B-BR-EMP-782"]
theorem a_note_enters_only_a_sent_trip_at_its_finish (stage : Stage) (fresh : Bool) (after : Int) (entries : Nat) :
    note stage fresh after entries = .noted ↔
      (stage = .sent ∨ stage = .sentAgain) ∧ fresh = true ∧ after = 0 ∧ entries < 500 := by
  unfold note
  cases stage <;> cases fresh <;> simp <;> repeat' split
  all_goals simp_all <;> omega

inductive Sync | saved | sending | sent | accepted | held | rejected
  deriving DecidableEq, Repr
namespace Sync
def all : List Sync := [saved, sending, sent, accepted, held, rejected]
def code : Sync → String
  | saved => "SAVED_ON_DEVICE" | sending => "SENDING" | sent => "SENT" | accepted => "ACCEPTED"
  | held => "NEEDS_REVIEW" | rejected => "REJECTED"
/-- The server answered for good: a held entry has its final receipt too. -/
def final : Sync → Bool | accepted | held | rejected => true | _ => false
end Sync

/-- `entriesUnconfirmed`: the button that sends the trip back stays off. -/
def waits (entries : List Sync) : Bool := entries.any fun s => s == .saved || s == .sending || s == .sent

/-- The trip goes back only when every entry of its logbook has a final receipt. -/
@[rule "B-BR-EMP-782"]
theorem a_trip_goes_back_only_after_every_entry_has_its_receipt (entries : List Sync) :
    waits entries = false ↔ ∀ s ∈ entries, s.final = true := by
  simp only [waits, List.any_eq_false]
  constructor <;> intro h s mem <;> have := h s mem <;> cases s <;> simp_all [Sync.final]

/-! ### Cases -/

def costCases : Array Json := ([(0, 0), (1, 0), (0, 1), (1, 1), (3250, 0), (3250, 1), (3250, 3249), (3250, 3250),
    (3250, 3251), (0, 3250), (1000000000000, 0), (1000000000000, 1000000000000)].map
  fun ((due, paid) : Nat × Nat) =>
    let c : Cost := { due, paid }
    vector (Json.mkObj [("due", due), ("paid", paid)])
      (Json.mkObj [("state", c.state.code), ("remaining", c.remaining), ("toReturn", c.toReturn)])).toArray

def Page.json (p : Page) : Json := Json.mkObj [("costs", toJson p.costs), ("total", p.total),
  ("next", match p.next with | none => Json.null | some n => toJson n)]

def pageCases : Array Json :=
  let firsts : List Page := [⟨[1, 2], 900, some 2⟩, ⟨[1], 900, some 1⟩, ⟨[1, 2], 900, none⟩]
  let seconds : List Page := [⟨[3], 700, none⟩, ⟨[3, 4], 0, some 4⟩, ⟨[3], 700, some 2⟩, ⟨[2, 3], 700, none⟩,
    ⟨[], 700, none⟩, ⟨[1], 700, some 1⟩, ⟨[5, 1], 700, some 9⟩]
  (firsts.flatMap fun p => seconds.map fun q =>
    vector (Json.mkObj [("page", p.json), ("following", q.json)])
      (match p.followedBy q with | none => Json.null | some all_ => all_.json)).toArray

def noteCase (stage : Stage) (fresh : Bool) (after : Int) (entries : Nat) : Json :=
  vector (Json.mkObj [("stage", stage.code), ("fresh", fresh), ("after", toJson after), ("entries", entries)])
    (note stage fresh after entries).code

def noteCases : Array Json :=
  let asks : List (Bool × Int × Nat) :=
    [(true, 0, 1), (true, -1, 1), (true, 1, 1), (false, 0, 1), (false, 1, 1), (true, 0, 0)]
  (Stage.all.flatMap fun stage => asks.map fun (fresh, after, entries) => noteCase stage fresh after entries).toArray
    ++ ([Stage.sent, .sentAgain].flatMap fun stage => [499, 500].map fun n => noteCase stage true 0 n).toArray

def books : List (List Sync) :=
  [[]] ++ Sync.all.map (fun s => [s])
    ++ Sync.all.flatMap fun s => [[s, Sync.accepted], [Sync.held, s], [Sync.rejected, Sync.accepted, s]]

def waitCases : Array Json := (books.map fun entries =>
  vector (Json.mkObj [("entries", toJson (entries.map (·.code)))]) (Json.bool (waits entries))).toArray

def vectors : List Vectors := [
  ⟨"emp7/own-reimbursement", ["B-BR-EMP-780"], costCases⟩,
  ⟨"emp7/own-reimbursement-pages", ["B-BR-EMP-780"], pageCases⟩,
  ⟨"emp7/returned-note", ["B-BR-EMP-782"], noteCases⟩, ⟨"emp7/returned-trip-waits", ["B-BR-EMP-782"], waitCases⟩]

end Abastevo.Emp7Member
