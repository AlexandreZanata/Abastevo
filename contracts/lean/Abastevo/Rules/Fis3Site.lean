import Abastevo.Rules.Fis1Ledger

/-! B-BR-FIS-201, 202, 205, 207, 208 and 209: which establishment a request may use
(`docs/enterprise/fiscal/establishments.md`; `internal/modules/fiscalissuance/domain/site`,
`application/establishments.go` and `application/service.go#Opens`). The adapter reads the declarations and proves the
reach of the caller; this model starts after that. -/

namespace Abastevo.Fis3Site

open Lean Fis1Ledger

/-- What a request or a storage key can say. The replay writes the text of each one. -/
inductive Name
  | empty | company | zero | malformed
  | id (n : Nat)
  deriving DecidableEq, Repr

inductive Refusal | required | undecided | unknown | closed | decided | whole | pair
  deriving DecidableEq, Repr

namespace Refusal
def code : Refusal → String
  | required => "required" | undecided => "undecided" | unknown => "unknown" | closed => "closed"
  | decided => "decided" | whole => "whole" | pair => "pair"
end Refusal

/-- One declared establishment. Entity 0 is an empty key of the legal entity. -/
structure Place where
  id : Name
  entity : Nat := 1
  declared : Bool := true
  used : Bool := false
  deriving DecidableEq, Repr

structure Reach where
  all : Bool := false
  default : Bool := false
  ids : List Name := []
  deriving DecidableEq, Repr

structure Directory where
  places : List Place := []
  home : Name := .empty
  reach : Reach := {}
  deriving DecidableEq, Repr

/-- A declared place counts, and a withdrawn one that has postings or is the default. -/
def counts (home : Name) (p : Place) : Bool := p.declared || p.used || decide (p.id = home)

def find (places : List Place) (id : Name) : Option Place := places.find? (fun p => decide (p.id = id))

def collect (home : Name) : List Place → List Place → Option (List Place)
  | kept, [] => some kept
  | kept, p :: rest =>
    if p.id = .empty ∨ p.id = .zero ∨ p.entity = 0 ∨ kept.any (fun q => decide (q.id = p.id)) = true then none
    else collect home (if counts home p then kept ++ [p] else kept) rest

/-- `site.New`. -/
def new (places : List Place) (home : Name) (reach : Reach) : Except Refusal Directory :=
  match collect home [] places with
  | none => .error .unknown
  | some kept => if home ≠ .empty ∧ find kept home = none then .error .unknown else .ok ⟨kept, home, reach⟩

/-- `Directory.Identity`: the establishment behind a storage key. -/
def Directory.identity (d : Directory) (key : Name) : Name :=
  if key ≠ .zero then key
  else if d.home = .empty then (match d.places with | [p] => p.id | _ => d.home) else d.home

def Directory.covers (d : Directory) (key : Name) : Bool :=
  d.reach.all || (d.reach.default && decide (key = .zero)) ||
    (decide (d.identity key ≠ .empty) && d.reach.ids.contains (d.identity key))

def Directory.decided (d : Directory) : Bool := decide (d.home ≠ .empty) || decide (d.places.length < 2)

/-- `Directory.Select`: the storage key of a requested establishment. -/
def Directory.select (d : Directory) (requested : Name) : Except Refusal Name :=
  if requested = .empty then
    if 1 < d.places.length then .error .required
    else if d.covers .zero = false then .error .unknown
    else .ok .zero
  else if find d.places requested = none then .error .unknown
  else
    let key := if requested ≠ d.identity .zero then requested else .zero
    if d.covers key = false then .error .unknown
    else if d.decided = false then .error .undecided
    else .ok key

def Directory.grantAll (d : Directory) : List Name → Except Refusal Unit
  | [] => .ok ()
  | id :: rest => match d.select id with
    | .error e => .error e
    | .ok _ => d.grantAll rest

/-- `Directory.Grant`: the establishments of a signed client. -/
def Directory.grant (d : Directory) (ids : List Name) : Except Refusal Unit :=
  if ids = [] then (d.select .empty).map (fun _ => ()) else d.grantAll ids

