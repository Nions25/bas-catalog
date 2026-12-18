#!/bin/sh
# Долгий поиск новых сайтов дрон-оборудования (в первую очередь китайских).
# Очередь хранится в базе: перезапуск продолжает с того же места.
cd /opt/bas-catalog || exit 1
mkdir -p logs
LOG=logs/discover-$(date +%F).log
HUBS=""
[ -f hubs_cn.txt ] && HUBS="-hubs hubs_cn.txt"
SEEDS=""
[ -f gpt_seeds_cn.txt ] && SEEDS="-seeds gpt_seeds_cn.txt"
while true; do
  echo "=== $(date -u '+%F %T') discover" >> "$LOG"
  ./catalog discover -db cat.db -target 10000 -workers 48 -checks 20000 -timeout 20s $HUBS $SEEDS >> "$LOG" 2>&1
  HUBS="" # хабы обходятся один раз (повтор отмечен в базе)
  set -- $(./catalog discover-stats -db cat.db -left)
  QUEUED=$1; CN=$3
  echo "=== $(date -u '+%F %T') очередь $QUEUED, китайских релевантных $CN" >> "$LOG"
  if [ "$CN" -ge 10000 ] || [ "$QUEUED" -eq 0 ]; then
    echo "=== цель достигнута или очередь пуста — поиск остановлен" >> "$LOG"
    break
  fi
  sleep 30
done
