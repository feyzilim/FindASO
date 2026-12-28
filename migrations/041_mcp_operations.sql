-- Request and work references commit with the original domain writes.
CREATE TABLE mcp_operations (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 request_id uuid NOT NULL UNIQUE,
 tool text NOT NULL,
 digest bytea NOT NULL CHECK (octet_length(digest)=32),
 scope jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 planning text,
 planned_at timestamptz
);
CREATE TABLE mcp_operation_items (
 seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 operation_id uuid NOT NULL REFERENCES mcp_operations,
 kind text NOT NULL CHECK(kind IN ('search','lookup','ai','subtitles','ads','watch','app','loop','plan')),
 target bigint NOT NULL,
 app_id bigint NOT NULL DEFAULT 0,
 source text NOT NULL,
 UNIQUE(operation_id,kind,target,app_id)
);
CREATE INDEX mcp_operation_page ON mcp_operation_items(operation_id,seq);
ALTER TABLE app_discovery_plans ADD COLUMN mcp_operation uuid REFERENCES mcp_operations,
 ADD COLUMN approved_model text, ADD COLUMN approved_settings_at timestamptz;
CREATE UNIQUE INDEX mcp_current_plan ON app_discovery_plans(mcp_operation) WHERE mcp_operation IS NOT NULL;
-- Both the membership trigger and the panel can stop an accepted scan.
CREATE FUNCTION mcp_finish_plan() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.mcp_operation IS NOT NULL AND (NEW.mode='off' OR NEW.last_planned_at IS DISTINCT FROM OLD.last_planned_at) THEN
   UPDATE public.mcp_operations SET planned_at=clock_timestamp(),
     planning=CASE WHEN NEW.last_planned_at IS DISTINCT FROM OLD.last_planned_at THEN NEW.progress_reason ELSE 'cancelled' END
     WHERE id=OLD.mcp_operation;
   NEW.mcp_operation=NULL;
 END IF;
 IF NEW.mode='off' THEN
   NEW.approved_model=NULL;
   NEW.approved_settings_at=NULL;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER mcp_plan_end BEFORE UPDATE ON app_discovery_plans FOR EACH ROW
 WHEN (OLD.mcp_operation IS NOT NULL OR OLD.approved_model IS NOT NULL)
 EXECUTE FUNCTION mcp_finish_plan();
