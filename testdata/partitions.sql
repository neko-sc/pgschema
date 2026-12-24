-- Partitioned tables, their constraints, indexes and foreign keys, and partitions created by them or attached to them.
CREATE EXTENSION btree_gist;
CREATE SCHEMA sales;

CREATE TABLE sales.events (
    id bigint NOT NULL,
    happened date NOT NULL,
    kind text NOT NULL DEFAULT 'none',
    region text COLLATE "C",
    score int,
    doubled int GENERATED ALWAYS AS (score * 2) STORED,
    CONSTRAINT events_kind_check CHECK (kind <> '')
) PARTITION BY RANGE (happened);
ALTER TABLE sales.events ADD CONSTRAINT events_pkey PRIMARY KEY (id, happened);
CREATE INDEX events_kind ON sales.events (kind);
COMMENT ON TABLE sales.events IS 'partitioned';

CREATE TABLE sales.events_2023 PARTITION OF sales.events FOR VALUES FROM ('2023-01-01') TO ('2024-01-01');

-- Created standalone with a different column order and a dropped column, then attached.
CREATE TABLE sales.events_2024 (
    region text COLLATE "C",
    dropped int,
    doubled int GENERATED ALWAYS AS (score * 2) STORED,
    score int,
    kind text NOT NULL DEFAULT 'other',
    happened date NOT NULL,
    id bigint NOT NULL,
    CONSTRAINT events_kind_check CHECK (kind <> '')
);
ALTER TABLE sales.events_2024 DROP COLUMN dropped;
ALTER TABLE sales.events_2024 ADD CONSTRAINT "events 2024 key" PRIMARY KEY (id, happened);
CREATE INDEX events_2024_kind_custom ON sales.events_2024 (kind);
CREATE INDEX events_2024_region ON sales.events_2024 (region);
ALTER TABLE sales.events ATTACH PARTITION sales.events_2024 FOR VALUES FROM ('2024-01-01') TO ('2025-01-01');
COMMENT ON TABLE sales.events_2024 IS 'attached';

CREATE TABLE sales.events_2025 PARTITION OF sales.events FOR VALUES FROM ('2025-01-01') TO ('2026-01-01') PARTITION BY RANGE (happened);
CREATE TABLE sales.events_2025_first_half PARTITION OF sales.events_2025 FOR VALUES FROM ('2025-01-01') TO ('2025-07-01');
CREATE TABLE sales.events_2025_rest PARTITION OF sales.events_2025 DEFAULT;
CREATE TABLE sales.events_default PARTITION OF sales.events DEFAULT;

ALTER TABLE sales.events ADD CONSTRAINT events_positive CHECK (id > 0) NOT VALID;

CREATE TABLE sales.buckets (id int NOT NULL, label text) PARTITION BY HASH (id);
CREATE TABLE sales.buckets_0 PARTITION OF sales.buckets FOR VALUES WITH (MODULUS 2, REMAINDER 0);
CREATE TABLE sales.buckets_1 PARTITION OF sales.buckets FOR VALUES WITH (MODULUS 2, REMAINDER 1);
ALTER TABLE sales.buckets ADD UNIQUE (id);
COMMENT ON CONSTRAINT buckets_0_id_key ON sales.buckets_0 IS 'partition constraint';
COMMENT ON INDEX sales.buckets_1_id_key IS 'partition index';

CREATE TABLE sales.codes (code int, part int, CONSTRAINT codes_key UNIQUE NULLS NOT DISTINCT (code, part)) PARTITION BY LIST (part);
CREATE TABLE sales.codes_1 PARTITION OF sales.codes FOR VALUES IN (1);

-- A partitioned table with an access method and an exclusion constraint, which one partition has under a name of its own.
CREATE TABLE sales.reservations (room int, during tsrange, CONSTRAINT reservations_no_overlap EXCLUDE USING gist (room WITH =, during WITH &&))
    PARTITION BY LIST (room);
ALTER TABLE sales.reservations SET ACCESS METHOD heap;
CREATE TABLE sales.reservations_1 PARTITION OF sales.reservations FOR VALUES IN (1);
CREATE TABLE sales.reservations_2 (room int, during tsrange);
ALTER TABLE sales.reservations_2 ADD CONSTRAINT reservations_2_custom EXCLUDE USING gist (room WITH =, during WITH &&);
ALTER TABLE sales.reservations ATTACH PARTITION sales.reservations_2 FOR VALUES IN (2);

