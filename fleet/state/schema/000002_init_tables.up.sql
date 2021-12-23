CREATE TYPE instance_state AS ENUM ('initialized', 'provisioned', 'running', 'terminated', 'stopped', 'failed');

CREATE TABLE IF NOT EXISTS engineers (
     id serial PRIMARY KEY,
     name TEXT NOT NULL,
     email TEXT NOT NULL UNIQUE,
     password TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS instances (
   id serial PRIMARY KEY,
   aws_id TEXT UNIQUE,
   name TEXT NOT NULL UNIQUE,
   private_ip TEXT,
   state instance_state NOT NULL,
   owner serial NOT NULL REFERENCES engineers(id),
   date_created TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX index_instances_engineerid ON instances(owner);