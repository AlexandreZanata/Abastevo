import Abastevo.Rules.MapsPublication

/-! Private places and trips on the phone (`docs/product/map/favorites-and-trips.md`, B-BR-MAP25-02 and 04): the text of
a coordinate in a file, and which document of a KMZ is read. What an archive holds is modelled by its names; the sizes
and the XML have their own tests. -/

namespace Abastevo.MapsSaved

open Lean (Json toJson)
open Abastevo.MapsPublication (has names walk walk_stays)

/-! ### A coordinate -/

/-- Degrees as they are written: a sign, the whole part and the digits after the point. -/
structure Degrees where
  negative : Bool := false
  whole : Nat
  digits : List Nat := []

def Degrees.scaled (d : Degrees) : Nat := d.digits.foldl (fun n digit => n * 10 + digit) d.whole

/-- `GeoPoint.parse`, for one axis. Micro-degrees, half up. `limit` is 90 or 180 degrees. -/
def Degrees.micro (d : Degrees) (limit : Nat) : Option Int :=
  if 1000 ≤ d.whole ∨ 18 < d.digits.length then none
  else
    let size := (2 * d.scaled * 1000000 + 10 ^ d.digits.length) / (2 * 10 ^ d.digits.length)
    if limit * 1000000 < size then none else some (if d.negative then -(size : Int) else size)

/-- A stored coordinate is on the globe, on the side that was written, and at most half a micro-degree (six
centimetres) from the text. Every text on the globe with up to eighteen decimals is accepted and a longer one is
refused, so nothing is moved to the edge or cut in silence. -/
@[rule "B-BR-MAP25-02"]
theorem a_coordinate_is_exact_or_refused (d : Degrees) (limit : Nat) :
    (∀ m, d.micro limit = some m → ∃ size : Nat, m = (if d.negative then -(size : Int) else size) ∧
      size ≤ limit * 1000000 ∧ 2 * (size * 10 ^ d.digits.length) ≤ 2 * (d.scaled * 1000000) + 10 ^ d.digits.length ∧
      2 * (d.scaled * 1000000) < 2 * (size * 10 ^ d.digits.length) + 10 ^ d.digits.length + 1) ∧
    (d.whole < 1000 → d.digits.length ≤ 18 → d.scaled ≤ limit * 10 ^ d.digits.length → (d.micro limit).isSome) ∧
    (18 < d.digits.length → d.micro limit = none) := by
  have positive : 0 < 10 ^ d.digits.length := Nat.pow_pos (by decide)
  unfold Degrees.micro
  generalize 10 ^ d.digits.length = unit at *
  generalize d.scaled = value at *
  have low := Nat.div_mul_le_self (2 * value * 1000000 + unit) (2 * unit)
  have high := Nat.lt_div_mul_add (a := 2 * value * 1000000 + unit) (b := 2 * unit) (by omega)
  have turn : (2 * value * 1000000 + unit) / (2 * unit) * (2 * unit) =
      2 * ((2 * value * 1000000 + unit) / (2 * unit) * unit) := by
    rw [Nat.mul_left_comm]
  rw [turn] at low high
  refine ⟨fun m h => ?_, fun whole short inside => ?_, fun long => ite_eq_left (.inr long)⟩
  · split at h
    · cases h
    · simp only at h
      split at h
      · cases h
      · rename_i fits
        simp only [Option.some.injEq] at h
        exact ⟨_, h.symm, by omega, by omega, by omega⟩
  · rw [ite_eq_right (by omega)]
    have most : (2 * value * 1000000 + unit) / (2 * unit) ≤ limit * 1000000 := by
      apply Nat.le_of_lt_succ
      apply (Nat.div_lt_iff_lt_mul (by omega)).mpr
      have : value * 1000000 ≤ limit * unit * 1000000 := Nat.mul_le_mul_right _ inside
      have same : (limit * 1000000).succ * (2 * unit) = 2 * (limit * unit * 1000000) + 2 * unit := by
        rw [Nat.succ_mul, Nat.mul_right_comm limit unit 1000000, Nat.mul_left_comm]
      omega
    simp only
    rw [ite_eq_right (by omega)]
    rfl

