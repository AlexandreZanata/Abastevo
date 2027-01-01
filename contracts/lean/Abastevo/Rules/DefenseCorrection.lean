import Abastevo.Kernel.Contract

/-! Corrections of a station by its drivers: what a correction may carry, when it is taken and who decides it
(`docs/product/stations/catalog.md`, B-BR-COR-01, -02, -03 and -06). Coordinates are thousandths of a degree. -/

namespace Abastevo.DefenseCorrection

open Lean

/-! ### What a correction carries: `application.NormalizeCorrection` -/

inductive Field | location | displayName | brand | address | operatingStatus
  deriving DecidableEq, Repr

namespace Field
def all : List Field := [location, displayName, brand, address, operatingStatus]
def text : Field → String
  | location => "location" | displayName => "display_name" | brand => "brand" | address => "address"
  | operatingStatus => "operating_status"
end Field

inductive Member | value | street | number | district | postalCode | city | state | status
  deriving DecidableEq, Repr

namespace Member
def all : List Member := [value, street, number, district, postalCode, city, state, status]
def text : Member → String
  | value => "value" | street => "street" | number => "number" | district => "district"
  | postalCode => "postal_code" | city => "municipality_code" | state => "state" | status => "status"
/-- The members that a field is made of. -/
def owner : Member → List Field
  | value => [.displayName, .brand]
  | status => [.operatingStatus]
  | _ => [.address]
end Member

/-- What the phone sent. `unknown` says that it has a member that no correction has. -/
structure Payload where
  lat : Int := 0
  lon : Int := 0
  texts : List (Member × String) := []
  unknown : Bool := false
  deriving Repr

/-- What is stored: a point or some texts. An empty text is not stored. -/
structure Stored where
  lat : Int
  lon : Int
  texts : List (Member × List Char)
  deriving DecidableEq, Repr

def Payload.get (p : Payload) (m : Member) : List Char :=
  match p.texts.find? (fun t => t.1 = m) with
  | some t => t.2.toList
  | none => []

/-- `unicode.IsSpace`. -/
def blank (c : Char) : Bool :=
  [' ', '\t', '\n', '\u000b', '\u000c', '\r', '\u0085', '\u00a0', '\u1680', '\u2028', '\u2029', '\u202f', '\u205f',
    '\u3000'].contains c || (decide (0x2000 ≤ c.toNat) && decide (c.toNat ≤ 0x200a))

def trim (s : List Char) : List Char := ((s.dropWhile blank).reverse.dropWhile blank).reverse

/-- Characters that a text may not have: controls but for the line break and the tab, and the marks of a page. -/
def refused (c : Char) : Bool :=
  c = '\uFFFD' || (decide (c.toNat < 32 ∨ (127 ≤ c.toNat ∧ c.toNat < 160)) && c ≠ '\n' && c ≠ '\t') ||
    c = '<' || c = '>'

/-- `normalizeText`. -/
def clean (least most : Nat) (s : List Char) : Option (List Char) :=
  let t := trim s
  if t.length < least ∨ most < t.length then none else if t.any refused then none else some t

/-- `normalizeDigits`: exactly so many digits, or nothing. -/
def digits (length : Nat) (s : List Char) : Option (List Char) :=
  let t := trim s
  if t = [] then some [] else if t.length ≠ length then none else if t.all Char.isDigit then some t else none

/-- The capital of a letter, with the two letters outside a to z that have one of A to Z as their capital. -/
def capital (c : Char) : Char := if c = '\u0131' then 'I' else if c = '\u017f' then 'S' else c.toUpper

/-- The 26 states and the Federal District. -/
def states : List String :=
  ["AC", "AL", "AM", "AP", "BA", "CE", "DF", "ES", "GO", "MA", "MG", "MS", "MT", "PA", "PB", "PE", "PI", "PR", "RJ",
    "RN", "RO", "RR", "RS", "SC", "SE", "SP", "TO"]

/-- `normalizeState`: one of them, or nothing. -/
def stateCode (s : List Char) : Option (List Char) :=
  let t := (trim s).map capital
  if t = [] then some [] else if states.contains (String.ofList t) then some t else none

