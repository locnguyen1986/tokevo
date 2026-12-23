DO $down$
DECLARE
    r record;
BEGIN
    FOR r IN
        SELECT c.oid::regclass AS name
          FROM pg_class c
         WHERE c.relnamespace = '{{SCHEMA}}'::regnamespace
           AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
           AND NOT c.relispartition
           AND c.relname <> 'schema_migrations'
    LOOP
        EXECUTE format('DROP TABLE IF EXISTS %s CASCADE', r.name);
    END LOOP;

    FOR r IN
        SELECT p.oid::regprocedure AS name
          FROM pg_proc p
         WHERE p.pronamespace = '{{SCHEMA}}'::regnamespace
           AND p.prokind IN ('f', 'p')
           AND NOT EXISTS (SELECT 1 FROM pg_depend d
                            WHERE d.objid = p.oid AND d.deptype = 'e')
    LOOP
        EXECUTE format('DROP FUNCTION IF EXISTS %s CASCADE', r.name);
    END LOOP;

    FOR r IN
        SELECT c.oid::regclass AS name
          FROM pg_class c
         WHERE c.relnamespace = '{{SCHEMA}}'::regnamespace
           AND c.relkind = 'S'
    LOOP
        EXECUTE format('DROP SEQUENCE IF EXISTS %s CASCADE', r.name);
    END LOOP;

    FOR r IN
        SELECT t.oid::regtype AS name
          FROM pg_type t
         WHERE t.typnamespace = '{{SCHEMA}}'::regnamespace
           AND t.typtype IN ('e', 'd', 'c', 'r')
           AND (t.typrelid = 0 OR EXISTS (SELECT 1 FROM pg_class c WHERE c.oid = t.typrelid AND c.relkind = 'c'))
    LOOP
        EXECUTE format('DROP TYPE IF EXISTS %s CASCADE', r.name);
    END LOOP;
END
$down$;
