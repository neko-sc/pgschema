-- Floating-point constants, which the server renders according to extra_float_digits, in every kind of expression.
CREATE TABLE public.readings (
    value double precision DEFAULT '0.0025'::double precision,
    ratio real CHECK (ratio > '1.1'::real)
);
CREATE VIEW public.scaled_readings AS SELECT value * '2.5e-3'::double precision AS scaled FROM public.readings;
CREATE FUNCTION public.scale(value double precision, factor double precision DEFAULT '0.333'::double precision) RETURNS double precision
    LANGUAGE sql IMMUTABLE RETURN value * factor;
CREATE INDEX readings_small ON public.readings (value) WHERE value < '0.125'::double precision;
