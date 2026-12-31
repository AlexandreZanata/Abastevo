import Abastevo.Rules.Access

/-! Access: what is written about a private read, who reads the trail, and what may be uploaded
(`docs/enterprise/permissions.md` 6 and 9, `docs/enterprise/privacy-security.md` 4). -/

namespace Abastevo.AccessTrail

open Lean AccessCatalog Access

/-! ### Private reads: a position, a track, the content of a document, an export -/

inductive Category | document | exportFile | live | track
  deriving DecidableEq, Repr

inductive Stage | issued | served
  deriving DecidableEq, Repr

namespace Category
def all : List Category := [.document, .exportFile, .live, .track]
def code : Category → String
  | document => "DOCUMENT_CONTENT" | exportFile => "EXPORT_FILE" | live => "LOCATION_LIVE" | track => "LOCATION_TRACK"
/-- `AccessCategory.Permission`. -/
def permission : Category → String
  | document => "doc.document.view_content" | exportFile => "rpt.export.run"
  | live => "gps.location.read_live" | track => "gps.track.read"
/-- `AccessCategory.TargetType`. -/
def target : Category → String
  | document => "document" | exportFile => "export" | live => "trip" | track => "trip"
/-- `AccessCategory.Action`: a live position has no link to issue. -/
def action : Category → Stage → Option String
  | document, .issued => some "document.access.issued" | document, .served => some "document.content.accessed"
  | exportFile, .issued => some "export.access.issued" | exportFile, .served => some "export.content.accessed"
  | live, .issued => none | live, .served => some "location.live.accessed"
  | track, .issued => some "location.track.issued" | track, .served => some "location.track.accessed"
/-- The record that a person sees around the private item. -/
def around : Category → String
  | live | track => "trip.trip.read"
  | document | exportFile => "exp.expense.read"
end Category

/-- An assignment to the whole company, without an end. -/
def whole (member : Nat) (role : Role) : Grant := { member, role, since := 0 }

theorem whole_allows (row : Row) (member now : Nat) (r : Record) (role : Role) (here : r.company = 1) :
    allows row member now r [whole member role] ↔
      (whole member role).opens row member now r = true := by
  rw [allows_iff]
  simp [here, whole]

/-- The role that sees the record and not the private item. -/
def Category.witness : Category → Role
  | .live | .track => .finance
  | .document | .exportFile => .supervisor

/-- Whoever sees the trip or the expense does not see the position, the track or the document for that reason:
some role opens every one of those records and is refused every one of those items. -/
@[rule "BR-AUTH-011"]
theorem reading_the_record_never_opens_the_private_item (c : Category) (record item : Row)
    (recordKnown : record ∈ table) (itemKnown : item ∈ table)
    (isRecord : record.permission = c.around) (isItem : item.permission = c.permission) :
    ∃ role, ∀ member now r, r.company = 1 →
      allows record member now r [whole member role] ∧ ¬ allows item member now r [whole member role] := by
  have opened : ∀ row ∈ table, row.permission = c.around → row.cell c.witness = ⟨.assigned, []⟩ := by
    cases c <;> decide +kernel
  have refused : ∀ row ∈ table, row.permission = c.permission → row.cell c.witness = ⟨.denied, []⟩ := by
    cases c <;> decide +kernel
  refine ⟨c.witness, fun member now r here => ?_⟩
  rw [whole_allows _ _ _ _ _ here, whole_allows _ _ _ _ _ here]
  have a := opened record recordKnown isRecord
  have b := refused item itemKnown isItem
  constructor
  · simp [Grant.opens, Grant.cell, Grant.live, Grant.reaches, before, whole, a]
  · simp [Grant.opens, Grant.cell, whole, b]

/-- A private item opens only through a live assignment that holds the permission of that item. -/
@[rule "BR-AUTH-011"]
theorem a_private_item_needs_its_own_permission (c : Category) (item : Row) (isItem : item.permission = c.permission)
    (member now : Nat) (r : Record) (grants : List Grant) (h : allows item member now r grants) :
    c.permission ≠ c.around ∧ (∀ other, other ≠ c → other.permission ≠ item.permission) ∧
      ∃ g ∈ grants, g.member = member ∧ g.live now = true ∧ (g.cell item).coverage ≠ .denied := by
  refine ⟨by cases c <;> decide, ?_, ?_⟩
  · intro other different
    rw [isItem]; revert different
    cases c <;> cases other <;> decide
  · obtain ⟨g, mem, mine, live, holds, _⟩ := allowed_only_by_a_live_assignment_of_the_person item member now r grants h
    exact ⟨g, mem, mine, live, holds⟩

