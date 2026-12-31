import Abastevo.Kernel.Contract

/-! What a pilot company may exist with and send (`docs/enterprise/contract.md`, B-BR-EMP-645 and 646). -/

namespace Abastevo.Emp6Pilot

open Lean

/-! ### The declaration of a new company (`TermsAcceptance.Mode`, `Onboarding.Create`) -/

/-- A text of the terms: the version and the digest are each of one declaration, or unknown. -/
inductive Declaration | demonstration | pilot | unknown
  deriving DecidableEq, Repr

namespace Declaration
def all : List Declaration := [demonstration, pilot, unknown]
def code : Declaration → String | demonstration => "SYNTHETIC" | pilot => "PILOT" | unknown => "UNKNOWN"
end Declaration

structure Request where
  version : Declaration
  digest : Declaration
  accepted : Bool := true
  deriving DecidableEq, Repr

inductive Outcome | created (mode : Declaration) | terms | disabled
  deriving DecidableEq, Repr

def mode (r : Request) : Option Declaration :=
  if r.accepted = true ∧ r.version = r.digest ∧ r.version ≠ .unknown then some r.version else none

/-- `isPublic` is every deployment that is not a development one. -/
def create (enabled isPublic : Bool) (r : Request) : Outcome :=
  match mode r with
  | none => .terms
  | some m => if enabled = false then .disabled else if isPublic = true ∧ m ≠ .pilot then .terms else .created m

/-- The companies that exist after some requests. -/
def companies (enabled isPublic : Bool) (before : List Declaration) (requests : List Request) : List Declaration :=
  before ++ requests.filterMap fun r => match create enabled isPublic r with | .created m => some m | _ => none

/-- Whatever is asked, a public deployment only adds pilots, and what existed before stays as it was. -/
@[rule "B-BR-EMP-645"]
theorem a_public_deployment_adds_only_pilots (enabled : Bool) (before : List Declaration) (requests : List Request) :
    ∃ added, companies enabled true before requests = before ++ added ∧ ∀ m ∈ added, m = .pilot := by
  refine ⟨_, rfl, fun m h => ?_⟩
  obtain ⟨r, _, is⟩ := List.mem_filterMap.mp h
  split at is
  · rename_i m' made
    simp only [Option.some.injEq] at is
    subst is
    unfold create at made
    split at made
    · cases made
    · split at made
      · cases made
      · split at made
        · cases made
        · rename_i ok
          simp only [Outcome.created.injEq] at made
          subst made
          exact Decidable.byContradiction fun other => ok ⟨rfl, other⟩
  · cases is

/-- The demonstration declaration is answered there as wrong terms, exactly as terms that nobody accepted. -/
@[rule "B-BR-EMP-645"]
theorem the_demonstration_is_refused_as_wrong_terms :
    create true true ⟨.demonstration, .demonstration, true⟩ = .terms ∧
      create true true ⟨.pilot, .pilot, false⟩ = .terms ∧
      create true false ⟨.demonstration, .demonstration, true⟩ = .created .demonstration := by decide

/-! ### The body of a write (`PilotBodyOK`) -/

inductive Value
  | null
  | text (s : String)
  | flag (b : Bool)
  | number (n : Int)
  | list (items : List Value)
  | object (fields : List (String × Value))

/-- The names that the declaration excludes. The gate of the routes keeps this list complete. -/
def excluded : List String :=
  ["work_phone", "work_email", "contact", "document", "plate", "serial_number", "invoice_document_id", "document_id",
    "photo_on_not_ok", "is_cover_photo", "licence_category", "licence_categories", "licence_expiry_day",
    "licence_enabled", "policy_number", "insurer_name", "latitude", "longitude", "lat", "lng", "lon", "latitude_e7",
    "longitude_e7", "lat_e7", "lng_e7", "lon_e7"]

/-- A form sends its empty fields, and an empty one says nothing. Zero is a value: it is a coordinate. -/
def Value.filled : Value → Bool
  | .null | .text "" | .flag false => false
  | _ => true

def Value.isNaturalPerson : Value → Bool
  | .text "NATURAL_PERSON" => true
  | _ => false

