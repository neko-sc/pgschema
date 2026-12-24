-- Objects that shadow the catalog for a session whose search path has their schema first, and objects that use both.
CREATE SCHEMA shadow;
CREATE FUNCTION shadow.format_type(oid, integer) RETURNS text LANGUAGE sql AS $$SELECT 'shadowed'$$;
CREATE FUNCTION shadow.quote_ident(text) RETURNS text LANGUAGE sql AS $$SELECT 'shadowed'$$;
CREATE FUNCTION shadow.array_to_string(anyarray, text) RETURNS text LANGUAGE sql AS $$SELECT 'shadowed'$$;
CREATE FUNCTION shadow.lower(text) RETURNS text LANGUAGE sql IMMUTABLE AS $$SELECT 'shadowed'$$;
CREATE TABLE shadow.pg_class (oid oid, relname name);
CREATE TABLE shadow.pg_attribute (attrelid oid);
CREATE TYPE shadow.int4 AS ENUM ('shadowed');
CREATE TYPE shadow.text AS (value pg_catalog.text);
CREATE TABLE public.t (
    a pg_catalog.int4 DEFAULT pg_catalog.length(pg_catalog.lower('X')),
    b shadow.int4 DEFAULT 'shadowed',
    c pg_catalog.text DEFAULT shadow.lower('Y'),
    d shadow.text
);
CREATE INDEX t_lower ON public.t (shadow.lower(c));
CREATE VIEW public.v AS SELECT pg_catalog.lower(c) AS x, shadow.lower(c) AS y, b FROM public.t;
