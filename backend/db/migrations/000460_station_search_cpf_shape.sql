-- 000460: the search column also loses a CPF written with only its last
-- separator, nine digits, a hyphen and two digits (B-BR-017). The rest is as in
-- 000329. The column is stored, so every station row is written again; its
-- type, indexes and grants stay.
ALTER TABLE directory_stations ALTER COLUMN public_search_name SET EXPRESSION AS (
    regexp_replace(display_name, '(^|[^0-9A-Za-z])([0-9]{9}-?[0-9]{2}|[0-9]{3}[.][0-9]{3}[.][0-9]{3}-[0-9]{2})(?=[^0-9A-Za-z]|$)', '\1', 'g')
    || E'\n' ||
    coalesce(regexp_replace(legal_name, '(^|[^0-9A-Za-z])([0-9]{9}-?[0-9]{2}|[0-9]{3}[.][0-9]{3}[.][0-9]{3}-[0-9]{2})(?=[^0-9A-Za-z]|$)', '\1', 'g'), '')
);
