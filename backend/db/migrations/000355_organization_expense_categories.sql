-- EMP-EXP-003 (B-BR-EMP-810..814). Categories of a company under the fixed ones,
-- and the one that the reviewer chose for an expense. The column `category` of
-- the expense and of its review stays the fixed one, so every figure, budget
-- line, file and signed operation is as it was. Nothing is backfilled.
CREATE TABLE org_expense_categories(
 org_id UUID NOT NULL REFERENCES organizations(org_id),
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 version BIGINT NOT NULL CHECK(version>=1),
 category TEXT NOT NULL CHECK(category IN('TOLL','PARKING','MAINTENANCE','LEASE','INSURANCE','FINE','OTHER')),
 name TEXT NOT NULL CHECK(org_asset_text_valid(name,60,true) AND name=btrim(name) AND name NOT LIKE '%  %' AND name=normalize(name)),
 state TEXT NOT NULL CHECK(state IN('ACTIVE','RETIRED')),
 operation_id UUID NOT NULL,
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(recorded_at)),
 PRIMARY KEY(org_id,id,version),
 UNIQUE(org_id,operation_id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
CREATE TABLE org_expense_category_choices(
 org_id UUID NOT NULL,expense_id UUID NOT NULL,
 revision BIGINT NOT NULL CHECK(revision>=1),
 -- The review entry on screen and its fixed category. A later entry with
 -- another fixed category ends the effect of the choice for good.
 review_sequence BIGINT NOT NULL CHECK(review_sequence>=1),
 category TEXT NOT NULL CHECK(category IN('TOLL','PARKING','MAINTENANCE','LEASE','INSURANCE','FINE','OTHER')),
 -- The version chosen holds the name of that day. Both absent: the choice before was removed.
 category_id UUID,category_version BIGINT,
 operation_id UUID NOT NULL,
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(recorded_at)),
 PRIMARY KEY(org_id,expense_id,revision),
 UNIQUE(org_id,operation_id),
 CHECK((category_id IS NULL)=(category_version IS NULL)),
 FOREIGN KEY(org_id,expense_id) REFERENCES org_expenses(org_id,id),
 FOREIGN KEY(org_id,category_id,category_version) REFERENCES org_expense_categories(org_id,id,version),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
ALTER TABLE org_expense_categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_expense_categories FORCE ROW LEVEL SECURITY;
CREATE POLICY org_expense_categories_scope ON org_expense_categories
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_expense_categories FROM PUBLIC;
ALTER TABLE org_expense_category_choices ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_expense_category_choices FORCE ROW LEVEL SECURITY;
CREATE POLICY org_expense_category_choices_scope ON org_expense_category_choices
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_expense_category_choices FROM PUBLIC;
CREATE TRIGGER org_expense_categories_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_expense_categories
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();
CREATE TRIGGER org_expense_category_choices_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_expense_category_choices
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

-- The organization row serializes the changes, so two people never add the same name.
CREATE FUNCTION org_expense_category_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE last public.org_expense_categories%ROWTYPE;named BOOLEAN;total BIGINT;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 SELECT * INTO last FROM public.org_expense_categories WHERE(org_id,id)=(NEW.org_id,NEW.id) ORDER BY version DESC LIMIT 1;
 -- Retiring is final, and a category never moves to another fixed one.
 IF NEW.version<>COALESCE(last.version,0)+1 OR(last.version IS NULL AND NEW.state<>'ACTIVE')
  OR(last.version IS NOT NULL AND(last.state<>'ACTIVE' OR last.category<>NEW.category OR(NEW.state='RETIRED')<>(NEW.name=last.name)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the category does not follow the last version';END IF;
 IF NEW.state='ACTIVE' THEN
  SELECT count(*),COALESCE(bool_or(lower(c.name)=lower(NEW.name)),false) INTO total,named FROM(
   SELECT DISTINCT ON(x.id) x.id,x.name,x.state FROM public.org_expense_categories x WHERE x.org_id=NEW.org_id ORDER BY x.id,x.version DESC
  ) c WHERE c.state='ACTIVE' AND c.id<>NEW.id;
  IF named THEN RAISE EXCEPTION USING ERRCODE='23505',CONSTRAINT='org_expense_categories_name',MESSAGE='an active category has this name';END IF;
  IF total>=100 THEN RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_expense_categories_limit',MESSAGE='too many active categories';END IF;
 END IF;
 IF NOT EXISTS(SELECT 1 FROM public.org_audit_events a JOIN public.org_memberships m ON m.account_id=a.actor_id AND(m.org_id,m.id)=(NEW.org_id,NEW.actor_membership_id) AND m.state='ACTIVE'
  WHERE(a.org_id,a.operation_id,a.target_id,a.target_type,a.action)=(NEW.org_id,NEW.operation_id,NEW.id,'expense.category','expense.category.changed'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='category actor or audit unavailable';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_expense_category_guard BEFORE INSERT ON org_expense_categories FOR EACH ROW EXECUTE FUNCTION org_expense_category_guard();

CREATE FUNCTION org_expense_category_choice_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 e public.org_expenses%ROWTYPE;
 last public.org_expense_category_choices%ROWTYPE;
 chosen public.org_expense_categories%ROWTYPE;
 head_sequence BIGINT;head_category TEXT;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 SELECT * INTO e FROM public.org_expenses WHERE(org_id,id)=(NEW.org_id,NEW.expense_id) AND origin_kind='DIRECT';
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='expense unavailable';END IF;
 IF EXISTS(SELECT 1 FROM public.org_finance_periods WHERE org_id=NEW.org_id AND period_month=date_trunc('month',e.reporting_day)::date AND state='LOCKED')
 THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='expense reporting period locked';END IF;
 SELECT r.sequence,r.category INTO head_sequence,head_category FROM public.org_expense_review_entries r
  WHERE(r.org_id,r.expense_id)=(NEW.org_id,NEW.expense_id) ORDER BY r.sequence DESC LIMIT 1;
 IF(NEW.review_sequence,NEW.category)<>(COALESCE(head_sequence,1),COALESCE(head_category,e.category))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the expense changed';END IF;
 SELECT * INTO last FROM public.org_expense_category_choices WHERE(org_id,expense_id)=(NEW.org_id,NEW.expense_id) ORDER BY revision DESC LIMIT 1;
 IF NEW.revision<>COALESCE(last.revision,0)+1 OR(NEW.category_id IS NULL AND last.category_id IS NULL)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the choice does not follow the last one';END IF;
 IF NEW.category_id IS NOT NULL THEN
  SELECT * INTO chosen FROM public.org_expense_categories WHERE(org_id,id)=(NEW.org_id,NEW.category_id) ORDER BY version DESC LIMIT 1;
  IF(chosen.version,chosen.state,chosen.category) IS DISTINCT FROM(NEW.category_version,'ACTIVE',NEW.category)
  THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 END IF;
 IF NOT public.org_expense_other_person(NEW.org_id,NEW.expense_id,NEW.actor_membership_id,NEW.operation_id)
  OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a JOIN public.org_memberships m ON m.account_id=a.actor_id AND(m.org_id,m.id)=(NEW.org_id,NEW.actor_membership_id)
   WHERE(a.org_id,a.operation_id,a.target_id,a.target_type,a.action)=(NEW.org_id,NEW.operation_id,NEW.expense_id,'expense.category_choice','expense.category_choice.changed'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='choice actor or audit unavailable';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_expense_category_choice_guard BEFORE INSERT ON org_expense_category_choices FOR EACH ROW EXECUTE FUNCTION org_expense_category_choice_guard();
