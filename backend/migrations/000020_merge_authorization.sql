ALTER TABLE reward_decisions
 ADD COLUMN approved_repo bigint,
 ADD COLUMN approved_base text,
 ADD COLUMN approved_token text,
 ADD COLUMN signer text,
 ADD COLUMN call_target text,
 ADD COLUMN call_data bytea,
 ADD COLUMN auto_merge boolean NOT NULL DEFAULT false,
 ADD COLUMN signing_started boolean NOT NULL DEFAULT false,
 ADD COLUMN pending_hash text,
 ADD COLUMN merge_note text NOT NULL DEFAULT '',
 ADD CONSTRAINT consent_requires_snapshot CHECK (NOT auto_merge OR
   (amount>0 AND approved_repo IS NOT NULL AND approved_base IS NOT NULL
    AND approved_token IS NOT NULL AND signer IS NOT NULL
    AND call_target IS NOT NULL AND call_data IS NOT NULL)),
 ADD CONSTRAINT candidate_hash_format CHECK (pending_hash ~ '^0x[0-9a-f]{64}$');
CREATE INDEX awaiting_merge ON reward_decisions(decision_id) WHERE status='reserving';

CREATE FUNCTION notify_reward_progress() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 recipient uuid;
 summary_text text;
 category_name text;
BEGIN
 IF NEW.status = OLD.status THEN RETURN NEW; END IF;
 CASE NEW.status
  WHEN 'no_reward' THEN summary_text := '贡献已登记，本次不奖励。';
  WHEN 'merged' THEN summary_text := '贡献已登记，等待奖励发放。';
  WHEN 'confirmed' THEN summary_text := '奖励已确认到账。';
  WHEN 'retry' THEN summary_text := '发放交易已回滚，等待复核。';
  ELSE RETURN NEW;
 END CASE;
 category_name := CASE WHEN NEW.status IN ('merged','no_reward') THEN 'collaboration' ELSE 'contribution' END;
 FOR recipient IN SELECT user_id FROM users WHERE user_id=NEW.reviewer_id
     OR gitea_user_id=NEW.recipient_id ORDER BY user_id FOR NO KEY UPDATE LOOP
  INSERT INTO notifications(user_id,event_key,category,kind,project_id,resource,summary)
  VALUES(recipient,'pr:'||NEW.decision_id||':'||NEW.status,category_name,
         'pr_'||NEW.status,NEW.project_id,NEW.pr_number::text,
         'PR #'||NEW.pr_number||' · '||summary_text)
  ON CONFLICT(user_id,event_key) DO NOTHING;
 END LOOP;
 RETURN NEW;
END $$;
CREATE TRIGGER reward_progress AFTER UPDATE OF status ON reward_decisions
 FOR EACH ROW EXECUTE FUNCTION notify_reward_progress();
