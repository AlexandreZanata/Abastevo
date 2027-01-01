import Abastevo.Kernel.Contract

/-! Backoffice: what stands between a request and an administrative command
(`docs/product/admin-tiers.md` §2 and `docs/product/backoffice.md` §2). -/

namespace Abastevo.BackofficeDoor

open Lean

/-- An IPv4 network: its first address and how many bits are fixed. -/
structure Network where
  first : Nat
  bits : Nat

def Network.has (n : Network) (address : Nat) : Bool := address / 2 ^ (32 - n.bits) = n.first / 2 ^ (32 - n.bits)

/-- Who holds the cookie. An owner session remembers the fingerprint of the key that opened it. -/
inductive Who
  | nobody
  /-- The table does not know the session, or it ended. -/
  | refused
  | unavailable
  | owner (key : Nat)
  | employee (blocks : Bool)
  deriving DecidableEq, Repr

/-- Three commands: the own session, one that asks for a power and one that is the owner's only. -/
inductive Command | logout | block | revokeAll
  deriving DecidableEq, Repr

inductive Body | fine (reason : Nat) | malformed | tooLarge
  deriving DecidableEq, Repr

structure Request where
  /-- `ANPFUEL_ADMIN_ALLOWED_CIDRS`; empty is a server without a fence. -/
  networks : List Network
  /-- The fingerprints of the configured keys: one, or two during a rotation. -/
  keys : List Nat
  /-- `none` is an address that the server could not resolve. -/
  client : Option Nat
  who : Who
  command : Command
  origin : Bool
  csrf : Bool
  key : Bool
  body : Body

inductive Answer | hidden | denied | unavailable | forbidden | csrf | invalid | tooLarge | done
  deriving DecidableEq, Repr

namespace Answer
def status : Answer → Nat
  | hidden => 404 | denied => 401 | unavailable => 503 | forbidden => 403 | csrf => 403 | invalid => 400
  | tooLarge => 413 | done => 204
def code : Answer → String
  | hidden => "" | denied => "admin.denied" | unavailable => "admin.unavailable" | forbidden => "admin.forbidden"
  | csrf => "admin.csrf" | invalid => "admin.invalid" | tooLarge => "admin.too-large" | done => ""
end Answer

/-- `Handler.fence`. -/
def inside (networks : List Network) (client : Option Nat) : Bool :=
  networks.isEmpty || client.any fun address => networks.any (·.has address)

/-- `domain.Allowed` for these three commands. -/
def may : Who → Command → Bool
  | .owner _, _ => true
  | .employee _, .logout => true
  | .employee blocks, .block => blocks
  | _, _ => false

/-- `Handler.RequireSession`: nothing when the person may go on. -/
def session (keys : List Nat) (who : Who) (command : Command) : Option Answer :=
  match who with
  | .nobody | .refused => some .denied
  | .unavailable => some .unavailable
  | .owner key => if keys.contains key then none else some .denied
  | .employee blocks => if may (.employee blocks) command then none else some .forbidden

/-- `Handler.PrepareMutation` and `Handler.mutate`. -/
def prepare (r : Request) : Answer :=
  if r.origin = false then .csrf
  else if r.csrf = false then .csrf
  else if r.key = false then .invalid
  else match r.body with
    | .malformed => .invalid
    | .tooLarge => .tooLarge
    | .fine reason =>
      if r.client = none then .invalid
      else if 10 ≤ reason ∧ reason ≤ 500 then .done else .invalid

/-- The whole way in, in the order of the code. `done` is the only answer that runs the command. -/
def answer (r : Request) : Answer :=
  if inside r.networks r.client = false then .hidden
  else (session r.keys r.who r.command).getD (prepare r)

theorem done_passed_every_check (r : Request) (h : answer r = .done) :
    inside r.networks r.client = true ∧ session r.keys r.who r.command = none ∧ prepare r = .done := by
  unfold answer at h
  split at h
  · cases h
  · rename_i a
    cases s : session r.keys r.who r.command with
    | none => rw [s] at h; exact ⟨by simpa using a, rfl, h⟩
    | some x =>
      rw [s] at h
      simp only [Option.getD_some] at h
      subst h
      unfold session at s
      split at s <;> (try split at s) <;> simp at s

/-- Outside the networks everything is a plain 404: the owner with a good session and a good
command reads the same answer as a stranger, so nobody learns that the area exists. -/
@[rule "ADM-08"]
theorem outside_the_networks_nobody_learns_anything (r : Request) (fence : r.networks ≠ [])
    (out : ∀ address, r.client = some address → ∀ n ∈ r.networks, n.has address = false) : answer r = .hidden := by
  have : inside r.networks r.client = false := by
    unfold inside
    have some_ : r.networks.isEmpty = false := by simpa using fence
    rw [some_, Bool.false_or]
    cases c : r.client with
    | none => rfl
    | some address =>
      simp only [Option.any_some, List.any_eq_false]
      intro n m; rw [out address c n m]; decide
  simp [answer, this]

/-- No command runs without the origin of the panel and the token of the session, for the owner too. -/
@[rule "ADM-06"]
theorem nothing_runs_from_another_site (r : Request) (h : answer r = .done) : r.origin = true ∧ r.csrf = true := by
  have ⟨_, _, p⟩ := done_passed_every_check r h
  unfold prepare at p
  split at p; · cases p
  split at p; · cases p
  rename_i a b
  exact ⟨by simpa using a, by simpa using b⟩