/-- A stored postal or city code has only digits, in its exact length: no sign and no letter takes a place. It carries
no rule, nor does the next one: COR-04 also asks for the polygon of the municipality, which was never built. -/
theorem a_stored_code_has_only_digits (length : Nat) (s t : List Char) (h : digits length s = some t) (k : t ≠ []) :
    t.length = length ∧ ∀ c ∈ t, c.isDigit = true := by
  unfold digits at h; simp only at h
  split at h
  · injection h with h; exact absurd h.symm k
  · split at h
    · cases h
    · split at h
      · rename_i exact_ all
        injection h with h; subst h
        exact ⟨by simpa using exact_, by simpa using all⟩
      · cases h

/-- A stored state is one that exists. -/
theorem a_stored_state_exists (s t : List Char) (h : stateCode s = some t) (k : t ≠ []) :
    String.ofList t ∈ states := by
  unfold stateCode at h; simp only at h
  split at h
  · injection h with h; exact absurd h.symm k
  · split at h
    · rename_i known
      injection h with h; subst h
      simpa using known
    · cases h

def inBrazil (lat lon : Int) : Bool :=
  !(decide (lat = 0) && decide (lon = 0)) && decide (-33750 ≤ lat) && decide (lat ≤ 5270) &&
    decide (-73990 ≤ lon) && decide (lon ≤ -34790)

def keep (texts : List (Member × List Char)) : Stored := ⟨0, 0, texts.filter (fun t => t.2 ≠ [])⟩

/-- The payload has a member of another field. -/
def Payload.foreign (p : Payload) (f : Field) : Bool :=
  p.texts.any (fun t => !t.1.owner.contains f) || (decide (f ≠ .location) && decide (p.lat ≠ 0 ∨ p.lon ≠ 0))

def normalize (field : Option Field) (p : Payload) : Option Stored :=
  match field with
  | none => none
  | some f =>
    if p.unknown = true ∨ p.foreign f = true then none
    else match f with
      | .location => if inBrazil p.lat p.lon = true then some ⟨p.lat, p.lon, []⟩ else none
      | .displayName | .brand => (clean 1 160 (p.get .value)).map fun v => keep [(.value, v)]
      | .address => do
        let street ← clean 1 160 (p.get .street)
        let number ← clean 0 20 (p.get .number)
        let district ← clean 0 80 (p.get .district)
        let postal ← digits 8 (p.get .postalCode)
        let city ← digits 7 (p.get .city)
        let state ← stateCode (p.get .state)
        some (keep [(.street, street), (.number, number), (.district, district), (.postalCode, postal),
          (.city, city), (.state, state)])
      | .operatingStatus =>
        if ["active", "temporarily_closed", "permanently_closed"].contains (String.ofList (p.get .status)) then
          some (keep [(.status, p.get .status)])
        else none

theorem keep_mem (texts : List (Member × List Char)) (t : Member × List Char) (h : t ∈ (keep texts).texts) :
    t ∈ texts ∧ t.2 ≠ [] := by simpa [keep] using h

/-- One correction speaks about one field: a member of another field refuses the whole payload. It carries no rule,
because COR-01 also speaks of the request around the payload and of what a correction never creates, which have tests. -/
theorem a_member_of_another_field_is_refused (f : Field) (p : Payload) (h : p.foreign f = true) :
    normalize (some f) p = none := by simp [normalize, h]