/-- Every private read that is served has an action of its own in the trail. -/
@[rule "BR-AUTH-011"]
theorem every_private_read_has_its_own_line_in_the_trail (c : Category) :
    ∃ a, c.action .served = some a ∧ ∀ other stage, other.action stage = some a → other = c ∧ stage = .served := by
  cases c <;> refine ⟨_, rfl, ?_⟩ <;> intro other stage <;> cases other <;> cases stage <;> decide

/-! ### Who reads the trail -/

/-- Only an owner, an administrator or an auditor of the company reads its trail, inside the reach of that role,
and never by delegation. A person with no assignment, such as an operator of the platform, reads nothing. -/
@[rule "BR-AUD-006"]
theorem the_trail_is_read_only_by_its_three_roles (row : Row) (known : row ∈ table)
    (trail : row.permission = "audit.event.read") (member now : Nat) (r : Record) (grants : List Grant)
    (h : allows row member now r grants) :
    ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true ∧ g.reaches member r = true
      ∧ g.source = none ∧ (g.role = .owner ∨ g.role = .admin ∨ g.role = .auditor) := by
  obtain ⟨company, here, g, mem, opens⟩ := (allows_iff ..).mp h
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq, bne_iff_ne] at opens
  have closed : ∀ row ∈ table, row.permission = "audit.event.read" → row.delegable = false ∧
      ∀ role ∈ Role.all, (row.cell role).coverage ≠ .denied → role = .owner ∨ role = .admin ∨ role = .auditor := by
    decide +kernel
  have rights := closed row known trail
  have direct : g.source = none := by
    cases from_ : g.source with
    | none => rfl
    | some s =>
      have : (g.cell row).coverage = .denied := by simp [Grant.cell, from_, delegatedCell, rights.1]
      exact absurd this opens.1.1.1.2
  refine ⟨g, mem, by rw [here g mem, company], opens.1.1.1.1.1, opens.1.1.1.1.2, opens.1.1.2, direct, ?_⟩
  apply rights.2 g.role g.role.mem_all
  simpa [Grant.cell, direct] using opens.1.1.1.2

/-! ### What one line of the trail may hold -/

def lower (c : Char) : Bool := decide ('a' ≤ c) && decide (c ≤ 'z')
def digit (c : Char) : Bool := decide ('0' ≤ c) && decide (c ≤ '9')
def hex (c : Char) : Bool := digit c || (decide ('a' ≤ c) && decide (c ≤ 'f'))

def idShape : Nat → List Char → Bool
  | _, [] => true
  | i, c :: rest => (if i = 8 ∨ i = 13 ∨ i = 18 ∨ i = 23 then c == '-' else hex c) && idShape (i + 1) rest

/-- `ValidID`: a written identifier in lower case that is not the empty one. -/
def isId (s : String) : Bool :=
  s.toList.length == 36 && idShape 0 s.toList && s != "00000000-0000-0000-0000-000000000000"

/-- `hashPattern`. -/
def isDigest (s : String) : Bool := s.toList.length == 64 && s.toList.all hex

/-- `codePattern`: words of lower case letters, digits and `_`, each after a point. `start` is the start of a word. -/
def words : Bool → List Char → Bool
  | start, [] => !start
  | true, c :: rest => lower c && words false rest
  | false, c :: rest => if c = '.' then words true rest else (lower c || digit c || c == '_') && words false rest

/-- `validCode`. -/
def isCode (s : String) : Bool := decide (s.toList.length ≤ 64) && words true s.toList

structure Definition where
  action : String
  target : String
  reasons : List String := []
  reasonRequired : Bool := false
  deriving Repr

structure Event where
  operation : String
  actor : String
  delegation : String := ""
  action : String
  target : String
  targetId : String
  reason : String := ""
  digest : String
  deriving Repr

def Event.fields (e : Event) : List String :=
  [e.operation, e.actor, e.delegation, e.action, e.target, e.targetId, e.reason, e.digest]

def distinct : List String → Bool
  | [] => true
  | a :: rest => !rest.contains a && distinct rest

/-- `NewCatalog`: the vocabulary that the modules register at the start. -/
def vocabularyOk (ds : List Definition) : Bool :=
  !ds.isEmpty && distinct (ds.map (·.action)) && ds.all fun d =>
    isCode d.action && isCode d.target && d.reasons.all isCode && (!d.reasonRequired || !d.reasons.isEmpty)

