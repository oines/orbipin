-- $1 is the RLS-bound scope. $2 is the time of the snapshot. The report
-- interval is [$3, $4) in Unix milliseconds. Never fetch user-provided values.
WITH device AS (
    SELECT min(created_at) AS login, max(last_seen_at) AS contact
    FROM devices WHERE workspace_id=$1
), agent AS (
    SELECT count(*) > 0 AS issued, count(last_used_at) > 0 AS used
    FROM tokens WHERE workspace_id=$1 AND kind='agent'
), card AS (
    SELECT least(min(s.created_at), (SELECT first_ms FROM product_first
               WHERE workspace_id=$1 AND kind='card')) AS published,
           count(*) FILTER (WHERE s.status='active' AND (s.expires_at IS NULL OR s.expires_at>$2)
               AND coalesce(pr.enabled,1)=1 AND coalesce(p.paused,0)=0 AND coalesce(p.removed,0)=0) > 0 AS active
    FROM surfaces s LEFT JOIN card_preferences p USING (workspace_id,card_id)
    LEFT JOIN programs pr ON pr.workspace_id=s.workspace_id AND pr.id=s.program_id
    WHERE s.workspace_id=$1
), processed AS (
    SELECT count(*) FILTER (WHERE status='done') AS done,
           count(*) FILTER (WHERE status='failed') AS failed,
           count(*) FILTER (WHERE status='skipped') AS skipped,
           count(*) FILTER (WHERE status='done' AND kind='action') > 0 AS action
    FROM jobs WHERE workspace_id=$1 AND updated_at >= $3 AND updated_at < $4
), pushes AS (
    SELECT count(*) FILTER (WHERE status='sent') AS accepted,
           count(*) FILTER (WHERE status='failed') AS rejected,
           count(*) FILTER (WHERE status='skipped') AS unsent
    FROM delivery_logs WHERE workspace_id=$1 AND created_at >= $3 AND created_at < $4
), queue AS (
    SELECT count(*) FILTER (WHERE status='pending' AND run_at<=$2) AS due,
           coalesce(($2 - min(run_at) FILTER (WHERE status='pending' AND run_at<=$2))/1000,0) AS oldest,
           count(*) FILTER (WHERE status='running' AND lease_until <= $2) AS expired
    FROM jobs WHERE workspace_id=$1 AND status IN ('pending','running')
)
SELECT login IS NOT NULL, issued, used, published IS NOT NULL, active,
       coalesce(contact >= $2 - 86400000, false),
       coalesce(login <= $2 - 86400000, false),
       coalesce(published >= login AND published < login + 86400000, false),
       coalesce(login >= $3 AND login < $4, false),
       coalesce(published >= $3 AND published < $4, false), action,
       EXISTS(SELECT FROM live_activities WHERE workspace_id=$1 AND created_at >= $3 AND created_at < $4),
       due, oldest, expired,
       (SELECT count(*) FROM delivery_queue WHERE workspace_id=$1 AND due<=$2)
         + (SELECT count(*) FROM notification_outbox WHERE workspace_id=$1 AND due<=$2),
       done, failed, skipped, accepted, rejected, unsent
FROM device CROSS JOIN agent CROSS JOIN card CROSS JOIN processed CROSS JOIN pushes CROSS JOIN queue
