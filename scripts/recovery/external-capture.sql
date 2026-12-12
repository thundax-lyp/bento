-- Install while source writes are fenced. The collector and this trigger must
-- reach the same external ledger. Use a private server-side libpq service file.
BEGIN;
CREATE EXTENSION IF NOT EXISTS dblink WITH SCHEMA public;
LOCK TABLE bento_recovery.cursor IN ACCESS EXCLUSIVE MODE;
SELECT 1 / (EXISTS (
    SELECT 1 FROM bento_recovery.cursor WHERE id = :'stream_id' AND position = :'start_position'
))::integer;
ALTER TABLE bento_recovery.event ADD COLUMN external_ticket uuid, ADD COLUMN destruction jsonb;
CREATE FUNCTION bento_recovery.admit_external() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE capture_id uuid;
DECLARE receipt text;
BEGIN
    SELECT id INTO STRICT capture_id FROM bento_recovery.cursor;
    NEW.external_ticket := gen_random_uuid();
    IF NEW.relation = 'workspace_destruction_operation' AND NEW.current IS NOT NULL THEN
        SELECT jsonb_build_object('operation', to_jsonb(d), 'confirmation', to_jsonb(c), 'request', to_jsonb(r))
          INTO STRICT NEW.destruction
          FROM public.workspace_destruction_operation d
          JOIN public.workspace_destruction_confirmation c USING (confirmation_id)
          JOIN public.workspace_destruction_request r USING (request_id)
         WHERE to_jsonb(d) = NEW.current;
    END IF;
    SELECT answer INTO STRICT receipt
      FROM public.dblink('service=bento-recovery-ledger',
         format('SELECT bento_external.admit(%L,%L,%L,%L)', capture_id, NEW.position,
                NEW.external_ticket, to_jsonb(NEW))) AS reply(answer text);
    IF receipt <> 'admitted' THEN
        RAISE EXCEPTION 'external capture unavailable';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER admit_external BEFORE INSERT ON bento_recovery.event
FOR EACH ROW EXECUTE FUNCTION bento_recovery.admit_external();
ALTER TABLE bento_recovery.event ENABLE ALWAYS TRIGGER admit_external;
COMMIT;