/-- `Directory.Record`: a command that names an earlier record. -/
def Directory.record (d : Directory) (key requested : Name) : Except Refusal Unit :=
  if key = .empty ∨ d.covers key = false then .error .unknown
  else if requested = .empty ∨ requested = d.identity key then .ok ()
  else if key = .zero ∧ d.decided = false then .error .undecided
  else .error .unknown

def Directory.whole (d : Directory) : Except Refusal Unit := if d.reach.all then .ok () else .error .whole

/-- `Directory.Open`: new business needs a declaration in force. -/
def Directory.open_ (d : Directory) (key : Name) : Except Refusal Unit :=
  if d.identity key = .empty then .ok ()
  else match find d.places (d.identity key) with
    | none => .error .closed
    | some p => if p.declared then .ok () else .error .closed

/-- `Directory.Pin`: the only declared establishment, when no row records it yet. -/
def Directory.pin (d : Directory) : Name :=
  if d.home ≠ .empty then .empty
  else match d.places with
    | [p] => if p.declared then p.id else .empty
    | _ => .empty

/-- `Directory.Choose`: the choice of the default establishment. -/
def Directory.choose (d : Directory) (id : Name) : Except Refusal Unit :=
  if d.reach.all = false then .error .whole
  else match find d.places id with
    | none => .error .unknown
    | some p => if d.home ≠ .empty then .error .decided else if p.declared then .ok () else .error .closed

/-- `Directory.Exchange`: a transfer of stock. -/
def Directory.exchange (d : Directory) (origin target : Name) : Except Refusal Unit :=
  match find d.places (d.identity origin), find d.places (d.identity target) with
  | some a, some b => if a.id = b.id ∨ a.entity ≠ b.entity then .error .pair else d.open_ target
  | _, _ => .error .pair

def Directory.keyOf (d : Directory) (p : Place) : Name := if p.id = d.identity .zero then .zero else p.id

def Directory.visible (d : Directory) : List Place := d.places.filter fun p => d.covers (d.keyOf p)

/-- `application.ValidEstablishment`: only a read that can sum takes the whole company. -/
def valid (n : Name) (sum : Bool) : Bool :=
  match n with
  | .empty => true
  | .id _ => true
  | .company => sum
  | .zero | .malformed => false

def validFrom : List Name → List Name → Bool
  | _, [] => true
  | seen, n :: rest => decide (n ≠ .empty) && valid n false && !seen.contains n && validFrom (n :: seen) rest

/-- `application.ValidEstablishments`: the list in the grant of a signed client. -/
def validList (ids : List Name) : Bool := decide (ids.length ≤ 20) && validFrom [] ids

/-- `Input.Opens`: the postings that are new business. -/
def opens : Kind → Bool
  | .purchase | .sale | .service | .expense | .opening | .openingReceivable | .openingPayable | .openingCash => true
  | _ => false

/-! ### What a directory holds -/

theorem collect_ok {home : Name} : ∀ {places kept out : List Place}, collect home kept places = some out →
    out = kept ++ places.filter (counts home) := by
  intro places
  induction places with
  | nil => intro kept out h; cases h; simp
  | cons p rest ih =>
    intro kept out h
    simp only [collect] at h
    split at h
    · cases h
    · have := ih h
      rw [this]
      by_cases c : counts home p = true <;> simp [c]

theorem new_ok {places : List Place} {home : Name} {reach : Reach} {d : Directory} (h : new places home reach = .ok d) :
    d.places = places.filter (counts home) ∧ d.home = home ∧ d.reach = reach := by
  unfold new at h
  split at h
  · cases h
  · rename_i kept e
    split at h
    · cases h
    · cases h; exact ⟨by simpa using collect_ok e, rfl, rfl⟩

theorem find_some {places : List Place} {id : Name} {p : Place} (h : find places id = some p) : p ∈ places ∧
    p.id = id := by
  unfold find at h
  exact ⟨List.mem_of_find?_eq_some h, by simpa using List.find?_some h⟩