/-! ### The document of a KMZ -/

def lower (name : List Char) : List Char := name.map Char.toLower

def ends (suffix : String) (name : List Char) : Bool := suffix.toList.isSuffixOf (lower name)

/-- A name that could leave a folder or name a drive. -/
def outside (name : List Char) : Bool :=
  name.isEmpty || name.head? == some '/' || name.contains '\\' || name.contains ':' || (names name).contains ['.', '.']

def nested (name : List Char) : Bool := [".kmz", ".zip", ".jar", ".gz"].any (ends · name)

def root (name : List Char) : Bool := !name.contains '/' && ends ".kml" name

def isDoc (name : List Char) : Bool := lower name == "doc.kml".toList

/-- What was chosen until now: its position and whether it is `doc.kml`. -/
abbrev Chosen := Option (Nat × Bool)

def choose (at_ : Nat) (name : List Char) (chosen : Chosen) : Chosen :=
  if root name && (chosen.isNone || isDoc name && !(chosen.map (·.2)).getD false) then some (at_, isDoc name)
  else chosen

/-- `KmzReader.readKml`, for the names of the archive in their order. The answer is the position of the document. -/
def read (at_ : Nat) (chosen : Chosen) : List (List Char) → Except String Nat
  | [] => match chosen with
    | none => .error "archive-no-kml"
    | some (position, _) => .ok position
  | name :: rest =>
    if 64 ≤ at_ then .error "archive-too-many-entries"
    else if outside name then .error "archive-name-refused"
    else if nested name then .error "archive-nested-refused"
    else read (at_ + 1) (choose at_ name chosen) rest

theorem read_checks {all : List (List Char)} {at_ : Nat} {chosen : Chosen} {i : Nat}
    (h : read at_ chosen all = .ok i) :
    (all = [] ∨ at_ + all.length ≤ 64) ∧ ∀ name ∈ all, outside name = false ∧ nested name = false := by
  induction all generalizing at_ chosen with
  | nil => simp
  | cons name rest ih =>
    unfold read at h
    split at h
    · cases h
    · split at h
      · cases h
      · split at h
        · cases h
        · rename_i room inside single
          obtain ⟨size, each⟩ := ih h
          refine ⟨.inr ?_, ?_⟩
          · rcases size with rfl | size
            · simp only [List.length_cons, List.length_nil]; omega
            · simp only [List.length_cons]; omega
          · intro other member
            rcases List.mem_cons.mp member with rfl | member
            · exact ⟨by simpa using inside, by simpa using single⟩
            · exact each other member

/-- What was chosen is a document of the root, and it is `doc.kml` as soon as one was seen. -/
def Right (seen : List (List Char)) (chosen : Chosen) : Prop :=
  (∀ i doc, chosen = some (i, doc) → ∃ name, seen[i]? = some name ∧ root name = true ∧ isDoc name = doc) ∧
    (∀ name ∈ seen, root name = true → ∃ i doc, chosen = some (i, doc) ∧ (isDoc name = true → doc = true))

