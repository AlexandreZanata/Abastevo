import Abastevo.Kernel.Contract

/-! The anonymous count of visits (B-BR-WEB-02 of `docs/product/landing/content.md`): what one open document reports,
from its address, the privacy settings of the browser and what happens in it. -/

namespace Abastevo.SiteVisit

open Lean (Json toJson)

/-! ### The page -/

inductive Page | home | pauta | prices | guide | other
  deriving DecidableEq, Repr
def Page.code : Page → String
  | home => "home" | pauta => "pauta" | prices => "prices" | guide => "guide" | other => "other"

/-- The parts of an address in small letters; the last one is empty when it ends in a bar. -/
abbrev Address := List String

def noLanguage : Address → Address
  | l :: x :: t => if l = "en" ∨ l = "es" then x :: t else l :: x :: t
  | s => s

def closed : List String :=
  ["admin", "empresas", "conta", "account", "cuenta", "excluir-conta", "delete-account", "eliminar-cuenta", "v1"]

/-- The category that is counted; `none` is a surface that is never measured. -/
def page (a : Address) : Option Page :=
  match noLanguage a with
  | [] => some .home
  | s :: _ => if s ∈ closed then none
    else some (if s = "" ∨ s = "index.html" then .home else if s = "pauta" then .pauta
      else if s ∈ ["precos", "fuel-prices", "precios"] then .prices
      else if s ∈ ["guias", "guides"] then .guide else .other)

/-! ### What happens in the document -/

structure Click where
  /-- The browser made the event, not a program. -/
  trusted : Bool := true
  prevented : Bool := false
  /-- `click`, or `auxclick` with the number of the button. -/
  aux : Option Nat := none
  download : Bool := false
  origin : String := "https://play.google.com"
  path : String := "/store/apps/details"
  id : String := "com.abastevo"
  deriving DecidableEq, Repr

inductive Step | hidden | restored | hash | shown | click (c : Click)
  deriving DecidableEq, Repr

structure Browser where
  gpc : Bool := false
  /-- The three places where a browser says "do not track". -/
  dnt : List String := []
  prerendering : Bool := false
  deriving DecidableEq, Repr

def optedOut (b : Browser) : Bool := b.gpc || b.dnt.any fun v => decide (v = "1" ∨ v = "yes")

/-- A person opened the page of Abastevo in Google Play. -/
def opensStore (c : Click) : Bool := c.trusted && !c.prevented && !c.download &&
  decide ((c.aux = none ∨ c.aux = some 1) ∧ c.origin = "https://play.google.com" ∧ c.path = "/store/apps/details" ∧
    c.id = "com.abastevo")

inductive Event | visit | play
  deriving DecidableEq, Repr
def Event.code : Event → String | visit => "visit" | play => "play_click"

/-- One step: whether the visit still waits for the page to be shown, and the event. -/
def step (waits : Bool) : Step → Bool × Option Event
  | .shown => (false, if waits then some .visit else none)
  | .click c => (waits, if opensStore c then some .play else none)
  | _ => (waits, none)

def happen : Bool → List Step → List Event
  | _, [] => []
  | waits, s :: t => (step waits s).2.toList ++ happen (step waits s).1 t

/-- `navigation.js`: the reports of one document. -/
def reports (a : Address) (b : Browser) (steps : List Step) : List (Event × Page) :=
  match page a with
  | none => []
  | some p => if optedOut b then []
    else ((if b.prerendering then [] else [Event.visit]) ++ happen b.prerendering steps).map (·, p)

theorem visits_of (waits : Bool) (steps : List Step) : (happen waits steps).countP (· = Event.visit) =
    if waits = true ∧ .shown ∈ steps then 1 else 0 := by
  induction steps generalizing waits with
  | nil => simp [happen]
  | cons s t ih =>
    unfold happen
    rw [List.countP_append, ih]
    cases s <;> cases waits <;> simp [step]
    all_goals (split <;> simp)

theorem plays_of (waits : Bool) (steps : List Step) : (happen waits steps).countP (· = Event.play) =
    steps.countP fun s => match s with | .click c => opensStore c | _ => false := by
  induction steps generalizing waits with
  | nil => simp [happen]
  | cons s t ih =>
    unfold happen
    rw [List.countP_append, ih, List.countP_cons]
    cases s <;> cases waits <;> simp [step]
    all_goals (split <;> simp_all <;> omega)

/-- A public document counts one visit when it is shown, and no more: going to a part of the page, leaving it and coming
back from the memory of the browser add nothing, however often they happen. -/
@[rule "B-BR-WEB-02"]
theorem one_document_is_one_visit (a : Address) (b : Browser) (steps : List Step) (p : Page) (h : page a = some p)
    (free : optedOut b = false) : (reports a b steps).countP (·.1 = Event.visit) =
      if b.prerendering = false ∨ .shown ∈ steps then 1 else 0 := by
  simp only [reports, h, free]
  have := visits_of b.prerendering steps
  cases k : b.prerendering <;> simp_all [Function.comp_def]

