-- Primary keys, unique, check, not-null, foreign key and exclusion constraints with every option.
CREATE EXTENSION btree_gist;
CREATE SCHEMA billing;

CREATE TABLE public.accounts (
    id int NOT NULL,
    region text NOT NULL,
    code text,
    alias text,
    balance numeric CHECK (balance >= 0),
    CONSTRAINT accounts_pkey PRIMARY KEY (id) WITH (fillfactor = 80),
    CONSTRAINT accounts_code_key UNIQUE (code) INCLUDE (alias),
    CONSTRAINT accounts_region_alias_key UNIQUE (region, alias) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT accounts_alias_key UNIQUE (alias) DEFERRABLE
);
ALTER TABLE public.accounts ADD CONSTRAINT accounts_code_check CHECK (code <> '') NOT VALID;
ALTER TABLE public.accounts ADD CONSTRAINT accounts_local_check CHECK (region <> 'nowhere') NO INHERIT;
COMMENT ON CONSTRAINT accounts_pkey ON public.accounts IS 'primary key';
COMMENT ON INDEX public.accounts_pkey IS 'primary key index';
COMMENT ON CONSTRAINT accounts_code_check ON public.accounts IS 'not valid check';
COMMENT ON CONSTRAINT accounts_local_check ON public.accounts IS 'inline check';
CREATE UNIQUE INDEX accounts_region_code ON public.accounts (region, code);

CREATE TABLE billing.invoices (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id int NOT NULL REFERENCES public.accounts ON DELETE CASCADE ON UPDATE RESTRICT,
    region text,
    code text,
    parent_id bigint,
    period tsrange,
    room int,
    CONSTRAINT invoices_account_code_fkey FOREIGN KEY (region, code) REFERENCES public.accounts (region, code) MATCH FULL DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT invoices_no_overlap EXCLUDE USING gist (room WITH =, period WITH &&) WHERE (room > 0)
);
ALTER TABLE billing.invoices ADD CONSTRAINT invoices_parent_fkey FOREIGN KEY (parent_id) REFERENCES billing.invoices (id) NOT VALID;
COMMENT ON CONSTRAINT invoices_parent_fkey ON billing.invoices IS 'self reference';
COMMENT ON CONSTRAINT invoices_no_overlap ON billing.invoices IS 'exclusion';

-- Not-null constraints that are named, not inherited or not valid, and constraints that are not enforced.
CREATE TABLE public.items (
    id int CONSTRAINT "item id required" NOT NULL,
    name text CONSTRAINT items_name_required NOT NULL NO INHERIT,
    price int,
    CONSTRAINT items_pkey PRIMARY KEY (id),
    CONSTRAINT items_price_check CHECK (price > 0) NOT ENFORCED
);
ALTER TABLE public.items ADD CONSTRAINT items_price_not_null NOT NULL price NOT VALID;
CREATE TABLE public.rooms (id int, during tstzrange, CONSTRAINT rooms_pkey PRIMARY KEY (id, during WITHOUT OVERLAPS));
CREATE TABLE public.bookings (
    room_id int,
    during tstzrange,
    item_id int,
    CONSTRAINT bookings_room_fkey FOREIGN KEY (room_id, PERIOD during) REFERENCES public.rooms (id, PERIOD during),
    CONSTRAINT bookings_item_fkey FOREIGN KEY (item_id) REFERENCES public.items NOT ENFORCED
);

CREATE TABLE public.nullable (a int, b int, CONSTRAINT nullable_a_key UNIQUE NULLS NOT DISTINCT (a));
CREATE UNIQUE INDEX nullable_b ON public.nullable (b) NULLS NOT DISTINCT;

-- A clustered table with a replica identity index, both on a primary key that needs quoting.
CREATE TABLE public."Ledger" ("Entry" int NOT NULL, amount int NOT NULL);
ALTER TABLE public."Ledger" ADD CONSTRAINT "Ledger Key" PRIMARY KEY ("Entry");
ALTER TABLE public."Ledger" CLUSTER ON "Ledger Key";
ALTER TABLE public."Ledger" REPLICA IDENTITY USING INDEX "Ledger Key";

-- Renaming the index behind a constraint renames the constraint with it, so the comment on the constraint finds it.
CREATE TABLE public.renamed (id int CONSTRAINT renamed_pkey PRIMARY KEY, code int CONSTRAINT renamed_code_key UNIQUE DEFERRABLE);
ALTER INDEX public.renamed_pkey RENAME TO renamed_id;
ALTER INDEX public.renamed_code_key RENAME TO renamed_code;
COMMENT ON CONSTRAINT renamed_id ON public.renamed IS 'renamed through its index';
COMMENT ON INDEX public.renamed_code IS 'renamed index';
ALTER TABLE public.renamed CLUSTER ON renamed_id;

-- ALTER TABLE ... ADD CONSTRAINT must repeat the storage parameters of a partitioned table's constraints before the deferrability.
CREATE TABLE public.ranges (
    id int,
    code int,
    CONSTRAINT ranges_pkey PRIMARY KEY (id) WITH (fillfactor = 50),
    CONSTRAINT ranges_code_key UNIQUE (code, id) INCLUDE (id) WITH (fillfactor = 60) DEFERRABLE INITIALLY DEFERRED
) PARTITION BY RANGE (id);
CREATE TABLE public.ranges_low PARTITION OF public.ranges FOR VALUES FROM (0) TO (10);
CREATE TABLE public.slots (a int, CONSTRAINT slots_excl EXCLUDE USING btree ((a + 1) WITH =) WITH (fillfactor = 70));
ALTER INDEX public.slots_excl ALTER COLUMN 1 SET STATISTICS 123;
