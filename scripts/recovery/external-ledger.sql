-- Run on the independent PostgreSQL instance. The source role receives only
-- EXECUTE on admit. The collector and recovery operator are trusted.
BEGIN;
CREATE SCHEMA bento_external;
CREATE TABLE bento_external.stream (
    id uuid PRIMARY KEY,
    manifest text NOT NULL CHECK (manifest ~ '^[0-9a-f]{64}$'),
    start_position bigint NOT NULL CHECK (start_position >= 0),
    inventory_anchor text,
    capture_identity uuid NOT NULL DEFAULT gen_random_uuid(),
    armed boolean NOT NULL DEFAULT false,
    admitted_count bigint NOT NULL DEFAULT 0,
    frozen_at timestamptz
);
CREATE TABLE bento_external.recovery_point (
    stream_id uuid NOT NULL REFERENCES bento_external.stream(id),
    manifest text NOT NULL,
    position bigint NOT NULL,
    inventory_anchor text NOT NULL UNIQUE,
    PRIMARY KEY (stream_id, manifest)
);
CREATE TABLE bento_external.event (
    stream_id uuid NOT NULL REFERENCES bento_external.stream(id),
    position bigint NOT NULL,
    ticket uuid PRIMARY KEY,
    payload jsonb NOT NULL,
    confirmed boolean NOT NULL DEFAULT false,
    aborted boolean NOT NULL DEFAULT false,
    CHECK (NOT (confirmed AND aborted))
);
CREATE UNIQUE INDEX external_committed_position
    ON bento_external.event (stream_id, position) WHERE confirmed;
CREATE INDEX external_stream_position ON bento_external.event (stream_id, position);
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
CREATE FUNCTION bento_external.admit(uuid, bigint, uuid, jsonb)
RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE stream bento_external.stream;
BEGIN
    SELECT * INTO STRICT stream FROM bento_external.stream s WHERE s.id = $1 FOR UPDATE;
    IF NOT stream.armed OR stream.frozen_at IS NOT NULL OR $2 <= stream.start_position
       OR current_setting('fsync') <> 'on' THEN
        RAISE EXCEPTION 'external capture unavailable';
    END IF;
    PERFORM set_config('synchronous_commit', 'on', true);
    INSERT INTO bento_external.event (stream_id, position, ticket, payload)
    VALUES ($1, $2, $3, $4);
    RETURN 'admitted';
END;
$$;
CREATE FUNCTION bento_external.identity(uuid)
RETURNS uuid LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT capture_identity FROM bento_external.stream WHERE id = $1
$$;
REVOKE ALL ON FUNCTION bento_external.identity(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION bento_external.admit(uuid,bigint,uuid,jsonb) FROM PUBLIC;
COMMIT;
