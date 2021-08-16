CREATE TYPE instance_state AS ENUM ('initialized', 'running', 'terminated', 'stopped', 'failed');

CREATE TABLE IF NOT EXISTS employees (
     id serial PRIMARY KEY,
     name TEXT NOT NULL,
     email TEXT NOT NULL UNIQUE,
     salt BYTEA,
     password BYTEA
)


CREATE TABLE IF NOT EXISTS instances (
   id serial PRIMARY KEY,
   aws_id TEXT NOT NULL UNIQUE,
   name TEXT NOT NULL UNIQUE,
   private_ip TEXT,
   state instance_state NOT NULL,
   employee_id serial NOT NULL REFERENCES employees(id),
   date_created TIMESTAMP DEFAULT NOW()
);