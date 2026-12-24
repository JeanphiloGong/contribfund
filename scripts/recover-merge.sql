-- psql -v id=... -f scripts/recover-merge.sql
-- If the first response was lost, supply -v project=... -v pr=... -v reviewer=... -v head=...
SELECT decision_id, project_id, pr_number, head_sha, recipient_id, status, reserve_tx_hash, cancel_tx_hash
FROM reward_decisions
\if :{?id}
WHERE decision_id = :'id';
\else
WHERE project_id = :'project' AND pr_number = :'pr' AND reviewer_id = :'reviewer'
  AND head_sha = :'head' AND status <> 'cancelled';
\endif
