-- Views and materialized views over tables, views, partitioned tables and functions. Names sort before the objects they read.
CREATE SCHEMA reports;
CREATE TABLE reports.orders (id int PRIMARY KEY, customer text NOT NULL, amount numeric NOT NULL, placed date NOT NULL);
INSERT INTO reports.orders VALUES (1, 'a', 10, '2025-01-01'), (2, 'b', 20, '2025-01-02');

CREATE VIEW reports.z_large_orders WITH (security_barrier) AS SELECT id, customer, amount FROM reports.orders WHERE amount > 15;
CREATE VIEW reports.a_large_customers AS SELECT DISTINCT customer FROM reports.z_large_orders;
CREATE VIEW reports.checked WITH (check_option = local) AS SELECT id, customer, amount, placed FROM reports.orders WHERE amount > 0;
CREATE VIEW reports.cascaded AS SELECT * FROM reports.checked WHERE amount < 100 WITH CASCADED CHECK OPTION;
CREATE VIEW reports.invoker WITH (security_invoker = true, security_barrier = false) AS SELECT id FROM reports.orders;
CREATE RECURSIVE VIEW reports.numbers (n) AS VALUES (1) UNION ALL SELECT n + 1 FROM numbers WHERE n < 10;
CREATE VIEW reports.renamed (order_id, who) AS SELECT id, customer FROM reports.orders;
ALTER VIEW reports.checked ALTER COLUMN amount SET DEFAULT 1;
COMMENT ON VIEW reports.checked IS 'checked view';
COMMENT ON COLUMN reports.checked.customer IS 'customer name';

CREATE MATERIALIZED VIEW reports.z_totals AS SELECT customer, sum(amount) AS total FROM reports.orders GROUP BY customer;
CREATE UNIQUE INDEX z_totals_customer ON reports.z_totals (customer);
CREATE INDEX z_totals_total ON reports.z_totals (total) WITH (fillfactor = 50);
CREATE INDEX z_totals_expression ON reports.z_totals ((total * 2));
ALTER INDEX reports.z_totals_expression ALTER COLUMN 1 SET STATISTICS 30;
COMMENT ON INDEX reports.z_totals_total IS 'by total';
ALTER MATERIALIZED VIEW reports.z_totals CLUSTER ON z_totals_customer;
ALTER MATERIALIZED VIEW reports.z_totals ALTER COLUMN total SET STATISTICS 200;
ALTER MATERIALIZED VIEW reports.z_totals ALTER COLUMN customer SET STORAGE EXTERNAL;
COMMENT ON MATERIALIZED VIEW reports.z_totals IS 'totals';
COMMENT ON COLUMN reports.z_totals.total IS 'sum';
CREATE MATERIALIZED VIEW reports.a_top AS SELECT customer FROM reports.z_totals WHERE total > 15;
CREATE MATERIALIZED VIEW reports.over_view WITH (fillfactor = 70, autovacuum_enabled = false) AS SELECT customer FROM reports.a_large_customers;
CREATE MATERIALIZED VIEW reports.unpopulated AS SELECT id FROM reports.orders WITH NO DATA;
CREATE INDEX unpopulated_id ON reports.unpopulated (id);

CREATE TABLE reports.events (id int, at date) PARTITION BY RANGE (at);
CREATE TABLE reports.events_2025 PARTITION OF reports.events FOR VALUES FROM ('2025-01-01') TO ('2026-01-01');
CREATE INDEX events_at ON reports.events (at);
CREATE MATERIALIZED VIEW reports.event_days AS SELECT at, count(*) AS events FROM reports.events GROUP BY at;

CREATE FUNCTION reports.order_count() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT count(*) FROM reports.orders; END;
CREATE MATERIALIZED VIEW reports.counted AS SELECT reports.order_count() AS orders;