theorem select_ok {d : Directory} {requested key : Name} (h : d.select requested = .ok key) :
    d.covers key = true ∧ (requested = .empty → key = .zero ∧ d.places.length ≤ 1) ∧
      (requested ≠ .empty → d.decided = true ∧ (∃ p, find d.places requested = some p) ∧
        key = if requested ≠ d.identity .zero then requested else .zero) := by
  unfold Directory.select at h
  split at h
  · rename_i e
    split at h
    · cases h
    split at h
    · cases h
    rename_i few c
    cases h
    exact ⟨by simpa using c, fun _ => ⟨rfl, by omega⟩, fun n => absurd e n⟩
  · rename_i e
    split at h
    · cases h
    rename_i known
    simp only at h
    generalize hk : (if requested ≠ d.identity .zero then requested else Name.zero) = k at h
    split at h
    · cases h
    split at h
    · cases h
    rename_i c w
    cases h
    refine ⟨by simpa using c, fun t => absurd t e, fun _ => ⟨by simpa using w, ?_, rfl⟩⟩
    cases f : find d.places requested with
    | none => exact absurd f known
    | some p => exact ⟨p, rfl⟩

/-! ### Omitted establishment (B-BR-FIS-202) -/

/-- An omitted establishment is refused exactly when there are two or more to choose from. Every declared one counts,
and a withdrawn one only while it has postings or is the default. -/
@[rule "B-BR-FIS-202"]
theorem an_omission_is_refused_exactly_when_there_is_a_choice {places : List Place} {home : Name} {reach : Reach}
    {d : Directory} (h : new places home reach = .ok d) :
    d.select .empty = .error .required ↔ 2 ≤ (places.filter fun p => p.declared || p.used ||
      decide (p.id = home)).length := by
  have p := (new_ok h).1
  have e : (places.filter fun p => p.declared || p.used || decide (p.id = home)) = d.places := by rw [p]; rfl
  rw [e]
  unfold Directory.select
  rw [ite_eq_left rfl]
  by_cases c : 1 < d.places.length
  · simp only [c, ite_true, true_iff]; omega
  · simp only [c, ite_false]
    split <;> simp <;> omega

/-- With one establishment or none the request works without the field, and naming the only one means the same. -/
@[rule "B-BR-FIS-202"]
theorem one_establishment_needs_no_field (d : Directory) (whole : d.reach.all = true) (few : d.places.length ≤ 1) :
    d.select .empty = .ok .zero ∧
      (∀ p, d.places = [p] → d.home = .empty ∨ d.home = p.id → p.id ≠ .empty → d.select p.id = .ok .zero) := by
  have covers (k : Name) : d.covers k = true := by simp [Directory.covers, whole]
  refine ⟨?_, fun p one home real => ?_⟩
  · unfold Directory.select
    rw [ite_eq_left rfl, ite_eq_right (by omega), ite_eq_right (by simp [covers])]
  · have identity : d.identity .zero = p.id := by
      unfold Directory.identity
      rcases home with home | home
      · simp [home, one]
      · simp [home, real]
    unfold Directory.select
    rw [ite_eq_right real, ite_eq_right (by simp [find, one])]
    simp only [identity, ne_eq, not_true_eq_false, ite_false]
    rw [ite_eq_right (by simp [covers]), ite_eq_right (by simp [Directory.decided]; omega)]

/-- A command that names an earlier record needs no establishment, and one that is sent must be the one of the record.
-/
@[rule "B-BR-FIS-202"]
theorem a_record_keeps_its_own_establishment (d : Directory) (key requested : Name) :
    (d.record key .empty = .ok () ↔ key ≠ .empty ∧ d.covers key = true) ∧
      (d.record key requested = .ok () → requested = .empty ∨ requested = d.identity key) := by
  constructor
  · unfold Directory.record
    by_cases bad : key = .empty ∨ d.covers key = false
    · rw [ite_eq_left bad]
      simp only [reduceCtorEq, false_iff, not_and]
      intro k; rcases bad with b | b
      · exact absurd b k
      · simp [b]
    · rw [ite_eq_right bad]
      simp only [true_or, ite_true, true_iff]
      simp only [not_or, Bool.not_eq_false] at bad
      exact bad
  · intro h
    unfold Directory.record at h
    split at h
    · cases h
    split at h
    · assumption
    split at h <;> cases h

