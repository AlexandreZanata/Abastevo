import Abastevo.Kernel.Contract

/-! The public check of a report (`docs/enterprise/modules/intelligence.md`, BR-RPT-017). A digest is a number here:
two files with the same number are the same file, and 0 is a text that is not a digest. -/

namespace Abastevo.RestReport

open Lean (Json toJson)

structure Page where
  text : Nat
  image : Nat
  deriving DecidableEq, Repr

/-- What the public ledger keeps of one issued report. -/
structure Publication where
  file : Nat
  pages : List Page
  deriving Repr

structure Request where
  /-- The serial has the shape of a serial. -/
  shaped : Bool
  /-- The page, 1 when it was not sent. -/
  page : Option Nat
  digest : Option Nat
  deriving Repr

inductive Status | registered | mismatch | verified
  deriving DecidableEq, Repr
def Status.code : Status → String | registered => "REGISTERED" | mismatch => "MISMATCH" | verified => "VERIFIED"

inductive Answer
  | malformed
  | notFound
  | unavailable
  | receipt (page pages : Nat) (status : Status) (proof : Option Page)
  deriving DecidableEq, Repr

def maxPages : Nat := 32

/-- `decodeVerification` and `VerifyReport`; `found` is what the ledger has for the serial. -/
def verify (found : Option Publication) (r : Request) : Answer :=
  let page := r.page.getD 1
  if r.shaped = false ∨ page < 1 ∨ maxPages < page ∨ r.digest = some 0 then .malformed
  else match found with
  | none => .notFound
  | some p =>
    if p.file = 0 ∨ p.pages.length < 1 ∨ maxPages < p.pages.length then .unavailable
    else match p.pages[page - 1]? with
    | none => .notFound
    | some one =>
      if one.text = 0 ∨ one.image = 0 then .unavailable
      else match r.digest with
      | none => .receipt page p.pages.length .registered none
      | some d => if p.file = d then .receipt page p.pages.length .verified (some one)
        else .receipt page p.pages.length .mismatch none

/-- The digests of a page come only with `VERIFIED`, and that needs the digest of the complete file. The digest of a
page, or any other one, is a `MISMATCH`; a serial alone is only `REGISTERED`. -/
@[rule "BR-RPT-017"]
theorem page_digests_need_the_digest_of_the_whole_file (p : Publication) (r : Request) (page pages : Nat) (s : Status)
    (proof : Option Page) (h : verify (some p) r = .receipt page pages s proof) :
    (s = .verified ↔ r.digest = some p.file) ∧ (proof.isSome = true ↔ s = .verified) ∧
      (s = .registered ↔ r.digest = none) := by
  unfold verify at h
  simp only at h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h
  · next e => cases h; simp [e]
  · next d e =>
    split at h
    · next q => cases h; simp [e, q]
    · next q => cases h; simp [e]; exact fun x => q x.symm

/-- Without the digest of the file, the answer depends on the number of pages alone: two reports with the same number
of pages and other contents get the same answer, so a guess of a covered value is never confirmed. -/
@[rule "BR-RPT-017"]
theorem without_the_file_the_answer_tells_only_the_number_of_pages (p q : Publication) (r : Request)
    (whole : ∀ x ∈ [p, q], x.file ≠ 0 ∧ ∀ one ∈ x.pages, one.text ≠ 0 ∧ one.image ≠ 0)
    (same : p.pages.length = q.pages.length) (n : r.digest ≠ some p.file) (m : r.digest ≠ some q.file) :
    verify (some p) r = verify (some q) r := by
  have ⟨pf, pp⟩ := whole p (by simp)
  have ⟨qf, qp⟩ := whole q (by simp)
  unfold verify
  simp only [same, pf, qf, false_or]
  split; · rfl
  split; · rfl
  generalize r.page.getD 1 - 1 = i
  cases x : p.pages[i]? with
  | none =>
    have : q.pages[i]? = none := by rw [List.getElem?_eq_none_iff] at x ⊢; omega
    rw [this]
  | some a =>
    have ⟨ia, ea⟩ := List.getElem?_eq_some_iff.mp x
    have ib : i < q.pages.length := by omega
    have y : q.pages[i]? = some q.pages[i] := List.getElem?_eq_getElem ib
    rw [y]
    have ga := pp a (by rw [← ea]; exact List.getElem_mem ia)
    have gb := qp q.pages[i] (List.getElem_mem ib)
    simp only [ga.1, ga.2, gb.1, gb.2, or_self, ite_false]
    cases d : r.digest with
    | none => rfl
    | some d' =>
      have u : p.file ≠ d' := fun e => n (by rw [d, e])
      have v : q.file ≠ d' := fun e => m (by rw [d, e])
      simp only [u, v, ite_false]

