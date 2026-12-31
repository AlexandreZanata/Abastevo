import Abastevo.Rules.Emp6Fleet
import Abastevo.Rules.Access
import Abastevo.Rules.AccessExpiry

/-! What the company panel offers and what the server shows it (`docs/enterprise/contract.md`, B-BR-EMP-655, 659, 672
and 681), and what the migration job may run (B-BR-EMP-671). -/

namespace Abastevo.Emp6Panel

open Lean AccessCatalog Access

/-! ### The commands that the panel shows (`ContextHints`) -/

/-- What a command is about: the whole company, the role that is given, the member, or the company as a fleet. -/
inductive Facts | company | givesRole | self | fleet
  deriving DecidableEq, Repr

def Facts.record (member : Nat) : Facts → Record
  | .company => {}
  | .givesRole => { givenRole := some .admin }
  | .self => { assignee := member }
  | .fleet => { fleetSide := some true }

structure Command where
  permission : String
  /-- The command changes something and its hint waits for a fresh sign-in. -/
  fresh : Bool
  facts : Facts := .company
  deriving DecidableEq, Repr

def commands : List Command :=
  [⟨"idn.employee.read", false, .company⟩] ++
  ["idn.employee.manage", "idn.invitation.manage", "subs.plan.manage", "find.finding.resolve", "org.group.manage",
    "org.lifecycle.manage", "org.ownership.transfer", "fleet.asset.manage", "fleet.asset.assign",
    "fleet.reservation.manage", "meter.reading.correct"].map (⟨·, true, .company⟩) ++
  [⟨"auth.role.assign", true, .givesRole⟩] ++
  ["auth.delegation.manage", "idn.membership.manage", "rpt.export.run", "import.batch.run",
    "fin.period.reopen"].map (⟨·, true, .company⟩) ++
  ["doc.document.view_content", "subs.plan.read", "data.usage.read", "fleet.asset.read", "kpi.dashboard.read",
    "find.finding.read", "audit.event.read", "maint.plan.manage", "maint.workorder.manage",
    "fiscal.ledger.manage", "fiscal.ledger.read", "fiscal.document.read", "fiscal.document.approve",
    "fiscal.document.export", "stock.tank.manage",
    "stock.movement.record", "gps.location.read_live", "gps.track.read", "gps.geofence.manage", "route.plan.manage",
    "org.structure.manage", "org.legal_entity.manage", "org.settings.manage", "trip.mission.manage",
    "trip.trip.review", "fuel.fueling.review", "exp.expense.review", "check.template.manage", "check.incident.manage",
    "trip.trip.read", "fuel.fueling.read", "integ.connection.manage", "budg.budget.manage", "fleet.supplier.manage",
    "fin.period.close", "fin.payment.record", "maint.workorder.review", "back.support.approve",
    "trip.trip.close_for_other", "org.settings.read"].map (⟨·, false, .company⟩) ++
  [⟨"exp.expense.read", false, .self⟩, ⟨"agree.agreement.manage", false, .fleet⟩,
    ⟨"agree.authorization.issue", false, .fleet⟩]

/-- The member sees the control now. -/
def shown (c : Command) (fresh : Bool) (member now : Nat) (grants : List Grant) : Bool :=
  (fresh || !c.fresh) && grants.any (·.opens (rowOf c.permission) member now (c.facts.record member))

/-- After a fresh sign-in the panel offers a command exactly when the server would accept it from this member: none is
offered to somebody who is refused, and none is kept from somebody who is not. -/
@[rule "B-BR-EMP-655"]
theorem every_command_the_server_accepts_is_offered (c : Command) (member now : Nat) (grants : List Grant)
    (here : ∀ g ∈ grants, g.company = 1) :
    shown c true member now grants = true ↔ allows (rowOf c.permission) member now (c.facts.record member) grants := by
  have home : (c.facts.record member).company = 1 := by cases c.facts <;> rfl
  rw [allows_iff]
  simp only [shown, Bool.true_or, Bool.true_and, List.any_eq_true]
  exact ⟨fun ⟨g, m, o⟩ => ⟨home, here, g, m, o⟩, fun ⟨_, _, g, m, o⟩ => ⟨g, m, o⟩⟩