/-- What is stored has only the members of its field, and a point only for a location. -/
theorem a_correction_carries_only_its_own_field (f : Field) (p : Payload) (s : Stored)
    (h : normalize (some f) p = some s) :
    (∀ t ∈ s.texts, f ∈ t.1.owner) ∧ (f ≠ .location → s.lat = 0 ∧ s.lon = 0) := by
  unfold normalize at h
  simp only at h
  split at h
  · cases h
  · cases f with
    | location =>
      simp only at h
      split at h
      · injection h with h; subst h; simp
      · cases h
    | displayName | brand =>
      simp only [Option.map_eq_some_iff] at h
      obtain ⟨v, _, h⟩ := h
      subst h
      refine ⟨fun t m => ?_, fun _ => ⟨rfl, rfl⟩⟩
      have := (keep_mem _ _ m).1
      simp only [List.mem_cons, List.not_mem_nil, or_false] at this
      subst this; simp [Member.owner]
    | address =>
      simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.some.injEq] at h
      obtain ⟨a, _, b, _, c, _, d, _, e, _, g, _, h⟩ := h
      subst h
      refine ⟨fun t m => ?_, fun _ => ⟨rfl, rfl⟩⟩
      have := (keep_mem _ _ m).1
      simp only [List.mem_cons, List.not_mem_nil, or_false] at this
      rcases this with k | k | k | k | k | k <;> subst k <;> simp [Member.owner]
    | operatingStatus =>
      simp only at h
      split at h
      · injection h with h
        subst h
        refine ⟨fun t m => ?_, fun _ => ⟨rfl, rfl⟩⟩
        have := (keep_mem _ _ m).1
        simp only [List.mem_cons, List.not_mem_nil, or_false] at this
        subst this; simp [Member.owner]
      · cases h

/-- A correction always says something about its field: a point in Brazil, or at least one text that is not empty. -/
theorem a_correction_always_proposes_something (f : Field) (p : Payload) (s : Stored)
    (h : normalize (some f) p = some s) :
    if f = .location then inBrazil s.lat s.lon = true else s.texts ≠ [] := by
  have some_ (t : Member × List Char) (l : List (Member × List Char)) (k : t.2 ≠ []) : (keep (t :: l)).texts ≠ [] := by
    simp [keep, k]
  have full (n : Nat) (a v : List Char) (k : clean 1 n a = some v) : v ≠ [] := by
    unfold clean at k
    simp only at k
    split at k
    · cases k
    · rename_i bounds
      split at k
      · cases k
      · injection k with k
        intro e
        rw [k, e] at bounds
        simp at bounds
  unfold normalize at h
  simp only at h
  split at h
  · cases h
  · cases f with
    | location =>
      simp only at h
      split at h
      · rename_i k; injection h with h; subst h; simpa using k
      · cases h
    | displayName | brand =>
      simp only [Option.map_eq_some_iff] at h
      obtain ⟨v, k, h⟩ := h
      subst h
      exact some_ _ _ (full _ _ _ k)
    | address =>
      simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.some.injEq] at h
      obtain ⟨a, k, b, _, c, _, d, _, e, _, g, _, h⟩ := h
      subst h
      exact some_ _ _ (full _ _ _ k)
    | operatingStatus =>
      simp only at h
      split at h
      · rename_i k
        injection h with h
        subst h
        refine some_ _ _ ?_
        intro e
        simp only at e
        rw [e] at k
        simp at k
      · cases h

/-! ### Taking one: `CorrectionService.Submit` -/

inductive Taken | created | repeated | conflict | quota | open_
  deriving DecidableEq, Repr

def Taken.text : Taken → String
  | created => "created" | repeated => "replay" | conflict => "conflict" | quota => "quota" | open_ => "open"

/-- What the account has: the correction under the same key, if any, whether it says the same, the corrections of the
last day and the open ones of the same station and field. -/
structure Account where
  sameKey : Option Bool
  day : Nat
  opened : Nat
  deriving DecidableEq, Repr

def submit (a : Account) : Taken :=
  match a.sameKey with
  | some same => if same = true then .repeated else .conflict
  | none => if 20 ≤ a.day then .quota else if 1 ≤ a.opened then .open_ else .created

/-- A new row needs a free place in the day and no open correction of the same field, and nothing else blocks it. -/
theorem a_new_correction_needs_a_place (a : Account) :
    submit a = .created ↔ a.sameKey = none ∧ a.day < 20 ∧ a.opened = 0 := by
  unfold submit
  cases a.sameKey with
  | some same => cases same <;> simp
  | none => by_cases d : 20 ≤ a.day <;> by_cases o : 1 ≤ a.opened <;> simp [d, o] <;> omega

