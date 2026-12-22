-- Modify "submission_results" table
ALTER TABLE "maxit"."submission_results" ALTER COLUMN "message" TYPE text;
-- Modify "submissions" table
ALTER TABLE "maxit"."submissions" ALTER COLUMN "status_message" TYPE text, ALTER COLUMN "status_message" DROP DEFAULT;
-- Modify "test_cases" table
ALTER TABLE "maxit"."test_cases" ADD COLUMN "deleted_at" timestamptz NULL;
-- Create index "idx_maxit_test_cases_deleted_at" to table: "test_cases"
CREATE INDEX "idx_maxit_test_cases_deleted_at" ON "maxit"."test_cases" ("deleted_at");
-- Uploading a new archive used to add test cases next to the old ones. An upload starts with test 1, so everything
-- before the newest test 1 of a task is outdated. The remaining tests take the highest limit set for their number,
-- because a limit edited by a teacher may have been saved on the outdated row.
UPDATE "maxit"."test_cases" tc SET "time_limit_ms" = m."time_limit_ms", "memory_limit_kb" = m."memory_limit_kb"
FROM (
  SELECT "task_id", "order", max("time_limit_ms") AS "time_limit_ms", max("memory_limit_kb") AS "memory_limit_kb"
  FROM "maxit"."test_cases" GROUP BY "task_id", "order" HAVING count(*) > 1
) m
WHERE tc."task_id" = m."task_id" AND tc."order" = m."order"
  AND tc."id" >= (SELECT max(n."id") FROM "maxit"."test_cases" n WHERE n."task_id" = tc."task_id" AND n."order" = 1);
UPDATE "maxit"."test_cases" tc SET "deleted_at" = CURRENT_TIMESTAMP
WHERE tc."id" < (SELECT max(n."id") FROM "maxit"."test_cases" n WHERE n."task_id" = tc."task_id" AND n."order" = 1);
