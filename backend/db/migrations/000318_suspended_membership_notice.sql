-- B-BR-EMP-644 (JRN-03): account-bound discovery of a suspended membership, so
-- the company chooser can name the company that stopped the access. It is
-- confined to the unselected bootstrap like the 000195 policy.
CREATE POLICY org_memberships_account_suspended_read ON org_memberships FOR SELECT
 USING(NULLIF(current_setting('anpfuel.org_id',true),'') IS NULL
  AND account_id=NULLIF(current_setting('anpfuel.account_context',true),'')::uuid
  AND state='SUSPENDED' AND access_model='EXISTING_ACCOUNT');