theorem choose_right {seen : List (List Char)} {chosen : Chosen} (name : List Char) (h : Right seen chosen) :
    Right (seen ++ [name]) (choose seen.length name chosen) := by
  obtain ⟨real, best⟩ := h
  have older (i : Nat) (x : List Char) (hx : seen[i]? = some x) : (seen ++ [name])[i]? = some x := by
    have small : i < seen.length := (List.getElem?_eq_some_iff.mp hx).1
    rw [List.getElem?_append_left small]; exact hx
  unfold choose
  split
  · rename_i take
    simp only [Bool.and_eq_true] at take
    refine ⟨?_, ?_⟩
    · intro i doc same
      simp only [Option.some.injEq, Prod.mk.injEq] at same
      obtain ⟨rfl, rfl⟩ := same
      exact ⟨name, by simp, take.1, rfl⟩
    · intro other member is
      refine ⟨_, _, rfl, fun doc => ?_⟩
      rcases List.mem_append.mp member with old | new
      · obtain ⟨i, d, had, good⟩ := best other old is
        have was := good doc
        subst was
        have := take.2
        rw [had] at this
        simp at this
      · simp only [List.mem_singleton] at new; rw [← new]; exact doc
  · rename_i keep
    refine ⟨?_, ?_⟩
    · intro i doc same
      obtain ⟨x, hx, good⟩ := real i doc same
      exact ⟨x, older i x hx, good⟩
    · intro other member is
      rcases List.mem_append.mp member with old | new
      · exact best other old is
      · simp only [List.mem_singleton] at new
        rw [new] at is ⊢
        cases had : chosen with
        | none => simp [is, had] at keep
        | some pair =>
          obtain ⟨i, d⟩ := pair
          refine ⟨i, d, rfl, fun doc => ?_⟩
          simpa [is, had, doc] using keep

theorem read_right {all seen : List (List Char)} {chosen : Chosen} {i : Nat} (right : Right seen chosen)
    (h : read seen.length chosen all = .ok i) :
    ∃ name, (seen ++ all)[i]? = some name ∧ root name = true ∧
      ((∃ other ∈ seen ++ all, root other = true ∧ isDoc other = true) → isDoc name = true) := by
  induction all generalizing seen chosen with
  | nil =>
    unfold read at h
    split at h
    · cases h
    · rename_i position doc
      simp only [Except.ok.injEq] at h
      subst h
      obtain ⟨name, found, is, same⟩ := right.1 _ _ rfl
      refine ⟨name, by simpa using found, is, fun ⟨other, member, rooted, isdoc⟩ => ?_⟩
      obtain ⟨_, _, chosen_, good⟩ := right.2 other (by simpa using member) rooted
      simp only [Option.some.injEq, Prod.mk.injEq] at chosen_
      rw [same, chosen_.2]; exact good isdoc
  | cons name rest ih =>
    unfold read at h
    split at h
    · cases h
    · split at h
      · cases h
      · split at h
        · cases h
        · have next := ih (choose_right name right) (by simpa using h)
          simpa using next

