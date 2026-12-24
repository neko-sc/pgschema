-- Enum, domain and composite types, and a table that uses all of them.
CREATE SCHEMA kinds;

CREATE TYPE kinds.mood AS ENUM ('sad', 'ok', 'happy');
ALTER TYPE kinds.mood ADD VALUE 'meh' BEFORE 'ok';
ALTER TYPE kinds.mood ADD VALUE 'it''s "quoted"';
CREATE TYPE kinds.nothing_yet AS ENUM ();
COMMENT ON TYPE kinds.mood IS 'feelings';

CREATE DOMAIN kinds.positive AS int CONSTRAINT positive_check CHECK (VALUE > 0);
-- Sorts before the domain it is based on.
CREATE DOMAIN kinds.a_small AS kinds.positive DEFAULT 1 CONSTRAINT small CHECK (VALUE < 100) NOT NULL;
CREATE DOMAIN kinds.code AS text COLLATE "C" DEFAULT 'none' CONSTRAINT code_required NOT NULL CHECK (VALUE <> '');
CREATE DOMAIN kinds.feeling AS kinds.mood CHECK (VALUE <> 'sad');
CREATE DOMAIN kinds.amount AS numeric(12, 2);
COMMENT ON CONSTRAINT positive_check ON DOMAIN kinds.positive IS 'inline check';
COMMENT ON CONSTRAINT code_required ON DOMAIN kinds.code IS 'inline not null';
COMMENT ON DOMAIN kinds.code IS 'codes';

-- Sorts before the domain it uses.
CREATE TYPE kinds.couple AS (left_value int, right_value text COLLATE "C", feeling kinds.feeling);
CREATE TYPE kinds.reshaped AS (a int, b int, c int);
ALTER TYPE kinds.reshaped DROP ATTRIBUTE b;
ALTER TYPE kinds.reshaped ADD ATTRIBUTE b text;
CREATE TYPE kinds.nothing AS ();
COMMENT ON TYPE kinds.couple IS 'two values';
COMMENT ON COLUMN kinds.couple.left_value IS 'left';

CREATE TABLE kinds.uses (
    mood kinds.mood DEFAULT 'happy',
    moods kinds.mood[],
    small kinds.a_small,
    amount kinds.amount,
    code kinds.code,
    couple kinds.couple,
    couples kinds.couple[]
);
-- A NOT VALID domain constraint that existing rows violate.
INSERT INTO kinds.uses (amount, code) VALUES (5000000, 'x');
ALTER DOMAIN kinds.amount ADD CONSTRAINT amount_limit CHECK (VALUE < 1000000) NOT VALID;
COMMENT ON CONSTRAINT amount_limit ON DOMAIN kinds.amount IS 'not valid';
