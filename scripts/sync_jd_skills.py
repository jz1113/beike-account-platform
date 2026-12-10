#!/usr/bin/env python3
"""京东 7 大核心技能同步与校验统一转发入口（实际实现收口于 backend/scripts/sync_jd_skills.py）。"""
from __future__ import annotations

import subprocess
import sys
from pathlib import Path

TARGET = Path(__file__).resolve().parent.parent / "backend" / "scripts" / "sync_jd_skills.py"


def main() -> int:
    return subprocess.call([sys.executable, "-B", str(TARGET), *sys.argv[1:]])


if __name__ == "__main__":
    sys.exit(main())
