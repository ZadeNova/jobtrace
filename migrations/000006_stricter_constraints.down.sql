-- Back to the 000001 rules: blank names allowed, and an 'interviewing' event may have no round.
ALTER TABLE application_events
    DROP CONSTRAINT application_events_round_matches_status,
    ADD CONSTRAINT application_events_check CHECK (
        (status = 'interviewing' AND (round_number IS NULL OR round_number > 0))
        OR (status <> 'interviewing' AND round_number IS NULL)
    );

ALTER TABLE job_applications
    DROP CONSTRAINT job_applications_company_not_blank,
    DROP CONSTRAINT job_applications_role_title_not_blank;
