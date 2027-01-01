-- P1: permission groups and OIDC SSO identity links (PostgreSQL).
CREATE TABLE "groups" ("id" text NOT NULL, "name" text NOT NULL, "description" text NOT NULL DEFAULT (''), "permissions" jsonb NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
CREATE UNIQUE INDEX "groups_name_key" ON "groups" ("name");
ALTER TABLE "users" ADD COLUMN "sso_issuer" text NULL;
ALTER TABLE "users" ADD COLUMN "sso_subject" text NULL;
CREATE UNIQUE INDEX "user_sso_issuer_sso_subject" ON "users" ("sso_issuer", "sso_subject");
CREATE TABLE "user_groups" ("user_id" text NOT NULL, "group_id" text NOT NULL, PRIMARY KEY ("user_id", "group_id"), CONSTRAINT "user_groups_user_id" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE, CONSTRAINT "user_groups_group_id" FOREIGN KEY ("group_id") REFERENCES "groups" ("id") ON DELETE CASCADE);
