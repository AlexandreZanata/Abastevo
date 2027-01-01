import Abastevo.Kernel.Contract

/-! The door of the station feedback that a phone sends again after it was offline (B-BR-F-OFFLINE-01 of
`docs/product/community/feedback-delivery.md`). What the receipt holds and the transaction are not here. -/

namespace Abastevo.SiteOffline

open Lean (Json toJson)

inductive Kind | comment | vote | report
  deriving DecidableEq, Repr
def Kind.code : Kind → String | comment => "comment" | vote => "vote" | report => "report"

/-- A key of the header: only a random UUID in small letters is one. -/
inductive Key | uuid | capital | zero | short
  deriving DecidableEq, Repr
def Key.text : Key → String
  | uuid => "3ec596c9-819a-47aa-ac43-366c09dcced1" | capital => "3EC596C9-819A-47AA-AC43-366C09DCCED1"
  | zero => "00000000-0000-0000-0000-000000000000" | short => "3ec596c9"

/-- A field of the body: not there, there with its value, or there with something else. -/
inductive Field (α : Type) | absent | value (v : α) | other (raw : String)
  deriving DecidableEq, Repr

structure Request where
  kind : Kind
  keys : List Key := []
  /-- `offline`; the value is the word `true`. -/
  offline : Field Unit := .absent
  /-- `expected_revision`, the one that the person saw. -/
  revision : Field Int := .absent
  deriving DecidableEq, Repr

inductive Answer | ordinary | refused | off | delivered (revision : Int)
  deriving DecidableEq, Repr

/-- The revision that a command takes to the write; a comment has none. -/
def seen (r : Request) : Option Int :=
  match r.kind, r.revision with
  | .comment, .absent => some 0
  | .vote, .value n | .report, .value n => if 1 ≤ n ∧ n ≤ 2147483647 then some n else none
  | _, _ => none

/-- `Handler.offline`, with the body of each route in front of it. -/
def door (enabled : Bool) (r : Request) : Answer :=
  if r.kind = .comment ∧ r.revision ≠ .absent then .refused
  else if r.keys = [] ∧ r.offline = .absent ∧ r.revision = .absent then .ordinary
  else match r.keys, r.offline, seen r with
    | [.uuid], .value (), some n => if enabled then .delivered n else .off
    | _, _, _ => .refused

/-- A write that has any mark of the offline queue is never made as an ordinary one, so a lost header or an old field
does not send it twice. A request without a mark keeps its contract, with the switch on or off. -/
@[rule "B-BR-F-OFFLINE-01"]
theorem a_marked_write_never_falls_back (enabled : Bool) (r : Request) :
    door enabled r = .ordinary ↔ r.keys = [] ∧ r.offline = .absent ∧ r.revision = .absent := by
  unfold door
  constructor
  · intro h
    split at h
    · cases h
    · split at h
      · assumption
      · split at h
        · split at h <;> cases h
        · cases h
  · intro h
    rw [ite_eq_right (by simp [h.2.2]), ite_eq_left h]

/-- Delivery needs the switch, one random key, the mark in the body and, for a vote or a report, the positive revision
that the person saw. With the switch off a complete request is told so, and nothing is written. -/
@[rule "B-BR-F-OFFLINE-01"]
theorem delivery_needs_the_switch_and_the_whole_pair (r : Request) (n : Int) :
    (door true r = .delivered n ↔ door false r = .off ∧ seen r = some n) ∧ door false r ≠ .delivered n ∧
    (door true r = .delivered n → r.keys = [.uuid] ∧ r.offline = .value () ∧
      (r.kind = .comment ∨ r.revision = .value n ∧ 1 ≤ n ∧ n ≤ 2147483647)) := by
  have pair : door true r = .delivered n → r.keys = [.uuid] ∧ r.offline = .value () ∧ seen r = some n := by
    intro h
    unfold door at h
    split at h
    · cases h
    · split at h
      · cases h
      · split at h
        · next a b c =>
          simp only [ite_true, Answer.delivered.injEq] at h
          exact ⟨a, b, h ▸ c⟩
        · cases h
  refine ⟨⟨fun h => ?_, fun ⟨h, e⟩ => ?_⟩, fun h => ?_, fun h => ?_⟩
  · have ⟨a, b, c⟩ := pair h
    refine ⟨?_, c⟩
    unfold door at h ⊢
    split at h
    · cases h
    · next one =>
      rw [ite_eq_right one, ite_eq_right (by simp [a])]
      simp [a, b, c]
  · unfold door at h ⊢
    split at h
    · cases h
    · next one =>
      rw [ite_eq_right one]
      split at h
      · cases h
      · next two =>
        rw [ite_eq_right two]
        split at h
        · next c => rw [e] at c; simp [Option.some.inj c]
        · cases h
  · unfold door at h
    split at h
    · cases h
    · split at h
      · cases h
      · split at h <;> simp at h
  · have ⟨a, b, c⟩ := pair h
    refine ⟨a, b, ?_⟩
    unfold seen at c
    split at c
    · next k _ => exact .inl k
    all_goals first
      | cases c
      | next k v => split at c
                    · next l => simp only [Option.some.injEq] at c; subst c; exact .inr ⟨v, l⟩
                    · cases c

/-! ### Cases for the code -/

def fieldJson {α : Type} (show_ : α → String) : Field α → Json
  | .absent => Json.null
  | .value v => show_ v
  | .other raw => raw

def cases : Array Json :=
  let one (enabled : Bool) (r : Request) : Json :=
    vector (Json.mkObj [("enabled", enabled), ("kind", r.kind.code), ("keys", toJson (r.keys.map Key.text)),
        ("offline", fieldJson (fun _ => "true") r.offline), ("revision", fieldJson toString r.revision)])
      (match door enabled r with
        | .ordinary => "ordinary" | .refused => "refused" | .off => "off" | .delivered n => s!"delivered {n}")
  let keys : List (List Key) := [[], [.uuid], [.capital], [.zero], [.short], [.uuid, .uuid]]
  let marks : List (Field Unit) := [.absent, .value (), .other "false", .other "null", .other "1", .other "\"true\""]
  let revisions : List (Field Int) := [.absent, .value 1, .value 2147483647, .value 0, .value (-1), .value 2147483648,
    .other "null", .other "1.1", .other "\"1\""]
  ((([true, false] : List Bool).flatMap fun enabled => ([.comment, .vote, .report] : List Kind).flatMap fun kind =>
    (keys.map fun k => one enabled ⟨kind, k, .value (), if kind = .comment then .absent else .value 3⟩) ++
    (marks.map fun m => one enabled ⟨kind, [.uuid], m, if kind = .comment then .absent else .value 3⟩) ++
    (revisions.map fun v => one enabled ⟨kind, [.uuid], .value (), v⟩) ++
    [one enabled { kind }, one enabled { kind, offline := .value () },
        one enabled { kind, revision := .value 1 }])).toArray

def vectors : List Vectors := [ ⟨"site/offline-feedback", ["B-BR-F-OFFLINE-01"], cases⟩ ]

end Abastevo.SiteOffline
