-- Recheck the reviewed facts after the remote reads. A merge key claimed by
-- another decision must abort both writes, so do not suppress unique violations.
WITH accepted AS (
    UPDATE reward_decisions d
    SET status = CASE WHEN d.amount = 0 THEN 'no_reward' ELSE 'merged' END
    FROM projects p
    WHERE d.decision_id = :'id' AND d.status = 'merging'
      AND d.head_sha = :'head' AND d.recipient_id = :'author' AND d.pr_number = :'pr'
      AND p.project_id = d.project_id AND p.gitea_repository_id = :'repo'
    RETURNING d.decision_id, d.project_id
)
INSERT INTO contributions (decision_id, project_id, merge_sha, merge_key)
SELECT decision_id, project_id, :'merge', decode(:'key', 'hex') FROM accepted
RETURNING decision_id;

-- A concurrent writer may have committed while the UPDATE waited. Read its
-- result in a fresh snapshot before treating a zero-row update as a replay.
SELECT :ROW_COUNT = 0 AS check_replay \gset
\if :check_replay
SELECT 'replay' FROM contributions
WHERE decision_id = :'id' AND merge_key = decode(:'key', 'hex')
  AND lower(merge_sha) = lower(:'merge');
\endif
