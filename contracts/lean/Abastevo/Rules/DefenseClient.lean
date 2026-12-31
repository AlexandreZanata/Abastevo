import Abastevo.Kernel.Contract

/-! Active defence: which addresses can be slowed down at all (`docs/security/active-defense.md`, DEF-06). -/

namespace Abastevo.DefenseClient

open Lean

structure Address where
  v6 : Bool
  value : Nat
  deriving DecidableEq, Repr

/-- A network: `value/bits`. The value may have bits after the mask, as an owner can write it. -/
structure Net where
  v6 : Bool
  value : Nat
  bits : Nat
  deriving DecidableEq, Repr

def width (v6 : Bool) : Nat := if v6 then 128 else 32

/-- The size of the part that the mask leaves open. -/
def Net.size (n : Net) : Nat := 2 ^ (width n.v6 - n.bits)
def Net.first (n : Net) : Nat := n.value / n.size * n.size

def Net.covers (n : Net) (a : Address) : Bool := n.v6 = a.v6 && a.value / n.size = n.value / n.size

def v4 (a b c d bits : Nat) : Net := ⟨false, ((a * 256 + b) * 256 + c) * 256 + d, bits⟩
/-- An IPv6 network by its first groups. -/
def v6 (groups : List Nat) (bits : Nat) : Net :=
  ⟨true, (groups ++ List.replicate (8 - groups.length) 0).foldl (fun n g => n * 65536 + g) 0, bits⟩

/-- Ours: loopback, private, link-local and the shared range of carriers. -/
def inside : List Net :=
  [ v4 0 0 0 0 8, v4 10 0 0 0 8, v4 100 64 0 0 10, v4 127 0 0 0 8, v4 169 254 0 0 16, v4 172 16 0 0 12,
    v4 192 168 0 0 16, v6 [] 127, v6 [0xfc00] 7, v6 [0xfe80] 10 ]

/-- The published proxies of the edge. -/
def edge : List Net :=
  [ v4 173 245 48 0 20, v4 103 21 244 0 22, v4 103 22 200 0 22, v4 103 31 4 0 22, v4 141 101 64 0 18,
    v4 108 162 192 0 18, v4 190 93 240 0 20, v4 188 114 96 0 20, v4 197 234 240 0 22, v4 198 41 128 0 17,
    v4 162 158 0 0 15, v4 104 16 0 0 13, v4 104 24 0 0 14, v4 172 64 0 0 13, v4 131 0 72 0 22, v6 [0x2400, 0xcb00] 32,
    v6 [0x2606, 0x4700] 32, v6 [0x2803, 0xf800] 32, v6 [0x2405, 0xb500] 32, v6 [0x2405, 0x8100] 32,
    v6 [0x2a06, 0x98c0] 29, v6 [0x2c0f, 0xf248] 32 ]

/-- Programs of other people that run at the edge: no proxy. -/
def workers : Net := v6 [0x2a06, 0x98c0, 0x3600] 48

/-- An IPv4 address written as IPv6 is the IPv4 address. -/
def plain (a : Address) : Address :=
  if a.v6 = true ∧ a.value / 2 ^ 32 = 0xffff then ⟨false, a.value % 2 ^ 32⟩ else a

/-- `ParseExemptions`: a wider network would switch the defence off for a whole country. -/
def accepted (n : Net) : Bool := decide (16 ≤ n.bits) && (!n.v6 || decide (32 ≤ n.bits))

/-- `Exemptions.Client`: one IPv4 address or one IPv6 /64, or nobody. -/
def client (listed : List Net) (a : Address) : Option Net :=
  let a := plain a
  if inside.any (·.covers a) ∨ listed.any (·.covers a) ∨ (edge.any (·.covers a) ∧ workers.covers a = false) then none
  else
    let bits := if a.v6 then 64 else 32
    some ⟨a.v6, a.value / 2 ^ (width a.v6 - bits) * 2 ^ (width a.v6 - bits), bits⟩

