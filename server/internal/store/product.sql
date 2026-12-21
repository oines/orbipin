-- Bound to one workspace. $2 is observation time; $3 is the last complete UTC day number.
-- Aggregate inside PostgreSQL. Never select identifiers, script/data fields or raw event payloads.
WITH inventory AS (
    SELECT s.card_id, min(s.created_at) AS created, max(s.updated_at) AS updated,
        bool_or(s.status='active' AND (s.expires_at IS NULL OR s.expires_at>$2)
            AND coalesce(c.paused,0)=0 AND coalesce(c.removed,0)=0 AND coalesce(p.enabled,1)=1) AS active,
        bool_or(s.status='active' AND (s.expires_at IS NULL OR s.expires_at>$2)
            AND coalesce(c.paused,0)=0 AND coalesce(c.removed,0)=0 AND coalesce(p.enabled,1)=1
            AND coalesce(nullif(s.presentations::jsonb,'null'::jsonb),'["widget"]'::jsonb) @> '["widget"]'::jsonb
            AND (c.locations IS NULL OR c.locations::jsonb @> '["widget"]'::jsonb)) AS widget,
        bool_or(c.paused=1) AS paused
    FROM surfaces s LEFT JOIN card_preferences c USING (workspace_id,card_id)
        LEFT JOIN programs p ON p.workspace_id=s.workspace_id AND p.id=s.program_id
    WHERE s.workspace_id=$1 AND s.status<>'retiring' AND s.card_id<>'' GROUP BY s.card_id
), devices_now AS (
    SELECT CASE lower(d.platform) WHEN 'ios' THEN 'ios' WHEN 'ipados' THEN 'ipados' WHEN 'macos' THEN 'macos' ELSE 'other' END AS platform,
        CASE WHEN d.os_version ~ '^[0-9]{1,2}([.]|$)' THEN split_part(d.os_version,'.',1) END AS os,
        CASE WHEN d.platform='ipados' OR d.model ILIKE 'ipad%' THEN 'ipad' WHEN d.model ILIKE 'iphone%' THEN 'iphone'
             WHEN d.platform='macos' THEN 'mac' ELSE 'other' END AS family,
        d.last_seen_at
    FROM devices d
    WHERE d.workspace_id=$1 AND d.revoked_at IS NULL
), history AS (
    SELECT day_no,jsonb_object_agg(kind,n) AS counts FROM product_days
    WHERE workspace_id=$1 AND day_no BETWEEN $3-61 AND $3 GROUP BY day_no
)
SELECT (SELECT coalesce(min(created_at),0) FROM devices WHERE workspace_id=$1),
       (SELECT jsonb_object_agg(kind,first_ms) FROM product_first WHERE workspace_id=$1),
       (SELECT jsonb_object_agg(day_no,counts) FROM history),
       (SELECT jsonb_build_object('programs',count(*),'enabled_programs',count(*) FILTER(WHERE enabled=1),
         'example_programs',count(*) FILTER(WHERE creation_path='example'),
         'agent_programs',count(*) FILTER(WHERE creation_path='agent'))
        FROM programs WHERE workspace_id=$1)
       || (SELECT jsonb_build_object('agents',count(*) FILTER(WHERE revoked_at IS NULL),
            'used_agents',count(*) FILTER(WHERE revoked_at IS NULL AND last_used_at IS NOT NULL)) FROM tokens WHERE workspace_id=$1 AND kind='agent')
       || (SELECT jsonb_build_object('cards',count(*),'active_cards',count(*) FILTER(WHERE active),
           'paused_cards',count(*) FILTER(WHERE paused),'widget_cards',count(*) FILTER(WHERE widget),
           'unchanged_day',count(*) FILTER(WHERE active AND updated<$2-86400000),
           'unchanged_week',count(*) FILTER(WHERE active AND updated<$2-604800000),
           'age_days',coalesce(sum(greatest(0,$2-created)/86400000) FILTER(WHERE active),0))
           FROM inventory)
       || (SELECT jsonb_build_object('interval_triggers',count(*) FILTER(WHERE kind='interval'),
           'cron_triggers',count(*) FILTER(WHERE kind='cron'),'hook_triggers',count(*) FILTER(WHERE kind='webhook'),
           'action_triggers',count(*) FILTER(WHERE kind='action'))
           FROM triggers WHERE workspace_id=$1 AND enabled=1)
       || (SELECT jsonb_build_object('script_ms',script_total_ms,'attempts',script_attempts,
                  'fetches',fetch_attempts,'response_bytes',fetch_response_bytes)
           FROM (SELECT coalesce(sum(script_total_ms),0) AS script_total_ms,coalesce(sum(script_attempts),0) AS script_attempts,
                 coalesce(sum(fetch_attempts),0) AS fetch_attempts,coalesce(sum(fetch_response_bytes),0) AS fetch_response_bytes
                 FROM ops_usage WHERE workspace_id=$1 AND day_ms=$3::bigint*86400000) usage),
       (SELECT jsonb_agg(jsonb_build_object('platform',platform,'os',os,'family',family,
                'recent',coalesce(last_seen_at>=$2-604800000,false))) FROM devices_now)