/-- A shared archive is read only when it has at most sixty-four entries, none of them is another archive and none has a
name that goes up, starts at the root, uses a backslash or names a drive. The document that is read is one of the root,
and it is `doc.kml` whenever the archive has one there. -/
@[rule "B-BR-MAP25-04"]
theorem a_shared_archive_stays_in_its_place (all : List (List Char)) (i : Nat) (h : read 0 none all = .ok i) :
    all.length ≤ 64 ∧
      (∀ name ∈ all, (∃ depth, walk 0 (names name) = some depth) ∧ name.head? ≠ some '/' ∧ '\\' ∉ name ∧ ':' ∉ name ∧
        nested name = false) ∧
      ∃ name, all[i]? = some name ∧ '/' ∉ name ∧ ends ".kml" name = true ∧
        ((∃ other ∈ all, root other = true ∧ isDoc other = true) → isDoc name = true) := by
  obtain ⟨size, each⟩ := read_checks h
  refine ⟨?_, ?_, ?_⟩
  · rcases size with rfl | size
    · simp
    · omega
  · intro name member
    obtain ⟨inside, single⟩ := each name member
    simp only [outside, Bool.or_eq_false_iff] at inside
    obtain ⟨⟨⟨⟨_, slash⟩, back⟩, drive⟩, up⟩ := inside
    refine ⟨walk_stays _ (fun is => ?_) 0, by simpa using slash, by simpa using back, by simpa using drive, single⟩
    rw [List.contains_iff_mem.mpr is] at up; cases up
  · have start : Right [] none := ⟨by simp, by simp⟩
    obtain ⟨name, found, is, best⟩ := read_right (seen := []) start h
    simp only [root, Bool.and_eq_true, Bool.not_eq_true'] at is
    exact ⟨name, by simpa using found, by simpa using is.1, is.2, by simpa using best⟩

/-! ### Cases for the code -/

def coordinateCases : Array Json :=
  let one (d : Degrees) :=
    let text := (if d.negative then "-" else "") ++ toString d.whole ++
      (if d.digits.isEmpty then "" else "." ++ String.join (d.digits.map toString))
    vector (Json.mkObj [("text", text)])
      (Json.mkObj [("lat", MapsPublication.opt (d.micro 90)), ("lon", MapsPublication.opt (d.micro 180))])
  let zeros (n : Nat) := List.replicate n 0
  let wholes := [0, 1, 25, 89, 90, 91, 179, 180, 181, 999, 1000]
  let tails := [[], [5], [4, 2, 9, 5], zeros 5 ++ [1], zeros 6 ++ [4], zeros 6 ++ [5], zeros 5 ++ [1, 5],
    zeros 6 ++ [4, 9, 9], [9, 9, 9, 9, 9, 9, 5], [9, 9, 9, 9, 9, 9, 4, 9, 9], zeros 17 ++ [1], zeros 18 ++ [1],
    [1, 2, 3, 4, 5, 6, 7, 8, 9, 0]]
  ([false, true].flatMap fun negative => wholes.flatMap fun whole => tails.map fun digits =>
    one { negative, whole, digits }).toArray

def archiveCases : Array Json :=
  let one (all : List String) :=
    vector (Json.mkObj [("names", toJson all)]) (match read 0 none (all.map String.toList) with
      | .ok i => Json.mkObj [("read", toJson i)]
      | .error reason => Json.mkObj [("refused", reason)])
  let single := ["doc.kml", "DOC.KML", "a.kml", "a.KML", "a.txt", ".kml", "kml", "sub/doc.kml", "sub/", "/doc.kml",
    "../doc.kml", "a/../doc.kml", "..", "a..kml", "..a.kml", "...", "a\\doc.kml", "\\doc.kml", "C:doc.kml", "a:b.kml",
    "a.kmz", "a.zip", "a.JAR", "a.gz", "a.gzip", "sub/a.Kmz", "zip", ".zip", "./doc.kml", "a//b.kml", "doc.kml/"]
  let pairs := single.map fun name => [name, "z.kml"]
  let orders := [["a.kml", "doc.kml", "b.kml"], ["doc.kml", "a.kml"], ["a.kml", "b.kml"], ["b.kml", "a.kml"],
    ["sub/doc.kml", "a.kml"], ["a.kml", "sub/doc.kml"], ["doc.kml", "Doc.kml"], ["a.kml", "Doc.kml", "doc.kml"],
    ["a.png", "files/", "files/b.png", "doc.kml"], ["a.txt", "b.txt"], ["a.kml", "b.kmz"], ["b.kmz", "../a.kml"],
    ["../a.kml", "b.kmz"]]
  let many (n : Nat) := (List.range n).map fun i => s!"f{i}.png"
  let sizes := [["a.kml"] ++ many 62, ["a.kml"] ++ many 63, ["a.kml"] ++ many 64, many 63 ++ ["a.kml"],
    many 64 ++ ["a.kml"], many 64 ++ ["../a.kml"], many 63 ++ ["../a.kml"], many 65]
  ([[]] ++ single.map ([·]) ++ pairs ++ orders ++ sizes).toArray.map one

def vectors : List Vectors :=
  [ ⟨"maps/saved-coordinate", ["B-BR-MAP25-02"], coordinateCases⟩,
    ⟨"maps/shared-archive", ["B-BR-MAP25-04"], archiveCases⟩ ]

end Abastevo.MapsSaved
