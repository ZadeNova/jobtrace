-- Fails, and changes nothing, while any event is 'assessment' or 'accepted': the old rule has no
-- such status, and deleting or renaming the event would lose what was recorded. To look first:
--   SELECT id, job_application_id, status FROM application_events
--   WHERE status IN ('assessment', 'accepted');
ALTER TABLE application_events
    DROP CONSTRAINT application_events_status_check,
    ADD CONSTRAINT application_events_status_check CHECK (status IN
        ('applied', 'interviewing', 'offer', 'rejected', 'withdrawn', 'ghosted'));