theorem covers_the_whole_range (n : Net) (a : Address) (same : n.v6 = a.v6) (from_ : n.first ≤ a.value)
    (to : a.value < n.first + n.size) : n.covers a = true := by
  have pos : 0 < n.size := Nat.two_pow_pos _
  have : a.value / n.size = n.value / n.size := by
    refine Nat.div_eq_of_lt_le from_ ?_
    rw [Nat.add_mul, Nat.one_mul]; exact to
  simp [Net.covers, same, this]

/-- Every address of a network that the owner listed, from the first to the last, has no client: nothing slows it. -/
@[rule "DEF-06"]
theorem a_listed_network_is_never_slowed (listed : List Net) (n : Net) (m : n ∈ listed) (a : Address)
    (v4 : a.v6 = false) (same : n.v6 = false) (from_ : n.first ≤ a.value) (to : a.value < n.first + n.size) :
    client listed a = none := by
  have : plain a = a := by simp [plain, v4]
  have covered := covers_the_whole_range n a (by rw [v4, same]) from_ to
  have : listed.any (·.covers a) = true := List.any_eq_true.mpr ⟨n, m, covered⟩
  simp [client, *]

/-- Loopback, private and shared addresses are never slowed, also when they are written as IPv6. -/
@[rule "DEF-06"]
theorem our_own_addresses_are_never_slowed (listed : List Net) (n : Net) (m : n ∈ inside) (x : Nat)
    (same : n.v6 = false) (from_ : n.first ≤ x) (to : x < n.first + n.size) (small : x < 2 ^ 32) :
    client listed ⟨false, x⟩ = none ∧ client listed ⟨true, 0xffff * 2 ^ 32 + x⟩ = none := by
  have one : plain ⟨false, x⟩ = ⟨false, x⟩ := by simp [plain]
  have two : plain ⟨true, 0xffff * 2 ^ 32 + x⟩ = ⟨false, x⟩ := by
    have a : (0xffff * 2 ^ 32 + x) / 2 ^ 32 = 0xffff := by omega
    have b : (0xffff * 2 ^ 32 + x) % 2 ^ 32 = x := by omega
    simp only [plain, a, b, and_self, ite_true]
  have covered : inside.any (·.covers ⟨false, x⟩) = true :=
    List.any_eq_true.mpr ⟨n, m, covers_the_whole_range n ⟨false, x⟩ same from_ to⟩
  constructor
  · simp only [client, one, covered, true_or, ite_true]
  · simp only [client, two, covered, true_or, ite_true]

/-- An address of the edge is nobody: when the real address of the visitors is lost, all of them have one of these. -/
@[rule "DEF-06"]
theorem the_edge_is_never_slowed (listed : List Net) (n : Net) (m : n ∈ edge) (a : Address) (not_mapped : plain a = a)
    (covered : n.covers a = true) (proxy : workers.covers a = false) : client listed a = none := by
  have : edge.any (·.covers a) = true := List.any_eq_true.mpr ⟨n, m, covered⟩
  simp [client, not_mapped, this, proxy]

/-- A measure is about one IPv4 address: who has another one is another client. -/
@[rule "DEF-04"]
theorem one_client_is_one_address (listed : List Net) (a b : Nat) (n : Net)
    (first : client listed ⟨false, a⟩ = some n) (second : client listed ⟨false, b⟩ = some n) : a = b := by
  have get (x : Nat) (h : client listed ⟨false, x⟩ = some n) : n.value = x := by
    unfold client at h
    simp only [plain, Bool.false_eq_true, false_and, ite_false] at h
    split at h
    · cases h
    · injection h with h
      rw [← h]
      simp [width]
  rw [← get a first, ← get b second]

