-- +goose Up
-- The exact spot of a business, chosen on a map. Both or neither.
--
-- Only additions, so an older binary keeps serving while this runs.
SET LOCAL lock_timeout = '4s';

ALTER TABLE providers
    ADD COLUMN map_lat double precision CHECK (map_lat BETWEEN -90 AND 90),
    ADD COLUMN map_lng double precision CHECK (map_lng BETWEEN -180 AND 180),
    ADD CONSTRAINT providers_map_pin_check CHECK ((map_lat IS NULL) = (map_lng IS NULL));

-- +goose Down
ALTER TABLE providers DROP COLUMN map_lng, DROP COLUMN map_lat;
