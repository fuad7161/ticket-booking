-- Runs once when the Docker volume is first created.
-- A separate database for tests, so `make test` never touches dev data.
CREATE DATABASE booking_test OWNER booking;