/-- The same key never writes twice: the answer is the stored one or a conflict, also with the day full. -/
theorem the_same_key_never_writes_again (a : Account) (same : Bool) (h : a.sameKey = some same) :
    submit a = if same = true then .repeated else .conflict := by simp [submit, h]

/-! ### Deciding one: `CorrectionService.Decide` and `Cancel` -/

inductive Status | pending | autoVerified | accepted | rejected | expired | cancelled | superseded | frozen
  deriving DecidableEq, Repr

namespace Status
def all : List Status := [pending, autoVerified, accepted, rejected, expired, cancelled, superseded, frozen]
def text : Status → String
  | pending => "pending" | autoVerified => "auto_verified" | accepted => "accepted" | rejected => "rejected"
  | expired => "expired" | cancelled => "cancelled" | superseded => "superseded" | frozen => "frozen"
/-- What a reviewer may write. -/
def decision : Status → Bool
  | accepted | rejected | expired | superseded | frozen => true
  | _ => false
end Status

structure Row where
  field : Field
  status : Status
  deriving DecidableEq, Repr

inductive Verdict | done | invalid | closed | notFound
  deriving DecidableEq, Repr

def Verdict.text : Verdict → String
  | done => "" | invalid => "invalid" | closed => "closed" | notFound => "not-found"

structure Outcome where
  verdict : Verdict
  row : Row
  /-- The point of the correction became a reviewed revision of the station. -/
  onTheMap : Bool
  deriving DecidableEq, Repr

/-- `signed`: the reviewer is named. `reason`: its length without the spaces around it, and its whole length.
`first`: nobody closed the row between the reading and the writing. -/
def decide_ (r : Row) (next : Option Status) (signed : Bool) (reason whole : Nat) (first : Bool) : Outcome :=
  if signed = false ∨ reason = 0 then ⟨.invalid, r, false⟩
  else match next with
    | none => ⟨.invalid, r, false⟩
    | some n =>
      if n.decision = false ∨ 1000 < whole then ⟨.invalid, r, false⟩
      else if r.status ≠ .pending ∨ first = false then ⟨.closed, r, false⟩
      else ⟨.done, { r with status := n }, decide (n = .accepted) && decide (r.field = .location)⟩

def cancel (r : Row) (owner first : Bool) : Outcome :=
  if owner = false then ⟨.notFound, r, false⟩
  else if r.status ≠ .pending ∨ first = false then ⟨.closed, r, false⟩
  else ⟨.done, { r with status := .cancelled }, false⟩

