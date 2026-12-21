-- Back to an instant. A date has no time of day, so each event becomes midnight Singapore time on
-- its date; the original times are not recoverable.
DROP VIEW job_application_summary;

ALTER TABLE application_events
    ALTER COLUMN occurred_at DROP DEFAULT,
    ALTER COLUMN occurred_at TYPE TIMESTAMPTZ USING (occurred_at::timestamp AT TIME ZONE 'Asia/Singapore'),
    ALTER COLUMN occurred_at SET DEFAULT now();

CREATE VIEW job_application_summary AS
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
    ORDER BY occurred_at DESC, id DESC
    LIMIT 1
) ce ON true;
