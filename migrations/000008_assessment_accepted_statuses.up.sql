-- Adds two statuses. 'assessment' is an online assessment or take-home, before the interviews.
-- 'accepted' follows an offer the user takes; without it 'offer' means both "still deciding" and
-- "took it". application_events_status_check is the name Postgres gave the
-- unnamed column CHECK in 000001.
--
-- The previous release keeps working: it reads the new values like any other status text.
ALTER TABLE application_events
    DROP CONSTRAINT application_events_status_check,
    ADD CONSTRAINT application_events_status_check CHECK (status IN
        ('applied', 'assessment', 'interviewing', 'offer', 'accepted', 'rejected', 'withdrawn', 'ghosted'));
