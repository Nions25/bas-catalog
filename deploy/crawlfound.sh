#!/bin/sh
# Разбор найденных сайтов на компоненты: API магазина целиком, иначе паук.
cd /opt/bas-catalog || exit 1
mkdir -p logs
while true; do
  LOG=logs/crawlfound-$(date +%F).log
  set -- $(./catalog discover-stats -db cat.db -left)
  LEFT=$2
  if [ "$LEFT" -gt 0 ]; then
    echo "=== $(date -u '+%F %T') crawl-found, осталось $LEFT" >> "$LOG"
    ./catalog crawl-found -db cat.db -n 300 -workers 24 -no-proxy >> "$LOG" 2>&1
  else
    # поиск ещё идёт или закончен: если обе службы простаивают — выходим
    if ! systemctl is-active --quiet bas-catalog-discover; then
      echo "=== $(date -u '+%F %T') всё найденное разобрано, чистка" >> "$LOG"
      ./catalog clean -db cat.db >> "$LOG" 2>&1
      ./catalog dupes -db cat.db -apply -show 0 -report logs/dupes-report.md >> "$LOG" 2>&1
      break
    fi
    sleep 300
  fi
done