/-- Closing the company, transferring it and reserving a vehicle are not offered to somebody who has to sign in again,
whatever the roles, and an old sign-in never shows more than a fresh one. -/
@[rule "B-BR-EMP-655"]
theorem an_old_sign_in_hides_closure_transfer_and_reservations (member now : Nat) (grants : List Grant) :
    (∀ c ∈ commands, c.permission ∈ ["org.lifecycle.manage", "org.ownership.transfer", "fleet.reservation.manage"] →
      shown c false member now grants = false) ∧
    ∀ c : Command, shown c false member now grants = true → shown c true member now grants = true := by
  constructor
  · intro c mem is
    have checked : commands.all (fun c => !["org.lifecycle.manage", "org.ownership.transfer",
        "fleet.reservation.manage"].contains c.permission || c.fresh) = true := by decide +kernel
    have := List.all_eq_true.mp checked c mem
    have waits : c.fresh = true := by
      simp only [Bool.or_eq_true, Bool.not_eq_true', List.contains_eq_mem, decide_eq_false_iff_not] at this
      exact this.resolve_left (fun out => out is)
    simp [shown, waits]
  · intro c h
    simp only [shown, Bool.and_eq_true] at h ⊢
    exact ⟨rfl, h.2⟩

/-! ### Closing the company (`ClosureDeadline`) -/

/-- The company closes only with its own name typed and in 7 to 90 days, thirty when no term was chosen, and the day
is exactly that many days later. -/
@[rule "B-BR-EMP-659"]
theorem a_closure_needs_the_name_and_a_term_of_7_to_90_days (typed : Bool) (days : Int) (now deadline : Nat) :
    AccessExpiry.closureDeadline typed days now = some deadline ↔
      typed = true ∧ ∃ term : Nat, 7 ≤ term ∧ term ≤ 90 ∧ (days = term ∨ days = 0 ∧ term = 30) ∧
        deadline = now + term * 86400 := by
  unfold AccessExpiry.closureDeadline
  constructor
  · intro h
    simp only at h
    have length : (if days = 0 then 30 else days) = 30 ∧ days = 0 ∨ (if days = 0 then 30 else days) = days := by
      by_cases zero : days = 0 <;> simp [zero]
    generalize (if days = 0 then 30 else days) = chosen at h length
    split at h
    · cases h
    · rename_i ok
      simp only [Bool.not_eq_true', not_or, Bool.not_eq_false] at ok
      simp only [Option.some.injEq] at h
      rcases length with ⟨rfl, zero⟩ | rfl
      · exact ⟨ok.1, 30, by omega, by omega, .inr ⟨zero, rfl⟩, h.symm⟩
      · exact ⟨ok.1, chosen.toNat, by omega, by omega, .inl (by omega), h.symm⟩
  · rintro ⟨rfl, term, low, high, is, rfl⟩
    rcases is with rfl | ⟨rfl, rfl⟩
    · have some_ : ¬term = 0 := by omega
      simp [some_]; omega
    · simp

/-! ### The three kinds (`CheckActivation`) -/

/-- A machine without a meter in service is told that the meter is missing, and an implement with a unit needs neither
a tank nor a meter. -/
@[rule "B-BR-EMP-672"]
theorem a_machine_asks_for_its_meter_and_an_implement_for_none (tanks : Nat) (meters : List MoneyFleetLife.Meter)
    (own : ∀ m ∈ meters, m.own = true) :
    (∀ unit, unit ≠ some false → (∀ m ∈ meters, m.inService = false) →
      ∃ noUnit noTank, MoneyFleetLife.activation .machine unit tanks meters = .missing noUnit noTank true) ∧
    MoneyFleetLife.activation .implement (some true) tanks meters = .ready := by
  have mine : meters.any (fun m => !m.own) = false := by
    simp only [List.any_eq_false, Bool.not_eq_true']; exact fun m k => by simp [own m k]
  constructor
  · intro unit some_ out
    have none_ : meters.any (·.inService) = false := by
      simp only [List.any_eq_false]; exact fun m k => by simp [out m k]
    exact ⟨unit.isNone, tanks == 0, by simp [MoneyFleetLife.activation, some_, mine, none_]⟩
  · simp [MoneyFleetLife.activation, mine]

/-! ### The document of a supplier (`supplierItem`) -/

inductive Document | none_ | cpf | cnpj
  deriving DecidableEq, Repr

def Document.code : Document → String | none_ => "" | cpf => "CPF" | cnpj => "CNPJ"

/-- What the panel receives: a hidden digit or the digit itself. A stored CPF always has its eleven digits. -/
def shownDocument (kind : Document) (digits : List Nat) : List (Option Nat) :=
  if kind = .cpf ∧ digits.length = 11 then List.replicate 9 none ++ (digits.drop 9).map some else digits.map some

/-- Two people whose CPF ends in the same check digits look the same: nothing else of a CPF leaves the server. -/
@[rule "B-BR-EMP-681"]
theorem only_the_check_digits_of_a_cpf_leave_the_server (a b : List Nat) (whole : a.length = 11)
    (other : b.length = 11) : shownDocument .cpf a = shownDocument .cpf b ↔ a.drop 9 = b.drop 9 := by
  simp only [shownDocument, whole, other, and_self, ite_true, List.append_cancel_left_eq]
  exact ⟨fun h => List.map_inj_right (fun _ _ => Option.some.inj) |>.mp h, fun h => by rw [h]⟩

/-- The registration of a company is public and arrives whole. -/
@[rule "B-BR-EMP-681"]
theorem a_cnpj_is_shown_whole (digits : List Nat) : (shownDocument .cnpj digits).filterMap id = digits := by
  simp [shownDocument]

/-! ### The privileges of a release (`parseGrants`) -/

abbrev Text := List Char

def gap (c : Char) : Bool := c == ' ' || c == '\t' || c == '\r' || c == '\n'
def trim (l : Text) : Text := ((l.dropWhile gap).reverse.dropWhile gap).reverse
def separator (c : Char) : Bool := c == ';' || c == ':' || c == '\'' || c == '\\'

def first : Text := "GRANT ".toList
def target : Text := " TO :\"runtime_role\";".toList
def grantee : Text := " TO \"abastevo_runtime\"".toList
def on : Text := " ON ".toList

/-- The text before and after the first `sep`. -/
def cut (sep : Text) : Text → Option (Text × Text)
  | [] => none
  | c :: rest =>
    if sep.isPrefixOf (c :: rest) then some ([], (c :: rest).drop sep.length)
    else (cut sep rest).map fun (before, after) => (c :: before, after)

def split (sep : Text) : Nat → Text → List Text
  | 0, l => [l]
  | n + 1, l => match cut sep l with
    | some (before, after) => before :: split sep n after
    | none => [l]

inductive Refused | another | noObject | empty
  deriving DecidableEq, Repr

/-- The middle of a line that is one grant to the runtime role, or nothing. -/
def grantOf (line : Text) : Option Text :=
  if target.isSuffixOf line then
    let grant := line.take (line.length - target.length)
    if first.isPrefixOf grant && !grant.any separator then some grant else none
  else none

/-- The privileges that one line names, each with its object. -/
def privilegesOf (line : Text) : Except Refused (List Text) :=
  match grantOf line with
  | none => .error .another
  | some grant => match cut on (grant.drop first.length) with
    | none => .error .noObject
    | some (names, object) => .ok ((split ", ".toList names.length names).map (· ++ on ++ object))

/-- A line that says nothing to the database. -/
def silent (line : Text) : Bool := line.isEmpty || "--".toList.isPrefixOf line

/-- The privileges of the script; the first line that is something else refuses all of it. -/
def privileges : List Text → Except Refused (List Text)
  | [] => .ok []
  | line :: rest =>
    if silent (trim line) then privileges rest
    else match privilegesOf (trim line) with
      | .error e => .error e
      | .ok some_ => match privileges rest with
        | .error e => .error e
        | .ok more => .ok (some_ ++ more)

/-- `parseGrants`: the list of the release, each privilege once and in order. -/
def parse (script : List Text) : Except Refused (List Text) :=
  match privileges script with
  | .error e => .error e
  | .ok [] => .error .empty
  | .ok l => .ok ((l.mergeSort fun a b => !decide (b < a)).eraseDups)

/-- What `convergeGrants` sends to the database for one privilege of the list. -/
def statement (privilege : Text) : Text := first ++ privilege ++ grantee

theorem cut_keeps (sep : Text) : ∀ (l a b : Text), cut sep l = some (a, b) → (∀ c ∈ a, c ∈ l) ∧ ∀ c ∈ b, c ∈ l := by
  intro l
  induction l with
  | nil => intro a b h; simp [cut] at h
  | cons x rest ih =>
    intro a b h
    unfold cut at h
    split at h
    · simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl⟩ := h
      exact ⟨by simp, fun c m => List.mem_of_mem_drop m⟩
    · cases k : cut sep rest with
      | none => simp [k] at h
      | some p =>
        simp only [k, Option.map_some, Option.some.injEq, Prod.mk.injEq] at h
        obtain ⟨rfl, rfl⟩ := h
        have := ih p.1 p.2 k
        refine ⟨fun c m => ?_, fun c m => List.mem_cons_of_mem _ (this.2 c m)⟩
        rcases List.mem_cons.mp m with rfl | m
        · exact List.mem_cons_self
        · exact List.mem_cons_of_mem _ (this.1 c m)

theorem split_keeps (sep : Text) : ∀ (n : Nat) (l part : Text), part ∈ split sep n l → ∀ c ∈ part, c ∈ l := by
  intro n
  induction n with
  | zero => intro l part m; simp only [split, List.mem_singleton] at m; subst m; exact fun _ h => h
  | succ n ih =>
    intro l part m
    unfold split at m
    split at m
    · rename_i a b k
      rcases List.mem_cons.mp m with rfl | m
      · exact (cut_keeps sep l _ _ k).1
      · exact fun c h => (cut_keeps sep l _ _ k).2 c (ih b part m c h)
    · simp only [List.mem_singleton] at m; subst m; exact fun _ h => h

theorem privileges_have_no_separator (script l : List Text) (h : privileges script = .ok l) :
    ∀ p ∈ l, ∀ c ∈ p, separator c = false := by
  induction script generalizing l with
  | nil => simp only [privileges, Except.ok.injEq] at h; subst h; simp
  | cons line rest ih =>
    unfold privileges at h
    split at h
    · exact ih _ h
    · split at h
      · cases h
      · rename_i some_ is
        split at h
        · cases h
        · rename_i more others
          simp only [Except.ok.injEq] at h
          subst h
          intro p m
          rcases List.mem_append.mp m with m | m
          · unfold privilegesOf at is
            split at is
            · cases is
            · rename_i grant g
              have clean : ∀ c ∈ grant, separator c = false := by
                unfold grantOf at g
                split at g
                · simp only at g
                  split at g
                  · rename_i ok
                    simp only [Option.some.injEq] at g
                    subst g
                    simp only [Bool.and_eq_true, Bool.not_eq_true', List.any_eq_false] at ok
                    exact fun c m => by simpa using ok.2 c m
                  · cases g
                · cases g
              split at is
              · cases is
              · rename_i names object k
                simp only [Except.ok.injEq] at is
                subst is
                obtain ⟨name, n, rfl⟩ := List.mem_map.mp m
                have parts := cut_keeps _ _ _ _ k
                intro c mc
                rcases List.mem_append.mp mc with mc | mc
                · rcases List.mem_append.mp mc with mc | mc
                  · exact clean c (List.mem_of_mem_drop (parts.1 c (split_keeps _ _ _ _ n c mc)))
                  · have : on.all (fun c => !separator c) = true := by decide
                    simpa using List.all_eq_true.mp this c mc
                · exact clean c (List.mem_of_mem_drop (parts.2 c mc))
          · exact ih _ others p m

/-- Whatever the list says, each privilege of it becomes one single `GRANT` to the runtime login: the statement starts
with that word, names that login last and holds no separator, so it can neither create nor change anything else. -/
@[rule "B-BR-EMP-671"]
theorem only_single_grants_to_the_runtime_login_run (script l : List Text) (h : parse script = .ok l) :
    l ≠ [] ∧ ∀ p ∈ l, first <+: statement p ∧ grantee <:+ statement p ∧ ∀ c ∈ statement p, separator c = false := by
  unfold parse at h
  split at h
  · cases h
  · cases h
  · rename_i all some_ is
    simp only [Except.ok.injEq] at h
    subst h
    have same : ∀ p, p ∈ ((all.mergeSort fun a b => !decide (b < a)).eraseDups) ↔ p ∈ all := by
      intro p; rw [List.mem_eraseDups, List.mem_mergeSort]
    constructor
    · intro none_
      cases all with
      | nil => exact some_ rfl
      | cons x rest => have := (same x).mpr List.mem_cons_self; rw [none_] at this; cases this
    · intro p m
      refine ⟨by rw [statement, List.append_assoc]; exact List.prefix_append .., List.suffix_append .., fun c k => ?_⟩
      have fixed : (first ++ grantee).all (fun c => !separator c) = true := by decide
      have fixed := fun c m => List.all_eq_true.mp fixed c m
      rcases List.mem_append.mp k with k | k
      · rcases List.mem_append.mp k with k | k
        · simpa using fixed c (List.mem_append.mpr (.inl k))
        · exact privileges_have_no_separator script all is p ((same p).mp m) c k
      · simpa using fixed c (List.mem_append.mpr (.inr k))

/-- One line that is not a grant to that login, wherever it is, and there is no list: nothing of it runs. -/
@[rule "B-BR-EMP-671"]
theorem one_other_statement_refuses_the_whole_script (before after : List Text) (line : Text)
    (says : silent (trim line) = false) (other : ¬first <+: trim line) :
    ∃ e, parse (before ++ line :: after) = .error e := by
  have refused : privilegesOf (trim line) = .error .another := by
    have : grantOf (trim line) = none := by
      unfold grantOf
      split
      · simp only
        split
        · rename_i ok
          simp only [Bool.and_eq_true, List.isPrefixOf_iff_prefix] at ok
          exact absurd (ok.1.trans (List.take_prefix ..)) other
        · rfl
      · rfl
    simp [privilegesOf, this]
  have all : ∃ e, privileges (before ++ line :: after) = .error e := by
    induction before with
    | nil => exact ⟨.another, by simp [privileges, says, refused]⟩
    | cons x rest ih =>
      obtain ⟨e, h⟩ := ih
      simp only [List.cons_append, privileges, h]
      split
      · exact ⟨e, rfl⟩
      · split <;> exact ⟨_, rfl⟩
  obtain ⟨e, h⟩ := all
  exact ⟨e, by simp [parse, h]⟩

/-! ### Cases for the code -/

def people : List (List Grant) :=
  (Role.all.filter (!·.station)).map (fun r => [grant r]) ++
  [[], [grant .driver .self], [grant .supervisor .self], [grant .admin .unit], [grant .fleetManager .costCentre],
    [grant .supervisor .unit, grant .finance], [{ grant .owner with member := 2 }],
    [{ grant .owner with until_ := some 200 }],
    [{ grant .owner with until_ := some 201 }], [{ grant .owner with ended := some 200 }],
    [{ grant .admin with since := 201 }],
    [{ grant .admin with since := 200 }], [grant .auditor, grant .approver]]

def commandCases : Array Json := (people.flatMap fun grants => [true, false].map fun (fresh : Bool) =>
  vector (Json.mkObj [("fresh", fresh), ("now", (200 : Nat)), ("grants", Json.arr (grants.map (·.json)).toArray)])
    (toJson ((commands.filter (shown · fresh 1 200 grants)).map (·.permission)))).toArray

def documentCases : Array Json :=
  let digits (l : List Nat) : String := String.join (l.map toString)
  let one (kind : Document) (l : List Nat) := vector (Json.mkObj [("kind", kind.code), ("document", digits l)])
    (String.join ((shownDocument kind l).map fun | some n => toString n | none => "*"))
  #[one .cpf [1, 2, 3, 4, 5, 6, 7, 8, 9, 0, 9], one .cpf [9, 8, 7, 6, 5, 4, 3, 2, 1, 0, 9],
    one .cpf [0, 0, 0, 0, 0, 0, 0, 0, 1, 9, 1], one .cpf [1, 2, 3, 4, 5, 6, 7, 8, 9, 1, 0],
    one .cnpj [1, 1, 2, 2, 2, 3, 3, 3, 0, 0, 0, 1, 8, 1], one .cnpj [1, 1, 2, 2, 2, 3, 3, 3, 0, 0, 0],
    one .none_ []]

def Refused.code : Refused → String | another => "OTHER" | noObject => "OBJECT" | empty => "EMPTY"

def scriptCases : Array Json :=
  let g := "GRANT SELECT ON a TO :\"runtime_role\";"
  let odd := ["REVOKE SELECT ON a FROM :\"runtime_role\";", "ALTER ROLE a LOGIN;", "CREATE ROLE a;",
      "GRANT SELECT ON a TO public;",
    "GRANT SELECT ON a TO b; REVOKE ALL ON a TO :\"runtime_role\";", "GRANT a TO :\"other\", b TO :\"runtime_role\";",
    "GRANT 'a' TO :\"runtime_role\";", "GRANT a\\b TO :\"runtime_role\";", "grant select on a TO :\"runtime_role\";",
    "GRANT SELECT ON a TO :\"runtime_role\"", "GRANT TO :\"runtime_role\";", "GRANT  TO :\"runtime_role\";",
    "SELECT 1;", "GRANT a TO :\"runtime_role\";", "GRANT a on b TO :\"runtime_role\";",
    "GRANT a ON TO :\"runtime_role\";",
    "-", "\\set role x", "GRANT SELECT ON a TO :\"runtime_role\"; -- note", " TO :\"runtime_role\";"]
  let good := ["", "-- a comment", "   ", "  " ++ g ++ "  ", "--;REVOKE",
      "GRANT SELECT(a,b) ON c TO :\"runtime_role\";",
    "GRANT USAGE ON SCHEMA \"x\" TO :\"runtime_role\";", "GRANT INSERT, SELECT ON a TO :\"runtime_role\";",
    "GRANT UPDATE, DELETE ON TABLE public.b TO :\"runtime_role\";", "GRANT a,b ON c TO :\"runtime_role\";",
    "GRANT a,  b ON c ON d TO :\"runtime_role\";", "GRANT , ON a TO :\"runtime_role\";",
    "GRANT  ON a TO :\"runtime_role\";", "GRANT SELECT ON a ON  TO :\"runtime_role\";"]
  let one (header : Bool) (lines : List String) :=
    vector (Json.mkObj [("header", header), ("lines", toJson lines)])
      (match header, parse (lines.map (·.toList)) with
        | false, _ => Json.mkObj [("refused", "SCHEMA"), ("privileges", toJson ([] : List String))]
        | _, .error e => Json.mkObj [("refused", e.code), ("privileges", toJson ([] : List String))]
        | _, .ok l => Json.mkObj [("refused", ""), ("privileges", toJson (l.map String.ofList))])
  ((odd ++ good).flatMap (fun l => [one true [l], one true [g, l], one true [l, g, ""]]) ++
    [one true [], one false [g], one false [], one false ["REVOKE"], one true [g, g],
      one true ["GRANT b ON c TO :\"runtime_role\";", "GRANT a, B ON c TO :\"runtime_role\";", g]]).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/panel-commands", ["B-BR-EMP-655"], commandCases⟩, ⟨"emp6/supplier-shown", ["B-BR-EMP-681"], documentCases⟩,
    ⟨"emp6/runtime-grants", ["B-BR-EMP-671"], scriptCases⟩ ]

end Abastevo.Emp6Panel