/-- In IPv6 it is one /64, what one home or phone receives, and nobody outside it. -/
@[rule "DEF-04"]
theorem one_client_is_one_home_network (listed : List Net) (a b : Nat) (n : Net)
    (first : client listed ⟨true, a⟩ = some n) (second : client listed ⟨true, b⟩ = some n) (six : n.v6 = true) :
    a / 2 ^ 64 = b / 2 ^ 64 := by
  have get (x : Nat) (h : client listed ⟨true, x⟩ = some n) : n.value = x / 2 ^ 64 * 2 ^ 64 := by
    unfold client at h
    simp only at h
    split at h
    · cases h
    · injection h with h
      by_cases mapped : x / 2 ^ 32 = 0xffff
      · rw [← h] at six
        simp [plain, mapped] at six
      · rw [← h]
        have : plain ⟨true, x⟩ = ⟨true, x⟩ := by simp [plain, mapped]
        simp only [this, ite_true, width]
  have := (get a first).symm.trans (get b second)
  omega

/-- An exemption is never a country: at most 65536 IPv4 addresses. -/
@[rule "DEF-06"]
theorem an_exemption_is_a_small_network (n : Net) (ok : accepted n = true) (four : n.v6 = false) :
    n.size ≤ 65536 := by
  have : 16 ≤ n.bits := by simp [accepted, four] at ok; exact ok
  have : width n.v6 - n.bits ≤ 16 := by simp [width, four]; omega
  exact Nat.pow_le_pow_right (by omega) this

/-! ### Cases for the code: the first and the last address of each network, and their neighbours outside -/

def hex (digits n : Nat) : String :=
  let d := Nat.toDigits 16 n
  String.ofList (List.replicate (digits - d.length) '0' ++ d)

def dotted (n : Nat) : String :=
  s!"{n / 2 ^ 24 % 256}.{n / 2 ^ 16 % 256}.{n / 2 ^ 8 % 256}.{n % 256}"

def groups (n : Nat) : String :=
  ":".intercalate ((List.range 8).map fun i => hex 1 (n / 2 ^ (16 * (7 - i)) % 65536))

def Address.text (a : Address) : String := if a.v6 then groups a.value else dotted a.value
def Net.text (n : Net) : String := Address.text ⟨n.v6, n.value⟩ ++ "/" ++ toString n.bits

/-- The bytes of the client in hexadecimal, so that no way of writing IPv6 matters. -/
def result (listed : List Net) (a : Address) : String :=
  if listed.all accepted then
    match client listed a with
    | none => ""
    | some n => hex (if n.v6 then 32 else 8) n.value ++ "/" ++ toString n.bits
  else "refused"

def around (n : Net) : List Address :=
  let first := n.first
  ([(first : Int) - 1, first, first + n.size / 2, first + n.size - 1, first + n.size].filter fun x =>
    decide (0 ≤ x) && decide (x < 2 ^ width n.v6)).map fun x => ⟨n.v6, x.toNat⟩

def cases : Array Json :=
  let case_ (listed : List Net) (a : Address) : Json :=
    vector (Json.mkObj [("address", a.text), ("listed", .arr (listed.map fun n => Json.str n.text).toArray)])
      (result listed a)
  let owner := [v4 203 0 113 77 28, v4 198 51 100 9 32, v6 [0x2001, 0xdb8, 5, 7, 9] 48,
    v6 [0x2001, 0xdb8, 9, 9, 0, 0, 0, 5] 128]
  let some_ : Address := ⟨false, (v4 203 0 113 5 32).value⟩
  let mapped (n : Net) : Address := ⟨true, 0xffff * 2 ^ 32 + n.value⟩
  (((inside ++ edge ++ [workers]).flatMap fun n => (around n).map (case_ [])) ++
    (owner.flatMap fun n => (around n).map (case_ owner)) ++
    ([v4 10 1 2 3 32, v4 203 0 113 5 32, v4 203 0 113 70 32, v4 104 16 0 1 32].map fun n => case_ owner (mapped n)) ++
    [case_ [v4 203 0 0 0 16] some_, case_ [v4 203 0 0 0 15] some_, case_ [v4 0 0 0 0 0] some_,
      case_ [v6 [0x2001, 0xdb8] 32] some_, case_ [v6 [0x2001, 0xdb8] 31] some_, case_ [v6 [0x2001] 16] some_]).toArray

def vectors : List Vectors := [⟨"defense/client", ["DEF-04", "DEF-06"], cases⟩]

end Abastevo.DefenseClient
