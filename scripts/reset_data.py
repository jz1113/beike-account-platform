"""仅用于一次性本机 HTTP 验收库。生产和日常工作库的旧清理入口已停用。"""
import argparse
import os
import re

import psycopg

INTAKE_TABLES = (
    "account_customer_edits", "distribution_items", "distribution_batches",
    "export_items", "dedup_keys", "account_reviews", "accounts", "source_rows",
    "exports", "imports",
)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verification-database", required=True)
    args = parser.parse_args()
    if not re.fullmatch(r"beike_verify_[0-9]+", args.verification_database):
        parser.error("只允许明确指定一次性验收库")
    with psycopg.connect(os.environ["OWNER_DATABASE_URL"]) as db:
        if db.info.host not in ("localhost", "127.0.0.1", "::1"):
            parser.error("只允许本机验收库")
        with db.cursor() as cursor:
            cursor.execute("SELECT current_database()")
            if cursor.fetchone()[0] != args.verification_database:
                parser.error("实际数据库与指定验收库不一致")
            cursor.execute("SET LOCAL row_security = off")
            cursor.execute("SET LOCAL lock_timeout = '5s'")
            cursor.execute("LOCK TABLE " + ", ".join(INTAKE_TABLES) + " IN ACCESS EXCLUSIVE MODE")
            for table in INTAKE_TABLES:
                cursor.execute("DELETE FROM " + table)
    print("已清空验收库的提报数据。授权、审计和附件均保留。")


if __name__ == "__main__":
    main()
