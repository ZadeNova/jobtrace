-- Back to ordering by occurred_at alone (the 000001 definition).
CREATE OR REPLACE VIEW job_application_summary AS
SELECT
    ja.id,
    ja.company,
    ja.role_title,
    ja.applied_at,
    ja.notes,
    ce.status        AS current_status,
    ce.round_number  AS current_round,
    ce.occurred_at   AS status_updated_at
FROM job_applications ja
LEFT JOIN LATERAL (
    SELECT status, round_number, occurred_at
    FROM application_events ae
    WHERE ae.job_application_id = ja.id
    ORDER BY occurred_at DESC
    LIMIT 1
) ce ON true;