/-! ### Default establishment (B-BR-FIS-201) -/

/-- Several establishments and no choice yet: nothing is guessed. No name gives a storage key, and the whole-company
caller is told that the default is missing. -/
@[rule "B-BR-FIS-201"]
theorem an_undecided_company_is_never_guessed (d : Directory) (none_ : d.home = .empty) (many : 2 ≤ d.places.length) :
    (∀ requested key, d.select requested ≠ .ok key) ∧
      (∀ p, find d.places p.id = some p → p.id ≠ .empty → d.reach.all = true → d.select p.id = .error .undecided) := by
  have open_ : d.decided = false := by simp [Directory.decided, none_]; omega
  constructor
  · intro requested key h
    obtain ⟨_, a, b⟩ := select_ok h
    by_cases e : requested = .empty
    · have := (a e).2; omega
    · have := (b e).1; rw [open_] at this; cases this
  · intro p known real whole
    unfold Directory.select
    rw [ite_eq_right real, ite_eq_right (by rw [known]; simp)]
    simp only
    rw [ite_eq_right (by simp [Directory.covers, whole]), ite_eq_left open_]

/-- Only the first posting of a company with one declared establishment records the meaning by itself. -/
@[rule "B-BR-FIS-201"]
theorem only_the_single_declaration_is_recorded_alone (d : Directory) (n : Nat) (h : d.pin = .id n) :
    d.home = .empty ∧ ∃ p, d.places = [p] ∧ p.id = .id n ∧ p.declared = true := by
  unfold Directory.pin at h
  split at h
  · cases h
  rename_i home
  split at h
  · rename_i p one
    split at h
    · rename_i dec; exact ⟨by simpa using home, p, one, h, dec⟩
    · cases h
  · cases h

/-- The choice needs the whole company, names a declaration in force, and is made once: with a default there is none. -/
@[rule "B-BR-FIS-201"]
theorem the_default_is_chosen_once (d : Directory) (id : Name) (h : d.choose id = .ok ()) :
    d.reach.all = true ∧ d.home = .empty ∧ ∃ p ∈ d.places, p.id = id ∧ p.declared = true := by
  unfold Directory.choose at h
  split at h
  · cases h
  rename_i whole
  split at h
  · cases h
  rename_i p known
  split at h
  · cases h
  rename_i home
  split at h
  · rename_i dec
    obtain ⟨m, e⟩ := find_some known
    exact ⟨by simpa using whole, by simpa using home, p, m, e, dec⟩
  · cases h

/-- Without a declaration, everything stays under the fixed key and no name is attached to it. -/
@[rule "B-BR-FIS-201"]
theorem without_a_declaration_everything_stays_under_the_key (home : Name) (reach : Reach) (d : Directory)
    (h : new [] home reach = .ok d) (whole : reach.all = true) :
    d.select .empty = .ok .zero ∧ d.identity .zero = .empty ∧ d.open_ .zero = .ok () := by
  obtain ⟨p, e, r⟩ := new_ok h
  have none_ : home = .empty := by
    unfold new at h
    simp only [collect] at h
    split at h
    · cases h
    · rename_i t
      by_cases x : home = .empty
      · exact x
      · exact absurd ⟨x, by simp [find]⟩ t
  have places : d.places = [] := by rw [p]; rfl
  have identity : d.identity .zero = .empty := by simp [Directory.identity, e, none_, places]
  exact ⟨(one_establishment_needs_no_field d (by rw [r]; exact whole) (by simp [places])).1, identity,
    by simp [Directory.open_, identity]⟩

/-! ### Scope of a member and of a signed client (B-BR-FIS-207, 208) -/

