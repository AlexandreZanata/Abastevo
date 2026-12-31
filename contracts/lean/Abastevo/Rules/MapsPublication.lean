import Abastevo.Kernel.Contract

/-! What may be published on the map (`docs/product/map/discovery.md`, B-BR-MAP-01, 03, 06, 07 and 13, and the pins of
`docs/operations/map-static-overlay.md`): the point of a place, its prices, its rights, the files of a map package and
the pins that a phone reads. Coordinates are whole degrees here, because only their limits matter. -/

namespace Abastevo.MapsPublication

open Lean (Json toJson)

/-! ### The point of a place -/

inductive Quality | reviewed | osm | unknown | city
  deriving DecidableEq, Repr

inductive Spot | station | entrance | node | centroid | city
  deriving DecidableEq, Repr

structure Place where
  quality : Quality
  lat : Option Int := none
  lon : Option Int := none
  spot : Option Spot := none
  entranceLat : Option Int := none
  entranceLon : Option Int := none

/-- Both or none, inside the limits of the globe. -/
def onEarth (lat lon : Option Int) : Bool :=
  match lat, lon with
  | none, none => true
  | some a, some b => decide (-90 ≤ a ∧ a ≤ 90 ∧ -180 ≤ b ∧ b ≤ 180)
  | _, _ => false

/-- A point drawn at the station or at its entrance is reviewed; one drawn at an OpenStreetMap shape says so. -/
def exact : Quality → Option Spot → Bool
  | .reviewed, some .station | .reviewed, some .entrance | .osm, some .node | .osm, some .centroid => true
  | _, _ => false

def Place.fits (p : Place) : Bool :=
  match p.quality with
  | .reviewed | .osm => p.lat.isSome && exact p.quality p.spot
  | .unknown => p.lat.isNone && p.spot.isNone
  | .city => p.spot == some .city

/-- The location of an assertion, with what it says about its pin and its entrance. -/
def Place.accepted (p : Place) (pin entrance : Bool) : Bool :=
  onEarth p.lat p.lon && p.fits && onEarth p.entranceLat p.entranceLon &&
    (p.entranceLat.isNone || p.quality == .reviewed) &&
    pin == (p.lat.isSome && exact p.quality p.spot) && entrance == (p.entranceLat.isSome && p.entranceLon.isSome)

/-- Only a reviewed point, or one marked as an OpenStreetMap shape, is a pin, and it has real coordinates. The centre of
a city and an unknown point never are. An entrance is published only for reviewed geometry. -/
@[rule "B-BR-MAP-01"]
theorem only_known_geometry_is_a_pin (p : Place) (pin entrance : Bool) (h : p.accepted pin entrance = true) :
    (pin = true → (∃ lat lon, p.lat = some lat ∧ p.lon = some lon ∧ -90 ≤ lat ∧ lat ≤ 90 ∧ -180 ≤ lon ∧ lon ≤ 180) ∧
      (p.quality = .reviewed ∧ (p.spot = some .station ∨ p.spot = some .entrance) ∨
        p.quality = .osm ∧ (p.spot = some .node ∨ p.spot = some .centroid))) ∧
    (p.quality = .unknown ∨ p.quality = .city → pin = false) ∧ (entrance = true → p.quality = .reviewed) := by
  simp only [Place.accepted, Bool.and_eq_true, beq_iff_eq] at h
  obtain ⟨⟨⟨⟨⟨earth, _⟩, _⟩, review⟩, pin_⟩, entrance_⟩ := h
  refine ⟨?_, ?_, ?_⟩
  · intro is
    rw [is] at pin_
    have both := (Bool.and_eq_true _ _).mp pin_.symm
    refine ⟨?_, ?_⟩
    · obtain ⟨lat, hlat⟩ := Option.isSome_iff_exists.mp both.1
      unfold onEarth at earth
      rw [hlat] at earth
      cases hlon : p.lon with
      | none => rw [hlon] at earth; cases earth
      | some lon =>
        rw [hlon] at earth
        have := of_decide_eq_true earth
        exact ⟨lat, lon, hlat, rfl, this⟩
    · have drawn := both.2
      revert drawn
      cases p.quality <;> cases p.spot with
      | none => intro no; cases no
      | some s => cases s <;> intro no <;> first | decide | cases no
  · intro kind
    rw [pin_]
    rcases kind with is | is <;> rw [is] <;> cases p.spot <;> simp [exact]
  · intro is
    rw [is] at entrance_
    have has_ := ((Bool.and_eq_true _ _).mp entrance_.symm).1
    cases hq : p.entranceLat with
    | none => rw [hq] at has_; cases has_
    | some _ => rw [hq] at review; simpa using review

