-- Make the database refuse rows the API would never write, so a hand-written INSERT, a restore
-- or a future job cannot store them either.
--
-- 1. A company or role that is empty or only whitespace. The API already refuses these.
-- 2. An 'interviewing' event with no round number. The API always assigns one, but the old check
--    allowed NULL. Such a row turns its stage into NULL in the flow query ('interviewing_round_'
--    || NULL is NULL), and /api/stats/flow then fails for every application, not only that one.
--
-- This fails, and changes nothing, if existing rows break the new rules. To look first:
--   SELECT id FROM job_applications WHERE company !~ '\S' OR role_title !~ '\S';
--   SELECT id FROM application_events WHERE status = 'interviewing' AND round_number IS NULL;
ALTER TABLE job_applications
    ADD CONSTRAINT job_applications_company_not_blank CHECK (company ~ '\S'),
    ADD CONSTRAINT job_applications_role_title_not_blank CHECK (role_title ~ '\S');

-- application_events_check is the name Postgres gave the unnamed table CHECK in 000001.
--
-- IS NOT NULL is not redundant: a CHECK only fails when its result is false, and NULL > 0 is NULL,
-- not false. Without it an 'interviewing' event with no round makes the whole expression NULL,
-- which counts as passing.
ALTER TABLE application_events
    DROP CONSTRAINT application_events_check,
    ADD CONSTRAINT application_events_round_matches_status CHECK (
        (status = 'interviewing' AND round_number IS NOT NULL AND round_number > 0)
        OR (status <> 'interviewing' AND round_number IS NULL)
    );