/-- A role for the whole company reaches every establishment. -/
@[rule "B-BR-FIS-207"]
theorem a_company_role_reaches_every_establishment (d : Directory) (whole : d.reach.all = true) (set : d.decided = true)
    (p : Place) (known : find d.places p.id = some p) (real : p.id ≠ .empty) :
    (∃ key, d.select p.id = .ok key) ∧ p ∈ d.visible ∧ d.whole = .ok () := by
  have covers (k : Name) : d.covers k = true := by simp [Directory.covers, whole]
  refine ⟨⟨if p.id ≠ d.identity .zero then p.id else .zero, ?_⟩, ?_, by simp [Directory.whole, whole]⟩
  · unfold Directory.select
    rw [ite_eq_right real, ite_eq_right (by rw [known]; simp)]
    simp only
    rw [ite_eq_right (by rw [covers]; simp), ite_eq_right (by rw [set]; simp)]
  · simp only [Directory.visible, List.mem_filter, covers, and_true]
    exact (find_some known).1

/-- A limited caller only gets a key of an establishment on its list, for a request and for an earlier record. -/
@[rule "B-BR-FIS-207" "B-BR-FIS-208"]
theorem a_limited_caller_stays_inside_its_list (d : Directory) (one : d.reach.all = false)
    (two : d.reach.default = false) :
    (∀ requested key, d.select requested = .ok key → d.identity key ∈ d.reach.ids) ∧
      (∀ key requested, d.record key requested = .ok () → d.identity key ∈ d.reach.ids) ∧
      (∀ p ∈ d.visible, d.identity (d.keyOf p) ∈ d.reach.ids) := by
  have key (k : Name) (h : d.covers k = true) : d.identity k ∈ d.reach.ids := by
    simp only [Directory.covers, one, two, Bool.false_and, Bool.or_self, Bool.false_or, Bool.and_eq_true,
      List.contains_iff_mem] at h
    exact h.2
  refine ⟨fun r k h => key k (select_ok h).1, fun k r h => ?_,
    fun p m => key _ (by simpa using (List.mem_filter.1 m).2)⟩
  unfold Directory.record at h
  split at h
  · cases h
  · rename_i c
    simp only [not_or, Bool.not_eq_false] at c
    exact key k c.2