/-- The map changes only when a named reviewer accepts, with a reason, a location that still waits. No other field, no
other decision and no withdrawal reaches it. It carries no rule: COR-02 also asks for the community layer of an accepted
name, brand, address and status, which is not built. -/
theorem only_an_accepted_location_reaches_the_map (r : Row) (next : Option Status) (signed : Bool)
    (reason whole : Nat) (first : Bool) :
    (decide_ r next signed reason whole first).onTheMap = true ↔
      signed = true ∧ reason ≠ 0 ∧ whole ≤ 1000 ∧ next = some .accepted ∧ r.field = .location ∧
        r.status = .pending ∧ first = true := by
  unfold decide_
  split
  · rename_i h
    rcases h with h | h <;> simp [h]
  · rename_i h
    simp only [not_or, Bool.not_eq_false] at h
    cases next with
    | none => simp
    | some n =>
      simp only
      by_cases w : 1000 < whole
      · have : ¬ whole ≤ 1000 := by omega
        simp [w, this]
      · have w' : whole ≤ 1000 := by omega
        cases n <;> cases k : r.status <;> cases first <;> simp [Status.decision, w, w', h]

/-- A correction itself changes nothing of the station: the field that it is about stays what it was in the record, and
what is closed never opens or changes again. -/
theorem a_closed_correction_changes_nothing (r : Row) (closed : r.status ≠ .pending) (next : Option Status)
    (signed owner first : Bool) (reason whole : Nat) :
    (decide_ r next signed reason whole first).row = r ∧ (decide_ r next signed reason whole first).onTheMap = false ∧
      (cancel r owner first).row = r := by
  unfold decide_ cancel
  refine ⟨?_, ?_, ?_⟩
  · split
    · rfl
    · cases next with
      | none => rfl
      | some n => simp only; split <;> simp [closed]
  · split
    · rfl
    · cases next with
      | none => rfl
      | some n => simp only; split <;> simp [closed]
  · split <;> simp [closed]

/-- Only its owner withdraws a correction, only while it waits, and whoever is not the owner reads the same answer as
for one that does not exist. -/
theorem only_the_owner_withdraws (r : Row) (owner first : Bool) :
    ((cancel r owner first).row.status = .cancelled ∧ r.status ≠ .cancelled → owner = true ∧ r.status = .pending) ∧
      (owner = false → (cancel r owner first).verdict = .notFound) := by
  unfold cancel
  cases owner <;> cases first <;> cases k : r.status <;> simp [k]

/-! ### Cases for the code -/

def valueCase (field : String) (p : Payload) : Json :=
  let known := Field.all.find? (·.text = field)
  let stored := normalize known p
  let texts (l : List (Member × String)) : Json := Json.mkObj (l.map fun t => (t.1.text, Json.str t.2))
  vector (Json.mkObj [("field", field), ("lat", toJson p.lat), ("lon", toJson p.lon), ("texts", texts p.texts),
      ("unknown", p.unknown)])
    (match stored with
      | none => Json.mkObj [("accepted", false), ("lat", (0 : Nat)), ("lon", (0 : Nat)), ("texts", texts [])]
      | some s => Json.mkObj [("accepted", true), ("lat", toJson s.lat), ("lon", toJson s.lon),
          ("texts", texts (s.texts.map fun t => (t.1, String.ofList t.2)))])

def many (n : Nat) (c : Char := 'a') : String := String.ofList (List.replicate n c)

/-- A payload with every member, so every field refuses it. -/
def full : Payload :=
  ⟨-23550, -46630, [(.value, " Posto Alfa "), (.street, "Rua A"), (.number, "100"), (.district, "Centro"),
    (.postalCode, "01000000"), (.city, "3550308"), (.state, "sp"), (.status, "active")], false⟩

/-- The members of one field, and the same with one member of another field. -/
def own (f : Field) : Payload :=
  let point (v : Int) : Int := if f = .location then v else 0
  ⟨point full.lat, point full.lon, full.texts.filter (fun t => t.1.owner.contains f), false⟩

def oneMore (f : Field) : List Payload :=
  (full.texts.filter (fun t => !t.1.owner.contains f)).map (fun t => { own f with texts := (own f).texts ++ [t] }) ++
    (full.texts.filter (fun t => !t.1.owner.contains f)).map (fun t => { own f with texts := (own f).texts ++ [(t.1, "")] }) ++
    (if f = .location then [] else [{ own f with lat := full.lat }, { own f with lon := full.lon }])

def valueCases : Array Json :=
  let names := Field.all.map Field.text ++
    ["", "price", "Location", "fuel", "fuel_products", "services", "connectors", "ownership", "legal_name", "cnpj"]
  let points : List (Int × Int) :=
    [(-3119, -60022), (0, 0), (0, -50000), (-33750, -53000), (-33751, -53000), (5270, -60000), (5271, -60000),
     (-10000, -73990), (-10000, -73991), (-10000, -34790), (-10000, -34789), (10000, 10000), (91000, -60000)]
  let valueTexts := ["a", "", "  ", many 160, many 161, " " ++ many 160 ++ " ", "a<b", "a>b", "a\tb", "a\nb",
    "a\u0001b", "a\u007fb", "Posto \u00c1gua", many 160 'é', "a\ufffdb", "\u00a0Posto\u3000",
    "\u000bPosto\u0085", "\u2003", "a\u0085b"]
  let address (m : Member) (s : String) : Payload := { texts := [(.street, "Rua A"), (m, s)] }
  let addresses : List Payload :=
    [{ texts := [(.street, "Rua A")] }, { texts := [(.street, many 160)] }, { texts := [(.street, many 161)] },
     { texts := [(.number, "10")] }, { texts := [] }] ++
    ["", "10", many 20, many 21, "<"].map (address .number) ++ ["Centro", many 80, many 81].map (address .district) ++
    ["01000000", "0100000", "010000000", "0100000a", " 01000000 ", "", "+1000000", "0100000+"].map
      (address .postalCode) ++
    ["3550308", "355030", "35503080", "355030x", "-550308", "--50308"].map (address .city) ++
    (states ++ ["sp", " mt ", "S", "SPA", "S1", "", "ZZ", "BR", "PZ", "\u017fp", "\u00e7a"]).map (address .state)
  (names.map (fun f => valueCase f full) ++ Field.all.map (fun f : Field => valueCase f.text (own f)) ++
    Field.all.flatMap (fun f : Field => (oneMore f).map (valueCase f.text)) ++ names.map (fun f => valueCase f { full with unknown := true }) ++
    points.map (fun (lat, lon) => valueCase "location" { lat, lon }) ++
    ["display_name", "brand"].flatMap (fun f => valueTexts.map fun s => valueCase f { texts := [(.value, s)] }) ++
    addresses.map (valueCase "address") ++
    ["active", "temporarily_closed", "permanently_closed", "", "deleted", "Active", " active"].map
      (fun s => valueCase "operating_status" { texts := [(.status, s)] })).toArray

def submitCases : Array Json :=
  (([none, some true, some false] : List (Option Bool)).flatMap fun key => [0, 1, 19, 20, 21].flatMap fun day =>
    [0, 1, 2].map fun opened =>
      vector (Json.mkObj [("same_key", toJson key), ("day", toJson day), ("open", toJson opened)])
        (Json.str (submit ⟨key, day, opened⟩).text)).toArray

def outcome (o : Outcome) : Json :=
  Json.mkObj [("error", o.verdict.text), ("status", o.row.status.text), ("on_the_map", o.onTheMap)]

def decideCase (r : Row) (next : String) (signed : Bool) (reason whole : Nat) (first : Bool) : Json :=
  vector (Json.mkObj [("field", r.field.text), ("status", r.status.text), ("decision", next), ("signed", signed),
      ("reason", toJson reason), ("spaces", toJson (whole - reason)), ("first", first)])
    (outcome (decide_ r (Status.all.find? (·.text = next)) signed reason whole first))

def decideCases : Array Json :=
  let next := Status.all.map Status.text ++ ["", "deleted"]
  (Status.all.flatMap (fun s => next.map fun n => decideCase ⟨.location, s⟩ n true 5 5 true) ++
    Field.all.flatMap (fun f => ["accepted", "rejected", "frozen"].map fun n =>
      decideCase ⟨f, .pending⟩ n true 5 5 true) ++
    [decideCase ⟨.location, .pending⟩ "accepted" false 5 5 true,
     decideCase ⟨.location, .pending⟩ "accepted" true 0 0 true,
     decideCase ⟨.location, .pending⟩ "accepted" true 0 3 true,
     decideCase ⟨.location, .pending⟩ "accepted" true 1000 1000 true,
     decideCase ⟨.location, .pending⟩ "accepted" true 1001 1001 true,
     decideCase ⟨.location, .pending⟩ "accepted" true 999 1001 true,
     decideCase ⟨.location, .pending⟩ "accepted" true 5 5 false,
     decideCase ⟨.brand, .pending⟩ "rejected" true 5 5 false]).toArray

def cancelCases : Array Json :=
  (Status.all.flatMap fun s => [true, false].flatMap fun (owner : Bool) => [true, false].map fun (first : Bool) =>
    vector (Json.mkObj [("status", s.text), ("owner", owner), ("first", first)])
      (outcome (cancel ⟨.location, s⟩ owner first))).toArray

def vectors : List Vectors :=
  [ ⟨"defense/correction-value", ["COR-01", "COR-04", "B-BR-COR-01"], valueCases⟩,
    ⟨"defense/correction-submit", ["COR-03"], submitCases⟩,
    ⟨"defense/correction-decide", ["COR-02", "COR-06"], decideCases⟩,
    ⟨"defense/correction-cancel", ["COR-02", "COR-06"], cancelCases⟩ ]

end Abastevo.DefenseCorrection
