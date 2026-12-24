-- Triggers of every form on tables, views and partitioned tables, in every enabled state.
CREATE SCHEMA audit;
CREATE TABLE audit.accounts (id int PRIMARY KEY, balance int, updated_at timestamptz);
CREATE TABLE audit.log (account_id int, happened timestamptz);
CREATE FUNCTION audit.touch() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN NEW.updated_at := pg_catalog.now(); RETURN NEW; END$$;
CREATE FUNCTION audit.record() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN INSERT INTO audit.log VALUES (NEW.id, pg_catalog.now()); RETURN NULL; END$$;
CREATE FUNCTION audit.nothing() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;

CREATE TRIGGER enabled_trigger BEFORE UPDATE ON audit.accounts FOR EACH ROW EXECUTE FUNCTION audit.touch();
CREATE TRIGGER disabled_trigger AFTER INSERT ON audit.accounts FOR EACH ROW EXECUTE FUNCTION audit.record();
ALTER TABLE audit.accounts DISABLE TRIGGER disabled_trigger;
CREATE TRIGGER replica_trigger AFTER DELETE ON audit.accounts FOR EACH ROW EXECUTE FUNCTION audit.record();
ALTER TABLE audit.accounts ENABLE REPLICA TRIGGER replica_trigger;
CREATE TRIGGER always_trigger AFTER UPDATE OF balance ON audit.accounts FOR EACH ROW
    WHEN (OLD.balance IS DISTINCT FROM NEW.balance) EXECUTE FUNCTION audit.record();
ALTER TABLE audit.accounts ENABLE ALWAYS TRIGGER always_trigger;
CREATE TRIGGER "Statement ""trigger""" AFTER TRUNCATE ON audit.accounts FOR EACH STATEMENT EXECUTE FUNCTION audit.nothing();
CREATE TRIGGER transitions AFTER INSERT ON audit.log REFERENCING NEW TABLE AS inserted FOR EACH STATEMENT EXECUTE FUNCTION audit.nothing();
CREATE CONSTRAINT TRIGGER deferred_check AFTER INSERT OR UPDATE ON audit.log FROM audit.accounts DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit.nothing();
COMMENT ON TRIGGER enabled_trigger ON audit.accounts IS 'touches';
COMMENT ON CONSTRAINT deferred_check ON audit.log IS 'constraint of a constraint trigger';

CREATE VIEW audit.account_view AS SELECT id, balance FROM audit.accounts;
CREATE FUNCTION audit.insert_account() RETURNS trigger LANGUAGE plpgsql
    AS $$BEGIN INSERT INTO audit.accounts (id, balance) VALUES (NEW.id, NEW.balance); RETURN NEW; END$$;
CREATE TRIGGER instead_of_insert INSTEAD OF INSERT ON audit.account_view FOR EACH ROW EXECUTE FUNCTION audit.insert_account();
COMMENT ON TRIGGER instead_of_insert ON audit.account_view IS 'view trigger';

-- events_2 inherits a state that differs from its parent's and passes it on to events_2_1, while events_2_2 has one of its own.
CREATE TABLE audit.events (id int, part int) PARTITION BY LIST (part);
CREATE TABLE audit.events_1 PARTITION OF audit.events FOR VALUES IN (1);
CREATE TABLE audit.events_2 PARTITION OF audit.events FOR VALUES IN (2) PARTITION BY LIST (id);
CREATE TABLE audit.events_2_1 PARTITION OF audit.events_2 FOR VALUES IN (1);
CREATE TABLE audit.events_2_2 PARTITION OF audit.events_2 FOR VALUES IN (2);
CREATE TRIGGER events_insert AFTER INSERT ON audit.events FOR EACH ROW EXECUTE FUNCTION audit.nothing();
ALTER TABLE audit.events ENABLE ALWAYS TRIGGER events_insert;
ALTER TABLE audit.events_2 DISABLE TRIGGER events_insert;
ALTER TABLE audit.events_2_2 ENABLE REPLICA TRIGGER events_insert;
CREATE TRIGGER events_1_own BEFORE INSERT ON audit.events_1 FOR EACH ROW EXECUTE FUNCTION audit.nothing();

-- Renaming a constraint trigger keeps the name of its constraint, also on the partitions that exist by then, but not on events_3.
CREATE CONSTRAINT TRIGGER log_check AFTER DELETE ON audit.log DEFERRABLE FOR EACH ROW EXECUTE FUNCTION audit.nothing();
ALTER TRIGGER log_check ON audit.log RENAME TO "Renamed ""check""";
COMMENT ON CONSTRAINT log_check ON audit.log IS 'constraint of a renamed trigger';
CREATE CONSTRAINT TRIGGER events_check AFTER UPDATE ON audit.events DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION audit.nothing();
ALTER TRIGGER events_check ON audit.events RENAME TO events_renamed;
CREATE TABLE audit.events_3 PARTITION OF audit.events FOR VALUES IN (3);
ALTER TABLE audit.events_1 DISABLE TRIGGER events_renamed;
