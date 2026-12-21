-- Preserve service order across upgrades from 00009. Unvisited rows receive
-- sequence values before new inserts can enter the sweep.
-- +goose Up
ALTER TABLE cronhub.log_archives
    ALTER COLUMN sweep_order SET DEFAULT nextval('cronhub.log_archive_sweep');
UPDATE cronhub.log_archives
    SET sweep_order=nextval('cronhub.log_archive_sweep')
    WHERE sweep_order=0;

-- +goose Down
ALTER TABLE cronhub.log_archives
    ALTER COLUMN sweep_order SET DEFAULT 0;
