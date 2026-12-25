-- +goose Up
-- One QR code for everything an owner offers: a business's page also lists
-- the owner's other businesses. Both must have this on, so an owner can keep
-- one business apart (a clinic and a turf). Only an addition.
SET LOCAL lock_timeout = '4s';
ALTER TABLE providers ADD COLUMN shown_together boolean NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE providers DROP COLUMN shown_together;