/-- The page of a receipt is the one that was asked for, and it exists in the report. -/
@[rule "BR-RPT-017"]
theorem a_receipt_is_about_a_page_of_the_report (p : Publication) (r : Request) (page pages : Nat) (s : Status)
    (proof : Option Page) (h : verify (some p) r = .receipt page pages s proof) :
    page = r.page.getD 1 ∧ pages = p.pages.length ∧ 1 ≤ page ∧ page ≤ pages ∧
      (∀ one, proof = some one → p.pages[page - 1]? = some one) := by
  unfold verify at h
  simp only at h
  split at h; · cases h
  next c =>
  split at h; · cases h
  split at h; · cases h
  next one e =>
  have len := (List.getElem?_eq_some_iff.mp e).1
  split at h; · cases h
  have low : 1 ≤ r.page.getD 1 := by omega
  have high : r.page.getD 1 ≤ p.pages.length := by omega
  split at h
  · cases h; exact ⟨rfl, rfl, low, high, fun _ x => by cases x⟩
  · split at h <;> cases h
    · exact ⟨rfl, rfl, low, high, fun _ x => by cases x; exact e⟩
    · exact ⟨rfl, rfl, low, high, fun _ x => by cases x⟩

/-! ### Cases -/

def publications : List (Option Publication) := [none, some ⟨10, [⟨11, 12⟩]⟩, some ⟨10, [⟨11, 12⟩, ⟨13, 14⟩, ⟨11, 14⟩]⟩,
  some ⟨20, [⟨21, 22⟩, ⟨13, 14⟩, ⟨11, 14⟩]⟩, some ⟨10, [⟨0, 12⟩, ⟨13, 0⟩, ⟨11, 14⟩]⟩, some ⟨0, [⟨11, 12⟩]⟩, some ⟨10,
    []⟩,
  some ⟨10, List.replicate 32 ⟨11, 12⟩⟩, some ⟨10, List.replicate 33 ⟨11, 12⟩⟩]

def checks : Vectors where
  name := "rest/report-check"
  rules := ["BR-RPT-017"]
  cases := (publications.flatMap fun p =>
    [none, some 0, some 1, some 2, some 3, some 32, some 33].flatMap fun page =>
      [none, some 0, some 10, some 11, some 20].flatMap fun digest =>
        (if page = none then [true, false] else [true]).map fun shaped =>
          vector (Json.mkObj [("found", toJson p.isSome), ("file", toJson ((p.map (·.file)).getD 0)),
              ("pages", toJson (((p.map (·.pages)).getD []).map fun x => [x.text, x.image])), ("shaped", toJson shaped),
              ("page", toJson page), ("digest", toJson digest)])
            (match verify p ⟨shaped, page, digest⟩ with
              | .malformed => Json.mkObj [("code", toJson (400 : Nat))]
              | .notFound => Json.mkObj [("code", toJson (404 : Nat))]
              | .unavailable => Json.mkObj [("code", toJson (503 : Nat))]
              | .receipt a b s proof => Json.mkObj ([("code", toJson (200 : Nat)), ("page", toJson a), ("pages",
                toJson b),
                  ("status", toJson s.code)] ++ (proof.map fun x => ("proof", toJson [x.text,
                    x.image])).toList))).toArray

def vectors : List Vectors := [checks]

end Abastevo.RestReport
