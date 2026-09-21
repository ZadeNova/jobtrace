-- Break occurred_at ties by id, so "the latest event" means the same thing everywhere.
--
-- occurred_at defaults to now(), which is the transaction timestamp, so two events written
-- in one transaction share it exactly. DeleteApplicationEvent already ordered by
-- (occurred_at DESC, id DESC) while this view ordered by occurred_at alone, so a tie could
-- make the current status and the deletable event disagree.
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
    ORDER BY occurred_at DESC, id DESC
    LIMIT 1
) ce ON true;
