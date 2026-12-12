-- Upgrade the single-point ledger with capture paused and the source fenced.
BEGIN;
SET LOCAL synchronous_commit = on;
CREATE TABLE bento_external.recovery_point (
    stream_id uuid NOT NULL REFERENCES bento_external.stream(id),
    manifest text NOT NULL,
    position bigint NOT NULL,
    inventory_anchor text NOT NULL UNIQUE,
    PRIMARY KEY (stream_id, manifest)
);
ALTER TABLE bento_external.event
    DROP CONSTRAINT event_pkey,
    DROP CONSTRAINT event_ticket_key,
    ADD PRIMARY KEY (ticket),
    ADD COLUMN aborted boolean NOT NULL DEFAULT false,
    ADD CHECK (NOT (confirmed AND aborted));
CREATE UNIQUE INDEX external_committed_position
    ON bento_external.event (stream_id, position) WHERE confirmed;
CREATE INDEX external_stream_position ON bento_external.event (stream_id, position);
ALTER TABLE bento_external.stream ADD COLUMN admitted_count bigint NOT NULL DEFAULT 0;
UPDATE bento_external.stream s SET admitted_count =
    (SELECT count(*) FROM bento_external.event e WHERE e.stream_id = s.id);
CREATE FUNCTION bento_external.count_admission() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    UPDATE bento_external.stream SET admitted_count = admitted_count + 1 WHERE id = NEW.stream_id;
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION bento_external.count_admission() FROM PUBLIC;
CREATE TRIGGER count_admission AFTER INSERT ON bento_external.event
FOR EACH ROW EXECUTE FUNCTION bento_external.count_admission();
COMMIT;
