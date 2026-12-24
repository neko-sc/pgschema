-- database: ENCODING = 'LATIN1' LC_COLLATE = 'C' LC_CTYPE = 'C'
-- A database whose encoding needs conversion to UTF-8. Unicode escapes keep the script independent of the client encoding.
CREATE TABLE public.U&"caf\00E9" (U&"na\00EFve" text DEFAULT U&'\00FC');
COMMENT ON TABLE public.U&"caf\00E9" IS U&'cr\00E8me br\00FBl\00E9e';