/-- Every command that ran had an idempotency key and a reason of 10 to 500 characters. -/
@[rule "ADM-12"]
theorem every_command_has_a_key_and_a_reason (r : Request) (h : answer r = .done) :
    r.key = true ∧ ∃ reason, r.body = .fine reason ∧ 10 ≤ reason ∧ reason ≤ 500 := by
  have ⟨_, _, p⟩ := done_passed_every_check r h
  unfold prepare at p
  split at p; · cases p
  split at p; · cases p
  split at p; · cases p
  rename_i k
  refine ⟨by simpa using k, ?_⟩
  split at p
  · cases p
  · cases p
  · rename_i reason e
    split at p; · cases p
    split at p
    · rename_i size; exact ⟨reason, e, size⟩
    · cases p

/-- Taking a key out of the configuration ends every session that it opened, on the next request. -/
@[rule "ADM-07"]
theorem a_key_that_left_ends_its_sessions (r : Request) (key : Nat) (who : r.who = .owner key)
    (left : key ∉ r.keys) : answer r = .hidden ∨ answer r = .denied := by
  unfold answer
  split
  · exact .inl rfl
  · right; rw [who]; simp [session, left]

/-- During a rotation the sessions of both keys work, whichever comes first. -/
@[rule "ADM-07"]
theorem both_keys_work_during_a_rotation (current next key : Nat) (command : Command)
    (one : key = current ∨ key = next) :
    session [current, next] (.owner key) command = none ∧ session [next, current] (.owner key) command = none := by
  rcases one with e | e <;> subst e <;> simp [session]

/-- A refused permission says the same whatever was sent: the target, the reason and the other
checks do not change the answer, and nothing ran. -/
@[rule "BO-04"]
theorem a_refused_permission_says_nothing_about_the_request (r : Request) (blocks : Bool)
    (who : r.who = .employee blocks) (no : may (.employee blocks) r.command = false)
    (in_ : inside r.networks r.client = true) : answer r = .forbidden := by
  simp [answer, in_, session, who, no]

/-- An employee who is let through holds the power, and never reaches what is the owner's only. -/
@[rule "BO-04"]
theorem an_employee_runs_only_what_the_role_opens (r : Request) (blocks : Bool) (who : r.who = .employee blocks)
    (h : answer r = .done) : r.command = .logout ∨ (r.command = .block ∧ blocks = true) := by
  have ⟨_, s, _⟩ := done_passed_every_check r h
  rw [who] at s
  cases c : r.command <;> cases blocks <;> simp_all [session, may]

/-! ### Cases for the code -/

def ip (a b c d : Nat) : Nat := ((a * 256 + b) * 256 + c) * 256 + d

def dotted (address : Nat) : String :=
  s!"{address / 16777216}.{address / 65536 % 256}.{address / 256 % 256}.{address % 256}"

def base : Request :=
  { networks := [⟨ip 198 51 100 0, 24⟩], keys := [1], client := some (ip 198 51 100 10), who := .owner 1,
    command := .revokeAll, origin := true, csrf := true, key := true, body := .fine 10 }

def fence (networks : List Network) (r : Request) : Request := { r with networks := networks }

/-- Each case changes two things, so the order of the checks is held as well. -/
def changes : List (Request → Request) :=
  [ id, ({ · with client := some (ip 198 51 101 0) }), ({ · with client := some (ip 198 51 100 255) }),
    ({ · with client := none }), fence [], fence [⟨ip 203 0 113 7, 32⟩, ⟨ip 198 51 100 8, 30⟩],
    ({ · with who := .nobody }), ({ · with who := .refused }), ({ · with who := .unavailable }),
    ({ · with who := .employee false }), ({ · with who := .employee true, command := .block }),
    ({ · with who := .employee false, command := .block }), ({ · with who := .owner 2 }), ({ · with keys := [2, 1] }),
    ({ · with command := .logout }), ({ · with origin := false }), ({ · with csrf := false }),
    ({ · with key := false }), ({ · with body := .malformed }), ({ · with body := .tooLarge }) ]

def reasons : List (Request → Request) := [0, 9, 11, 500, 501].map fun n r => { r with body := .fine n }

def requestJson (r : Request) : Json :=
  let (kind, held, key) : String × Nat × Nat := match r.who with
    | .nobody => ("nobody", 0, 0) | .refused => ("refused", 0, 0) | .unavailable => ("unavailable", 0, 0)
    | .owner key => ("owner", 0, key) | .employee blocks => ("employee", if blocks then 1 else 0, 0)
  let (body, reason) : String × Nat := match r.body with
    | .fine n => ("fine", n) | .malformed => ("malformed", 0) | .tooLarge => ("too-large", 0)
  Json.mkObj
    [("networks", toJson (r.networks.map fun n => s!"{dotted n.first}/{n.bits}")), ("keys", toJson r.keys),
      ("client", (r.client.map dotted).getD ""), ("who", kind), ("blocks", decide (held = 1)), ("fingerprint", key),
      ("command", match r.command with | .logout => "logout" | .block => "block" | .revokeAll => "revoke-all"),
      ("origin", r.origin), ("csrf", r.csrf), ("key", r.key), ("body", body), ("reason", reason)]

def cases_ : Array Json :=
  let one (r : Request) : Json :=
    let a := answer r
    vector (requestJson r) (Json.mkObj [("status", a.status), ("code", a.code), ("ran", decide (a = .done))])
  let pairs := (changes.zipIdx).flatMap fun (first, i) =>
    (changes.zipIdx.filter fun p => i ≤ p.2).map fun (second, _) => one (second (first base))
  let long := reasons.flatMap fun reason => [id, ({ · with who := .employee true, command := .block })].map fun other =>
    one (reason (other base))
  (pairs ++ long).toArray

def vectors : List Vectors :=
  [ ⟨"backoffice/door", ["ADM-06", "ADM-07", "ADM-08", "ADM-12", "BO-04"], cases_⟩ ]

end Abastevo.BackofficeDoor
