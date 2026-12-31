import Abastevo.Kernel.Contract

/-! The notice that a page of the site is still loading (B-BR-WEB-01 of `docs/product/landing/content.md`). -/

namespace Abastevo.SiteNotice

open Lean (Json toJson)

/-- A link that the reader activated. `own` says that it stays on the site, `folder` that it is a page and not a file,
and `here` that it is the page that is already open. -/
structure Link where
  trusted : Bool := true
  prevented : Bool := false
  download : Bool := false
  own : Bool := true
  folder : Bool := true
  here : Bool := false
  newTab : Bool := false
  held : Bool := false
  deriving DecidableEq, Repr

inductive Event
  | follow (l : Link)
  /-- A form of the page was sent. -/
  | send (get own prevented : Bool)
  /-- The page is left or restored, the reader touches it or goes back, or the tab is hidden or shown. -/
  | clear (name : String)
  | wait (ms : Nat)
  deriving DecidableEq, Repr

/-- The event starts loading another page of the site in this tab. -/
def Event.opens : Event → Bool
  | follow l => l.trusted && !l.prevented && !l.download && l.own && l.folder && !l.here && !l.newTab && !l.held
  | send get own prevented => get && own && !prevented
  | _ => false

def Event.clears : Event → Bool
  | clear _ => true
  | _ => false

def Event.ms : Event → Nat
  | wait ms => ms
  | _ => 0

/-- Milliseconds before the notice appears, and until it goes away by itself. -/
def appears : Nat := 160
def gone : Nat := 10160

/-- `navigation.js`: how long ago the page began to load, or nothing. -/
def step (since : Option Nat) (e : Event) : Option Nat :=
  if e.opens then some 0
  else if e.clears then none
  else since.bind fun t => if t + e.ms < gone then some (t + e.ms) else none

def run (es : List Event) : Option Nat := es.foldl step none
def showing (es : List Event) : Bool := (run es).any (appears ≤ ·)
def waited (es : List Event) : Nat := (es.map Event.ms).sum

/-- Nothing in the list starts another page or clears the notice. -/
def Quiet (es : List Event) : Prop := ∀ e ∈ es, e.opens = false ∧ e.clears = false

theorem quiet_run : ∀ (es : List Event) (t : Nat), t < gone → Quiet es →
    es.foldl step (some t) = if t + waited es < gone then some (t + waited es) else none
  | [], t, h, _ => by simp [waited, h]
  | e :: es, t, h, q => by
    have ⟨a, b⟩ := q e (by simp)
    have rest : Quiet es := fun x m => q x (by simp [m])
    have none_ : ∀ l : List Event, Quiet l → l.foldl step none = none := by
      intro l ql
      induction l with
      | nil => rfl
      | cons x l ih =>
        have ⟨c, d⟩ := ql x (by simp)
        simpa [step, c, d] using ih fun y m => ql y (by simp [m])
    have total : waited (e :: es) = e.ms + waited es := by simp [waited]
    simp only [List.foldl_cons, step, a, b, Bool.false_eq_true, ite_false, Option.bind_some, total]
    by_cases k : t + e.ms < gone
    · rw [ite_eq_left k, quiet_run es _ k rest, Nat.add_assoc]
    · rw [ite_eq_right k, none_ es rest, ite_eq_right (by omega)]

