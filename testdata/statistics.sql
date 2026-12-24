-- Extended statistics of every kind, on columns and expressions of tables and materialized views, also in another schema.
CREATE SCHEMA stats;
CREATE TABLE public.measurements (city text, zip text, temperature numeric, at timestamptz);
CREATE STATISTICS public.measurements_city_zip (ndistinct, dependencies) ON city, zip FROM public.measurements;
CREATE STATISTICS stats.measurements_mcv (mcv) ON city, zip FROM public.measurements;
CREATE STATISTICS stats.measurements_expressions ON (lower(city)), (temperature * 2) FROM public.measurements;
CREATE STATISTICS stats."Quoted ""statistics""" ON city, temperature FROM public.measurements;
ALTER STATISTICS stats.measurements_mcv SET STATISTICS 500;
ALTER STATISTICS public.measurements_city_zip SET STATISTICS 0;
COMMENT ON STATISTICS stats.measurements_mcv IS 'most common values';
CREATE MATERIALIZED VIEW public.measurement_cities AS SELECT city, zip FROM public.measurements;
CREATE STATISTICS public.cities ON city, zip FROM public.measurement_cities;
