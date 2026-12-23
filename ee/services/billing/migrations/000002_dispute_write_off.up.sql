-- 000002: the operator verb that decides who bears a chargeback's written-off
-- credit (dispute_write_off) may write its audit row.
--
-- Locks: swapping the check takes a brief exclusive lock on an operator table.
-- The new list only adds a value, so every stored row passes and the check is
-- added without reading them; VALIDATE then reads them under a lock that lets
-- writes through. Rerunning the file is safe.
SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.billing_ops_audit DROP CONSTRAINT IF EXISTS billing_ops_audit_action_check;
ALTER TABLE {{SCHEMA}}.billing_ops_audit
    ADD CONSTRAINT billing_ops_audit_action_check CHECK ((action = ANY (ARRAY['inbox_replay'::text, 'deposit_manual_close'::text, 'deposit_reconcile'::text, 'dispute_manual_close'::text, 'wallet_freeze_override'::text, 'dispute_sweep_settled'::text, 'deposit_refund'::text, 'refund_sweep_settled'::text, 'refund_sweep_failed'::text, 'wallet_activation'::text, 'provider_customer_bind'::text, 'dispute_write_off'::text]))) NOT VALID;
ALTER TABLE {{SCHEMA}}.billing_ops_audit VALIDATE CONSTRAINT billing_ops_audit_action_check;
