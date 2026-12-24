SET LOCAL lock_timeout = '5s';

DO $$
BEGIN
  IF to_regclass('{{SCHEMA}}.request_archives') IS NOT NULL THEN
    IF NOT EXISTS (SELECT 1 FROM {{SCHEMA}}.request_archives) THEN
      DROP TABLE {{SCHEMA}}.request_archives;
    END IF;
  END IF;
END $$;
