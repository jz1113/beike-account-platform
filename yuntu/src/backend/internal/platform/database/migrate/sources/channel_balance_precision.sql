ALTER TABLE "RelayChannel" ADD COLUMN "balanceCostRemainderMicros" INTEGER NOT NULL DEFAULT 0 CHECK ("balanceCostRemainderMicros" >= 0 AND "balanceCostRemainderMicros" < 10000);
