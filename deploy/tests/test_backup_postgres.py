import argparse
import io
import json
import os
import subprocess
import sys
import tempfile
import traceback
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import backup


class TestBackupPostgres(unittest.TestCase):
    def test_dsn_formats_and_sqlite_fallback(self):
        for dsn in (
            "postgres://db/app",
            "postgresql://db/app?sslmode=require",
            "host='/tmp/socket directory' dbname=app password='a b'",
            r"application_name = 'ops nightly' dbname=app password=a\ b",
            "service=nightly",
        ):
            with self.subTest(dsn=dsn):
                self.assertTrue(backup.is_postgres_dsn(dsn))
        self.assertFalse(backup.is_postgres_dsn(""))
        with self.assertRaises(ValueError):
            backup.is_postgres_dsn("mysql://host/db")

    def test_dsn_password_is_stripped_from_argv_and_passed_via_env(self):
        dsn = "host='/tmp/socket directory' dbname=demo password='quoted value'"
        expected_clean_dsn = "host='/tmp/socket directory' dbname=demo"
        with tempfile.TemporaryDirectory() as temp:
            target = Path(temp) / "database.dump"
            counts = {table: i for i, table in enumerate(backup.CORE_TABLES)}
            snapshot = "00000003-00000002-1"
            reader, writer = os.pipe()
            with os.fdopen(writer, "w") as pipe:
                print(snapshot, *(f"{table}|{count}" for table, count in counts.items()),
                      "BEIKE_SNAPSHOT_READY", sep="\n", file=pipe)
            with os.fdopen(reader, "rb") as stream:
                proc = MagicMock()
                proc.stdin, proc.stdout = io.BytesIO(), stream
                proc.__enter__.return_value = proc

                def run(command, **kwargs):
                    if command[0] == "pg_dump":
                        target.write_bytes(b"unit fixture")
                    return subprocess.CompletedProcess(command, 0, "archive catalog", "")

                with patch.object(backup.shutil, "which", side_effect=lambda command: command), \
                     patch.object(backup.subprocess, "Popen", return_value=proc) as open_client, \
                     patch.object(backup.subprocess, "run", side_effect=run) as run_client:
                    self.assertEqual(backup.hot_backup_postgres(dsn, target), counts)
                exporter = open_client.call_args.args[0]
                exporter_env = open_client.call_args.kwargs.get("env") or {}
                dump = run_client.call_args_list[0].args[0]
                dump_env = run_client.call_args_list[0].kwargs.get("env") or {}
                self.assertEqual(exporter[exporter.index("--dbname") + 1], expected_clean_dsn)
                self.assertEqual(dump[dump.index("--dbname") + 1], expected_clean_dsn)
                self.assertNotIn("quoted value", " ".join(exporter))
                self.assertNotIn("quoted value", " ".join(dump))
                self.assertEqual(exporter_env.get("PGPASSWORD"), "quoted value")
                self.assertEqual(dump_env.get("PGPASSWORD"), "quoted value")
                self.assertEqual(dump[dump.index("--snapshot") + 1], snapshot)
                self.assertTrue(proc.stdin.closed)
                proc.wait.assert_called_once()

    def test_split_postgres_dsn_password_uri_and_conninfo(self):
        cases = [
            (
                "postgresql://alice:p%40ss%3A1@db.internal:5432/beike?sslmode=require",
                "postgresql://alice@db.internal:5432/beike?sslmode=require",
                "p@ss:1",
            ),
            (
                "postgres://alice@db.internal/beike?sslmode=require&password=s%201",
                "postgres://alice@db.internal/beike?sslmode=require",
                "s 1",
            ),
            (
                "postgres://user:sec@[::1]:5432/app",
                "postgres://user@[::1]:5432/app",
                "sec",
            ),
            (
                r"application_name = 'ops nightly' dbname=app password=a\ b",
                "application_name = 'ops nightly' dbname=app",
                "a b",
            ),
            (
                "postgresql://alice@db.internal:5432/beike?sslmode=require",
                "postgresql://alice@db.internal:5432/beike?sslmode=require",
                None,
            ),
            (
                "host='/tmp/socket' port=54862 user=fixture dbname=source_db",
                "host='/tmp/socket' port=54862 user=fixture dbname=source_db",
                None,
            ),
        ]
        for raw_dsn, expected_dsn, expected_pw in cases:
            with self.subTest(dsn=raw_dsn):
                clean_dsn, pw = backup.split_postgres_dsn_password(raw_dsn)
                self.assertEqual(clean_dsn, expected_dsn)
                self.assertEqual(pw, expected_pw)
        self.assertIsNone(backup.build_pg_env(None))

    def test_failures_and_timeouts_do_not_log_connection_material(self):
        marker = "synthetic-test-value"
        args = ["pg_dump", "--dbname", f"host=localhost password={marker}"]
        for outcome in (
            subprocess.CompletedProcess(args, 2, marker, marker),
            subprocess.TimeoutExpired(args, 1, stderr=marker),
        ):
            with self.subTest(outcome=type(outcome).__name__):
                with patch.object(backup.subprocess, "run", side_effect=outcome if isinstance(outcome, Exception) else None, return_value=outcome):
                    try:
                        backup.run_pg_client(args, "pg_dump 备份", 1)
                    except RuntimeError as exc:
                        self.assertNotIn(marker, "".join(traceback.format_exception(type(exc), exc, exc.__traceback__)))
                        self.assertIn("pg_dump", str(exc))
                    else:
                        self.fail("应报告备份失败")


