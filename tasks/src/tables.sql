-- Safe to run again: each start runs it. The public schema is what the reader role sees.

CREATE EXTENSION IF NOT EXISTS unaccent;

CREATE OR REPLACE FUNCTION fold(given text) RETURNS text LANGUAGE sql STABLE PARALLEL SAFE
    RETURN normalize(lower(unaccent(normalize(given, NFD))), NFC);
COMMENT ON FUNCTION fold(text) IS 'A text without capitals and accents, for comparing: fold(title) LIKE ''%atlantico%''.';

CREATE TABLE IF NOT EXISTS app_time (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    now timestamptz NOT NULL,
    today date NOT NULL GENERATED ALWAYS AS ((now AT TIME ZONE 'Europe/Berlin')::date) STORED
);
COMMENT ON TABLE app_time IS 'One row: the current time in this app. Use it in place of the now() of Postgres.';
COMMENT ON COLUMN app_time.only_row IS 'Always true, so that there is only one row.';
COMMENT ON COLUMN app_time.now IS 'The current time in this app.';
COMMENT ON COLUMN app_time.today IS 'The current day in Berlin. An open task with a due_date before it is overdue.';

CREATE TABLE IF NOT EXISTS people (
    email text PRIMARY KEY,
    name text NOT NULL,
    role text NOT NULL,
    time_zone text NOT NULL,
    is_me boolean NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS people_one_me ON people (is_me) WHERE is_me;
COMMENT ON TABLE people IS 'The team: everyone who can own a task or lead a project.';
COMMENT ON COLUMN people.email IS 'The email, which names a person in all other tables.';
COMMENT ON COLUMN people.name IS 'First and last name.';
COMMENT ON COLUMN people.role IS 'What the person does in the company.';
COMMENT ON COLUMN people.time_zone IS 'A named time zone, such as Europe/Berlin.';
COMMENT ON COLUMN people.is_me IS 'True for the one person the API acts for.';

CREATE TABLE IF NOT EXISTS holidays (
    day date PRIMARY KEY,
    name text NOT NULL
);
COMMENT ON TABLE holidays IS 'Bank holidays in Berlin. Working days are Monday to Friday except for these, for everyone.';
COMMENT ON COLUMN holidays.day IS 'The day of the holiday.';
COMMENT ON COLUMN holidays.name IS 'Its name in English.';

CREATE TABLE IF NOT EXISTS projects (
    id text PRIMARY KEY,
    number integer NOT NULL UNIQUE GENERATED ALWAYS AS (substring(id FROM 9)::integer) STORED,
    name text NOT NULL UNIQUE CHECK (char_length(name) BETWEEN 1 AND 100),
    description text NOT NULL CHECK (char_length(description) <= 10000),
    lead_email text REFERENCES people,
    created_by text NOT NULL REFERENCES people,
    created_at timestamptz NOT NULL,
    CHECK (id = 'project_' || number AND number > 0)
);
COMMENT ON TABLE projects IS 'Projects. Every task belongs to one.';
COMMENT ON COLUMN projects.id IS 'Such as project_3; the same id as in the API.';
COMMENT ON COLUMN projects.number IS 'The number in the id, for sorting.';
COMMENT ON COLUMN projects.name IS 'The name; no two projects share one.';
COMMENT ON COLUMN projects.description IS 'What the project is about; empty if nothing is written.';
COMMENT ON COLUMN projects.lead_email IS 'Who leads the project; null if nobody does.';
COMMENT ON COLUMN projects.created_by IS 'Who created the project.';
COMMENT ON COLUMN projects.created_at IS 'When it was created.';

CREATE TABLE IF NOT EXISTS tasks (
    id text PRIMARY KEY,
    number integer NOT NULL UNIQUE GENERATED ALWAYS AS (substring(id FROM 6)::integer) STORED,
    project_id text NOT NULL REFERENCES projects,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    description text NOT NULL CHECK (char_length(description) <= 10000),
    owner_email text REFERENCES people,
    state text NOT NULL CHECK (state IN ('TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE', 'CANCELLED')),
    due_date date CHECK (due_date BETWEEN '2026-01-01' AND '2028-12-31'),
    work_days integer NOT NULL CHECK (work_days BETWEEN 1 AND 60),
    created_by text NOT NULL REFERENCES people,
    created_at timestamptz NOT NULL,
    changed_by text NOT NULL REFERENCES people,
    changed_at timestamptz NOT NULL CHECK (changed_at >= created_at),
    CHECK (id = 'task_' || number AND number > 0)
);
COMMENT ON TABLE tasks IS 'Tasks. One is open in TODO, IN_PROGRESS and IN_REVIEW, and closed in DONE and CANCELLED.';
COMMENT ON COLUMN tasks.id IS 'Such as task_12; the same id as in the API.';
COMMENT ON COLUMN tasks.number IS 'The number in the id, for sorting.';
COMMENT ON COLUMN tasks.project_id IS 'The project the task belongs to.';
COMMENT ON COLUMN tasks.title IS 'What has to be done, in one line. Two tasks may have the same title.';
COMMENT ON COLUMN tasks.description IS 'More about it; empty if nothing is written.';
COMMENT ON COLUMN tasks.owner_email IS 'Who does the task; null if nobody does yet.';
COMMENT ON COLUMN tasks.state IS 'TODO, IN_PROGRESS, IN_REVIEW, DONE or CANCELLED.';
COMMENT ON COLUMN tasks.due_date IS 'The working day on which the task has to be finished; null if there is none.';
COMMENT ON COLUMN tasks.work_days IS 'How many working days the task takes after its blockers are due.';
COMMENT ON COLUMN tasks.created_by IS 'Who created the task.';
COMMENT ON COLUMN tasks.created_at IS 'When it was created.';
COMMENT ON COLUMN tasks.changed_by IS 'Who changed the task last, also when their change to another task moved this due date.';
COMMENT ON COLUMN tasks.changed_at IS 'When it was changed last. Comments do not count.';

CREATE TABLE IF NOT EXISTS blockers (
    task_id text NOT NULL REFERENCES tasks,
    blocked_by_id text NOT NULL REFERENCES tasks,
    PRIMARY KEY (task_id, blocked_by_id),
    CHECK (task_id <> blocked_by_id)
);
CREATE INDEX IF NOT EXISTS blockers_by_blocker ON blockers (blocked_by_id);
COMMENT ON TABLE blockers IS 'Which task waits for which. A row stays when the blocker is closed, but only an open blocker still blocks.';
COMMENT ON COLUMN blockers.task_id IS 'The task that waits.';
COMMENT ON COLUMN blockers.blocked_by_id IS 'The task it waits for, its blocker.';

CREATE TABLE IF NOT EXISTS comments (
    id text PRIMARY KEY,
    number integer NOT NULL UNIQUE GENERATED ALWAYS AS (substring(id FROM 9)::integer) STORED,
    task_id text NOT NULL REFERENCES tasks,
    author_email text NOT NULL REFERENCES people,
    text text NOT NULL CHECK (char_length(text) BETWEEN 1 AND 5000),
    created_at timestamptz NOT NULL,
    CHECK (id = 'comment_' || number AND number > 0)
);
CREATE INDEX IF NOT EXISTS comments_by_task ON comments (task_id);
COMMENT ON TABLE comments IS 'Comments on tasks.';
COMMENT ON COLUMN comments.id IS 'Such as comment_7; the same id as in the API.';
COMMENT ON COLUMN comments.number IS 'The number in the id, for sorting.';
COMMENT ON COLUMN comments.task_id IS 'The task the comment is on.';
COMMENT ON COLUMN comments.author_email IS 'Who wrote it.';
COMMENT ON COLUMN comments.text IS 'What it says.';
COMMENT ON COLUMN comments.created_at IS 'When it was written.';

-- What the reader role never sees.
CREATE SCHEMA IF NOT EXISTS kept;

CREATE TABLE IF NOT EXISTS kept.tokens (
    hash text PRIMARY KEY,
    ends_at double precision NOT NULL
);
COMMENT ON COLUMN kept.tokens.ends_at IS 'Milliseconds since 1970, by the real clock.';

CREATE TABLE IF NOT EXISTS kept.requests (
    id text PRIMARY KEY,
    request jsonb NOT NULL,
    answer jsonb NOT NULL
);

CREATE OR REPLACE FUNCTION kept.shown(at timestamptz) RETURNS text LANGUAGE sql IMMUTABLE
    RETURN to_char(at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"');

CREATE OR REPLACE VIEW kept.records AS
SELECT 1 AS place, 'project' AS kind, id, number,
    to_jsonb(projects) - 'number' || jsonb_build_object('created_at', kept.shown(created_at)) AS body
FROM projects
UNION ALL
SELECT 2, 'task', id, number,
    to_jsonb(tasks) - 'number' || jsonb_build_object(
        'created_at', kept.shown(created_at),
        'changed_at', kept.shown(changed_at),
        'blocked_by', (
            SELECT coalesce(jsonb_agg(blocker.id ORDER BY blocker.number), '[]')
            FROM blockers JOIN tasks AS blocker ON blocker.id = blocked_by_id
            WHERE task_id = tasks.id
        )
    )
FROM tasks
UNION ALL
SELECT 3, 'comment', id, number,
    to_jsonb(comments) - 'number' || jsonb_build_object('created_at', kept.shown(created_at))
FROM comments;

-- The records as they were after the last reset.
CREATE TABLE IF NOT EXISTS kept.start (
    place integer NOT NULL,
    kind text NOT NULL,
    id text PRIMARY KEY,
    number integer NOT NULL,
    body jsonb NOT NULL
);
