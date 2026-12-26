#!/bin/bash
# Records one demo.   usage: record.sh demo|handoff
set -e
export TERM=xterm-256color
out=/rec/out/$1
/rec/setup.sh "$1" >/dev/null 2>&1
/rec/drive.sh "$1" &
asciinema rec -q --overwrite --cols 104 --rows 18 -c "tmux -2 attach -t default" "$out.raw"
wait
# Drop what tmux prints when the server exits.
sed '/1049l/,$d' "$out.raw" >"$out.cast"
agg --font-dir /fonts --font-family "JetBrains Mono,DejaVu Sans Mono" --font-size 16 --line-height 1.3 --theme 0F1B3D,c8d0e0,1c2541,e06c75,98c379,F2B84B,61afef,c678dd,56b6c2,c8d0e0,5c6370,e06c75,98c379,F2B84B,61afef,c678dd,56b6c2,ffffff "$out.cast" "$out.gif"
