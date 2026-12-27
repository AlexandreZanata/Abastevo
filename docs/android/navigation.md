# Bottom tab navigation

Task: user-requested bounded P19-T02/P20-T02 navigation correction.
Base: `8a4503c`; isolated worktree because maintained dev contains another agent's edits.

## Behavior contract

- B-BR-NAV-01: Every bottom-bar tap opens the selected tab's base destination: Explore → Home, Community → Community, Profile → Profile. A previously visited child must not be restored by that action.
- B-BR-NAV-02: Repeated taps at a base destination do not add duplicate entries. Existing screen Back actions and persisted application data retain their contracts.
- B-BR-NAV-03: When the selected base already exists in the back stack, pop to that entry instead of creating a replacement. Its ViewModel and saved UI state survive tab switches, while child destinations above it are discarded.
- BUC-NAV-01: Given Home → Select location (including deeper search/location paths), tapping Explore returns to Home.
- BUC-NAV-02: Given Community → Contributions or Profile → Settings → Help, tapping the corresponding tab returns to its base.
- BUC-NAV-03: Given another tab was left on a child screen, switching back opens its base. Repeated taps and subsequent Back do not reveal that discarded child.
- BUC-NAV-04: After onboarding or initial week selection replaces its start entry with Home, switching tabs still discards the previous tab's children and keeps the same Home entry.
- BUC-NAV-05: The first manual city picker opens over Home with onboarding removed.
  Back from municipalities, also after choosing a city from the search,
  returns to the state list with its search, just like the toolbar
  arrow. Back from states, saving a city or choosing Explore leaves Home
  without a stale picker underneath. Map city selection still returns to Map.
- The onboarding destination survives a rotation while saving a skip or a
  manual city choice. The recreated screen consumes that destination once.
- Skipping the first download leaves a free route back to the ANP survey on
  Home. Without a saved week, picking a city manually opens the week picker
  in place. While the first survey is still downloading or has failed, the
  picker shows that instead, with retry, and Back returns to the list.
  Closing either keeps the state, city list and search. After a verified
  import, confirm the same municipality against the current state list before
  saving. Respect a manual choice without prompting for GPS in that session.
  Finish onboarding only after the first usable survey has been selected.

## Offline route recovery

BUC-NAV-07. When a requested route crosses into a region without installed data,
the planner names the missing region with the same display label as guidance
and offers Downloads. Keep the SDK identifier for lookup. A trip from Curitiba
to an uncovered point in Santa Catarina must show "Santa Catarina" in the
missing-map list, with no preview for the failed request.

## Returning driver without a network

BUC-NAV-06 (Appendix A2, steps 2–10). With two imported ANP summaries, the
driver can select a different state, see that a municipality lacks data
for the active week and return to a city with prices. Settings must allow
a saved survey week to be selected while offline. Home and Stations must
agree on the chosen date across rotation. The ethanol card opens Stations
with its fuel selector set to ethanol. Returning to Settings and choosing
the other saved week must update the accessible date on Home. A repeated
source label cannot identify the screen or prove that the week changed.
Operational notes belong to the week they describe.

On a compact screen, drivers must be able to read and select a matching
state or municipality while typing with enlarged text. Hide the current
location shortcut and secondary headings while the keyboard occupies the
window. Restore them when it closes. A location error must remain visible.

Each opening of the week sheet checks saved summaries and connectivity
once. A rotation keeps the current catalog, pending retry and any active
download. Reopening after losing the network offers saved weeks even if
the previous catalog was online. A retry of the failed selection and a
fresh catalog request must remain separate and reachable on a short screen.
Two surveys ending on the same day but starting on different days must
remain individually selectable in both the catalog and the saved list.
The current-week label must allow the driver to tap the row through it.
The full date stays readable even if the tags need another line.

BR-015 / BUC-NAV-06. Weekly and on-demand station imports share the same
job state and exclusion lock. Only its owner may restore idle after a
cancellation or rejected period. Never publish a successful import for an
interrupted operation. While a saved choice waits behind an import, show
progress with the selected dates and let the driver cancel without
starting another download. A local storage failure leaves the previous
week selected and the failed choice available for retry.