/-- Only an activation by a person of the page of Abastevo counts as one, apart from the visits, and each one counts. -/
@[rule "B-BR-WEB-02"]
theorem each_opening_of_the_store_counts_apart (a : Address) (b : Browser) (steps : List Step) (p : Page)
    (h : page a = some p) (free : optedOut b = false) : (reports a b steps).countP (·.1 = Event.play) =
      steps.countP fun s => match s with | .click c => opensStore c | _ => false := by
  simp only [reports, h, free]
  have := plays_of b.prerendering steps
  cases k : b.prerendering <;> simp_all [Function.comp_def]

/-- Who asked not to be measured is not, and neither is a private surface, in the three languages. Every report of a
document has the category of that document. -/
@[rule "B-BR-WEB-02"]
theorem privacy_and_private_pages_send_nothing (a : Address) (b : Browser) (steps : List Step) :
    (optedOut b = true → reports a b steps = []) ∧
    (∀ s rest, s ∈ closed → (a = s :: rest ∨ a = "en" :: s :: rest ∨ a = "es" :: s :: rest) → reports a b steps = []) ∧
    ∀ r ∈ reports a b steps, page a = some r.2 := by
  refine ⟨fun h => ?_, fun s rest m e => ?_, fun r m => ?_⟩
  · unfold reports; split <;> simp [h]
  · have words : ∀ s ∈ closed, s ≠ "en" ∧ s ≠ "es" := by decide
    have own := words s m
    have none_ : page a = none := by
      rcases e with rfl | rfl | rfl
      · cases rest with
        | nil => simp [page, noLanguage, m]
        | cons x t => simp [page, noLanguage, own, m]
      · simp [page, noLanguage, m]
      · simp [page, noLanguage, m]
    simp [reports, none_]
  · unfold reports at m
    split at m
    · cases m
    · next p h =>
      split at m
      · cases m
      · obtain ⟨_, _, rfl⟩ := List.mem_map.1 m; exact h

/-! ### Cases for the code -/

def Step.json : Step → Json
  | hidden => "pagehide" | restored => "pageshow" | hash => "hashchange" | shown => "prerenderingchange"
  | click c => Json.mkObj [("trusted", c.trusted), ("prevented", c.prevented), ("aux", toJson c.aux),
      ("download", c.download), ("href", c.origin ++ c.path ++ "?id=" ++ c.id)]

def visitCases : Array Json :=
  let one (a : Address) (b : Browser) (steps : List Step) : Json :=
    vector (Json.mkObj [("path", "/" ++ "/".intercalate a), ("gpc", b.gpc), ("dnt", toJson b.dnt),
        ("prerendering", b.prerendering), ("steps", Json.arr (steps.map Step.json).toArray)])
      (Json.arr ((reports a b steps).map fun r => Json.mkObj [("event", r.1.code), ("page", r.2.code)]).toArray)
  let life : List Step := [.hash, .hidden, .restored, .click {}, .hidden, .restored, .hash]
  let addresses : List Address := [[""], ["index.html"], ["en", ""], ["es", ""], ["en"], ["precos", ""], ["precos"],
    ["en", "fuel-prices", "x", ""], ["es", "precios", ""], ["guias", "a", ""], ["en", "guides", ""], ["pauta", ""],
    ["es", "pauta", ""], ["ferramentas", ""], ["precos-novos", ""], ["contas", ""], ["administracao", ""],
        ["x", "admin", ""],
    ["en", "es", "precos", ""]] ++ (closed.flatMap fun s => [[s], [s, ""], ["en", s, ""], ["es", s, "x", ""]])
  let clicks : List Click := [{}, { trusted := false }, { prevented := true }, { aux := some 1 }, { aux := some 2 },
    { download := true }, { origin := "http://play.google.com" }, { origin := "https://play.google.com.example.org" },
    { path := "/store/apps/details/" }, { path := "/store/apps/developer" }, { id := "com.abastevo.other" },
        { id := "" }]
  ((addresses.map fun a => one a {} life) ++
    ([{ gpc := true }, { dnt := ["1"] }, { dnt := ["yes"] }, { dnt := ["0"] }, { dnt := ["unspecified"] },
        { dnt := ["", "1"] },
      { dnt := ["0", "", "yes"] }, { dnt := ["", "", "true"] }, { gpc := true, prerendering := true }].map fun b =>
        one [""] b [.shown, .click {}]) ++
    ([[], [.hidden, .restored], [.shown], [.shown, .shown], [.hash, .shown, .restored, .click {}, .shown]].map fun s =>
      one ["guias", ""] { prerendering := true } s) ++
    (clicks.map fun c => one ["pauta", ""] {} [.click c, .click c]) ++ [one [""] {} [.shown, .shown]]).toArray

def vectors : List Vectors := [ ⟨"site/web-visit", ["B-BR-WEB-02"], visitCases⟩ ]

end Abastevo.SiteVisit
