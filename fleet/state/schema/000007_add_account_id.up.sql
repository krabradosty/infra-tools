-- add non-null column with default value because it's required and then drop default value
ALTER TABLE github_runners ADD COLUMN account_id TEXT NOT NULL DEFAULT '247521507133';
ALTER TABLE github_runners ALTER COLUMN account_id DROP DEFAULT;