/-! ### Prices -/

inductive Source | anp | community | osm | ocm
  deriving DecidableEq, Repr

inductive Product
  | ethanol | regular | additived | premium | s500 | s10 | cng | lpg | electricity
  deriving DecidableEq, Repr

inductive Unit_ | litre | cubicMetre | cylinder | kilowattHour
  deriving DecidableEq, Repr

/-- The unit that each fuel is sold in. Electric energy has no price of this kind. -/
def Product.unit : Product → Option Unit_
  | .cng => some .cubicMetre
  | .lpg => some .cylinder
  | .electricity => none
  | _ => some .litre

/-- A price in thousandths of a real. The days are those of the survey. -/
structure Price where
  source : Source
  station : Nat := 1
  product : Product := .regular
  unit : Unit_ := .litre
  amount : Int := 5890
  first : Option Nat := none
  last : Option Nat := none
  deriving DecidableEq

/-- The survey of the agency has a period; what a person saw has only its day. -/
def Price.period (p : Price) : Bool :=
  match p.source, p.first, p.last with
  | .anp, some a, some b => decide (a ≤ b)
  | .community, none, none => true
  | _, _, _ => false

def Price.sound (p : Price) : Bool :=
  p.product.unit == some p.unit && decide (1 ≤ p.amount ∧ p.amount ≤ 1000000) && p.period

/-- The prices of an assertion from `source` about `station`. `known` is what it says about having a price. -/
def pricesAccepted (source : Source) (station : Option Nat) (prices : List Price) (known : Bool) : Bool :=
  (station.isSome || !(source == .anp || source == .community)) &&
    prices.all (fun p => p.source == source && some p.station == station && p.sound) &&
    decide (prices.map Price.product).Nodup && known == !prices.isEmpty

