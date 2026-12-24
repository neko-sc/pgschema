-- requires: 19
-- Changing CHECK enforcement and the expression of a virtual column referenced by a CHECK.
CREATE TABLE public.measurements (
    reading int,
    doubled int GENERATED ALWAYS AS (reading) VIRTUAL,
    address inet,
    CONSTRAINT positive_reading CHECK (reading > 0) NOT ENFORCED,
    CONSTRAINT small_reading CHECK (reading < 100),
    CONSTRAINT positive_doubled CHECK (doubled > 0)
);
ALTER TABLE public.measurements ALTER CONSTRAINT positive_reading ENFORCED;
ALTER TABLE public.measurements ALTER CONSTRAINT small_reading NOT ENFORCED;
ALTER TABLE public.measurements ALTER COLUMN doubled SET EXPRESSION AS (reading * 2);
CREATE STATISTICS public.measurement_values ON reading, doubled FROM public.measurements;

-- The default GiST operator class for inet needs no extension.
CREATE INDEX measurements_address ON public.measurements USING gist (address);
