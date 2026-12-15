-- Confirmation takes the recipient's account before the organization root.
-- For the terminal projection in 000189 the root is held already. The origin
-- protected by org_account_managed_identity_guard is immutable. Check it
-- without relocking the account only for this never-active reduction.
CREATE OR REPLACE FUNCTION org_membership_account_model_guard() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE managed_org UUID;
BEGIN
 IF NEW.account_id IS NULL THEN RETURN NEW; END IF;
 IF TG_OP='UPDATE' AND OLD.state='INVITED' AND NEW.state='ENDED'
  AND NEW.end_reason='ADMISSION_ENDED'
  AND (NEW.org_id,NEW.id,NEW.account_id,NEW.access_model) =
      (OLD.org_id,OLD.id,OLD.account_id,OLD.access_model)
  AND EXISTS (
   SELECT 1 FROM public.org_invitation_acceptances
   WHERE org_id=OLD.org_id AND membership_id=OLD.id AND account_id=OLD.account_id
    AND state IN ('REJECTED','EXPIRED','ENDED')
  ) THEN
  SELECT enterprise_managed_org_id INTO managed_org FROM public.accounts WHERE id=NEW.account_id;
 ELSE
  SELECT enterprise_managed_org_id INTO managed_org FROM public.accounts WHERE id=NEW.account_id FOR SHARE;
 END IF;
 IF (managed_org IS NOT NULL AND (managed_org<>NEW.org_id OR NEW.access_model<>'MANAGED'))
  OR (NEW.state='ACTIVE' AND NEW.access_model='MANAGED' AND managed_org IS NULL) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='account origin does not match membership';
 END IF;
 RETURN NEW;
END $$;
