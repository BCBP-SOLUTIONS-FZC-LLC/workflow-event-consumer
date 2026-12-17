-- The databases and roles of the two target services in docker-compose.yml. Each service applies its
-- own migrations. The Definition Service refuses to start if its application role can bypass
-- row-level security, so its roles are the ones its own local setup uses.
CREATE ROLE workflow_definition_app LOGIN PASSWORD 'devpassword' NOSUPERUSER NOBYPASSRLS;
CREATE ROLE workflow_definition_migrator LOGIN PASSWORD 'devpassword' BYPASSRLS;
CREATE DATABASE workflow_definition OWNER workflow_definition_migrator;

CREATE ROLE wfexec LOGIN PASSWORD 'devpassword' SUPERUSER;
CREATE DATABASE workflow_execution OWNER wfexec;

\connect workflow_definition
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;
GRANT USAGE, CREATE ON SCHEMA public TO workflow_definition_migrator;
GRANT USAGE ON SCHEMA public TO workflow_definition_app;
ALTER DEFAULT PRIVILEGES FOR ROLE workflow_definition_migrator IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO workflow_definition_app;
ALTER DEFAULT PRIVILEGES FOR ROLE workflow_definition_migrator IN SCHEMA public
  GRANT USAGE, SELECT ON SEQUENCES TO workflow_definition_app;