/-- The notice is on the screen only when another page of the site was opened in this tab, that page is slow, and
nothing
happened since: from 160 milliseconds until 10 seconds later. -/
@[rule "B-BR-WEB-01"]
theorem the_notice_shows_only_a_slow_page_of_the_site (es : List Event) :
    showing es = true ↔ ∃ before e after, es = before ++ e :: after ∧ e.opens = true ∧ Quiet after ∧
      160 ≤ waited after ∧ waited after < 10160 := by
  have back : ∀ es t, run es = some t → t < gone ∧ ∃ before e after, es = before ++ e :: after ∧ e.opens = true ∧
      Quiet after ∧ waited after = t := by
    intro es
    generalize n : es.length = k
    induction k generalizing es with
    | zero => intro t h; simp [List.length_eq_zero_iff.1 n, run] at h
    | succ k ih =>
      intro t h
      obtain ⟨front, x, rfl⟩ : ∃ front x, es = front ++ [x] := by
        rcases List.eq_nil_or_concat es with e | ⟨front, x, e⟩
        · simp [e] at n
        · exact ⟨front, x, by simpa using e⟩
      have len : front.length = k := by simpa using n
      simp only [run, List.foldl_append, List.foldl_cons, List.foldl_nil, step] at h
      split at h
      · next o => cases h; exact ⟨by decide, front, x, [], rfl, o, (by simp [Quiet]), rfl⟩
      · next o =>
        split at h
        · cases h
        · next c =>
          cases r : front.foldl step none with
          | none => simp [r] at h
          | some u =>
            simp only [r, Option.bind_some] at h
            split at h
            · next small =>
              cases h
              obtain ⟨_, before, e, after, rfl, oe, q, w⟩ := ih front len u r
              refine ⟨small, before, e, after ++ [x], by simp, oe, ?_, by simp [waited, ← w]⟩
              intro y m
              rcases List.mem_append.1 m with m | m
              · exact q y m
              · rw [List.mem_singleton.1 m]; exact ⟨by simpa using o, by simpa using c⟩
            · cases h
  constructor
  · intro h
    simp only [showing] at h
    cases r : run es with
    | none => simp [r] at h
    | some t =>
      obtain ⟨small, before, e, after, eq, o, q, w⟩ := back es t r
      have low : 160 ≤ t := by simp only [r, Option.any_some] at h; exact of_decide_eq_true h
      have high : t < 10160 := by simpa [gone] using small
      exact ⟨before, e, after, eq, o, q, by omega, by omega⟩
  · rintro ⟨before, e, after, rfl, o, q, low, high⟩
    have : run (before ++ e :: after) = some (waited after) := by
      simp only [run, List.foldl_append, List.foldl_cons, step, o, ite_true]
      rw [quiet_run after 0 (by decide) q]; simp [gone, high]
    simp [showing, this, appears, low]

/-- Leaving the page, coming back to it or touching it removes the notice at once, and it does not return by itself. -/
@[rule "B-BR-WEB-01"]
theorem a_cancelled_page_leaves_no_notice (before after : List Event) (name : String)
    (h : ∀ e ∈ after, e.opens = false) : showing (before ++ .clear name :: after) = false := by
  have none_ : ∀ l : List Event, (∀ e ∈ l, e.opens = false) → l.foldl step none = none := by
    intro l q
    induction l with
    | nil => rfl
    | cons x l ih => simpa [step, q x (by simp)] using ih fun y m => q y (by simp [m])
  have : run (before ++ .clear name :: after) = none := by
    simp only [run, List.foldl_append, List.foldl_cons]
    exact none_ after h
  simp [showing, this]

/-! ### Cases for the code -/

def Event.json : Event → Json
  | follow l => Json.mkObj [("trusted", l.trusted), ("prevented", l.prevented), ("download", l.download),
      ("own", l.own), ("folder", l.folder), ("here", l.here), ("newTab", l.newTab), ("held", l.held)]
  | send get own prevented => Json.mkObj [("get", get), ("own", own), ("prevented", prevented)]
  | clear name => name
  | wait ms => ms

/-- After every event, whether the notice has text. -/
def seen (es : List Event) : List Bool := (List.range es.length).map fun i => showing (es.take (i + 1))

def cases : Array Json :=
  let one (es : List Event) : Json :=
    vector (Json.mkObj [("events", Json.arr (es.map Event.json).toArray)]) (toJson (seen es))
  let go : Event := .follow {}
  let links : List Link := [{}, { trusted := false }, { prevented := true }, { download := true }, { own := false },
    { folder := false }, { here := true }, { newTab := true }, { held := true }]
  let clears := ["pagehide", "pageshow", "pointerdown", "keydown", "popstate", "visibilitychange"]
  (links.map fun l => one [.follow l, .wait 159, .wait 1, .wait 9999, .wait 1]).toArray ++
  (clears.map fun c => one [go, .wait 200, .clear c, .wait 200, go, .wait 100, .clear c, .wait 500]).toArray ++
  #[one [.wait 200], one [.send true true false, .wait 160], one [.send false true false, .wait 160],
    one [.send true false false, .wait 160], one [.send true true true, .wait 160],
    one [go, .wait 100, go, .wait 100, .wait 60], one [go, .wait 200, go, .wait 159, .wait 1, .wait 10000],
    one [go, .wait 200, .follow { own := false }, .wait 9959, .wait 1], one [go, .wait 10160], one [go, .wait 10159]]

def vectors : List Vectors := [ ⟨"site/page-notice", ["B-BR-WEB-01"], cases⟩ ]

end Abastevo.SiteNotice
