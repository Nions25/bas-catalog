#!/bin/sh
# Глубокий повторный обход сайтов, с которых старый паук прочитал только 40
# страниц. Каждый пройденный сайт отмечается в базе: перезапуск продолжает.
cd /opt/bas-catalog || exit 1
mkdir -p logs
LOG=logs/deep-$(date +%F).log
echo "=== $(date -u '+%F %T') глубокий обход" >> "$LOG"
./catalog crawl-found -db cat.db -deep -n 5000 -workers 40 -per 2500 -patience 120 -site-time 90m -no-proxy >> "$LOG" 2>&1 || exit 1
echo "=== $(date -u '+%F %T') чистка" >> "$LOG"
./catalog clean -db cat.db >> "$LOG" 2>&1
./catalog dupes -db cat.db -apply -show 0 -report logs/dupes-report.md >> "$LOG" 2>&1
echo "=== $(date -u '+%F %T') готово" >> "$LOG"