def private_ (field : String) (v : Value) : Bool :=
  excluded.contains field.toLower && v.filled || field.toLower == "kind" && v.isNaturalPerson

mutual
def ok : Value → Bool
  | .object fields => okFields fields
  | .list items => okItems items
  | _ => true
def okFields : List (String × Value) → Bool
  | [] => true
  | (f, v) :: rest => !private_ f v && ok v && okFields rest
def okItems : List Value → Bool
  | [] => true
  | v :: rest => ok v && okItems rest
end

/-- A field is inside a body at any depth, through objects and lists. -/
inductive Inside (f : String) (v : Value) : Value → Prop
  | here {fields} : (f, v) ∈ fields → Inside f v (.object fields)
  | field {fields g w} : (g, w) ∈ fields → Inside f v w → Inside f v (.object fields)
  | item {items w} : w ∈ items → Inside f v w → Inside f v (.list items)

theorem okFields_iff (fields : List (String × Value)) :
    okFields fields = true ↔ ∀ p ∈ fields, private_ p.1 p.2 = false ∧ ok p.2 = true := by
  induction fields with
  | nil => simp [okFields]
  | cons p rest ih => obtain ⟨f, v⟩ := p; simp [okFields, ih, and_assoc]

theorem okItems_iff (items : List Value) : okItems items = true ↔ ∀ v ∈ items, ok v = true := by
  induction items with
  | nil => simp [okItems]
  | cons v rest ih => simp [okItems, ih]

/-- A write of a pilot goes on exactly when no field of it, however deep, is filled with excluded data. -/
@[rule "B-BR-EMP-646"]
theorem a_pilot_never_sends_excluded_data (body : Value) :
    ok body = true ↔ ∀ f v, Inside f v body → private_ f v = false := by
  match body with
  | .object fields =>
    have deeper : ∀ p ∈ fields, (ok p.2 = true ↔ ∀ f v, Inside f v p.2 → private_ f v = false) :=
      fun p _ => a_pilot_never_sends_excluded_data p.2
    simp only [ok, okFields_iff]
    constructor
    · intro h f v is
      cases is with
      | here m => exact (h _ m).1
      | field m is => exact (deeper _ m).mp (h _ m).2 f v is
    · exact fun h p m => ⟨h _ _ (.here m), (deeper p m).mpr fun f v is => h f v (.field m is)⟩
  | .list items =>
    have deeper : ∀ w ∈ items, (ok w = true ↔ ∀ f v, Inside f v w → private_ f v = false) :=
      fun w _ => a_pilot_never_sends_excluded_data w
    simp only [ok, okItems_iff]
    constructor
    · intro h f v is
      cases is with
      | item m is => exact (deeper _ m).mp (h _ m) f v is
    · exact fun h w m => (deeper w m).mpr fun f v is => h f v (.item m is)
  | .null | .text _ | .flag _ | .number _ => simp only [ok, true_iff]; exact fun f v is => nomatch is
termination_by sizeOf body
decreasing_by
  all_goals simp_wf
  · have := List.sizeOf_lt_of_mem ‹p ∈ fields›
    obtain ⟨f, v⟩ := p
    simp only [Prod.mk.sizeOf_spec] at this ⊢
    omega
  · have := List.sizeOf_lt_of_mem ‹w ∈ items›
    omega

/-- A name that is not excluded stays allowed with any text: the internal identifiers of people and vehicles pass. -/
@[rule "B-BR-EMP-646"]
theorem other_names_stay_allowed (fields : List (String × String))
    (h : ∀ p ∈ fields, p.1.toLower ∉ excluded ∧ p.1.toLower ≠ "kind") :
    ok (.object (fields.map fun p => (p.1, .text p.2))) = true := by
  simp only [ok, okFields_iff, List.mem_map, forall_exists_index, and_imp]
  rintro _ p m rfl
  simp [private_, (h p m).1, (h p m).2, ok]

/-! ### An offline operation (`excludedFromPilot`) -/

/-- What a phone sends later is judged by the same body, and location and files never pass. -/
def refused (type : String) (attachments : Nat) (body : Value) : Bool :=
  "gps.".isPrefixOf type || attachments != 0 || !ok body