/-- `Catalog.Validate`: nothing is stored without it. -/
def accepts (ds : List Definition) (e : Event) : Bool :=
  match ds.find? (·.action == e.action) with
  | none => false
  | some d => e.target == d.target && isId e.operation && isId e.actor && isId e.targetId
      && (e.delegation == "" || isId e.delegation) && isDigest e.digest
      && (if e.reason = "" then !d.reasonRequired else d.reasons.contains e.reason)

/-- What the vocabulary itself says: an action, a kind of target or a reason. -/
def registered (ds : List Definition) (text : String) : Prop :=
  ∃ d ∈ ds, text = d.action ∨ text = d.target ∨ text ∈ d.reasons

/-- A field is empty, an identifier, a digest or a registered word. A name, a price, a coordinate, a secret or a
sentence is none of these, in whatever field it comes. -/
@[rule "BR-AUD-004"]
theorem anything_else_is_refused (ds : List Definition) (e : Event) (text : String) (carried : text ∈ e.fields)
    (notEmpty : text ≠ "") (notId : isId text = false) (notDigest : isDigest text = false)
    (notWord : ¬ registered ds text) : accepts ds e = false := by
  apply Bool.eq_false_iff.mpr
  intro ok
  unfold accepts at ok
  split at ok
  · exact Bool.noConfusion ok
  · rename_i d found
    have mem := List.mem_of_find?_eq_some found
    have same : d.action = e.action := by simpa using List.find?_some found
    simp only [Bool.and_eq_true, beq_iff_eq, Bool.or_eq_true] at ok
    obtain ⟨⟨⟨⟨⟨⟨target, op⟩, actor⟩, targetId⟩, delegation⟩, digest⟩, reason⟩ := ok
    simp only [Event.fields, List.mem_cons, List.not_mem_nil, or_false] at carried
    rcases carried with h | h | h | h | h | h | h | h
    · rw [h, op] at notId; exact Bool.noConfusion notId
    · rw [h, actor] at notId; exact Bool.noConfusion notId
    · rcases delegation with none_ | id
      · exact notEmpty (h.trans none_)
      · rw [h, id] at notId; exact Bool.noConfusion notId
    · exact notWord ⟨d, mem, Or.inl (h.trans same.symm)⟩
    · exact notWord ⟨d, mem, Or.inr (Or.inl (h.trans target))⟩
    · rw [h, targetId] at notId; exact Bool.noConfusion notId
    · have some_ : e.reason ≠ "" := fun none_ => notEmpty (h.trans none_)
      simp only [some_, ↓reduceIte, List.contains_eq_mem, decide_eq_true_eq] at reason
      exact notWord ⟨d, mem, Or.inr (Or.inr (h ▸ reason))⟩
    · rw [h, digest] at notDigest; exact Bool.noConfusion notDigest

/-- The only characters of the trail. No space, comma, `@`, `:`, `/`, sign or capital letter. -/
def plain (c : Char) : Bool := lower c || digit c || c == '-' || c == '_' || c == '.'

theorem hex_plain (c : Char) (h : hex c = true) : plain c = true := by
  simp only [hex, plain, lower, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq] at h ⊢
  rcases h with d | ⟨a, f⟩
  · simp [d]
  · have : c ≤ 'z' := Char.le_trans f (by decide)
    simp [a, this]

theorem idShape_plain (l : List Char) (i : Nat) (h : idShape i l = true) : ∀ c ∈ l, plain c = true := by
  induction l generalizing i with
  | nil => simp
  | cons c rest ih =>
    simp only [idShape, Bool.and_eq_true] at h
    intro x mem
    rcases List.mem_cons.mp mem with same | later
    · subst same
      have first := h.1
      split at first
      · simp only [beq_iff_eq] at first; subst first; decide
      · exact hex_plain _ first
    · exact ih _ h.2 x later

theorem words_plain (l : List Char) (start : Bool) (h : words start l = true) : ∀ c ∈ l, plain c = true := by
  induction l generalizing start with
  | nil => simp
  | cons c rest ih =>
    intro x mem
    cases start with
    | true =>
      simp only [words, Bool.and_eq_true] at h
      rcases List.mem_cons.mp mem with same | later
      · subst same; simp [plain, h.1]
      · exact ih _ h.2 x later
    | false =>
      simp only [words] at h
      split at h
      · rename_i point
        rcases List.mem_cons.mp mem with same | later
        · subst same; subst point; decide
        · exact ih _ h x later
      · simp only [Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq] at h
        rcases List.mem_cons.mp mem with same | later
        · subst same; rcases h.1 with (a | b) | u
          · simp [plain, a]
          · simp [plain, b]
          · subst u; decide
        · exact ih _ h.2 x later

