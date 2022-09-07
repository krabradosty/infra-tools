CREATE TABLE IF NOT EXISTS github_runners (
   job_id BIGINT PRIMARY KEY,
   aws_id TEXT UNIQUE,
   date_created TIMESTAMP NOT NULL DEFAULT NOW()
);
