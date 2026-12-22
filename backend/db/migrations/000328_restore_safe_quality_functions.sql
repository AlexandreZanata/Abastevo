-- 000328: these functions back CHECK constraints of quality_sanction_events.
-- pg_restore loads data with an empty search_path, so an unqualified call
-- inside them fails and the whole table restores empty. Only the reference to
-- the helper changes; results stay identical.
CREATE OR REPLACE FUNCTION quality_history_money_minor(raw_text TEXT) RETURNS NUMERIC
LANGUAGE SQL IMMUTABLE STRICT PARALLEL SAFE AS $money$
 SELECT CASE WHEN public.quality_history_money_text(raw_text) ~ '^(0|[1-9][0-9]*|[1-9][0-9]{0,2}(\.[0-9]{3})+),[0-9]{2}$'
 THEN replace(replace(public.quality_history_money_text(raw_text),'.',''),',','')::numeric
 ELSE NULL END
$money$;
CREATE OR REPLACE FUNCTION quality_history_unknown_paid(raw_text TEXT) RETURNS BOOLEAN
LANGUAGE SQL IMMUTABLE STRICT PARALLEL SAFE AS $money$
 SELECT btrim(raw_text, E' \t\n\r\f' || U&'\000B\0085\00A0\1680\2000\2001\2002\2003\2004\2005\2006\2007\2008\2009\200A\2028\2029\202F\205F\3000') LIKE 'R$%'
  AND public.quality_history_money_text(raw_text)='-'
$money$;
