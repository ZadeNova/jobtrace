ALTER TABLE job_applications
    ALTER COLUMN applied_at SET DEFAULT (now() AT TIME ZONE 'Asia/Singapore')::date;
