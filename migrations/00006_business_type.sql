-- +goose Up
-- What kind of business it is (turf, barber...). It only picks the words and
-- starting values on the owner's pages: internal/business checks the value,
-- and the booking engine never reads it.
ALTER TABLE providers ADD COLUMN business_type text NOT NULL DEFAULT 'other'
    CHECK (length(business_type) BETWEEN 1 AND 30);

-- +goose Down
ALTER TABLE providers DROP COLUMN business_type;
