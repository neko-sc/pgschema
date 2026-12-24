-- Functions and procedures in every form. BEGIN ATOMIC bodies depend on the tables they read, which sort after them.
CREATE SCHEMA logic;

CREATE FUNCTION logic.add(a int, b int DEFAULT 1) RETURNS int LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS 'SELECT a + b';
CREATE FUNCTION logic.add(a numeric, b numeric) RETURNS numeric LANGUAGE sql IMMUTABLE LEAKPROOF AS $$SELECT a + b$$;
CREATE FUNCTION logic.greet(name text, OUT greeting text, INOUT counter int) LANGUAGE plpgsql AS $$
BEGIN
    greeting := 'hello ' || name;
    counter := counter + 1;
END
$$;
CREATE FUNCTION logic.total(VARIADIC numbers int[]) RETURNS bigint LANGUAGE sql STABLE COST 5 AS 'SELECT sum(n) FROM unnest(numbers) n';
CREATE FUNCTION logic.secure() RETURNS text LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, logic SET work_mem = '8MB'
    AS $$SELECT current_user::text$$;
CREATE FUNCTION logic.rows_of(count int) RETURNS TABLE (n int, label text) LANGUAGE sql ROWS 7
    AS $$SELECT n, n::text FROM generate_series(1, count) n$$;
CREATE PROCEDURE logic.log_message(IN message text, INOUT result text DEFAULT NULL) LANGUAGE plpgsql AS $$BEGIN result := message; END$$;
CREATE FUNCTION logic."Quoted ""name"""(x int) RETURNS int LANGUAGE sql AS 'SELECT x';
COMMENT ON FUNCTION logic.add(int, int) IS 'adds integers';
COMMENT ON PROCEDURE logic.log_message(text, text) IS 'logs';

CREATE FUNCTION logic.next_code() RETURNS text LANGUAGE sql VOLATILE AS $$SELECT 'code-' || pg_catalog.random()::text$$;
CREATE FUNCTION logic.is_even(value int) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT value % 2 = 0';
CREATE FUNCTION logic.doubled(value int) RETURNS int LANGUAGE sql IMMUTABLE BEGIN ATOMIC SELECT value * 2; END;

CREATE TABLE logic.items (
    id int GENERATED ALWAYS AS IDENTITY,
    value int CHECK (logic.is_even(value)),
    code text DEFAULT logic.next_code(),
    twice int GENERATED ALWAYS AS (logic.doubled(value)) STORED
);

CREATE FUNCTION logic.a_count_items() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT count(*) FROM logic.items; END;
CREATE PROCEDURE logic.a_insert_item(new_value int) LANGUAGE sql BEGIN ATOMIC INSERT INTO logic.items (value) VALUES (new_value); END;
CREATE FUNCTION logic.items_from(minimum int) RETURNS SETOF logic.items LANGUAGE sql STABLE AS 'SELECT * FROM logic.items WHERE value >= minimum';
CREATE TABLE logic.counters (count bigint DEFAULT logic.a_count_items());