/-- An establishment outside the reach answers exactly as one that does not exist, so nobody learns about it. -/
@[rule "B-BR-FIS-207" "B-BR-FIS-208"]
theorem an_establishment_outside_the_reach_does_not_exist (d : Directory) (id other : Name) (real : id ≠ .empty)
    (real' : other ≠ .empty) (outside : d.covers (if id ≠ d.identity .zero then id else .zero) = false)
    (absent : find d.places other = none) :
    d.select id = .error .unknown ∧ d.select other = .error .unknown := by
  unfold Directory.select
  rw [ite_eq_right real, ite_eq_right real', ite_eq_left absent]
  refine ⟨?_, rfl⟩
  split
  · rfl
  · simp only; rw [ite_eq_left outside]

/-- A unit without an establishment opens nothing at all. -/
@[rule "B-BR-FIS-207"]
theorem an_empty_reach_opens_nothing (d : Directory) (h : d.reach = {}) :
    (∀ r k, d.select r ≠ .ok k) ∧ (∀ k r, d.record k r ≠ .ok ()) ∧ d.visible = [] ∧ d.whole = .error .whole := by
  have t := a_limited_caller_stays_inside_its_list d (by rw [h]) (by rw [h])
  have none_ (n : Name) : n ∉ d.reach.ids := by rw [h]; simp
  refine ⟨fun r k e => none_ _ (t.1 r k e), fun k r e => none_ _ (t.2.1 k r e), ?_, by simp [Directory.whole, h]⟩
  cases v : d.visible with
  | nil => rfl
  | cons p rest => exact absurd (t.2.2 p (by rw [v]; simp)) (none_ _)

/-- A grant without a list means the default establishment in every directory, so a branch that is declared later never
widens an old key. -/
@[rule "B-BR-FIS-208"]
theorem a_new_branch_never_widens_an_old_grant (d : Directory) (h : d.reach = { default := true })
    (own : ∀ p ∈ d.places, p.id ≠ .zero) :
    (∀ r k, d.select r = .ok k → k = .zero) ∧ (∀ k r, d.record k r = .ok () → k = .zero) ∧
      (∀ p ∈ d.visible, p.id = d.identity .zero) ∧ d.whole = .error .whole := by
  have key (k : Name) (c : d.covers k = true) : k = .zero := by simpa [Directory.covers, h] using c
  refine ⟨fun r k e => key k (select_ok e).1, fun k r e => ?_, fun p m => ?_, by simp [Directory.whole, h]⟩
  · unfold Directory.record at e
    split at e
    · cases e
    · rename_i c; simp only [not_or, Bool.not_eq_false] at c; exact key k c.2
  · obtain ⟨m, c⟩ := List.mem_filter.1 m
    have z := key _ (by simpa using c)
    unfold Directory.keyOf at z
    split at z
    · assumption
    · exact absurd z (own p m)

/-- With two establishments the owner must send the list. A list has at most 20 real establishments, each once, and
never the whole company. -/
@[rule "B-BR-FIS-208"]
theorem a_grant_names_its_establishments (d : Directory) (ids : List Name) :
    (2 ≤ d.places.length → d.grant [] = .error .required) ∧
      (validList ids = true → ids.length ≤ 20 ∧ ids.Nodup ∧ ∀ n ∈ ids, ∃ k, n = .id k) := by
  constructor
  · intro many
    simp only [Directory.grant, ite_true, Directory.select]
    rw [ite_eq_left (by omega)]; rfl
  · intro h
    simp only [validList, Bool.and_eq_true, decide_eq_true_eq] at h
    have go : ∀ (l seen : List Name), validFrom seen l = true →
        l.Nodup ∧ (∀ n ∈ l, n ∉ seen) ∧ ∀ n ∈ l, ∃ k, n = .id k := by
      intro l
      induction l with
      | nil => intro seen _; simp
      | cons n rest ih =>
        intro seen v
        simp only [validFrom, Bool.and_eq_true, decide_eq_true_eq, Bool.not_eq_true', List.contains_eq_mem,
          decide_eq_false_iff_not] at v
        obtain ⟨⟨⟨a, b⟩, c⟩, r⟩ := v
        obtain ⟨x, y, z⟩ := ih _ r
        refine ⟨List.nodup_cons.2 ⟨fun m => (y n m) (by simp), x⟩, ?_, ?_⟩
        · intro m hm; rcases List.mem_cons.1 hm with e | e
          · rw [e]; exact c
          · exact fun s => y m e (by simp [s])
        · intro m hm; rcases List.mem_cons.1 hm with e | e
          · rw [e]; cases n <;> simp_all [valid]
          · exact z m e
    exact ⟨h.1, (go ids [] h.2).1, (go ids [] h.2).2.2⟩

/-! ### Transfers and withdrawn establishments (B-BR-FIS-205, 209) -/

theorem open_ok {d : Directory} {key : Name} (h : d.open_ key = .ok ()) (real : d.identity key ≠ .empty) :
    ∃ p, find d.places (d.identity key) = some p ∧ p.declared = true := by
  unfold Directory.open_ at h
  rw [ite_eq_right real] at h
  split at h
  · cases h
  · rename_i p e
    split at h
    · rename_i t; exact ⟨p, e, t⟩
    · cases h

/-- A transfer is between two different establishments of the same legal entity, and the one that receives is still
declared. -/
@[rule "B-BR-FIS-205" "B-BR-FIS-209"]
theorem a_transfer_needs_two_places_of_one_company (d : Directory) (origin target : Name)
    (h : d.exchange origin target = .ok ()) :
    ∃ a b, a ∈ d.places ∧ b ∈ d.places ∧ a.id = d.identity origin ∧ b.id = d.identity target ∧ a.id ≠ b.id ∧
      a.entity = b.entity ∧ (d.identity target ≠ .empty → b.declared = true) := by
  unfold Directory.exchange at h
  split at h
  · rename_i a b ea eb
    split at h
    · cases h
    rename_i c
    simp only [not_or, Decidable.not_not] at c
    obtain ⟨ma, ia⟩ := find_some ea
    obtain ⟨mb, ib⟩ := find_some eb
    refine ⟨a, b, ma, mb, ia, ib, c.1, c.2, fun real => ?_⟩
    obtain ⟨p, e, dec⟩ := open_ok h real
    rw [eb] at e; cases e; exact dec
  · cases h

/-- Purchases, sales, services, expenses and openings are refused in a withdrawn establishment. Everything that only
follows or empties what is there does not ask, and the reads still reach it. -/
@[rule "B-BR-FIS-209"]
theorem a_withdrawn_establishment_takes_no_new_business (d : Directory) (p : Place)
    (known : find d.places p.id = some p)
    (real : p.id ≠ .empty) (other : p.id ≠ .zero) (gone : p.declared = false) (whole : d.reach.all = true)
    (set : d.decided = true) :
    d.open_ p.id = .error .closed ∧ (∃ key, d.select p.id = .ok key) ∧ d.record p.id .empty = .ok () ∧
      (∀ k, opens k = false ↔ k = .customerReturn ∨ k = .supplierReturn ∨ k = .giveBack ∨ k = .reversal ∨
        k = .correction ∨ k = .count ∨ k = .withdrawal ∨ k = .transfer) := by
  have identity : d.identity p.id = p.id := by simp [Directory.identity, other]
  refine ⟨?_, (a_company_role_reaches_every_establishment d whole set p known real).1, ?_,
    fun k => by cases k <;> simp [opens]⟩
  · unfold Directory.open_
    rw [identity, ite_eq_right real, known]; simp [gone]
  · unfold Directory.record
    rw [ite_eq_right (by simp [real, Directory.covers, whole]), ite_eq_left (.inl rfl)]

/-- Stock can leave a withdrawn establishment, and never enter it. -/
@[rule "B-BR-FIS-209"]
theorem a_withdrawn_establishment_can_only_be_emptied (d : Directory) (a b : Place) (ka : find d.places a.id = some a)
    (kb : find d.places b.id = some b) (ra : a.id ≠ .empty) (za : a.id ≠ .zero) (rb : b.id ≠ .empty) (zb : b.id ≠ .zero)
    (gone : a.declared = false) (here : b.declared = true) (same : a.entity = b.entity) (two : a.id ≠ b.id) :
    d.exchange a.id b.id = .ok () ∧ d.exchange b.id a.id = .error .closed := by
  have ia : d.identity a.id = a.id := by simp [Directory.identity, za]
  have ib : d.identity b.id = b.id := by simp [Directory.identity, zb]
  constructor
  · unfold Directory.exchange
    rw [ia, ib, ka, kb]
    simp only
    rw [ite_eq_right (by simp [two, same])]
    unfold Directory.open_
    rw [ib, ite_eq_right rb, kb]; simp [here]
  · unfold Directory.exchange
    rw [ia, ib, ka, kb]
    simp only
    rw [ite_eq_right (by simp [two.symm, same.symm])]
    unfold Directory.open_
    rw [ia, ite_eq_right ra, ka]; simp [gone]

/-! ### Cases for the code -/

/-- The number of a name in the case files; the replay writes the text. -/
def Name.number : Name → Int
  | .empty => 0 | .company => -1 | .zero => -2 | .malformed => -3 | .id n => n

def unitText : Except Refusal Unit → String | .ok _ => "" | .error e => e.code
def nameText : Except Refusal Name → String | .ok n => s!"{n.number}" | .error e => e.code

def names : List Name := [.empty, .company, .zero, .malformed, .id 1, .id 2, .id 3, .id 9]

def numbers (l : List Name) : Json := Json.arr (l.map fun n => (Json.num (n.number : Int))).toArray
def texts (l : List String) : Json := Json.arr (l.map Json.str).toArray

def lists : List (List Name) := [[], [.id 1], [.id 2, .id 1], [.id 1, .id 9], [.company], [.id 3]]

def answers (d : Directory) : Json := Json.mkObj [("refused", ""),
  ("identity", numbers (names.map d.identity)), ("decided", d.decided), ("pin", (Json.num (d.pin.number : Int))),
  ("visible", numbers (d.visible.map (·.id))), ("whole", unitText d.whole),
  ("select", texts (names.map fun n => nameText (d.select n))),
  ("record", texts (names.flatMap fun k => names.map fun r => unitText (d.record k r))),
  ("open", texts (names.map fun n => unitText (d.open_ n))),
  ("choose", texts (names.map fun n => unitText (d.choose n))),
  ("exchange", texts (names.flatMap fun a => names.map fun b => unitText (d.exchange a b))),
  ("grant", texts (lists.map fun l => unitText (d.grant l)))]

def placeSets : List (List Place × Name) :=
  let a : Place := { id := .id 1 }
  let b : Place := { id := .id 2 }
  let gone : Place := { id := .id 3, declared := false }
  let used : Place := { id := .id 3, declared := false, used := true }
  [([], .empty), ([a], .empty), ([a], .id 1), ([a, b], .empty), ([a, b], .id 1), ([a, b], .id 2), ([a, gone], .id 1),
    ([a, gone], .empty), ([a, used], .id 1), ([a, used], .empty), ([gone], .empty), ([used], .empty),
    ([a, b, used], .id 1),
    ([a, b, used], .empty), ([a, b, gone], .id 3), ([a, { b with entity := 2 }], .id 1),
    ([a, b, { id := .id 3, entity := 2 }], .id 1),
    ([a, a], .empty), ([gone, gone], .empty), ([{ a with id := .zero }], .empty), ([{ a with id := .empty }], .empty),
    ([{ a with entity := 0 }], .empty), ([a], .id 9), ([a], .zero), ([], .id 1)]

def reaches : List Reach := [{ all := true }, { default := true }, {}, { ids := [.id 1] }, { ids := [.id 2] },
  { ids := [.id 1, .id 2, .id 3] }, { ids := [.id 9] }]

def directoryCases : List Json := placeSets.flatMap fun (places, home) => reaches.map fun r =>
  vector (Json.mkObj [("places", Json.arr (places.map fun p => Json.mkObj [("id", (Json.num (p.id.number : Int))),
      ("entity", (Json.num (p.entity : Int))), ("declared", p.declared), ("used", p.used)]).toArray),
    ("home", (Json.num (home.number : Int))), ("all", r.all), ("default", r.default), ("ids", numbers r.ids),
    ("names", numbers names), ("lists", Json.arr (lists.map numbers).toArray)])
    (match new places home r with
      | .error e => Json.mkObj [("refused", e.code)]
      | .ok d => answers d)

def shapeCases : List Json :=
  let many (n : Nat) : List Name := (List.range n).map fun i => .id (i + 1)
  [vector (Json.mkObj [("names", numbers names),
    ("lists", Json.arr ((lists ++ [many 19, many 20, many 21, [.id 1, .id 1],
      [.id 1, .id 2, .id 1], [.empty], [.id 1, .zero], [.malformed], [.id 1, .company]]).map numbers).toArray)])
    (Json.mkObj [("one", toJson (names.map (valid · false))), ("sum", toJson (names.map (valid · true))),
      ("lists", toJson ((lists ++ [many 19, many 20, many 21, [.id 1, .id 1], [.id 1, .id 2, .id 1], [.empty],
        [.id 1, .zero],
        [.malformed], [.id 1, .company]]).map validList))])]

def opensCases : List Json := Kind.all.map fun k => vector (Json.str k.code) (Json.bool (opens k))

def vectors : List Vectors :=
  [⟨"fis3/directory", ["B-BR-FIS-201", "B-BR-FIS-202", "B-BR-FIS-205", "B-BR-FIS-207", "B-BR-FIS-208", "B-BR-FIS-209"],
      directoryCases.toArray⟩,
    ⟨"fis3/establishment-names", ["B-BR-FIS-208"], shapeCases.toArray⟩,
    ⟨"fis3/new-business", ["B-BR-FIS-209"], opensCases.toArray⟩]

end Abastevo.Fis3Site
