-- Runs once, on the first start of an empty data volume.
-- A separate database for `make test`, so tests never touch dev data.
CREATE DATABASE cbms_test OWNER cbms;