@unittest.skipUnless(os.environ.get("BEIKE_TEST_BACKUP_PG_BIN"), "需提供隔离测试用的 PostgreSQL 工具目录")
class TestBackupPostgresIntegration(unittest.TestCase):
    def test_manifest_and_restore_share_snapshot_with_a_concurrent_writer(self):
        with tempfile.TemporaryDirectory(prefix="beike-pg-backup-", dir="/tmp") as temp:
            root = Path(temp)
            tools = Path(os.environ["BEIKE_TEST_BACKUP_PG_BIN"]).resolve()
            socket, cluster, out = root / "socket", root / "cluster", root / "backups"
            socket.mkdir(mode=0o700)
            out.mkdir()
            env = {
                "PATH": str(tools) + os.pathsep + os.defpath,
                "LC_ALL": "C", "PGHOST": str(socket), "PGPORT": "54862",
                "PGUSER": "fixture", "PGCONNECT_TIMEOUT": "5", "BEIKE_DATA_DIR": str(root),
            }

            def client(name, *args, sql=None):
                result = subprocess.run([str(tools / name), *map(str, args)], input=sql,
                                        capture_output=True, text=True, check=True, timeout=60)
                return result.stdout.strip()

            def psql(db, sql):
                return client("psql", "-XqAtw", "-v", "ON_ERROR_STOP=1", "-d", db, sql=sql)

            with patch.dict(os.environ, env, clear=True):
                client("initdb", "-D", cluster, "--auth=trust", "--username=fixture", "--encoding=UTF8", "--locale=C", "--no-sync")
                client("pg_ctl", "-D", cluster, "-l", root / "postgres.log", "-o",
                       f"-k {socket} -p 54862 -c listen_addresses=''", "-w", "start")
                try:
                    for name in ("source_db", "restored_db"):
                        client("createdb", name)
                    tables = backup.CORE_TABLES
                    psql("source_db", "".join(
                        f"CREATE TABLE {t} (id integer primary key, label text); INSERT INTO {t} VALUES (1, 'old');"
                        for t in tables
                    ))
                    dsn = f"host='{socket}' port=54862 user=fixture dbname=source_db application_name=backup_test"
                    args = argparse.Namespace(pg_url=dsn, db=str(root / "unused.db"), uploads="", novels="", imports="",
                                              force_rotate=False, keep_count=2)
                    dump = backup.dump_postgres_snapshot

                    def write_then_dump(url, archive, snapshot):
                        # 导出事务已建立；另一个连接在 pg_dump 导入该快照前更新并提交。
                        changes = "".join(f"UPDATE {t} SET label='new'; INSERT INTO {t} VALUES (2, 'more');" for t in tables)
                        psql("source_db", "BEGIN;" + changes + "COMMIT;")
                        dump(url, archive, snapshot)

                    with patch.object(backup, "dump_postgres_snapshot", side_effect=write_then_dump):
                        self.assertEqual(backup.create_snapshot(args, root, out), 0)
                    snapshot_dir, = list(out.glob("20*"))
                    manifest = json.loads((snapshot_dir / "manifest.json").read_text())
                    self.assertEqual(manifest["row_counts"], {t: 1 for t in tables})
                    self.assertEqual(manifest["database_engine"], "postgres")
                    client("pg_restore", "--exit-on-error", "--single-transaction", "--dbname=restored_db", snapshot_dir / "database.dump")
                    observed = " UNION ALL ".join(f"SELECT '{t}', COUNT(*), string_agg(label, ',' ORDER BY id) FROM {t}" for t in tables)
                    self.assertCountEqual(psql("restored_db", observed).splitlines(), [t + "|1|old" for t in tables])
                    self.assertCountEqual(psql("source_db", observed).splitlines(), [t + "|2|new,more" for t in tables])
                    check_sessions = "SELECT COUNT(*) FROM pg_stat_activity WHERE application_name='backup_test' AND xact_start IS NOT NULL"
                    self.assertEqual(psql("source_db", check_sessions), "0")
                    # 归档写入失败也应释放持有快照的事务。
                    with self.assertRaisesRegex(RuntimeError, "pg_dump"):
                        backup.hot_backup_postgres(dsn, root / "missing" / "archive.dump")
                    self.assertEqual(psql("source_db", check_sessions), "0")
                finally:
                    client("pg_ctl", "-D", cluster, "-m", "fast", "-w", "stop")


if __name__ == "__main__":
    unittest.main()
