-- +goose Up
-- What customers want to know before they come: a logo, where it is, how to
-- reach the business. Everything is optional; '' means not given.
--
-- Only additions, so an older binary keeps serving while this runs.
SET LOCAL lock_timeout = '4s';

-- logo is the version of the picture in provider_logos, part of its address,
-- so browsers can keep a picture for good. '' means there is none.
ALTER TABLE providers
    ADD COLUMN logo       text NOT NULL DEFAULT '' CHECK (length(logo) <= 64),
    ADD COLUMN about      text NOT NULL DEFAULT '' CHECK (length(about) <= 600),
    ADD COLUMN whatsapp   text NOT NULL DEFAULT '' CHECK (whatsapp = '' OR whatsapp ~ '^\+[1-9][0-9]{6,14}$'),
    ADD COLUMN email      text NOT NULL DEFAULT '' CHECK (length(email) <= 254),
    ADD COLUMN address    text NOT NULL DEFAULT '' CHECK (length(address) <= 300),
    ADD COLUMN directions text NOT NULL DEFAULT '' CHECK (length(directions) <= 300),
    ADD COLUMN map_link   text NOT NULL DEFAULT '' CHECK (map_link = '' OR map_link ~ '^https?://'),
    ADD COLUMN visit_note text NOT NULL DEFAULT '' CHECK (length(visit_note) <= 600),
    ADD COLUMN website    text NOT NULL DEFAULT '' CHECK (website = '' OR website ~ '^https?://'),
    ADD COLUMN facebook   text NOT NULL DEFAULT '' CHECK (facebook = '' OR facebook ~ '^https?://'),
    ADD COLUMN instagram  text NOT NULL DEFAULT '' CHECK (instagram = '' OR instagram ~ '^https?://');

-- The pictures have their own table: providers is read on every page.
CREATE TABLE provider_logos (
    provider_id  bigint      PRIMARY KEY REFERENCES providers (id),
    content_type text        NOT NULL CHECK (content_type IN ('image/png', 'image/jpeg')),
    picture      bytea       NOT NULL CHECK (length(picture) BETWEEN 1 AND 2097152),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- The person behind the account. Only the operator sees these.
ALTER TABLE accounts
    ADD COLUMN name  text NOT NULL DEFAULT '' CHECK (length(name) <= 100),
    ADD COLUMN phone text NOT NULL DEFAULT '' CHECK (phone = '' OR phone ~ '^\+[1-9][0-9]{6,14}$');

-- +goose Down
ALTER TABLE accounts DROP COLUMN phone, DROP COLUMN name;
DROP TABLE provider_logos;
ALTER TABLE providers DROP COLUMN instagram, DROP COLUMN facebook, DROP COLUMN website, DROP COLUMN visit_note,
    DROP COLUMN map_link, DROP COLUMN directions, DROP COLUMN address, DROP COLUMN email, DROP COLUMN whatsapp,
    DROP COLUMN about, DROP COLUMN logo;