-- The primary key of a partition whose index is attached to an index that backs no constraint.
CREATE TABLE public.p (id int NOT NULL, k int NOT NULL) PARTITION BY LIST (k);
CREATE TABLE public.p1 PARTITION OF public.p FOR VALUES IN (1);
ALTER TABLE public.p1 ADD PRIMARY KEY (id, k);
CREATE UNIQUE INDEX p_key ON public.p (id, k);

-- Not-null constraints that are not valid, which a partition has under a name of its own or under that of its parent.
CREATE TABLE sales.drafts (id int, kind text, part int) PARTITION BY LIST (kind);
CREATE TABLE sales.drafts_a PARTITION OF sales.drafts FOR VALUES IN ('a') PARTITION BY LIST (part);
CREATE TABLE sales.drafts_a_1 PARTITION OF sales.drafts_a FOR VALUES IN (1);
CREATE TABLE sales.drafts_a_2 PARTITION OF sales.drafts_a FOR VALUES IN (2);
CREATE TABLE sales.drafts_b PARTITION OF sales.drafts FOR VALUES IN ('b') PARTITION BY LIST (part);
CREATE TABLE sales.drafts_b_1 PARTITION OF sales.drafts_b FOR VALUES IN (1);
ALTER TABLE ONLY sales.drafts_a_1 ADD CONSTRAINT drafts_a_1_own NOT NULL id NOT VALID;
ALTER TABLE ONLY sales.drafts_b_1 ADD CONSTRAINT drafts_b_1_own NOT NULL id NOT VALID;
ALTER TABLE sales.drafts_a ADD CONSTRAINT drafts_a_own NOT NULL id NOT VALID;
-- drafts_c defines the constraint itself, under the name of its parent's. drafts_d was attached with it, which left it inherited only.
CREATE TABLE sales.drafts_c PARTITION OF sales.drafts FOR VALUES IN ('c');
ALTER TABLE ONLY sales.drafts_c ADD CONSTRAINT drafts_id NOT NULL id NOT VALID;
ALTER TABLE sales.drafts ADD CONSTRAINT drafts_id NOT NULL id NOT VALID, ADD CONSTRAINT drafts_part NOT NULL part NOT VALID;
CREATE TABLE sales.drafts_d (part int, kind text, id int);
ALTER TABLE sales.drafts_d ADD CONSTRAINT drafts_id NOT NULL id NOT VALID, ADD CONSTRAINT drafts_part NOT NULL part NOT VALID;
ALTER TABLE sales.drafts ATTACH PARTITION sales.drafts_d FOR VALUES IN ('d');
COMMENT ON CONSTRAINT drafts_a_1_own ON sales.drafts_a_1 IS 'own name';
COMMENT ON CONSTRAINT drafts_a_own ON sales.drafts_a_2 IS 'name of the parent';

-- Foreign keys from and to partitioned tables.
CREATE TABLE sales.event_notes (event_id bigint, happened date, note text,
    FOREIGN KEY (event_id, happened) REFERENCES sales.events (id, happened));
CREATE TABLE sales.bucket_items (bucket_id int REFERENCES sales.buckets (id), position int) PARTITION BY RANGE (position);
CREATE TABLE sales.bucket_items_low PARTITION OF sales.bucket_items FOR VALUES FROM (0) TO (100);
CREATE TABLE sales.items (id int PRIMARY KEY);
CREATE TABLE sales.measurements (item_id int, at date) PARTITION BY RANGE (at);
CREATE TABLE sales.measurements_2025 PARTITION OF sales.measurements FOR VALUES FROM ('2025-01-01') TO ('2026-01-01');
ALTER TABLE sales.measurements ADD CONSTRAINT measurements_item_fkey FOREIGN KEY (item_id) REFERENCES sales.items NOT VALID;
CREATE TABLE sales.validated_measurements (item_id int, at date) PARTITION BY RANGE (at);
CREATE TABLE sales.validated_measurements_2025 PARTITION OF sales.validated_measurements FOR VALUES FROM ('2025-01-01') TO ('2026-01-01');
ALTER TABLE sales.validated_measurements ADD CONSTRAINT validated_measurements_item_fkey FOREIGN KEY (item_id) REFERENCES sales.items;

CREATE TABLE sales.numbered (id int GENERATED BY DEFAULT AS IDENTITY, part int NOT NULL) PARTITION BY LIST (part);
CREATE TABLE sales.numbered_1 PARTITION OF sales.numbered FOR VALUES IN (1);
ALTER TABLE sales.numbered ADD PRIMARY KEY (id, part) DEFERRABLE INITIALLY DEFERRED;
