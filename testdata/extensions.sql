-- Extensions in their own schemas, an extension that requires another, and objects that use extension objects across schemas.
CREATE SCHEMA extensions;
CREATE EXTENSION citext WITH SCHEMA extensions;
CREATE EXTENSION pg_trgm WITH SCHEMA extensions;
CREATE EXTENSION earthdistance CASCADE;
CREATE EXTENSION hstore WITH SCHEMA extensions VERSION '1.7';
CREATE EXTENSION btree_gist;
CREATE EXTENSION pg_buffercache WITH SCHEMA extensions;

CREATE TABLE public.users (
    id int PRIMARY KEY,
    email extensions.citext NOT NULL,
    attributes extensions.hstore,
    location public.earth
);
CREATE INDEX users_email_trigram ON public.users USING gin (email extensions.gin_trgm_ops);
CREATE INDEX users_location ON public.users USING gist (location);

-- Types that come with an extension's types and views: the array type of a type, and the row type of a view with its array type.
CREATE TABLE public.type_arrays (aliases extensions.citext[]);
CREATE TABLE public.row_types (buffer extensions.pg_buffercache);
CREATE TABLE public.row_type_arrays (buffers extensions.pg_buffercache[]);