theorem id_small (s : String) (h : isId s = true) : s.toList.length ≤ 64 ∧ ∀ c ∈ s.toList, plain c = true := by
  simp only [isId, Bool.and_eq_true, beq_iff_eq] at h
  exact ⟨by omega, idShape_plain _ _ h.1.2⟩

theorem code_small (s : String) (h : isCode s = true) : s.toList.length ≤ 64 ∧ ∀ c ∈ s.toList, plain c = true := by
  simp only [isCode, Bool.and_eq_true, decide_eq_true_eq] at h
  exact ⟨h.1, words_plain _ _ h.2⟩

/-- Every field of a stored line is short and made only of the characters of identifiers and codes. -/
@[rule "BR-AUD-004"]
theorem a_line_of_the_trail_is_only_references_and_codes (ds : List Definition) (known : vocabularyOk ds = true)
    (e : Event) (ok : accepts ds e = true) :
    ∀ text ∈ e.fields, text.toList.length ≤ 64 ∧ ∀ c ∈ text.toList, plain c = true := by
  intro text carried
  by_cases empty : text = ""
  · subst empty; simp
  by_cases id : isId text = true
  · exact id_small _ id
  by_cases digest : isDigest text = true
  · simp only [isDigest, Bool.and_eq_true, beq_iff_eq, List.all_eq_true] at digest
    exact ⟨by omega, fun c mem => hex_plain c (digest.2 c mem)⟩
  by_cases word : registered ds text
  · obtain ⟨d, mem, which⟩ := word
    simp only [vocabularyOk, Bool.and_eq_true, List.all_eq_true] at known
    have codes := known.2 d mem
    rcases which with h | h | h
    · exact h ▸ code_small _ codes.1.1.1
    · exact h ▸ code_small _ codes.1.1.2
    · exact code_small _ (codes.1.2 _ h)
  · have := anything_else_is_refused ds e text carried empty (by simpa using id) (by simpa using digest) word
    rw [this] at ok; exact Bool.noConfusion ok

/-! ### Uploads: sizes are bytes -/

def mib : Nat := 1024 * 1024

/-- `ByteLimit`. -/
def limit (type : String) : Option Nat :=
  if type = "image/jpeg" ∨ type = "image/png" then some (5 * mib)
  else if type = "application/pdf" then some (10 * mib)
  else if type = "application/xml" then some mib
  else none

/-- The size part of `Object.Validate`. -/
def fits (type : String) (bytes : Nat) : Bool :=
  match limit type with
  | none => false
  | some most => decide (1 ≤ bytes) && decide (bytes ≤ most)

/-- An original is an image of at most 5 MiB, a PDF of at most 10 MiB or an XML of at most 1 MiB, never empty.
Archives, programs and every other type are refused. -/
@[rule "BR-PRIV-020"]
theorem an_original_has_a_listed_type_and_its_limit (type : String) (bytes : Nat) :
    fits type bytes = true ↔ 1 ≤ bytes ∧
      ((type = "image/jpeg" ∨ type = "image/png") ∧ bytes ≤ 5242880
        ∨ type = "application/pdf" ∧ bytes ≤ 10485760
        ∨ type = "application/xml" ∧ bytes ≤ 1048576) := by
  unfold fits limit mib
  by_cases image : type = "image/jpeg" ∨ type = "image/png"
  · have pdf : type ≠ "application/pdf" := by rcases image with h | h <;> subst h <;> decide
    have xml : type ≠ "application/xml" := by rcases image with h | h <;> subst h <;> decide
    simp [image, pdf, xml]
  · by_cases pdf : type = "application/pdf"
    · subst pdf; simp
    · by_cases xml : type = "application/xml"
      · subst xml; simp
      · simp [image, pdf, xml]

/-! ### Cases -/

def readCases : Array Json := Id.run do
  let mut out := #[]
  for c in Category.all do
    for (stage, name) in [(some Stage.issued, "ISSUED"), (some Stage.served, "SERVED"), (none, "OPENED")] do
      out := out.push (vector (Json.mkObj [("category", c.code), ("stage", name)]) (Json.mkObj [
        ("permission", c.permission), ("target", c.target),
        ("action", (stage.bind (c.action ·)).getD "")]))
  for name in ["", "DOCUMENT", "document_content", "TRIP"] do
    for stage in ["ISSUED", "SERVED"] do
      out := out.push (vector (Json.mkObj [("category", name), ("stage", stage)])
        (Json.mkObj [("permission", ""), ("target", ""), ("action", "")]))
  return out

def id1 : String := "7b0e2a54-0000-4000-8000-000000000001"
def id2 : String := "7b0e2a54-0000-4000-8000-00000000000a"
def digest1 : String := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