/-- Working offline opens nothing: whatever the route refuses in a pilot is also refused in a batch. -/
@[rule "B-BR-EMP-646"]
theorem offline_work_opens_nothing (type : String) (attachments : Nat) (body : Value) (f : String) (v : Value)
    (h : Inside f v body) (p : private_ f v = true) : refused type attachments body = true := by
  have : ok body = false := by
    cases e : ok body with
    | false => rfl
    | true => have := (a_pilot_never_sends_excluded_data body).mp e f v h; rw [p] at this; cases this
  simp [refused, this]

/-! ### Cases for the code -/

def creationCases : Array Json :=
  ([true, false].flatMap fun (enabled : Bool) => [true, false].flatMap fun (isPublic : Bool) =>
    Declaration.all.flatMap fun version => Declaration.all.flatMap fun digest =>
        [true, false].map fun (accepted : Bool) =>
      vector (Json.mkObj [("enabled", enabled), ("public", isPublic), ("version", version.code),
          ("digest", digest.code),
          ("accepted", accepted)])
        (match create enabled isPublic ⟨version, digest, accepted⟩ with
          | .created m => m.code | .terms => "TERMS" | .disabled => "DISABLED")).toArray

mutual
def Value.json : Value → Json
  | .null => .null
  | .text s => s
  | .flag b => b
  | .number n => n
  | .list items => .arr (jsonItems items).toArray
  | .object fields => Json.mkObj (jsonFields fields)
def jsonItems : List Value → List Json
  | [] => []
  | v :: rest => v.json :: jsonItems rest
def jsonFields : List (String × Value) → List (String × Json)
  | [] => []
  | (f, v) :: rest => (f, v.json) :: jsonFields rest
end

/-- One value in several places of a body. -/
def places (f : String) (v : Value) : List Value :=
  [.object [(f, v)], .object [("label", .text "x"), (f, v)], .object [("employee", .object [(f, v)])],
    .object [("questions", .list [.object [("text", .text "x")], .object [(f, v)]])],
    .object [("a", .object [("b", .list [.list [.object [(f, v)]]])])], .list [.object [(f, v)]]]

def bodies : List Value :=
  let full : List Value := [.text "x", .number 0, .number (-1), .flag true, .list [], .list [.text "D"], .object [],
      .text " "]
  let empty : List Value := [.null, .text "", .flag false]
  excluded.flatMap (fun f => [.object [(f, .text "x")], .object [(f, .text "")]]) ++
    (full ++ empty).flatMap (places "plate") ++ ["PLATE", "Work_Phone", "LAT_E7"].flatMap (places · (.text "x")) ++
    ["NATURAL_PERSON", "natural_person", "COMPANY", ""].flatMap (fun s => places "kind" (.text s) ++
    [.object [("reason", .text s)]]) ++
    [.object [("KIND", .text "NATURAL_PERSON")], .object [("subject_kind", .text "NATURAL_PERSON")],
      .object [("kind", .list [.text "NATURAL_PERSON"])], .object [("kind", .flag true)],
      .object [("label", .text "plate")],
      .object [("registration_number", .text "E-7"), ("fleet_number", .text "F-1")], .object [("plates", .text "x")],
      .object [("plate", .text ""), ("employee", .object [("contact", .text "x")])], .object [], .null, .text "plate"]

def bodyCases : Array Json := (bodies.map fun b => vector b.json (ok b)).toArray

def operationCases : Array Json :=
  (["gps.track.append", "gps.record", "gpsx.record", "fuel.gps.record", "trip.start"].flatMap fun (type : String) =>
    [0, 1, 2].flatMap fun n => [.object [("note", .text "x")], .object [("plate", .text "x")],
    .object [("plate", .text "")],
      .object [("points", .list [.object [("lat_e7", .number 0)]])]].map fun (b : Value) =>
        vector (Json.mkObj [("type", type), ("attachments", (n : Nat)), ("payload", b.json)])
            (refused type n b)).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/pilot-creation", ["B-BR-EMP-645"], creationCases⟩, ⟨"emp6/pilot-body", ["B-BR-EMP-646"], bodyCases⟩,
    ⟨"emp6/pilot-operation", ["B-BR-EMP-646"], operationCases⟩ ]

end Abastevo.Emp6Pilot
