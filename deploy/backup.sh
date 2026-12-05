#!/usr/bin/env bash
# SQLite 热备份。
#
# VACUUM INTO 在 WAL 模式下产生一致性快照，不需要停服，
# 也不会因为写入正在进行而得到损坏的文件。
# 备份期间只持读事务，写入会短暂等待，通常在一秒内结束。
set -euo pipefail

DB="${DB_PATH:-./data/canteen.db}"
DIR="${BACKUP_DIR:-./backups}"
KEEP_DAYS="${KEEP_DAYS:-14}"

if [ ! -f "$DB" ]; then
  echo "数据库不存在: $DB" >&2
  exit 1
fi

mkdir -p "$DIR"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT="$DIR/canteen-$STAMP.db"

# 目标文件必须不存在，VACUUM INTO 不接受覆盖
sqlite3 "$DB" "PRAGMA wal_checkpoint(TRUNCATE); VACUUM INTO '$OUT';"
gzip -f "$OUT"

find "$DIR" -name 'canteen-*.db.gz' -mtime +"$KEEP_DAYS" -delete
echo "备份完成: $OUT.gz"
ls -lh "$OUT.gz" | awk '{print "大小:", $5}'
