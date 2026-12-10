"""双库快照在并发、业务行数骤降和文件损坏时的回归。"""
import os
import sqlite3
import subprocess
import sys
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path


DEPLOY = Path(__file__).resolve().parents[1]


class SnapshotTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.output = self.root / "backups"
        self.data = self.root / "data"
        creator = self.data / "yuntu"
        creator.mkdir(parents=True)
        with sqlite3.connect(self.data / "novel.db") as conn:
            conn.executescript("CREATE TABLE users(id); INSERT INTO users VALUES(1); CREATE TABLE books(id);")
            conn.executemany("INSERT INTO books VALUES(?)", [(n,) for n in range(20)])
        with sqlite3.connect(creator / "yuntu.db") as conn:
            conn.execute("CREATE TABLE assets(id)")

    def backup(self, *options):
        env = {"BEIKE_DATA_DIR": str(self.data), "PATH": os.defpath}
        return subprocess.run([sys.executable, DEPLOY / "backup.py", "--out", self.output,
                               "--keep-count", "1", *options], env=env, capture_output=True)

    def snapshots(self):
        return list(self.output.glob("20*T*Z"))

    def test_concurrent_backups_and_corrupt_creator_copy(self):
        with ThreadPoolExecutor(2) as workers:
            results = list(workers.map(lambda _: self.backup(), range(2)))
        self.assertEqual([r.returncode for r in results], [0, 0])
        snapshot, = self.snapshots()
        verify = [sys.executable, DEPLOY / "verify_snapshot.py", snapshot]
        self.assertEqual(subprocess.run(verify, capture_output=True).returncode, 0)
        (snapshot / "yuntu.db.dump").write_bytes(b"damaged")
        self.assertNotEqual(subprocess.run(verify, capture_output=True).returncode, 0)

    def test_repeated_drop_preserves_last_good_copy(self):
        self.assertEqual(self.backup().returncode, 0)
        healthy = self.snapshots()
        with sqlite3.connect(self.data / "novel.db") as conn:
            conn.execute("DELETE FROM books")
        for _ in range(2):
            self.assertNotEqual(self.backup().returncode, 0)
            self.assertEqual(self.snapshots(), healthy)
        self.assertEqual(self.backup("--force-rotate").returncode, 0)
        self.assertNotEqual(self.snapshots(), healthy)

    def test_named_restore_preserves_integrity_checks(self):
        self.assertEqual(self.backup().returncode, 0)
        snapshot, = self.snapshots()
        restored = snapshot.rename(self.root / "迁移演练")
        verify = [sys.executable, DEPLOY / "verify_snapshot.py", restored]
        self.assertEqual(subprocess.run(verify, capture_output=True).returncode, 0)
        (restored / "files.tar.gz").write_bytes(b"damaged")
        self.assertNotEqual(subprocess.run(verify, capture_output=True).returncode, 0)

    def test_rotation_keeps_older_formats_and_counts_complete_snapshots(self):
        self.output.mkdir()
        legacy = self.output / "backup-legacy.tar.gz"
        legacy.write_bytes(b"legacy")
        partial = self.output / "20200102T000000Z"
        partial.mkdir()
        self.assertEqual(self.backup().returncode, 0)
        saved, = [p for p in self.snapshots() if p != partial]
        old = saved.rename(self.output / "20200101T000000Z")
        self.assertEqual(self.backup("--keep-count", "2").returncode, 0)
        self.assertTrue(old.is_dir())
        self.assertTrue(partial.is_dir())
        self.assertTrue(legacy.is_file())

    def test_azhuo_data_dir_overrides_yuntu_db_path(self):
        custom_creator = self.root / "custom-creator-data"
        custom_creator.mkdir(parents=True)
        with sqlite3.connect(custom_creator / "yuntu.db") as conn:
            conn.executescript("CREATE TABLE custom_marker(id); INSERT INTO custom_marker VALUES(42);")
        # 即使移除默认 base_dir/yuntu，通过 AZHUO_DATA_DIR 仍应准确备份自定义创作库
        (self.data / "yuntu" / "yuntu.db").unlink()
        env = {
            "BEIKE_DATA_DIR": str(self.data),
            "AZHUO_DATA_DIR": str(custom_creator),
            "PATH": os.defpath,
        }
        res = subprocess.run(
            [sys.executable, DEPLOY / "backup.py", "--out", self.output, "--keep-count", "1"],
            env=env,
            capture_output=True,
        )
        self.assertEqual(res.returncode, 0, res.stderr.decode("utf-8", errors="replace"))
        snapshot, = self.snapshots()
        yuntu_dump = snapshot / "yuntu.db.dump"
        self.assertTrue(yuntu_dump.is_file())
        with sqlite3.connect(yuntu_dump) as conn:
            row = conn.execute("SELECT id FROM custom_marker").fetchone()
        self.assertEqual(row, (42,))
        verify = [sys.executable, DEPLOY / "verify_snapshot.py", snapshot]
        self.assertEqual(subprocess.run(verify, capture_output=True).returncode, 0)

    def test_jd_core_tables_drop_triggers_circuit_breaker(self):
        with sqlite3.connect(self.data / "novel.db") as conn:
            conn.execute("CREATE TABLE jd_sku_pool(id)")
            conn.executemany("INSERT INTO jd_sku_pool VALUES(?)", [(n,) for n in range(20)])
        self.assertEqual(self.backup().returncode, 0)
        healthy = self.snapshots()
        with sqlite3.connect(self.data / "novel.db") as conn:
            conn.execute("DELETE FROM jd_sku_pool")
        res = self.backup()
        self.assertNotEqual(res.returncode, 0)
        self.assertEqual(self.snapshots(), healthy)

    def test_tar_add_live_dir_tolerates_vanishing_files(self):
        import tarfile
        from unittest import mock

        if str(DEPLOY) not in sys.path:
            sys.path.insert(0, str(DEPLOY))
        import backup

        live_dir = self.root / "live_uploads"
        live_dir.mkdir()
        keep_file = live_dir / "keep.txt"
        vanish_file = live_dir / "vanish.tmp"
        keep_file.write_text("ok", encoding="utf-8")
        vanish_file.write_text("gone", encoding="utf-8")

        tar_path = self.root / "live.tar.gz"
        orig_add = tarfile.TarFile.add

        def flaky_add(tar_self, name, arcname=None, recursive=True, *args, **kwargs):
            if Path(name).name == "vanish.tmp":
                raise FileNotFoundError(name)
            return orig_add(tar_self, name, arcname=arcname, recursive=recursive, *args, **kwargs)

        with mock.patch.object(tarfile.TarFile, "add", new=flaky_add):
            with tarfile.open(tar_path, "w:gz") as tar:
                backup.tar_add_live_dir(tar, live_dir, "uploads")

        with tarfile.open(tar_path, "r:gz") as tar:
            names = tar.getnames()
        self.assertIn("uploads/keep.txt", names)
        self.assertNotIn("uploads/vanish.tmp", names)

    def test_yuntu_created_mid_backup_does_not_fail_toctou_validation(self):
        import argparse
        from unittest import mock

        if str(DEPLOY) not in sys.path:
            sys.path.insert(0, str(DEPLOY))
        import backup

        yuntu_path = self.data / "yuntu" / "yuntu.db"
        yuntu_path.unlink()
        self.output.mkdir(parents=True, exist_ok=True)
        (self.data / "uploads").mkdir(parents=True, exist_ok=True)
        (self.data / "uploads" / "a.txt").write_text("hi", encoding="utf-8")

        orig_tar_add = backup.tar_add_live_dir

        def create_yuntu_during_tar(tar, directory, arcname):
            if arcname == "uploads" and not yuntu_path.exists():
                with sqlite3.connect(yuntu_path) as conn:
                    conn.execute("CREATE TABLE late_table(id)")
            return orig_tar_add(tar, directory, arcname)

        args = argparse.Namespace(
            pg_url="",
            db=str(self.data / "novel.db"),
            uploads="",
            novels="",
            imports="",
            keep_count=1,
            force_rotate=False,
            _db_explicit=False,
        )
        with mock.patch.dict(os.environ, {"BEIKE_DATA_DIR": str(self.data)}, clear=False), \
             mock.patch.object(backup, "tar_add_live_dir", side_effect=create_yuntu_during_tar):
            rc = backup.create_snapshot(args, self.data, self.output)
        self.assertEqual(rc, 0)
        self.assertEqual(len(self.snapshots()), 1)
