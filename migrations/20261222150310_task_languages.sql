-- Create "task_languages" table
CREATE TABLE "maxit"."task_languages" (
  "task_id" bigint NOT NULL,
  "language_config_id" bigint NOT NULL,
  PRIMARY KEY ("task_id", "language_config_id"),
  CONSTRAINT "fk_maxit_task_languages_language_config" FOREIGN KEY ("language_config_id") REFERENCES "maxit"."language_configs" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "fk_maxit_task_languages_task" FOREIGN KEY ("task_id") REFERENCES "maxit"."tasks" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION
);
