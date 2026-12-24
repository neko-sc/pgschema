-- Permissive and restrictive row-level security policies for every command, for roles and for PUBLIC.
DO $$ BEGIN CREATE ROLE pgschema_policy_reader; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$;
DO $$ BEGIN CREATE ROLE "pgschema policy ""writer"""; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$;
CREATE SCHEMA secure;
CREATE TABLE secure.members (name text PRIMARY KEY);
CREATE TABLE secure.documents (id int, owner_name text, body text, published boolean);
ALTER TABLE secure.documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE secure.documents FORCE ROW LEVEL SECURITY;
CREATE POLICY everyone_reads ON secure.documents FOR SELECT USING (published);
CREATE POLICY members_write ON secure.documents AS PERMISSIVE FOR INSERT TO pgschema_policy_reader, "pgschema policy ""writer"""
    WITH CHECK (EXISTS (SELECT FROM secure.members m WHERE m.name = owner_name));
CREATE POLICY owner_updates ON secure.documents FOR UPDATE USING (owner_name = current_user) WITH CHECK (owner_name = current_user);
CREATE POLICY no_deletes ON secure.documents AS RESTRICTIVE FOR DELETE TO pgschema_policy_reader USING (false);
CREATE POLICY "all ""commands""" ON secure.documents TO PUBLIC USING (true);
COMMENT ON POLICY everyone_reads ON secure.documents IS 'published documents';

CREATE TABLE secure.tenants (id int, tenant text) PARTITION BY LIST (tenant);
CREATE TABLE secure.tenants_a PARTITION OF secure.tenants FOR VALUES IN ('a');
ALTER TABLE secure.tenants ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_only ON secure.tenants USING (tenant = current_setting('app.tenant', true));

-- A policy whose query groups by a primary key, so it needs the constraint to exist.
CREATE TABLE secure.labels (id int PRIMARY KEY, value text);
CREATE POLICY labelled ON secure.documents FOR SELECT USING (EXISTS (SELECT 1 FROM secure.labels GROUP BY id HAVING value = 'x'));
