---
name: abastevo-trip-budget
description: Estimate fuel costs for Brazilian road trips and monthly fleets with Abastevo, compare consumption scenarios, or prepare a budget for owner review when explicitly requested.
---

# Trip and fleet fuel planning

Answer in the user's language. For a calculation collect only the missing assumptions. Keep names, registration plates, routes, exact locations, credentials and account keys out of tool inputs.

## Frame the estimate

- Use the distance of one complete trip in km, including a return leg only once. Double a one-way distance only when a symmetric return is specified. Do not infer distance from city names or invent missing legs.
- Use a positive km/L figure for each fuel and group of vehicles. Convert L/100 km as 100 divided by that figure. For a monthly fleet use the total number of trips across the group. Multiply by vehicle count only when trips were stated per vehicle. Add volumes across groups instead of averaging their efficiencies.
- When the user supplies a contract price, use it for the requested scenario and identify its source. For ANP price data use Abastevo's `anp_weekly_price` with a Brazilian state code and a supported fuel (`GASOLINE_REGULAR`, `ETHANOL`, `DIESEL_S10`, `DIESEL_S500`). If diesel type is ambiguous, ask. Fetch each distinct state and fuel once per scenario. Cite ANP, week, observation count, state and BRL/L. Describe the sampled average and avoid promising pump prices.
- For multiple states ask where fuel is bought and how litres are split, or state a single agreed reference. Never silently substitute a different state, fuel or week. If disconnected or missing a sample, give volumes only or use an explicitly supplied price labelled as such. Never substitute a chat estimate if the user requested tool-only results.

## Show a checkable calculation

Compute total km as complete trip km times trips. Divide by km/L to get litres. Use exact survey price in BRL/L from `quote.mean_milli_brl_numerator / (1000 * quote.mean_milli_brl_denominator)` when available. Preserve fractions through multiplication and addition. Round monetary totals once to cents, half up. Mark totals based only on a rounded price as approximate. Prefer a calculator when available.

Report assumptions, total km, litres and BRL per trip and per month as applicable. Separate fuel from tolls, freight, wages, taxes and maintenance. Compare alternatives only on equal distances and trip counts. Label a user-specified reserve separately. Warn about missing costs and never represent an estimate as a binding quote.

## Sending a draft to the owner's panel

A chat estimate has no effect on the account. A chat reply cannot grant OAuth permissions. Only use a preparation tool when the user explicitly wants a draft sent for review, the corresponding tool is available and the inputs fit its schema exactly.

- Both preparation tools use the latest state ANP sample. They cannot represent contract prices, a reserve, multiple groups, mixed fuels or other charges. Keep such plans in the conversation. Ask before submitting a separate ANP-only scenario.
- For a single homogeneous fleet scenario, use `prepare_fleet_budget` with one state, fuel, complete integer `trip_km`, aggregate integer `trips_per_month` and `km_per_litre_tenths` (3.2 km/L becomes 32). Never coerce, split, truncate or silently round inputs to fit.
- For an explicit whole number of litres per month use `prepare_fuel_budget`. If the required tool is absent, say that no draft was submitted. Never use another tool to bypass permissions.
- Report a pending draft only after the server returns `pending_confirmation`. Use its `monthly_brl_cents` as authoritative. Direct the owner to https://www.abastevo.com.br/conectar/#budgets for review. Keep the receipt private. Use `fuel_budget_status` only to check that same request. Do not automatically retry an ambiguous submission. Only the owner can approve, decline or download a confirmed budget.