def sample : Event :=
  { operation := id1, actor := id2, action := "trip.closed", target := "trip", targetId := id1,
    reason := "trip.late", digest := digest1 }

def vocabulary : List Definition := [
  { action := "trip.closed", target := "trip", reasons := ["trip.late", "other_1"], reasonRequired := true },
  { action := "asset.changed", target := "asset", reasons := ["asset.sold"] },
  { action := "org.created", target := "org" }]

/-- Texts that are not references: a name, a coordinate, a secret, a sentence, an address, another writing. -/
def strangers : List String :=
  ["Maria", "maria", "-15.6,-56.0", "Bearer synthetic", "a receipt description", "https://files.invalid/x",
   "7B0E2A54-0000-4000-8000-000000000001", "00000000-0000-0000-0000-000000000000", "7b0e2a5400004000800000000000001",
   "7b0e2a54-0000-4000-8000-00000000000g", "7b0e2a54-0000-4000-8000-0000000000011",
   "7b0e2a54-0000-4000-80000-00000000001",
   "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdeg",
   "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcde",
   "0123456789ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef", " ", "asset.sold", "trip", "org"]

def eventJson (ds : List Definition) (e : Event) : Json := Json.mkObj [
  ("vocabulary", Json.arr (ds.map fun d => Json.mkObj [("action", d.action), ("target", d.target),
    ("reasons", toJson d.reasons), ("reasonRequired", d.reasonRequired)]).toArray),
  ("operation", e.operation), ("actor", e.actor), ("delegation", e.delegation), ("action", e.action),
  ("target", e.target), ("targetId", e.targetId), ("reason", e.reason), ("digest", e.digest)]

/-- The vocabulary is refused, or the event gets its answer. -/
def trailAnswer (ds : List Definition) (e : Event) : String :=
  if !vocabularyOk ds then "vocabulary" else if accepts ds e then "stored" else "refused"

def eventCases : Array Json := Id.run do
  let mut out := #[]
  let add (ds : List Definition) (e : Event) : Json := vector (eventJson ds e) (toJson (trailAnswer ds e))
  for text in "" :: id1 :: digest1 :: strangers do
    for e in [{ sample with operation := text }, { sample with actor := text }, { sample with delegation := text },
        { sample with action := text }, { sample with target := text }, { sample with targetId := text },
        { sample with reason := text }, { sample with digest := text }] do
      out := out.push (add vocabulary e)
  for (action, target) in [("trip.closed", "trip"), ("asset.changed", "asset"), ("org.created", "org"),
      ("trip.closed", "asset"), ("org.created", "trip")] do
    for reason in ["", "trip.late", "other_1", "asset.sold"] do
      out := out.push (add vocabulary { sample with action, target, reason })
  let long := String.ofList (List.replicate 64 'a')
  for word in ["", "a", "A", "a.", ".a", "a..b", "a.b", "a_b", "_a", "a.1", "a.b1", "1a", "a b", "a-b", "a.é", long,
      long ++ "a"] do
    let trip : Definition := { action := "trip.closed", target := "trip" }
    out := out.push (add [{ trip with action := word }] { sample with action := word, reason := "" })
    out := out.push (add [{ trip with target := word }] { sample with target := word, reason := "" })
    out := out.push (add [{ trip with reasons := [word] }] { sample with reason := word })
  out := out.push (add [] sample)
  let bare : Definition := { action := "trip.closed", target := "trip", reasonRequired := true }
  out := out.push (add [bare] { sample with reason := "" })
  out := out.push (add (vocabulary ++ [{ action := "trip.closed", target := "asset" }]) sample)
  return out

def sizeCases : Array Json := Id.run do
  let mut out := #[]
  for type in ["image/jpeg", "image/png", "application/pdf", "application/xml", "application/zip", "text/xml",
      "IMAGE/JPEG", "application/x-msdownload", "image/webp", ""] do
    for bytes in [0, 1, mib - 1, mib, mib + 1, 5 * mib - 1, 5 * mib, 5 * mib + 1, 10 * mib - 1, 10 * mib,
        10 * mib + 1] do
      out := out.push (vector (Json.mkObj [("type", type), ("bytes", (bytes : Nat))]) (Json.mkObj [
        ("limit", (limit type).getD 0), ("fits", fits type bytes)]))
  return out

def vectors : List Vectors := [
  ⟨"access/sensitive-read", ["BR-AUTH-011"], readCases⟩,
  ⟨"access/trail-event", ["BR-AUD-004"], eventCases⟩,
  ⟨"access/upload-bounds", ["BR-PRIV-020"], sizeCases⟩]

end Abastevo.AccessTrail
