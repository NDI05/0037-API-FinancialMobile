-- Legacy compatibility: accounts that predate onboarding and have no Google identity are password
-- accounts, so they keep the old normal-login behavior and are marked complete. Accounts with a
-- linked Google identity stay NULL on purpose: the next Google login must take them through the
-- explicit bank step rather than guessing a bank from transaction history.
UPDATE users
   SET registration_completed_at = COALESCE(created_at, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
       updated_at = COALESCE(updated_at, created_at, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
 WHERE registration_completed_at IS NULL
   AND NOT EXISTS (
     SELECT 1 FROM google_identities g WHERE g.owner_id = users.owner_id
   );
