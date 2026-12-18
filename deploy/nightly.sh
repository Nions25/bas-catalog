#!/bin/sh
# Ночной сбор каталога: магазины по API, сайты производителей, очистка.
set -u
exec 9>/opt/bas-catalog/.crawl.lock
flock -n 9 || { echo "сбор уже идёт"; exit 0; }
cd /opt/bas-catalog
B=./catalog
DB=cat.db
L=logs/$(date +%F)
mkdir -p logs
retail() { grep -v '^#' "$1" | sed 's#https\?://##; s#^www\.##; s#/.*##' | grep . | paste -sd, -; }

$B bulk -db $DB -workers 24 > $L-bulk.log 2>&1
for f in retailers_codex.txt retailers_more.txt; do
  [ -f "$f" ] && $B bulk -db $DB -only "$(retail $f)" -sites $f -workers 6 > $L-$f.log 2>&1
done
$B harvest -db $DB -per 800 -workers 24 > $L-harvest.log 2>&1
$B clean -db $DB > $L-clean.log 2>&1
$B dupes -db $DB -apply -show 0 -report logs/dupes-report.md > $L-dupes.log 2>&1
find logs -name '*.log' -mtime +14 -delete
