-- An event's occurred_at becomes a calendar date (Singapore), like applied_at. The time of day was
-- never wanted: the date is what gets cross-checked against an email, and it can now be chosen
-- when an event is logged. Events on the same date keep their order through id, which every
-- "latest event" query already uses as a tie-breaker (000005).
--
-- Existing instants become the Singapore calendar day they fall on. The summary view reads
-- occurred_at, so it is dropped and re-created (unchanged) around the type change.
DROP VIEW job_application_summary;

ALTER TABLE application_events
    ALTER COLUMN occurred_at DROP DEFAULT,
    ALTER COLUMN occurred_at TYPE DATE USING (occurred_at AT TIME ZONE 'Asia/Singapore')::date,
    ALTER COLUMN occurred_at SET DEFAULT (now() AT TIME ZONE 'Asia/Singapore')::date;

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
