-- name: ReadPautaSelection :one
SELECT brand,cities FROM pauta_selections
WHERE account_id= @owner::uuid AND live= @live AND term_start= @term_start;

-- name: ClaimPautaCity :one
-- A conflicting INSERT waits and evaluates the cap on the committed selection.
INSERT INTO pauta_selections(account_id,live,term_start,brand,cities)
VALUES (@owner::uuid,@live,@term_start,@brand,ARRAY[@city::text])
ON CONFLICT(account_id,live) DO UPDATE SET
    term_start=EXCLUDED.term_start,brand=EXCLUDED.brand,
    cities=CASE
        WHEN pauta_selections.term_start < EXCLUDED.term_start THEN EXCLUDED.cities
        WHEN @city::text=ANY(pauta_selections.cities) THEN pauta_selections.cities
        ELSE array_append(pauta_selections.cities,@city::text) END
WHERE pauta_selections.term_start < EXCLUDED.term_start
   OR (pauta_selections.term_start = EXCLUDED.term_start
       AND pauta_selections.brand = EXCLUDED.brand
       AND (@city::text=ANY(pauta_selections.cities) OR cardinality(pauta_selections.cities)<2))
RETURNING cities;

-- name: ErasePautaSelection :exec
DELETE FROM pauta_selections WHERE account_id= @owner::uuid;
