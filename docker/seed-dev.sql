-- Example data for judging the frontend with realistic content.
--
-- Targets ONLY the jobtrace_demo database and refuses to run anywhere else, so it can
-- never touch your real jobtrace data. It wipes and reseeds, so it is safe to re-run.
-- Companies and notes are made up; dates are relative to today (Singapore time).
--
-- One-time setup, then seed (the app applies migrations when it starts):
--   docker exec jobtrace-postgres psql -U jobtrace -c "CREATE DATABASE jobtrace_demo"
--   POSTGRES_DB=jobtrace_demo go run ./cmd/server      # start once, then stop it (Ctrl+C)
--   docker exec -i jobtrace-postgres psql -U jobtrace -d jobtrace_demo < docker/seed-dev.sql
--
-- Then run the app against it:
--   POSTGRES_DB=jobtrace_demo go run ./cmd/server

\set ON_ERROR_STOP on

BEGIN;

DO $$
BEGIN
    IF current_database() <> 'jobtrace_demo' THEN
        RAISE EXCEPTION 'refusing to seed database "%": this script only runs against jobtrace_demo', current_database();
    END IF;
END $$;

TRUNCATE job_applications RESTART IDENTITY CASCADE;

CREATE TEMP TABLE seed_apps (company text, role_title text, days_ago int, notes text) ON COMMIT DROP;
INSERT INTO seed_apps VALUES
    ('UBS',        'Software Engineer Intern',  12, 'Referred by a friend on the platform team.'),
    ('Visa',       'Backend Intern',            10, ''),
    ('GovTech',    'Software Engineer Intern',  30, ''),
    ('TikTok',     'SDET Intern',               25, ''),
    ('Grab',       'Backend Engineer Intern',   21, 'Team works on driver payments.'),
    ('Shopee',     'Platform Engineer Intern',  18, ''),
    ('DBS',        'Software Engineer Intern',  16, ''),
    ('Stripe',     'SRE Intern',                40, 'Applied through the careers page.'),
    ('Datadog',    'SRE Intern',                 8, ''),
    ('Cloudflare', 'Systems Engineer Intern',   35, ''),
    ('Sea',        'Backend Intern',            14, ''),
    ('Atlassian',  'Backend Engineer Intern',   45, 'Strong interest. Team builds Jira platform services.'),
    ('Bloomberg',  'Software Engineer Intern',  28, ''),
    ('Palantir',   'Forward Deployed Intern',   50, ''),
    ('Airwallex',  'Backend Intern',             6, ''),
    ('Canva',      'Backend Engineer Intern',   20, ''),
    ('Coinbase',   'Site Reliability Intern',   27, ''),
    ('Databricks', 'Software Engineer Intern',   4, ''),
    ('Wise',       'Backend Intern',            22, ''),
    ('Rakuten',    'Platform Intern',            9, ''),
    ('ByteDance',  'Backend Intern',            31, ''),
    ('Microsoft',  'Software Engineer Intern',  38, ''),
    ('Uber',       'Backend Intern',            42, ''),
    ('Tokopedia',  'Backend Intern',            26, ''),
    ('Zendesk',    'Backend Intern',            17, ''),
    ('Klook',      'Software Engineer Intern',  19, ''),
    ('Agoda',      'Backend Intern',            36, ''),
    ('Razer',      'Platform Intern',           33, ''),
    ('Ninja Van',  'Backend Intern',            29, ''),
    ('Carousell',  'Software Engineer Intern',  23, ''),
    ('PayPal',     'SRE Intern',                32, '');

