CREATE TYPE identity_role AS ENUM ('engineer', 'admin', 'cicd');

ALTER TABLE engineers ADD COLUMN role identity_role NOT NULL DEFAULT 'engineer';