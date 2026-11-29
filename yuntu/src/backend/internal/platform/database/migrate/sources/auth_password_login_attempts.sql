CREATE TABLE IF NOT EXISTS "PasswordLoginAttempt" (
    "email" TEXT NOT NULL,
    "ip" TEXT NOT NULL,
    "failures" INTEGER NOT NULL,
    "lockedUntil" TEXT NOT NULL DEFAULT '',
    PRIMARY KEY ("email", "ip")
);

ALTER TABLE "EmailCode" ADD COLUMN "deliveryFailed" INTEGER NOT NULL DEFAULT 0;