/-- A published price keeps the unit that its product is sold in, so a cylinder, a cubic metre or a kilowatt-hour is
never shown by the litre. It is above zero, because zero would read as free, and a product has one price for each
source. -/
@[rule "B-BR-MAP-03"]
theorem a_price_keeps_its_unit_and_is_never_zero (source : Source) (station : Option Nat) (prices : List Price)
    (known : Bool) (h : pricesAccepted source station prices known = true) :
    (∀ p ∈ prices, p.product.unit = some p.unit ∧ 0 < p.amount ∧ p.amount ≤ 1000000 ∧ p.source = source ∧
      some p.station = station ∧ (p.unit = .litre → p.product ≠ .cng ∧ p.product ≠ .lpg ∧ p.product ≠ .electricity)) ∧
    (prices.map Price.product).Nodup ∧ (known = true ↔ prices ≠ []) := by
  simp only [pricesAccepted, Bool.and_eq_true, List.all_eq_true, beq_iff_eq, decide_eq_true_eq] at h
  obtain ⟨⟨⟨_, each⟩, once⟩, known_⟩ := h
  refine ⟨?_, once, ?_⟩
  · intro p hp
    obtain ⟨⟨source_, station_⟩, sound⟩ := each p hp
    simp only [Price.sound, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at sound
    obtain ⟨⟨unit, low, high⟩, _⟩ := sound
    refine ⟨unit, by omega, high, source_, station_, fun litre => ?_⟩
    rw [litre] at unit
    refine ⟨?_, ?_, ?_⟩ <;> intro is <;> rw [is] at unit <;> simp [Product.unit] at unit
  · rw [known_]; cases prices <;> simp

/-- The agency always says which survey a price comes from, and a price seen by a person never claims a survey. -/
@[rule "B-BR-MAP-03"]
theorem each_price_keeps_its_period (p : Price) (h : p.sound = true) :
    (p.source = .anp → ∃ a b, p.first = some a ∧ p.last = some b ∧ a ≤ b) ∧
      (p.source = .community → p.first = none ∧ p.last = none) ∧ (p.source = .anp ∨ p.source = .community) := by
  obtain ⟨source, station, product, unit, amount, first, last⟩ := p
  simp only [Price.sound, Bool.and_eq_true] at h
  have period := h.2
  cases source <;> cases first <;> cases last <;> simp_all [Price.period]

/-- What one source says is never shown as the answer of another: no price stands in the assertions of two sources, and
the public maps bring none. A place without a price of its source says that it has none. -/
@[rule "B-BR-MAP-02"]
theorem one_source_never_answers_for_another (a b : Source) (stationA stationB : Option Nat)
    (pricesA pricesB : List Price) (knownA knownB : Bool) (ha : pricesAccepted a stationA pricesA knownA = true)
    (hb : pricesAccepted b stationB pricesB knownB = true) (different : a ≠ b) :
    (∀ p ∈ pricesA, p ∉ pricesB) ∧ (a ≠ .anp → a ≠ .community → pricesA = [] ∧ knownA = false) ∧
      (pricesA = [] → knownA = false) := by
  obtain ⟨eachA, _, saysA⟩ := a_price_keeps_its_unit_and_is_never_zero a stationA pricesA knownA ha
  obtain ⟨eachB, _, _⟩ := a_price_keeps_its_unit_and_is_never_zero b stationB pricesB knownB hb
  have absent : pricesA = [] → knownA = false := fun none_ => by
    cases h : knownA with
    | false => rfl
    | true => exact absurd none_ (saysA.mp h)
  refine ⟨fun p pa pb => different ((eachA p pa).2.2.2.1.symm.trans (eachB p pb).2.2.2.1), fun no1 no2 => ?_, absent⟩
  have none_ : pricesA = [] := by
    cases h : pricesA with
    | nil => rfl
    | cons p rest =>
      have member : p ∈ pricesA := by rw [h]; exact List.mem_cons_self
      have source := (eachA p member).2.2.2.1
      simp only [pricesAccepted, Bool.and_eq_true, List.all_eq_true] at ha
      have kind := (each_price_keeps_its_period p (ha.1.1.2 p member).2).2.2
      rw [source] at kind
      rcases kind with is | is
      · exact absurd is no1
      · exact absurd is no2
  exact ⟨none_, absent none_⟩

/-! ### Rights, dates and the whole generation -/

inductive Clock | missing | day | instant
  deriving DecidableEq, Repr

structure Item where
  id : Nat := 1
  source : Source := .anp
  rightsSource : Source := .anp
  license : String := "ADMITTED"
  attribution : Nat := 10
  hash : Bool := true
  observed : Clock := .instant
  published : Clock := .instant
  fetched : Clock := .instant
  live : Bool := false

def Item.sound (i : Item) : Bool :=
  [i.observed, i.published, i.fetched].all (· == .instant) && i.rightsSource == i.source && i.license == "ADMITTED" &&
    decide (1 ≤ i.attribution ∧ i.attribution ≤ 500) && i.hash && !i.live

/-- `ParseAssertions`: one generation, whole or not at all. -/
def published (items : List Item) : Bool :=
  decide (1 ≤ items.length ∧ items.length ≤ 10000) && items.all Item.sound && decide (items.map Item.id).Nodup

/-- One place without admitted rights, or with the rights of another source, stops the whole generation, wherever it is
in it. What is published always has its attribution and the digest of its source. -/
@[rule "B-BR-MAP-07"]
theorem missing_rights_stop_the_generation (items : List Item) (h : published items = true) :
    ∀ i ∈ items, i.license = "ADMITTED" ∧ i.rightsSource = i.source ∧ 0 < i.attribution ∧ i.attribution ≤ 500 ∧
      i.hash = true := by
  simp only [published, Bool.and_eq_true, List.all_eq_true] at h
  intro i hi
  have sound := h.1.2 i hi
  simp only [Item.sound, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at sound
  obtain ⟨⟨⟨⟨⟨_, source⟩, license⟩, low, high⟩, hash⟩, _⟩ := sound
  exact ⟨license, source, by omega, high, hash⟩

/-- Nothing is published as live, because no live feed is admitted, and each place says when it was seen, published and
fetched. -/
@[rule "B-BR-MAP-06"]
theorem nothing_claims_to_be_live (items : List Item) (h : published items = true) :
    ∀ i ∈ items, i.live = false ∧ i.observed = .instant ∧ i.published = .instant ∧ i.fetched = .instant := by
  simp only [published, Bool.and_eq_true, List.all_eq_true] at h
  intro i hi
  have sound := h.1.2 i hi
  simp only [Item.sound, Bool.and_eq_true, List.all_cons, List.all_nil, beq_iff_eq, Bool.not_eq_true'] at sound
  obtain ⟨⟨⟨⟨⟨clocks, _⟩, _⟩, _⟩, _⟩, live⟩ := sound
  exact ⟨live, clocks.1, clocks.2.1, clocks.2.2.1⟩

/-! ### The files of a map package -/

/-- `a` directly followed by `b`. -/
def has (a b : Char) : List Char → Bool
  | x :: y :: rest => (x == a && y == b) || has a b (y :: rest)
  | _ => false

def plain (c : Char) : Bool := c.isAlphanum || c == '.' || c == '_' || c == '/' || c == '-'

/-- `ValidPackagePath`. A single space may be only between two characters of one name. -/
def safePath (p : List Char) : Bool :=
  decide (1 ≤ p.length ∧ p.length ≤ 160) && p.all (fun c => plain c || c == ' ') && p.head? != some ' ' &&
    p.getLast? != some ' ' && !has ' ' ' ' p && !has '.' '.' p && p.head? != some '/' &&
    !has ' ' '/' p && !has '/' ' ' p

/-- The names between the slashes. -/
def names : List Char → List (List Char)
  | [] => [[]]
  | c :: rest =>
    if c = '/' then [] :: names rest
    else match names rest with
      | s :: more => (c :: s) :: more
      | [] => [[c]]

/-- How deep below the folder of the maps a path ends. `none` when it leaves that folder on the way. -/
def walk : Nat → List (List Char) → Option Nat
  | depth, [] => some depth
  | depth, s :: rest =>
    if s = ['.', '.'] then (match depth with | 0 => none | above + 1 => walk above rest)
    else if s = [] ∨ s = ['.'] then walk depth rest
    else walk (depth + 1) rest

theorem names_start (p : List Char) (c : Char) (s : List Char) (more : List (List Char)) (h : names p = (c :: s) ::
    more) :
    ∃ rest, p = c :: rest := by
  cases p with
  | nil => simp [names] at h
  | cons d rest =>
    unfold names at h
    split at h
    · simp at h
    · split at h <;> simp only [List.cons.injEq] at h <;> exact ⟨rest, by rw [h.1.1]⟩

theorem two_dots_are_seen (p : List Char) (h : ['.', '.'] ∈ names p) : has '.' '.' p = true := by
  induction p with
  | nil => simp [names] at h
  | cons c rest ih =>
    have later (seen : has '.' '.' rest = true) : has '.' '.' (c :: rest) = true := by
      cases rest with
      | nil => simp [has] at seen
      | cons d more => simp [has, seen]
    unfold names at h
    split at h
    · simp only [List.mem_cons, reduceCtorEq, false_or] at h; exact later (ih h)
    · split at h
      · rename_i s more same
        rcases List.mem_cons.mp h with first | other
        · simp only [List.cons.injEq] at first
          rw [← first.2] at same
          obtain ⟨tail, start⟩ := names_start rest _ _ _ same
          simp [start, has, ← first.1]
        · exact later (ih (by rw [same]; exact List.mem_cons_of_mem _ other))
      · simp at h

theorem walk_stays (all : List (List Char)) (safe : ['.', '.'] ∉ all) (depth : Nat) : ∃ d, walk depth all = some d := by
  induction all generalizing depth with
  | nil => exact ⟨depth, rfl⟩
  | cons s rest ih =>
    simp only [List.mem_cons, not_or] at safe
    unfold walk
    rw [ite_eq_right (Ne.symm safe.1)]
    split
    · exact ih safe.2 depth
    · exact ih safe.2 (depth + 1)

/-- A file of a map package never leaves the folder of the maps: its path does not start at the root and no name in it
goes up. Nor can it name another drive, an address or a control character. -/
@[rule "B-BR-MAP-13"]
theorem a_package_never_leaves_its_folder (p : List Char) (h : safePath p = true) :
    (∃ depth, walk 0 (names p) = some depth) ∧ p.head? ≠ some '/' ∧ p.length ≤ 160 ∧
      ∀ c ∈ p, c ≠ '\\' ∧ c ≠ ':' ∧ c ≠ '%' ∧ c ≠ '\n' ∧ c.toNat < 128 := by
  simp only [safePath, Bool.and_eq_true, List.all_eq_true, bne_iff_ne, Bool.not_eq_true', decide_eq_true_eq] at h
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨size, chars⟩, _⟩, _⟩, _⟩, dots⟩, root⟩, _⟩, _⟩ := h
  refine ⟨walk_stays _ (fun up => ?_) 0, root, size.2, fun c hc => ?_⟩
  · rw [two_dots_are_seen p up] at dots; simp at dots
  · have known := chars c hc
    refine ⟨?_, ?_, ?_, ?_, ?_⟩
    all_goals try (intro is; subst is; revert known; decide)
    simp only [plain, Char.isAlphanum, Char.isAlpha, Char.isUpper, Char.isLower, Char.isDigit, Bool.or_eq_true,
      Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq, ge_iff_le, UInt32.le_iff_toNat_le] at known
    show c.val.toNat < 128
    have top : 'Z'.val.toNat = 90 ∧ 'z'.val.toNat = 122 ∧ '9'.val.toNat = 57 := by decide
    rcases known with (((((((up | low) | digit) | is) | is) | is) | is) | is)
    · omega
    · omega
    · omega
    all_goals subst is; decide

structure File where
  id : String
  path : String
  bytes : Int := 1

structure Manifest where
  files : List File
  needs : List String := []
  commercial : Bool := true
  offline : Bool := true
  redistribution : Bool := true

/-- `ParseNativeManifest`, for the files, what they need and the rights. -/
def Manifest.accepted (m : Manifest) : Bool :=
  decide (1 ≤ m.files.length ∧ m.files.length ≤ 200) &&
    m.files.all (fun f => safePath f.path.toList && decide (1 ≤ f.bytes ∧ f.bytes ≤ 4294967296)) &&
    decide (m.files.map File.id).Nodup && decide (m.files.map File.path).Nodup &&
    m.needs.all (fun need => (m.files.map File.id).contains need) && decide m.needs.Nodup &&
    m.commercial && m.offline && m.redistribution

/-- A map is activated only with everything that it needs in the same signed list, one file for each path, sizes below 4
GiB and the right to use, keep and hand on the data. -/
@[rule "B-BR-MAP-13" "B-BR-MAP-07"]
theorem a_map_is_complete_and_may_be_given (m : Manifest) (h : m.accepted = true) :
    (∀ need ∈ m.needs, ∃ f ∈ m.files, f.id = need) ∧ (m.files.map File.path).Nodup ∧ (m.files.map File.id).Nodup ∧
      (∀ f ∈ m.files, safePath f.path.toList = true ∧ 0 < f.bytes ∧ f.bytes ≤ 4294967296) ∧
      m.commercial = true ∧ m.offline = true ∧ m.redistribution = true := by
  simp only [Manifest.accepted, Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq, List.contains_iff_mem,
    List.mem_map] at h
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨_, files⟩, ids⟩, paths⟩, needs⟩, _⟩, commercial⟩, offline⟩, redistribution⟩ := h
  exact ⟨needs, paths, ids, fun f hf => ⟨(files f hf).1, by have := (files f hf).2; omega, (files f hf).2.2⟩,
    commercial, offline, redistribution⟩

/-! ### The pins that a phone reads -/

/-- A line of the complete overlay of one state. -/
structure Record where
  station : Bool := true
  directory : Bool := true
  fuel : Bool := true
  quality : String := "reviewed"
  lat : Bool := true
  lon : Bool := true

def tiers : List String := ["reviewed", "osm-mapped", "anp-reported", "address-point"]

/-- `writeMobilePins`, for one record. -/
def Record.isPin (r : Record) : Bool :=
  r.station && r.directory && r.fuel && r.lat && r.lon && tiers.contains r.quality

def pinKeys : List String := ["latitude_deg", "longitude_deg", "municipality_code", "name", "quality", "station_id"]

/-- The keys of each line that is written for the phone. -/
def pinLines (records : List Record) : List (List String) := (records.filter Record.isPin).map fun _ => pinKeys

/-- A record without a real point, or known only by its city, is never written as a pin, and no line has a price, a
company number or who contributed. -/
@[rule "B-BR-MAP-STATIC-01"]
theorem a_city_centre_is_never_a_pin (records : List Record) :
    (pinLines records).length ≤ records.length ∧
      (∀ r ∈ records.filter Record.isPin, r.quality ≠ "unknown" ∧ r.quality ≠ "city-centroid" ∧ r.lat = true ∧
        r.lon = true ∧ r.station = true) ∧
      ∀ line ∈ pinLines records, ∀ private_ ∈ ["cnpj", "prices", "amount_milli_brl", "account", "photo"],
        private_ ∉ line := by
  refine ⟨?_, ?_, ?_⟩
  · simp only [pinLines, List.length_map]; exact List.length_filter_le _ _
  · intro r hr
    have pin := (List.mem_filter.mp hr).2
    simp only [Record.isPin, Bool.and_eq_true] at pin
    obtain ⟨⟨⟨⟨⟨station, _⟩, _⟩, lat⟩, lon⟩, tier⟩ := pin
    refine ⟨?_, ?_, lat, lon, station⟩ <;> intro is <;> rw [is] at tier <;> simp [tiers] at tier
  · intro line hl
    simp only [pinLines, List.mem_map] at hl
    obtain ⟨_, _, rfl⟩ := hl
    decide

/-! ### Cases for the code -/

def Quality.code : Quality → String
  | reviewed => "reviewed" | osm => "osm-mapped" | unknown => "unknown" | city => "city-centroid"

def Spot.code : Spot → String
  | station => "station" | entrance => "entrance" | node => "osm_node" | centroid => "osm_centroid"
  | city => "city_centroid"

def Source.code : Source → String
  | anp => "ANP" | community => "COMMUNITY" | osm => "OSM" | ocm => "OCM"

def Product.code : Product → String
  | ethanol => "ETHANOL_HYDRATED" | regular => "GASOLINE_REGULAR" | additived => "GASOLINE_ADDITIVED"
  | premium => "GASOLINE_PREMIUM_GRADE" | s500 => "DIESEL_S500" | s10 => "DIESEL_S10" | cng => "CNG" | lpg => "LPG_P13"
  | electricity => "ELECTRICITY"

def Unit_.code : Unit_ → String
  | litre => "L" | cubicMetre => "M3" | cylinder => "KG_13" | kilowattHour => "KWH"

def opt {α : Type} [Lean.ToJson α] : Option α → Json
  | none => Json.null
  | some v => toJson v

def locationCases : Array Json :=
  let one (p : Place) (pin entrance : Bool) :=
    vector (Json.mkObj [("quality", p.quality.code), ("lat", opt p.lat), ("lon", opt p.lon),
      ("spot", opt (p.spot.map Spot.code)), ("entranceLat", opt p.entranceLat), ("entranceLon", opt p.entranceLon),
      ("pin", toJson pin), ("entrance", toJson entrance)]) (p.accepted pin entrance)
  let qualities := [Quality.reviewed, .osm, .unknown, .city]
  let spots := [none, some Spot.station, some .entrance, some .node, some .centroid, some .city]
  let points : List (Option Int × Option Int) :=
    [(some (-23), some (-46)), (none, none), (some (-23), none), (some (-90), some 180), (some 91, some 0)]
  let places := qualities.flatMap fun quality => spots.flatMap fun spot => points.flatMap fun (lat, lon) =>
    [true, false].map fun (pin : Bool) => one { quality, lat, lon, spot } pin false
  let edges := [(some 90, some (-180)), (some (-91), some 0), (some 0, some 181), (some 0, some (-181)),
      (none, some 0)].map fun (lat, lon) => one { quality := .reviewed, lat, lon, spot := some .station } true false
  let entrances := [(Quality.reviewed, some Spot.station), (.osm, some .node), (.city, some .city)].flatMap
    fun (quality, spot) => (points ++ [(some 90, some (-180)), (some 0, some 181), (none, some 0)]).flatMap
      fun (entranceLat, entranceLon) => [true, false].map fun (entrance : Bool) =>
        let p : Place := { quality, lat := some (-23), lon := some (-46), spot, entranceLat, entranceLon }
        one p (quality != Quality.city) entrance
  (places ++ edges ++ entrances).toArray

def priceCases : Array Json :=
  let one (source : Source) (station : Option Nat) (prices : List Price) (known : Bool) :=
    vector (Json.mkObj [("source", source.code), ("station", opt station), ("known", toJson known),
      ("prices", Json.arr (prices.toArray.map fun p => Json.mkObj [("source", p.source.code),
        ("station", toJson p.station), ("product", p.product.code), ("unit", p.unit.code), ("amount", toJson p.amount),
        ("first", opt p.first), ("last", opt p.last)]))]) (pricesAccepted source station prices known)
  let seen : Price := { source := .community }
  let survey : Price := { source := .anp, first := some 1, last := some 7 }
  let products := [Product.ethanol, .regular, .additived, .premium, .s500, .s10, .cng, .lpg, .electricity]
  let units := products.flatMap fun product => [Unit_.litre, .cubicMetre, .cylinder, .kilowattHour].map fun unit =>
    one .community (some 1) [{ seen with product, unit }] true
  let amounts := [-1, 0, 1, 999999, 1000000, 1000001].flatMap fun amount =>
    [one .community (some 1) [{ seen with amount }] true, one .anp (some 1) [{ survey with amount }] true]
  let periods := [Source.anp, .community, .osm, .ocm].flatMap fun source =>
    [(none, none), (some 1, some 7), (some 7, some 7), (some 8, some 7), (some 1, none), (none, some 7)].map
      fun (first, last) => one source (some 1) [{ source, first, last }] true
  let lists := [one .anp (some 1) [] false, one .anp (some 1) [] true, one .anp (some 1) [survey] false,
    one .anp none [] false, one .community none [] false, one .osm none [] false, one .osm (some 1) [] false,
    one .anp (some 1) [seen] true, one .community (some 1) [survey] true, one .anp (some 1) [survey, seen] true,
    one .anp (some 2) [survey] true, one .anp none [survey] true,
    one .anp (some 1) [survey, { survey with product := .premium }] true,
    one .anp (some 1) [survey, { survey with product := .additived }, survey] true,
    one .community (some 1) [seen, { seen with amount := 6000 }] true,
    one .community (some 1) [seen, { seen with product := .cng, unit := .cubicMetre }] true]
  (units ++ amounts ++ periods ++ lists).toArray

def publicationCases : Array Json :=
  let clock : Clock → String := fun | .missing => "" | .day => "2026-10-18" | .instant => "2026-10-18T12:00:00Z"
  let one (items : List Item) :=
    vector (Json.mkObj [("items", Json.arr (items.toArray.map fun i => Json.mkObj [("id", toJson i.id),
      ("source", i.source.code), ("rightsSource", i.rightsSource.code), ("license", i.license),
      ("attribution", toJson i.attribution), ("hash", toJson i.hash), ("observed", clock i.observed),
      ("published", clock i.published), ("fetched", clock i.fetched), ("live", toJson i.live)]))]) (published items)
  let base : Item := {}
  let sources := [Source.anp, .community, .osm, .ocm]
  let rights := sources.flatMap fun source => sources.map fun rightsSource => [{ base with source, rightsSource }]
  let licenses := ["", "admitted", "PENDING", "REVOKED", "MIT"].map fun license => [{ base with license }]
  let texts := [0, 1, 500, 501].map fun attribution => [{ base with attribution }]
  let clocks := [Clock.missing, .day, .instant].flatMap fun observed => [Clock.missing, .day, .instant].flatMap
    fun published => [Clock.missing, .day, .instant].map fun fetched => [{ base with observed, published, fetched }]
  let bad := [{ base with id := 2, license := "REVOKED" }, { base with id := 2, live := true },
    { base with id := 2, hash := false }, { base with id := 2, rightsSource := .osm }, base, { base with id := 2 }]
  let lists := bad.flatMap fun second =>
    [[second], [base, second], [second, base], [base, second, { base with id := 3 }]]
  ([[]] ++ rights ++ licenses ++ texts ++ clocks ++ lists).toArray.map one

def pathCases : Array Json :=
  let long (n : Nat) := String.ofList (List.replicate n 'a')
  let paths := ["", "a", "Brazil_Mato Grosso.mwm", "maps/2026/Brazil_Sao Paulo.mwm", " a", "a ", "a  b", "a b c", "/a",
    "a/", "/", "//", "a//b", ".", "..", "../a", "a/..", "a/../b", "a/..b", "a..b", "...", ".a", "a/.b/c", "./a", " /a",
    "a /b", "a/ b", "a/b c/d", "a\\b", "..\\a", "C:a", "C:/a", "a%2e", "a\nb", "a\n", "\ta", "a\u0000b", "a?b", "a*b",
    "maps/São Paulo.mwm", "a\u00a0b", "https:a", "a-b_c.d", "0", "-a", "_", long 160, long 161, long 159 ++ " ",
    long 158 ++ " a", long 159 ++ " a"]
  paths.toArray.map fun (p : String) => vector (Json.mkObj [("path", toJson p)]) (safePath p.toList)

def manifestCases : Array Json :=
  let one (m : Manifest) :=
    vector (Json.mkObj [("files", Json.arr (m.files.toArray.map fun f => Json.mkObj [("id", f.id), ("path", f.path),
      ("bytes", toJson f.bytes)])), ("needs", toJson m.needs), ("commercial", toJson m.commercial),
      ("offline", toJson m.offline), ("redistribution", toJson m.redistribution)]) m.accepted
  let a : File := ⟨"a", "a.mwm", 1⟩
  let b : File := ⟨"b", "b.mwm", 1⟩
  let many (n : Nat) : List File := (List.range n).map fun i => ⟨s!"p{i}", s!"p{i}.mwm", 1⟩
  let sizes := [-1, 0, 1, 4294967296, 4294967297].map fun bytes => (⟨[{ a with bytes }], [],
      true, true, true⟩ : Manifest)
  let needs := [[], ["a"], ["b"], ["a", "b"], ["b", "a"], ["a", "a"], ["c"], ["a", "c"], [""]].map
    fun needs => (⟨[a, b], needs, true, true, true⟩ : Manifest)
  let files := [[], [a], [a, a], [a, { b with id := "a" }], [a, { b with path := "a.mwm" }],
      [a, { b with path := "../b.mwm" }], [a, { b with path := "A.mwm" }], many 200, many 201].map
    fun files => (⟨files, [], true, true, true⟩ : Manifest)
  let rights := [true, false].flatMap fun commercial => [true, false].flatMap fun offline =>
    [true, false].map fun redistribution => (⟨[a, b], ["a"], commercial, offline, redistribution⟩ : Manifest)
  (sizes ++ needs ++ files ++ rights).toArray.map one

def pinCases : Array Json :=
  let one (records : List Record) :=
    vector (Json.mkObj [("records", Json.arr (records.toArray.map fun r => Json.mkObj [("station", toJson r.station),
      ("directory", toJson r.directory), ("fuel", toJson r.fuel), ("quality", r.quality), ("lat", toJson r.lat),
      ("lon", toJson r.lon)]))]) (toJson (pinLines records))
  let base : Record := {}
  let qualities := tiers ++ ["unknown", "city-centroid", "", "REVIEWED"]
  let single := qualities.flatMap fun quality => [true, false].flatMap fun lat => [true, false].map fun lon =>
    [{ base with quality, lat, lon }]
  let owners := [true, false].flatMap fun station => [true, false].flatMap fun directory => [true,
      false].map fun fuel =>
    [{ base with station, directory, fuel }]
  let lists := [[], [base, { base with quality := "city-centroid" }, { base with quality := "address-point" }]]
  (single ++ owners ++ lists).toArray.map one

def vectors : List Vectors :=
  [ ⟨"maps/location", ["B-BR-MAP-01"], locationCases⟩,
    ⟨"maps/prices", ["B-BR-MAP-02", "B-BR-MAP-03"], priceCases⟩,
    ⟨"maps/publication", ["B-BR-MAP-06", "B-BR-MAP-07"], publicationCases⟩,
    ⟨"maps/package-path", ["B-BR-MAP-13"], pathCases⟩,
    ⟨"maps/manifest", ["B-BR-MAP-07", "B-BR-MAP-13"], manifestCases⟩,
    ⟨"maps/phone-pins", ["B-BR-MAP-STATIC-01"], pinCases⟩ ]

end Abastevo.MapsPublication