-- Events after the initial "applied" one. Round numbers are computed below, like the server does.
CREATE TEMP TABLE seed_events (company text, status text, days_ago int, notes text) ON COMMIT DROP;
INSERT INTO seed_events VALUES
    ('UBS',        'assessment',    9, 'Online assessment: 2 coding questions, 90 minutes.'),
    ('UBS',        'interviewing',  4, 'Technical interview with two engineers. Mostly Go and SQL.'),
    ('UBS',        'interviewing',  1, 'Final round booked for next Thursday.'),
    ('GovTech',    'assessment',   24, ''),
    ('GovTech',    'rejected',     17, 'Email only, no feedback.'),
    ('TikTok',     'assessment',   19, 'Take-home: a small REST service.'),
    ('TikTok',     'ghosted',       5, ''),
    ('Grab',       'assessment',   18, ''),
    ('Grab',       'interviewing', 15, 'Recruiter call.'),
    ('Grab',       'interviewing',  8, 'Coding round plus a short system design discussion.'),
    ('Grab',       'offer',         2, 'Verbal offer. Written offer expected by Friday.'),
    ('Shopee',     'assessment',   12, ''),
    ('Shopee',     'rejected',      6, ''),
    ('Stripe',     'interviewing', 33, 'Recruiter screen.'),
    ('Stripe',     'interviewing', 26, 'Systems round: debugging a failing deploy.'),
    ('Stripe',     'rejected',     20, 'Not moving forward after the systems round.'),
    ('Cloudflare', 'ghosted',       8, ''),
    ('Sea',        'assessment',    7, 'HackerRank OA, 2 questions.'),
    ('Atlassian',  'interviewing', 38, 'Recruiter call.'),
    ('Atlassian',  'interviewing', 30, 'Pair programming session.'),
    ('Atlassian',  'interviewing', 22, 'Behavioural round with the hiring manager.'),
    ('Atlassian',  'offer',        14, 'Accepted verbally, waiting on contract.'),
    ('Bloomberg',  'rejected',     19, ''),
    ('Palantir',   'rejected',     40, ''),
    ('Canva',      'assessment',   13, 'OA passed.'),
    ('Canva',      'interviewing',  5, 'Technical interview, two rounds back to back.'),
    ('Coinbase',   'withdrawn',    20, 'Withdrew: role moved to another country.'),
    ('Datadog',    'assessment',    3, 'Online assessment sent.'),
    ('Wise',       'ghosted',       3, ''),
    ('ByteDance',  'rejected',     18, ''),
    ('Microsoft',  'ghosted',       6, ''),
    ('Uber',       'interviewing', 35, 'Recruiter call.'),
    ('Uber',       'interviewing', 27, 'System design round. Waiting to hear back.'),
    ('Tokopedia',  'rejected',     15, ''),
    ('Zendesk',    'interviewing', 10, 'Recruiter screen, then a take-home.'),
    ('Klook',      'ghosted',       2, ''),
    -- The less common paths: an offer accepted, declined and straight from applying, and an end
    -- after interviews.
    ('Agoda',      'interviewing', 30, ''),
    ('Agoda',      'offer',        20, ''),
    ('Agoda',      'accepted',     18, 'Signed.'),
    ('Razer',      'offer',        21, 'Direct offer after a career fair.'),
    ('Razer',      'withdrawn',    16, 'Declined.'),
    ('Ninja Van',  'interviewing', 24, ''),
    ('Ninja Van',  'ghosted',       9, ''),
    ('Carousell',  'interviewing', 17, ''),
    ('Carousell',  'withdrawn',    11, ''),
    ('PayPal',     'interviewing', 25, ''),
    ('PayPal',     'interviewing', 19, ''),
    ('PayPal',     'offer',        12, ''),
    ('PayPal',     'rejected',     10, 'Headcount was cut and the offer withdrawn.');

-- A day offset becomes a Singapore-time instant at a stable, varied hour of that day.
CREATE FUNCTION pg_temp.sgt_instant(company text, status text, days_ago int) RETURNS timestamptz AS $$
    SELECT (
        ((now() AT TIME ZONE 'Asia/Singapore')::date - days_ago)::timestamp
        + make_interval(
            hours => 9 + abs(hashtext(company || status || days_ago::text)) % 10,
            mins  => abs(hashtext(days_ago::text || status || company)) % 60)
    ) AT TIME ZONE 'Asia/Singapore';
$$ LANGUAGE sql STABLE;

INSERT INTO job_applications (company, role_title, applied_at, notes, created_at)
SELECT company,
       role_title,
       (now() AT TIME ZONE 'Asia/Singapore')::date - days_ago,
       NULLIF(notes, ''),
       pg_temp.sgt_instant(company, 'applied', days_ago)
FROM seed_apps;

INSERT INTO application_events (job_application_id, status, round_number, occurred_at, notes)
SELECT ja.id,
       e.status,
       CASE WHEN e.status = 'interviewing'
            THEN (ROW_NUMBER() OVER (PARTITION BY e.company, e.status ORDER BY e.days_ago DESC))::int
       END,
       (now() AT TIME ZONE 'Asia/Singapore')::date - e.days_ago,
       NULLIF(e.notes, '')
FROM (
    SELECT company, 'applied' AS status, days_ago, '' AS notes FROM seed_apps
    UNION ALL
    SELECT company, status, days_ago, notes FROM seed_events
) e
JOIN job_applications ja ON ja.company = e.company
-- Oldest first, "applied" before anything else on the same day: events share a date now, so ids
-- are what order them, and the ids must follow the order things happened in.
ORDER BY e.days_ago DESC, (e.status = 'applied') DESC;

COMMIT;
