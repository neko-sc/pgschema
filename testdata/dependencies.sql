-- Dependencies across kinds and schemas that only a topological order satisfies: every object sorts before what it depends on.
CREATE SCHEMA a_first;
CREATE SCHEMA z_last;
CREATE TYPE z_last.color AS ENUM ('red', 'green');
CREATE FUNCTION z_last.is_bright(value z_last.color) RETURNS boolean LANGUAGE sql IMMUTABLE BEGIN ATOMIC SELECT value = 'green'; END;
CREATE DOMAIN a_first.bright AS z_last.color CHECK (z_last.is_bright(VALUE));
CREATE TABLE z_last.palette (id int PRIMARY KEY, color a_first.bright);
CREATE TYPE a_first.palette_entry AS (entry z_last.palette, note text);
CREATE FUNCTION a_first.palette_size() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT count(*) FROM z_last.palette; END;
CREATE SEQUENCE z_last.ids;
CREATE FUNCTION a_first.next_id() RETURNS bigint LANGUAGE sql BEGIN ATOMIC SELECT nextval('z_last.ids'); END;
CREATE TABLE a_first.uses (id bigint DEFAULT a_first.next_id(), entry a_first.palette_entry, size bigint DEFAULT a_first.palette_size());
CREATE VIEW z_last.v1 AS SELECT * FROM a_first.uses;
CREATE VIEW a_first.v2 AS SELECT size FROM z_last.v1;
CREATE FUNCTION a_first.v2_total() RETURNS numeric LANGUAGE sql STABLE BEGIN ATOMIC SELECT sum(size) FROM a_first.v2; END;
CREATE MATERIALIZED VIEW a_first.m1 AS SELECT a_first.v2_total() AS total;
-- A function that reads the identity sequence of a table, which exists only once the table does.
CREATE TABLE z_last.counters (id bigint GENERATED ALWAYS AS IDENTITY);
CREATE FUNCTION a_first.next_counter() RETURNS bigint LANGUAGE sql BEGIN ATOMIC SELECT nextval('z_last.counters_id_seq'); END;
