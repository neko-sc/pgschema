-- Indexes that do not back constraints.
CREATE TABLE public.documents (
    id int NOT NULL,
    title text,
    body text,
    tags text[],
    created_at timestamptz,
    score int
);
CREATE INDEX documents_partial ON public.documents (created_at) WHERE score > 10;
CREATE INDEX documents_expression ON public.documents (lower(title), (score + 1));
ALTER INDEX public.documents_expression ALTER COLUMN 1 SET STATISTICS 300;
ALTER INDEX public.documents_expression ALTER COLUMN 2 SET STATISTICS 50;
CREATE INDEX documents_pattern ON public.documents (title text_pattern_ops DESC NULLS LAST);
CREATE INDEX documents_collated ON public.documents (title COLLATE "C");
CREATE INDEX documents_include ON public.documents (id) INCLUDE (title) WITH (fillfactor = 60, deduplicate_items = off);
CREATE INDEX documents_tags ON public.documents USING gin (tags) WITH (fastupdate = off);
CREATE INDEX documents_created_brin ON public.documents USING brin (created_at) WITH (pages_per_range = 16);
CREATE INDEX documents_hash ON public.documents USING hash (body);
CREATE UNIQUE INDEX documents_id ON public.documents (id);
COMMENT ON INDEX public.documents_hash IS 'hash index';
ALTER TABLE public.documents CLUSTER ON documents_pattern;
ALTER TABLE public.documents REPLICA IDENTITY USING INDEX documents_id;
CREATE INDEX "Quoted ""index""" ON public.documents (score);