## Driver hub vehicle selection

Home tank-cost cards open the vehicle list. Profile and Vehicles open the
[driver hub](../product/driver-suite/mobile-hub.md). These entry points do
not preselect a vehicle from the Home carousel.

- An empty garage offers registration. A single vehicle is ready to use.
  With several vehicles, choose one in the hub before opening quick refuel,
  charging, shifts and earnings, entry history or monthly indicators and export.
  Vehicle management remains available before choosing. The picker shows
  tank or battery capacity and distinguishes identical names by garage
  position. Position is only a visual hint, never a navigation identifier.
- The hub keeps the choice by vehicle ID while its navigation entry and
  session survive. Rotation, returning from another screen, renaming or
  reordering vehicles and refreshing Premium status preserve a valid choice.
  The choice grants no access and does not change local retention rules.
- Returning from the garage reloads the list. If the chosen vehicle was
  removed, choose again even when only one vehicle remains. An account
  switch, sign-out or a new sign-in session clears the previous choice.
  A stale tap must never open a different vehicle in its place.

## Trip calculator and toll expense

- `trip-calculator?fromRoute=` opens from the driver hub (between cities) and
  from the route card (the route on the map). The address carries only where
  the plan comes from. If the process died, the calculator opens on cities.
- `vehicle-entries/{vehicleId}?action=toll&centavos=` opens the expense form
  with a bounded amount. An amount out of range is ignored.

## Scope and validation

Presentation navigation only: no domain/auth/storage/backend/dependency change. Reuse the existing Navigation Compose controller and bottom bar. Stop saving/restoring child back stacks for bottom-bar actions; keep single-top navigation and the existing graph start anchor.

Executed from the isolated worktree:

```sh
ANDROID_HOME=/data/dev/android/sdk/Sdk ./gradlew :app:testDebugUnitTest --tests '*navigation.*' :app:lintDebug :app:assembleDebug :app:assembleDebugAndroidTest --no-parallel --max-workers=2 --console=plain
```

Result: BUILD SUCCESSFUL (3m 23s), 18 JVM navigation tests / zero failures, errors or skips (Routes 10, tab mapping 7, auth manifest 1). Android lint: zero errors/fatal issues, 222 warnings. Debug app and instrumentation APK compilation passed. Five new actual-controller/bar instrumentation cases cover location/deeper paths, Community/Profile child stacks, switching tabs, repeated taps and an initial location destination. These cases compiled but were NOT EXECUTED; native behavior remains OWED under the deferred manual/device batch. Existing JVM route tests do not prove native stack behavior.

`git diff --check` passed. Scoped source/test/docs review found no credentials, private data, GPS or media added. No dependency or domain change; no backend/SQL checks required.

Tested source SHA-256:

Publication: user authorized push to dev; no main merge, deployment or wiki publication in this task. Preserve the occupied checkout and all unrelated changes. Recovery: revert only this task's commit.

- `app/src/main/kotlin/com/anpfuel/app/navigation/AnpNavGraph.kt`: `188f78d6385980cb8fc99c99b908a50b616a80587b789df717c98b1a0f5f7727`.
- `app/src/main/kotlin/com/anpfuel/app/navigation/TabNavigation.kt`: `f1bca9648aa9d5411fbd4c3991577acc237f0947c7779cc7e498180e3afc2eee`.
- `app/src/androidTest/kotlin/com/anpfuel/app/navigation/BottomTabNavigationDeviceTest.kt`: `9840a395e3e7c47ca6d3032fa40382f00b3a9bbe80d167cd7bba12eb37bf1357`.

Remote verified: `git@github.com:AlexandreZanata/Abastevo.git` (previous repository name redirects to Abastevo); push permission present. Main protection still requires strict `Quick verification` (GitHub Actions app 15368). No checks/merge requested or inferred for main.
