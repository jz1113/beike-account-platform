"""全量清空业务数据并保留机构/用户/设置。用法: DATABASE_URL=... python scripts/reset_data.py --confirm RESET_ALL_DATA"""
import argparse, os, sys
import psycopg

TABLES = ["distribution_items","distribution_batches","export_items","dedup_keys","account_reviews","accounts","source_rows","exports","imports"]

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--confirm", required=True)
    args = ap.parse_args()
    if args.confirm != "RESET_ALL_DATA":
        print("需 --confirm RESET_ALL_DATA"); sys.exit(1)
    dsn = os.environ.get("DATABASE_URL") or os.environ.get("OWNER_DATABASE_URL")
    if not dsn: print("缺少 DATABASE_URL"); sys.exit(1)
    with psycopg.connect(dsn, autocommit=True) as c:
        with c.cursor() as cur:
            for t in TABLES:
                cur.execute(f"DELETE FROM {t}")
            cur.execute("DELETE FROM audit_logs WHERE action NOT LIKE 'user%'")
    print("已清空，可重新入库")

if __name__ == "__main__":
    main()
