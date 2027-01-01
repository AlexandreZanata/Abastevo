-- VAL-38. A full logical restore recreates this one-row materialized view
-- and refreshes it in post-data. Its UUID is therefore new, while the data
-- section preserves the receipt from the source database. No customer data,
-- credentials or tenant key is present in either relation.
CREATE MATERIALIZED VIEW public.tracking_restore_generation AS
    SELECT pg_catalog.gen_random_uuid() AS generation
    WITH DATA;

CREATE TABLE public.tracking_restore_receipt (
    singleton boolean PRIMARY KEY CHECK (singleton),
    generation uuid NOT NULL
);
INSERT INTO public.tracking_restore_receipt(singleton, generation)
    SELECT true, generation FROM public.tracking_restore_generation;

REVOKE ALL ON public.tracking_restore_generation, public.tracking_restore_receipt FROM PUBLIC;
